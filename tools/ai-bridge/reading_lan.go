package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type readingLAN struct {
	svc *readingService

	mu             sync.Mutex
	srv            *http.Server
	port           int
	urls           []string
	startedAt      time.Time
	lastActivity   time.Time
	idleTimeout    time.Duration
	maxLifetime    time.Duration
	code           string
	codeExpires    time.Time
	sessions       map[string]*lanSession
	failures       map[string][]time.Time
	queue          []string
	closed         bool
}

type lanSession struct {
	csrf    string
	expires time.Time
}

const lanCookieName = "air_lan_sid"

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is exceptional; fall back to time-based entropy
		// but never reuse an empty token.
		x := time.Now().UnixNano()
		for i := range b {
			b[i] = byte(x >> uint((i%8)*8))
		}
	}
	return hex.EncodeToString(b)
}

func randomCode() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	n := int(b[0])<<16 | int(b[1])<<8 | int(b[2])
	v := 100000 + n%900000
	return strconv.Itoa(v)
}

func lanListenAddress() string {
	if v := strings.TrimSpace(getenv("AIREADING_LAN_LISTEN")); v != "" {
		return v
	}
	port := 8790
	if v := strings.TrimSpace(getenv("AIREADING_LAN_PORT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n < 65536 {
			port = n
		}
	}
	return fmt.Sprintf("0.0.0.0:%d", port)
}

func getenv(k string) string {
	return os.Getenv(k)
}

func (s *readingService) lanURLs(port int) []string {
	urls := []string{}
	if listen := strings.TrimSpace(getenv("AIREADING_LAN_LISTEN")); strings.HasPrefix(listen, "127.0.0.1") || strings.HasPrefix(listen, "localhost") {
		return []string{fmt.Sprintf("http://127.0.0.1:%d/", port)}
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok || ipnet.IP.IsLoopback() || ipnet.IP.To4() == nil || ipnet.IP.IsLinkLocalUnicast() {
			continue
		}
		urls = append(urls, fmt.Sprintf("http://%s:%d/", ipnet.IP.String(), port))
	}
	if len(urls) == 0 {
		urls = append(urls, fmt.Sprintf("http://127.0.0.1:%d/", port))
	}
	return urls
}

func (s *readingService) lanStatus() map[string]any {
	s.mu.Lock()
	l := s.lan
	s.mu.Unlock()
	if l == nil {
		return map[string]any{"running": false}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return map[string]any{"running": false}
	}
	return map[string]any{
		"running": true, "port": l.port, "urls": append([]string(nil), l.urls...),
		"started_at": l.startedAt, "idle_minutes": int(l.idleTimeout / time.Minute), "lifetime_minutes": int(l.maxLifetime / time.Minute),
		"expires_at": l.startedAt.Add(l.maxLifetime), "paired_devices": len(l.sessions), "pending_input": len(l.queue),
	}
}

func (s *readingService) stopLANObject(l *readingLAN) {
	if l == nil {
		return
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.closed = true
	srv := l.srv
	l.sessions = map[string]*lanSession{}
	l.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
	s.mu.Lock()
	if s.lan == l {
		s.lan = nil
	}
	s.mu.Unlock()
}

func (s *readingService) startLAN(idleMin, lifetimeMin int) (map[string]any, error) {
	if idleMin <= 0 {
		idleMin = 10
	}
	if idleMin > 60 {
		idleMin = 60
	}
	if lifetimeMin <= 0 {
		lifetimeMin = 30
	}
	if lifetimeMin > 120 {
		lifetimeMin = 120
	}
	if lifetimeMin < idleMin {
		lifetimeMin = idleMin
	}
	// Replace an existing session; a new pairing code invalidates old cookies.
	s.mu.Lock()
	old := s.lan
	s.lan = nil
	s.mu.Unlock()
	if old != nil {
		s.stopLANObject(old)
	}
	addr := lanListenAddress()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("无法监听局域网端口：%v", err)
	}
	port := 0
	if ta, ok := ln.Addr().(*net.TCPAddr); ok {
		port = ta.Port
	}
	now := time.Now()
	l := &readingLAN{
		svc: s, port: port, urls: s.lanURLs(port), startedAt: now, lastActivity: now,
		idleTimeout: time.Duration(idleMin) * time.Minute, maxLifetime: time.Duration(lifetimeMin) * time.Minute,
		code: randomCode(), codeExpires: now.Add(5 * time.Minute),
		sessions: map[string]*lanSession{}, failures: map[string][]time.Time{},
	}
	srv := &http.Server{Handler: l, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second}
	l.srv = srv
	s.mu.Lock()
	s.lan = l
	s.mu.Unlock()
	go func() {
		_ = srv.Serve(ln)
		s.stopLANObject(l)
	}()
	go l.monitor(s)
	return map[string]any{
		"running": true, "port": port, "urls": append([]string(nil), l.urls...), "pairing_code": l.code,
		"code_expires_at": l.codeExpires, "idle_minutes": idleMin, "lifetime_minutes": lifetimeMin,
		"max_expires_at": l.startedAt.Add(l.maxLifetime),
		"warning": "局域网管理页使用 HTTP，仅限可信的家庭/私人局域网；请勿在公共 Wi-Fi 或不可信网络开启。",
	}, nil
}

func (l *readingLAN) monitor(s *readingService) {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for range t.C {
		l.mu.Lock()
		closed := l.closed
		idle := time.Since(l.lastActivity)
		life := time.Since(l.startedAt)
		hasSession := len(l.sessions) > 0
		l.mu.Unlock()
		if closed {
			return
		}
		// Close when nobody has used the page for the idle window and either a
		// session existed or the pairing code window elapsed. Also enforce the
		// hard lifetime cap regardless of activity.
		if life > l.maxLifetime || (idle > l.idleTimeout && (hasSession || time.Now().Before(l.codeExpires) == false)) {
			s.stopLANObject(l)
			return
		}
	}
}

func (l *readingLAN) touchLocked() { l.lastActivity = time.Now() }

func (l *readingLAN) clientIP(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

func (l *readingLAN) auth(r *http.Request) (*lanSession, bool) {
	c, err := r.Cookie(lanCookieName)
	if err != nil || c.Value == "" {
		return nil, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, false
	}
	sess := l.sessions[c.Value]
	if sess == nil {
		return nil, false
	}
	if time.Now().After(sess.expires) {
		delete(l.sessions, c.Value)
		return nil, false
	}
	sess.expires = time.Now().Add(l.idleTimeout)
	l.touchLocked()
	return sessionCopy(sess), true
}

func sessionCopy(s *lanSession) *lanSession {
	if s == nil {
		return nil
	}
	x := *s
	return &x
}

func (l *readingLAN) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	path := r.URL.Path
	if r.Method == http.MethodGet && path == "/" {
		l.mu.Lock()
		l.touchLocked()
		l.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(readingLANPage))
		return
	}
	if path == "/favicon.ico" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if path == "/api/lan/login" {
		if r.Method != http.MethodPost {
			apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
			return
		}
		l.handleLogin(w, r)
		return
	}
	if path != "/api/lan/logout" && path != "/api/lan/state" && path != "/api/lan/input" &&
		!strings.HasPrefix(path, "/api/reading/") {
		apiError(w, http.StatusNotFound, "页面不存在")
		return
	}
	sess, ok := l.auth(r)
	if !ok {
		apiError(w, http.StatusUnauthorized, "需要先输入词典笔上显示的配对码")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		header := strings.TrimSpace(r.Header.Get("X-CSRF-Token"))
		if header == "" || subtle.ConstantTimeCompare([]byte(header), []byte(sess.csrf)) != 1 {
			apiError(w, http.StatusForbidden, "安全校验失败，请刷新页面后重试")
			return
		}
	}
	if path == "/api/lan/logout" {
		if r.Method != http.MethodPost {
			apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
			return
		}
		if c, err := r.Cookie(lanCookieName); err == nil {
			l.mu.Lock()
			delete(l.sessions, c.Value)
			l.mu.Unlock()
		}
		http.SetCookie(w, &http.Cookie{Name: lanCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if path == "/api/lan/state" {
		if r.Method != http.MethodGet {
			apiError(w, http.StatusMethodNotAllowed, "仅支持 GET")
			return
		}
		l.handleState(w, r, sess)
		return
	}
	if path == "/api/lan/input" {
		if r.Method != http.MethodPost {
			apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
			return
		}
		l.handleRemoteInput(w, r)
		return
	}
	if !lanAllowedReadingRoute(r.Method, path) {
		apiError(w, http.StatusForbidden, "局域网页面不支持该操作，请回到词典笔操作")
		return
	}
	l.svc.dispatchLANReading(w, r)
}

func lanAllowedReadingRoute(method, path string) bool {
	if method == http.MethodGet {
		switch path {
		case "/api/reading/prompts", "/api/reading/history", "/api/reading/favorites", "/api/reading/words",
			"/api/reading/usage", "/api/reading/record", "/api/reading/config/backups", "/api/reading/export", "/api/reading/job":
			return true
		}
		return false
	}
	if method != http.MethodPost {
		return false
	}
	switch path {
	case "/api/reading/settings", "/api/reading/task", "/api/reading/prompts/save", "/api/reading/prompts/reset",
		"/api/reading/channels/save", "/api/reading/channels/delete", "/api/reading/channels/toggle", "/api/reading/channels/test",
		"/api/reading/config/backup", "/api/reading/config/restore", "/api/reading/favorite/note", "/api/reading/favorite/delete",
		"/api/reading/words/note", "/api/reading/words/delete", "/api/reading/record/delete", "/api/reading/history/clear",
		"/api/reading/cache/clear":
		return true
	}
	return false
}

func (l *readingLAN) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := l.clientIP(r)
	l.mu.Lock()
	nowT := time.Now()
	arr := l.failures[ip][:0]
	for _, t := range l.failures[ip] {
		if nowT.Sub(t) < time.Minute {
			arr = append(arr, t)
		}
	}
	l.failures[ip] = arr
	if len(arr) >= 5 {
		l.mu.Unlock()
		apiError(w, http.StatusTooManyRequests, "尝试次数过多，请一分钟后再试")
		return
	}
	l.mu.Unlock()
	var req struct {
		Code string `json:"code"`
	}
	if err := readingDecodeBody(w, r, &req, 4096); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Code = strings.TrimSpace(req.Code)
	l.mu.Lock()
	valid := l.code != "" && time.Now().Before(l.codeExpires) && subtle.ConstantTimeCompare([]byte(req.Code), []byte(l.code)) == 1
	if !valid {
		l.failures[ip] = append(l.failures[ip], time.Now())
		l.mu.Unlock()
		apiError(w, http.StatusUnauthorized, "配对码不正确或已过期")
		return
	}
	token := randomHex(32)
	csrf := randomHex(24)
	l.sessions[token] = &lanSession{csrf: csrf, expires: time.Now().Add(l.idleTimeout)}
	// A code can pair another device during its short window, but lock out
	// brute force attempts once one pairing succeeded.
	delete(l.failures, ip)
	l.touchLocked()
	l.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: lanCookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "csrf": csrf})
}

func (l *readingLAN) handleState(w http.ResponseWriter, r *http.Request, sess *lanSession) {
	s := l.svc
	s.mu.Lock()
	cfgView := s.cfg.sanitizedView()
	active := s.active
	counts := map[string]int{"records": len(s.records), "favorites": len(s.favorites), "words": len(s.words), "cache_entries": len(s.cache)}
	cacheHits := s.cacheMeta.Hits
	s.mu.Unlock()
	// Build compact state using existing handlers' data builders.
	s.mu.Lock()
	history := []readingHistoryItem{}
	for i := len(s.records) - 1; i >= 0 && len(history) < 100; i-- {
		history = append(history, historyItemFrom(s.records[i]))
	}
	favorites := s.sortedFavoritesLocked()
	if len(favorites) > 200 {
		favorites = favorites[:200]
	}
	words := append([]WordEntry(nil), s.words...)
	if len(words) > 500 {
		words = words[:500]
	}
	s.mu.Unlock()
	usage, _ := s.readingUsageSummary()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "csrf": sess.csrf, "config": cfgView, "active": active, "counts": counts, "cache_hits": cacheHits,
		"history": history, "favorites": favorites, "words": words, "prompts": s.readingPromptsList(),
		"usage": usage, "backups": s.listBackups(), "lan": s.lanStatus(),
	})
}

func (l *readingLAN) handleRemoteInput(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := readingDecodeBody(w, r, &req, 64<<10); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		apiError(w, http.StatusBadRequest, "请输入文本")
		return
	}
	if len([]rune(text)) > readingMaxTextRunes {
		apiError(w, http.StatusBadRequest, fmt.Sprintf("文本过长，请控制在 %d 字以内", readingMaxTextRunes))
		return
	}
	l.mu.Lock()
	if len(l.queue) >= 8 {
		l.mu.Unlock()
		apiError(w, http.StatusTooManyRequests, "待接收文本已达上限，请先在词典笔读取")
		return
	}
	l.queue = append(l.queue, text)
	l.touchLocked()
	n := len(l.queue)
	l.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "queued": n, "message": "文本已发送到词典笔；打开 AI 精读前台即可接收"})
}

func (s *readingService) lanPullInput() []string {
	s.mu.Lock()
	l := s.lan
	s.mu.Unlock()
	if l == nil {
		return []string{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := append([]string(nil), l.queue...)
	l.queue = nil
	return out
}

func (s *readingService) dispatchLANReading(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/api/reading/export" {
		q := r.URL.Query()
		if q.Get("secrets") == "1" || q.Get("secrets") == "true" {
			apiError(w, http.StatusForbidden, "局域网页面禁止导出含密钥的配置")
			return
		}
		if q.Get("save") == "1" || q.Get("save") == "true" {
			// Remote browsers should receive the file, not create files on device.
			q.Set("download", "1")
		}
		if q.Get("download") != "1" {
			apiError(w, http.StatusBadRequest, "局域网导出请使用下载链接")
			return
		}
	}
	switch path {
	case "/api/reading/settings":
		s.handleSettings(w, r)
	case "/api/reading/task":
		s.handleTaskSave(w, r)
	case "/api/reading/prompts":
		s.handlePrompts(w, r)
	case "/api/reading/prompts/save":
		s.handlePromptSave(w, r)
	case "/api/reading/prompts/reset":
		s.handlePromptReset(w, r)
	case "/api/reading/channels/save":
		s.handleChannelSave(w, r)
	case "/api/reading/channels/delete":
		s.handleChannelDelete(w, r)
	case "/api/reading/channels/toggle":
		s.handleChannelToggle(w, r)
	case "/api/reading/channels/test":
		s.handleChannelTest(w, r)
	case "/api/reading/config/backups":
		s.handleConfigBackups(w, r)
	case "/api/reading/config/backup":
		s.handleConfigBackup(w, r)
	case "/api/reading/config/restore":
		s.handleConfigRestore(w, r)
	case "/api/reading/favorite/note":
		s.handleFavoriteNote(w, r)
	case "/api/reading/favorite/delete":
		s.handleFavoriteDelete(w, r)
	case "/api/reading/words/note":
		s.handleWordNote(w, r)
	case "/api/reading/words/delete":
		s.handleWordDelete(w, r)
	case "/api/reading/record/delete":
		s.handleRecordDelete(w, r)
	case "/api/reading/history/clear":
		s.handleHistoryClear(w, r)
	case "/api/reading/cache/clear":
		s.handleCacheClear(w, r)
	case "/api/reading/history":
		s.handleHistory(w, r)
	case "/api/reading/favorites":
		s.handleFavorites(w, r)
	case "/api/reading/words":
		s.handleWords(w, r)
	case "/api/reading/usage":
		s.handleUsage(w, r)
	case "/api/reading/record":
		s.handleRecordGet(w, r)
	case "/api/reading/job":
		s.handleJobGet(w, r)
	case "/api/reading/export":
		s.handleExport(w, r)
	default:
		apiError(w, http.StatusForbidden, "局域网页面不支持该操作")
	}
}

func (s *readingService) handleLANStatus(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lan": s.lanStatus()})
}

func (s *readingService) handleLANStart(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		IdleMinutes     int `json:"idle_minutes,omitempty"`
		LifetimeMinutes int `json:"lifetime_minutes,omitempty"`
	}
	// Body is optional; an empty request uses defaults.
	_ = readingDecodeBody(w, r, &req, 4096)
	info, err := s.startLAN(req.IdleMinutes, req.LifetimeMinutes)
	if err != nil {
		apiError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lan": info})
}

func (s *readingService) handleLANStop(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	s.mu.Lock()
	l := s.lan
	s.mu.Unlock()
	if l != nil {
		s.stopLANObject(l)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lan": map[string]any{"running": false}})
}

func (s *readingService) handleLANInputPull(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": s.lanPullInput()})
}

const readingLANPage = `<!DOCTYPE html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>AI 精读 · 局域网管理</title>
<style>
*{box-sizing:border-box}body{margin:0;background:#f4f2ec;color:#24231f;font:14px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI","Microsoft YaHei",sans-serif}
header{background:#243b32;color:#f4f2ec;padding:14px 20px;display:flex;justify-content:space-between;align-items:center;gap:12px}
header h1{margin:0;font-size:19px;font-weight:650;letter-spacing:.02em}header button{background:transparent;color:#f4f2ec;border:1px solid #ffffff55}
main{max-width:1080px;margin:0 auto;padding:16px}.card{background:#fff;border:1px solid #ddd7c8;border-radius:10px;padding:16px;margin-bottom:14px}
h2{font-size:16px;margin:0 0 10px;color:#243b32}h3{font-size:14px;margin:14px 0 6px;color:#3a4a40}
button,.btn{cursor:pointer;border:1px solid #b9b29f;background:#fff;color:#24231f;border-radius:7px;padding:6px 12px;font-size:13px}
button.primary{background:#243b32;color:#fff;border-color:#243b32}button.danger{color:#9b2c1f;border-color:#d9a69d}
input,select,textarea{font:inherit;color:#24231f;background:#fffdf8;border:1px solid #c8c1af;border-radius:6px;padding:6px 8px;max-width:100%}
textarea{width:100%;min-height:100px;resize:vertical}label{display:block;font-size:12px;color:#5c594f;margin:8px 0 2px}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:10px}.row{display:flex;flex-wrap:wrap;gap:8px;align-items:center}
.muted{color:#737063;font-size:12px}.pill{display:inline-block;padding:1px 8px;border-radius:999px;background:#e9e5d9;font-size:12px;margin-right:4px}
.tabs{display:flex;flex-wrap:wrap;gap:6px;margin-bottom:12px}.tabs button.active{background:#243b32;color:#fff}
pre{white-space:pre-wrap;word-break:break-word;background:#f8f6f0;border:1px solid #e2ddcf;border-radius:8px;padding:10px;max-height:460px;overflow:auto;font:13px/1.55 ui-monospace,Consolas,"Microsoft YaHei",monospace}
.item{border-top:1px solid #e7e2d5;padding:10px 0}.item:first-child{border-top:0}.ok{color:#20613a}.err{color:#a12d22}.login{max-width:420px;margin:70px auto}
code{background:#ece8dc;padding:1px 5px;border-radius:4px}a{color:#245b4a}
table{border-collapse:collapse;width:100%;font-size:13px}th,td{border-bottom:1px solid #e7e2d5;text-align:left;padding:6px 4px;vertical-align:top}
</style></head><body>
<header><h1>AI 精读 · 局域网管理</h1><div id="headActions"></div></header>
<main>
<section id="loginView" class="card login" style="display:none">
  <h2>输入词典笔显示的配对码</h2>
  <p class="muted">请在词典笔的「AI 精读 → 设置 → 局域网管理」中开启并查看 6 位配对码。管理页使用 HTTP，仅限可信的家庭或私人局域网使用。</p>
  <label>6 位配对码</label><input id="loginCode" inputmode="numeric" maxlength="6" autocomplete="one-time-code" style="width:160px;font-size:20px;letter-spacing:.18em">
  <div class="row" style="margin-top:12px"><button class="primary" id="loginBtn">连接</button></div>
  <p id="loginMsg" class="err"></p>
</section>
<section id="appView" style="display:none">
  <div class="tabs" id="tabs">
    <button data-tab="input">远程输入</button><button data-tab="channels">渠道与模型</button><button data-tab="settings">设置与提示词</button><button data-tab="history">阅读历史</button><button data-tab="library">收藏与生词</button><button data-tab="usage">用量与导出</button>
  </div>
  <div id="content"></div>
</section>
</main>
<script>
(function(){
var csrf='',state=null,tab='input',editingId='',editingModels=[],detailRecord=null;
function esc(s){return String(s==null?'':s).replace(/[&<>"']/g,function(c){return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]})}
function el(id){return document.getElementById(id)}
async function api(path,opts){
  opts=opts||{};opts.headers=Object.assign({'Content-Type':'application/json'},opts.headers||{});
  if(csrf && opts.method && opts.method!=='GET'){opts.headers['X-CSRF-Token']=csrf}
  var r;try{r=await fetch(path,opts)}catch(e){throw new Error('无法连接局域网服务；可能已自动关闭或网络中断，请在词典笔重新开启')}
  var txt=await r.text(),data;try{data=JSON.parse(txt)}catch(e){data={raw:txt}}
  if(r.status===401 && path!=='/api/lan/login'){showLogin();throw new Error(data.error||'会话已过期，请重新配对')}
  if(!r.ok||data.ok===false){throw new Error(data.error||data.message||('请求失败 HTTP '+r.status))}
  return data;
}
function showLogin(){csrf='';el('appView').style.display='none';el('loginView').style.display='block';el('headActions').innerHTML='';}
function showApp(){el('loginView').style.display='none';el('appView').style.display='block';el('headActions').innerHTML='<button id="logoutBtn">退出管理页</button>';el('logoutBtn').onclick=logout;}
async function logout(){try{await api('/api/lan/logout',{method:'POST',body:'{}'})}catch(e){}showLogin();}
async function login(){
  var code=el('loginCode').value.trim();el('loginMsg').textContent='';
  try{var d=await api('/api/lan/login',{method:'POST',body:JSON.stringify({code:code})});csrf=d.csrf||'';el('loginCode').value='';await refresh();showApp();}
  catch(e){el('loginMsg').textContent=e.message}
}
async function refresh(){
  try{state=await api('/api/lan/state');if(state.csrf){csrf=state.csrf}if(el('appView').style.display==='none'){showApp()}render();}
  catch(e){ if(el('appView').style.display!=='none'){setMsg(e.message)} }
}
function setMsg(t,bad){var x=el('msg');if(x){x.textContent=t;x.className=bad?'err':'ok'}}
function nav(t){tab=t;document.querySelectorAll('#tabs button').forEach(function(b){b.classList.toggle('active',b.getAttribute('data-tab')===t)});render();}
function modelOptions(includeAll){if(!state)return '';var out='<option value="">未选择</option>';state.config.providers.forEach(function(p){if(!p.usable)return;if(includeAll||p.enabled){p.models.forEach(function(m){var id=p.id+'/'+m.id;out+='<option value="'+esc(id)+'">'+esc((p.enabled?'':'[已停用] ')+p.name+' · '+m.name)+'</option>'})}});return out;}
function render(){if(!state)return;var c=el('content'),h='';document.querySelectorAll('#tabs button').forEach(function(b){b.classList.toggle('active',b.getAttribute('data-tab')===tab)});
  if(tab==='input'){
    h='<div class="card"><h2>局域网输入原文</h2><p class="muted">发送后在词典笔前台打开 AI 精读，文本会自动填入输入框；设备端会保留原文，使用当前精读模式。</p><textarea id="remoteText" placeholder="在这里输入或粘贴原文……"></textarea><div class="row" style="margin-top:10px"><button class="primary" id="sendText">发送到词典笔</button></div><p id="msg"></p></div><div class="card"><h2>服务状态</h2>';
    var l=state.lan||{};if(l.running){h+='<p><span class="pill">运行中</span> '+esc((l.urls||[]).join(' / '))+'</p><p class="muted">空闲自动关闭：'+(l.idle_minutes||10)+' 分钟；最长运行：'+(l.lifetime_minutes||30)+' 分钟。待接收文本：'+(l.pending_input||0)+' 条；已配对设备：'+(l.paired_devices||0)+'。请在词典笔上停止或退出。</p>'}else{h+='<p class="err">局域网服务当前未运行。</p>'}
    h+='</div>';
  } else if(tab==='channels'){
    h='<div class="card"><h2>渠道</h2><p class="muted">API Key 不会显示或回传。编辑时 Key 留空表示保持原值；停用渠道不会删除配置。</p>';
    state.config.providers.forEach(function(p){h+='<div class="item"><div class="row"><strong>'+esc(p.name)+'</strong><span class="pill">'+esc(p.id)+'</span><span class="pill">'+esc(p.type||p.protocol)+'</span><span class="pill">'+(p.enabled?'已启用':'已停用')+'</span><span class="pill">'+(p.has_key?'已配置 Key':'未配置 Key')+'</span></div><div class="muted">'+esc(p.base_url)+'</div><div class="row" style="margin-top:6px"><button data-action="edit-channel" data-id="'+esc(p.id)+'">编辑</button><button data-action="toggle-channel" data-id="'+esc(p.id)+'">'+(p.enabled?'停用':'启用')+'</button><button data-action="test-channel" data-id="'+esc(p.id)+'">测试连接</button><button class="danger" data-action="delete-channel" data-id="'+esc(p.id)+'">删除</button></div><div class="muted" data-test="'+esc(p.id)+'"></div></div>');
    h+='<div class="item" id="channelFormBox"><h3 id="chTitle">新增渠道</h3><div class="grid"><div><label>渠道 ID（新增可留空，自动生成）</label><input id="chId" maxlength="48" placeholder="例如 my-api"></div><div><label>名称</label><input id="chName"></div><div><label>协议</label><select id="chType"><option value="openai">openai</option><option value="responses">responses</option><option value="anthropic">anthropic</option><option value="gemini">gemini</option></select></div></div><label>Base URL</label><input id="chBase" style="width:100%" placeholder="https://..."><label>API Key（编辑时留空不修改）</label><input id="chKey" type="password" autocomplete="off" style="width:100%"><label><input type="checkbox" id="chClear"> 清除已有 Key</label><label>模型列表（每行一个：模型 ID | 显示名称）</label><textarea id="chModels" placeholder="model-a | 模型 A&#10;model-b | 模型 B"></textarea><div class="row" style="margin-top:8px"><button class="primary" data-action="save-channel">保存渠道</button><button data-action="new-channel">清空表单</button></div><p id="msg"></p></div></div>';
    h+='<div class="card"><h2>任务模型与备用</h2><p class="muted">主模型失败且尚未产生输出时可自动切换备用模型；重试次数 0–3。修改后立即生效。</p><label>任务</label><select id="taskSel">'+Object.keys(state.config.task_labels||{}).map(function(k){return '<option value="'+esc(k)+'">'+esc(state.config.task_labels[k])+'</option>'}).join('')+'</select><label>主模型</label><select id="taskPrimary" style="width:100%">'+modelOptions(false)+'</select><label>备用模型（可多选）</label><select id="taskFallbacks" multiple size="4" style="width:100%">'+modelOptions(false)+'</select><div class="grid"><div><label>最大输出 token</label><input id="taskTokens" type="number" min="1" max="32768"></div><div><label>单次超时（秒）</label><input id="taskTimeout" type="number" min="1" max="600"></div><div><label>最大重试次数</label><input id="taskRetries" type="number" min="0" max="3"></div></div><div class="row" style="margin-top:8px"><button class="primary" data-action="save-task">保存任务模型</button></div><p id="msg2"></p></div>';
    h+='<div class="card"><h2>配置备份</h2><p class="muted">修改渠道、模型映射时自动备份，也可手动备份；保留密钥只存在词典笔本地。</p><div class="row"><button data-action="backup-config">立即备份</button></div>';
    (state.backups||[]).forEach(function(b){h+='<div class="item row"><span>'+esc(b.name)+'</span><span class="muted">'+esc(new Date(b.modified_at).toLocaleString())+'</span><button data-action="restore-config" data-name="'+esc(b.name)+'">恢复</button></div>'});
    h+='</div>';
  } else if(tab==='settings'){
    var s=state.config.settings;
    h='<div class="card"><h2>精读偏好</h2><div class="grid">';
    h+=sel('sWork', '默认工作模式', s.work_mode, [['on_demand','按需语法分析'],['auto','自动语法分析'],['pure','纯翻译']]);
    h+=sel('sStrategy','自动策略',s.auto_strategy,[['parallel','并行（译文优先显示）'],['serial','串行（先翻译再分析）'],['merged','合并请求']]);
    h+=sel('sDepth','默认讲解深度',s.depth,[['concise','简明'],['detailed','详细'],['gaokao','高考']]);
    h+=sel('sScan','扫描方式',s.scan_mode,[['single','单次扫描'],['continuous','连续扫描合并'],['manual','手动提交'],['smart','智能追加']]);
    h+=sel('sSrc','默认源语言',s.source_lang,[['auto','自动识别'],['en','英语'],['zh-Hans','简体中文'],['zh-Hant','繁体中文'],['ja','日语'],['ko','韩语'],['fr','法语'],['de','德语'],['es','西班牙语'],['ru','俄语']]);
    h+=sel('sTgt','默认目标语言',s.target_lang,[['zh-Hans','简体中文'],['zh-Hant','繁体中文'],['en','英语'],['ja','日语'],['ko','韩语'],['fr','法语'],['de','德语'],['es','西班牙语'],['ru','俄语']]);
    h+=sel('sStyle','翻译风格',s.style,[['natural','自然流畅'],['faithful','忠实直译']]);
    h+='<div><label>历史记录上限（10–500）</label><input id="sHistory" type="number" min="10" max="500" value="'+esc(s.history_limit)+'"></div><div><label>总请求超时（秒）</label><input id="sTimeout" type="number" min="10" max="600" value="'+esc(s.total_timeout_sec)+'"></div><div><label>上下文条数（0–5）</label><input id="sCtxLen" type="number" min="0" max="5" value="'+esc(s.context_length)+'"></div><div><label>上下文预算（token，200–8000）</label><input id="sCtxBudget" type="number" min="200" max="8000" value="'+esc(s.context_token_budget)+'"></div></div><div class="row" style="margin-top:8px">';
    h+=chk('sCtx','同篇上下文',s.context_enabled)+chk('sCache','语法缓存',s.cache_enabled)+chk('sStream','优先流式输出',s.stream)+chk('sFallback','启用备用模型',s.fallback_enabled);
    h+='</div><div class="row" style="margin-top:10px"><button class="primary" data-action="save-settings">保存设置</button></div><p id="msg"></p></div>';
    h+='<div class="card"><h2>提示词</h2><label>提示词</label><select id="promptSel" style="width:100%">'+(state.prompts||[]).map(function(p){return '<option value="'+esc(p.id)+'">'+esc(p.title)+(p.is_custom?'（已自定义）':'')+'</option>'}).join('')+'</select><textarea id="promptText" style="min-height:240px;margin-top:8px"></textarea><div class="row" style="margin-top:8px"><button class="primary" data-action="save-prompt">保存提示词</button><button data-action="reset-prompt">恢复默认</button></div><p id="msg2"></p></div>';
  } else if(tab==='history'){
    h='<div class="card"><h2>阅读历史</h2><p class="muted">最多显示最近 100 条；点「查看」读取完整译文与语法分析。</p>';
    (state.history||[]).forEach(function(it){h+='<div class="item"><div class="row"><strong>'+esc(it.title)+'</strong><span class="pill">'+esc(it.created_at?new Date(it.created_at).toLocaleString():'')+'</span><span class="pill">译文：'+esc(statusText(it.translation_status))+'</span><span class="pill">语法：'+esc(statusText(it.grammar_status))+'</span></div><div class="muted">'+esc(it.raw_preview)+'</div><div class="row" style="margin-top:6px"><button data-action="view-record" data-id="'+esc(it.id)+'">查看</button><button class="danger" data-action="delete-record" data-id="'+esc(it.id)+'">删除记录</button></div></div>'});
    if(!(state.history||[]).length)h+='<p class="muted">暂无阅读记录</p>';
    h+='</div><div class="card"><h2>记录详情</h2><pre id="recordDetail">点击上方「查看」显示</pre></div><div class="card"><div class="row"><button class="danger" data-action="clear-history">清空全部历史</button><button data-action="clear-cache">清空语法缓存</button></div><p class="muted">收藏与生词不会随历史清空而删除。</p><p id="msg"></p></div>';
  } else if(tab==='library'){
    h='<div class="card"><h2>收藏长难句（'+(state.favorites||[]).length+'）</h2>';
    (state.favorites||[]).forEach(function(f){var sn=f.snapshot||{};h+='<div class="item"><div class="row"><strong>'+esc(sn.title||'收藏')+'</strong><span class="pill">'+esc(f.created_at?new Date(f.created_at).toLocaleString():'')+'</span></div><div class="muted">'+esc((sn.translation||'').slice(0,120))+'</div><div class="muted">备注：'+esc(f.note||'（无）')+'</div><div class="row" style="margin-top:6px"><button data-action="note-favorite" data-id="'+esc(f.id)+'">编辑备注</button><button class="danger" data-action="delete-favorite" data-id="'+esc(f.id)+'">取消收藏</button></div></div>'});
    if(!(state.favorites||[]).length)h+='<p class="muted">暂无收藏</p>';
    h+='</div><div class="card"><h2>生词本（'+(state.words||[]).length+'）</h2>';
    (state.words||[]).forEach(function(w){h+='<div class="item"><strong>'+esc(w.word)+'</strong> <span class="muted">'+esc([w.pos,w.phonetic].filter(Boolean).join(' '))+'</span><div>'+esc(w.context_meaning||w.common_meaning||'')+'</div><div class="muted">笔记：'+esc(w.note||'（无）')+'</div><div class="row" style="margin-top:6px"><button data-action="note-word" data-id="'+esc(w.id)+'">编辑笔记</button><button class="danger" data-action="delete-word" data-id="'+esc(w.id)+'">删除</button></div></div>'});
    if(!(state.words||[]).length)h+='<p class="muted">暂无生词</p>';
    h+='</div>';
  } else if(tab==='usage'){
    var u=state.usage||{};
    h='<div class="card"><h2>用量与延迟</h2><p class="muted">'+esc(u.note||'实际用量与估算用量分开统计，不混算。')+'</p><div class="grid">';
    [['请求总数',u.requests],['成功 / 失败 / 取消',(u.success||0)+' / '+(u.failed||0)+' / '+(u.cancelled||0)],['上游实际用量请求',u.actual_requests],['本地估算请求',u.estimated_requests],['未知用量请求',u.unknown_requests],['实际 Token（输入+输出）',(u.actual_prompt||0)+' + '+(u.actual_completion||0)],['估算 Token（独立）',u.estimated_total||0],['平均耗时（毫秒）',u.avg_duration_ms||0],['平均首字（毫秒）',u.avg_first_token_ms||0],['语法缓存命中',(u.cache_hits||0)+'（今日 '+(u.cache_hits_today||0)+'）']].forEach(function(x){h+='<div><div class="muted">'+esc(x[0])+'</div><strong>'+esc(x[1])+'</strong></div>'});
    h+='</div><h3>按渠道</h3><table><tr><th>渠道</th><th>请求</th><th>实际用量</th><th>估算</th><th>未知</th><th>平均耗时</th></tr>';
    (u.by_channel||[]).forEach(function(b){h+='<tr><td>'+esc(b.name||b.key)+'</td><td>'+esc(b.requests)+'</td><td>'+esc(b.actual_requests)+'</td><td>'+esc(b.estimated_requests)+'</td><td>'+esc(b.unknown_requests)+'</td><td>'+esc(b.avg_duration_ms)+' ms</td></tr>'});
    if(!(u.by_channel||[]).length)h+='<tr><td colspan="6" class="muted">暂无调用记录</td></tr>';
    h+='</table><h3>按任务</h3><table><tr><th>任务</th><th>请求</th><th>成功</th><th>失败</th><th>实际用量</th><th>估算</th><th>未知</th></tr>';
    (u.by_feature||[]).forEach(function(b){h+='<tr><td>'+esc((state.config.task_labels||{})[b.key]||b.key)+'</td><td>'+esc(b.requests)+'</td><td>'+esc(b.success)+'</td><td>'+esc(b.failed)+'</td><td>'+esc(b.actual_requests)+'</td><td>'+esc(b.estimated_requests)+'</td><td>'+esc(b.unknown_requests)+'</td></tr>'});
    if(!(u.by_feature||[]).length)h+='<tr><td colspan="7" class="muted">暂无调用记录</td></tr>';
    h+='</table></div><div class="card"><h2>数据与导出（已脱敏）</h2><p class="muted">导出文件不包含 API Key 或自定义请求头；含密钥的配置只能在词典笔本机操作。</p><div class="row"><a class="btn" href="/api/reading/export?format=json&scope=all&download=1">导出全部 JSON</a><a class="btn" href="/api/reading/export?format=md&scope=records&download=1">导出历史 Markdown</a><a class="btn" href="/api/reading/export?format=csv&scope=records&download=1">导出历史 CSV</a><a class="btn" href="/api/reading/export?format=csv&scope=words&download=1">导出生词本 CSV</a><a class="btn" href="/api/reading/export?format=json&scope=config&download=1">导出脱敏配置 JSON</a></div></div>';
  }
  c.innerHTML=h;attach();
}
function sel(id,label,val,opts){var h='<div><label>'+esc(label)+'</label><select id="'+id+'">';opts.forEach(function(o){h+='<option value="'+esc(o[0])+'"'+(String(o[0])===String(val)?' selected':'')+'>'+esc(o[1])+'</option>'});return h+'</select></div>'}
function chk(id,label,val){return '<label style="display:inline-flex;gap:4px;align-items:center;margin-right:12px"><input type="checkbox" id="'+id+'"'+(val?' checked':'')+'>'+esc(label)+'</label>'}
function statusText(s){return ({done:'已完成',completed:'已完成',queued:'排队中',pending:'等待中',generating:'生成中',running:'生成中',error:'失败',cancelled:'已取消',interrupted:'已中断',partial:'部分完成',draft:'草稿',skipped:'已跳过','':'未开始'})[s]||s}
function attach(){
  var x;
  if(x=el('loginBtn'))x.onclick=login;if(x=el('loginCode'))x.onkeydown=function(e){if(e.key==='Enter')login()};
  var rnt=el('remoteText');if(rnt){var old=rnt.value;rnt.value=old||'';el('sendText').onclick=async function(){var t=rnt.value.trim();if(!t){showMsg('请输入文本',true);return}try{var d=await api('/api/lan/input',{method:'POST',body:JSON.stringify({text:t})});rnt.value='';showMsg(d.message||'已发送',false);refresh();}catch(e){showMsg(e.message,true)}}}
  var ts=el('taskSel');if(ts){ts.onchange=loadTask;loadTask();}
  var ps=el('promptSel');if(ps){ps.onchange=loadPrompt;loadPrompt();}
  document.querySelectorAll('[data-action]').forEach(function(b){b.onclick=function(){doAction(b.getAttribute('data-action'),b)}});
}
function showMsg(t,bad){var x=el('msg');if(x){x.textContent=t;x.className=bad?'err':'ok'}}
function loadTask(){var t=el('taskSel').value,b=(state.config.tasks||{})[t]||{};el('taskPrimary').value=b.primary||'';el('taskTokens').value=b.max_tokens||2048;el('taskTimeout').value=b.timeout_sec||60;el('taskRetries').value=b.max_retries==null?1:b.max_retries;Array.from(el('taskFallbacks').options).forEach(function(o){o.selected=(b.fallbacks||[]).indexOf(o.value)>=0});}
function loadPrompt(){var id=el('promptSel').value,p=(state.prompts||[]).find(function(x){return x.id===id});el('promptText').value=p?p.content:'';}
function fillChannel(p){editingId=p?p.id:'';editingModels=p?JSON.parse(JSON.stringify(p.models||[])):[];el('chTitle').textContent=p?'编辑渠道：'+p.name:'新增渠道';el('chId').value=p?p.id:'';el('chId').disabled=!!p;el('chName').value=p?p.name:'';el('chType').value=p?(p.type||p.protocol||'openai'):'openai';el('chBase').value=p?p.base_url:'';el('chKey').value='';el('chClear').checked=false;el('chModels').value=(p?p.models:[]).map(function(m){return m.id+(m.name&&m.name!==m.id?' | '+m.name:'')}).join('\n');}
async function doAction(action,b){
  try{
  if(action==='edit-channel'){var p=state.config.providers.find(function(x){return x.id===b.getAttribute('data-id')});fillChannel(p);return}
  if(action==='new-channel'){fillChannel(null);return}
  if(action==='toggle-channel'){await api('/api/reading/channels/toggle',{method:'POST',body:JSON.stringify({id:b.getAttribute('data-id'),enabled:!state.config.providers.find(function(x){return x.id===b.getAttribute('data-id')}).enabled})});await refresh();return}
  if(action==='delete-channel'){if(!confirm('确认删除这个渠道？任务中引用它的映射会被替换为默认可用模型，配置自动备份。'))return;await api('/api/reading/channels/delete',{method:'POST',body:JSON.stringify({id:b.getAttribute('data-id'),confirm:true})});await refresh();return}
  if(action==='test-channel'){var p=state.config.providers.find(function(x){return x.id===b.getAttribute('data-id')});var target=document.querySelector('[data-test="'+p.id+'"]');target.textContent='测试中…';var mid=(p.models&&p.models[0])?p.models[0].id:'';var d=await api('/api/reading/channels/test',{method:'POST',body:JSON.stringify({provider_id:p.id,model_id:mid})});target.textContent=d.ok?('连接正常：'+d.latency_ms+' ms，回复：'+(d.reply||'')):('测试失败：'+(d.error||'未知错误'));return}
  if(action==='save-channel'){
    var lines=el('chModels').value.split('\n').map(function(x){return x.trim()}).filter(Boolean);var models=lines.map(function(line){var parts=line.split('|');var id=parts[0].trim(),name=(parts[1]||id).trim();if(!id)return null;var old=editingModels.find(function(m){return m.id===id})||{};return Object.assign({},old,{id:id,name:name})}).filter(Boolean);
    var body={name:el('chName').value.trim(),type:el('chType').value,base_url:el('chBase').value.trim(),models:models};var id=el('chId').value.trim()||editingId;if(id)body.id=id;var key=el('chKey').value;if(key)body.api_key=key;if(el('chClear').checked)body.clear_key=true;var d=await api('/api/reading/channels/save',{method:'POST',body:JSON.stringify(body)});await refresh();showMsg('渠道已保存',false);return}
  if(action==='save-task'){var task=el('taskSel').value;var fb=Array.from(el('taskFallbacks').selectedOptions).map(function(o){return o.value}).filter(Boolean);var binding={primary:el('taskPrimary').value,fallbacks:fb,max_tokens:Number(el('taskTokens').value),timeout_sec:Number(el('taskTimeout').value),max_retries:Number(el('taskRetries').value)};await api('/api/reading/task',{method:'POST',body:JSON.stringify({task:task,binding:binding})});await refresh();el('msg2').textContent='任务配置已保存';return}
  if(action==='backup-config'){await api('/api/reading/config/backup',{method:'POST',body:'{}'});await refresh();return}
  if(action==='restore-config'){if(!confirm('确认恢复这个配置备份？当前配置会先自动备份。'))return;await api('/api/reading/config/restore',{method:'POST',body:JSON.stringify({name:b.getAttribute('data-name'),confirm:true})});await refresh();return}
  if(action==='save-settings'){var s={work_mode:el('sWork').value,auto_strategy:el('sStrategy').value,depth:el('sDepth').value,scan_mode:el('sScan').value,source_lang:el('sSrc').value,target_lang:el('sTgt').value,style:el('sStyle').value,history_limit:Number(el('sHistory').value),total_timeout_sec:Number(el('sTimeout').value),context_length:Number(el('sCtxLen').value),context_token_budget:Number(el('sCtxBudget').value),context_enabled:el('sCtx').checked,cache_enabled:el('sCache').checked,stream:el('sStream').checked,fallback_enabled:el('sFallback').checked};await api('/api/reading/settings',{method:'POST',body:JSON.stringify(s)});await refresh();showMsg('设置已保存',false);return}
  if(action==='save-prompt'){var d=await api('/api/reading/prompts/save',{method:'POST',body:JSON.stringify({id:el('promptSel').value,content:el('promptText').value})});state.prompts=d.items;await refresh();showMsg('提示词已保存',false);return}
  if(action==='reset-prompt'){if(!confirm('确认恢复这个提示词的默认内容？'))return;var d=await api('/api/reading/prompts/reset',{method:'POST',body:JSON.stringify({id:el('promptSel').value})});state.prompts=d.items;await refresh();showMsg('已恢复默认',false);return}
  if(action==='view-record'){var d=await api('/api/reading/record?id='+encodeURIComponent(b.getAttribute('data-id')));var r=d.record;var txt='原文：\n'+r.raw_text+'\n\n'+((r.cleaned_text&&r.cleaned_text!==r.raw_text)?'整理后：\n'+r.cleaned_text+'\n\n':'')+'译文：\n'+(r.translation||'（无）')+'\n\n语法与精读：\n'+(r.grammar&&r.grammar.raw?r.grammar.raw:'（无）');var pd=el('recordDetail');if(pd)pd.textContent=txt;return}
  if(action==='delete-record'){if(!confirm('确认删除这条阅读记录？已有的长难句收藏会保留。'))return;await api('/api/reading/record/delete',{method:'POST',body:JSON.stringify({record_id:b.getAttribute('data-id'),confirm:true})});await refresh();return}
  if(action==='clear-history'){if(!confirm('确认清空全部阅读历史？收藏与生词本会保留，此操作不可撤销。'))return;await api('/api/reading/history/clear',{method:'POST',body:JSON.stringify({confirm:true})});await refresh();return}
  if(action==='clear-cache'){if(!confirm('确认清空语法分析缓存？'))return;await api('/api/reading/cache/clear',{method:'POST',body:JSON.stringify({confirm:true})});await refresh();return}
  if(action==='note-favorite'){var f=(state.favorites||[]).find(function(x){return x.id===b.getAttribute('data-id')});var n=prompt('收藏备注',f?(f.note||''):'');if(n===null)return;await api('/api/reading/favorite/note',{method:'POST',body:JSON.stringify({id:f.id,note:n})});await refresh();return}
  if(action==='delete-favorite'){if(!confirm('确认取消这个收藏？'))return;await api('/api/reading/favorite/delete',{method:'POST',body:JSON.stringify({id:b.getAttribute('data-id'),confirm:true})});await refresh();return}
  if(action==='note-word'){var w=(state.words||[]).find(function(x){return x.id===b.getAttribute('data-id')});var n=prompt('单词笔记',w?(w.note||''):'');if(n===null)return;await api('/api/reading/words/note',{method:'POST',body:JSON.stringify({id:w.id,note:n})});await refresh();return}
  if(action==='delete-word'){if(!confirm('确认删除这个生词？'))return;await api('/api/reading/words/delete',{method:'POST',body:JSON.stringify({id:b.getAttribute('data-id'),confirm:true})});await refresh();return}
  }catch(e){alert(e.message)}
}
document.querySelectorAll('#tabs button').forEach(function(b){b.onclick=function(){nav(b.getAttribute('data-tab'))}});
async function init(){document.querySelectorAll('#tabs button').forEach(function(b){b.classList.toggle('active',b.getAttribute('data-tab')===tab)});try{var s=await api('/api/lan/state');state=s;csrf=s.csrf||'';showApp();render();}catch(e){showLogin();}}
init();
})();
</script></body></html>`
