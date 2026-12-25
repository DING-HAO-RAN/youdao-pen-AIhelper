// qt-bridge：在词典笔本机运行的 OpenAI 兼容流式答疑桥。
// 它接收扫题解析 App 发往 AI 流式回答地址的请求，按当前选中的渠道/模型调用大模型，
// 再用有道原生 YAppSSE 能识别的事件格式（event:begin / event:message / event:end）流式回传。
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const version = "4.1"

const originalServiceURL = "https://pen-math.youdao.com/smart/llm/stream"

type ModelEntry struct {
	Vision  *bool    `json:"vision"`
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Efforts []string `json:"efforts,omitempty"`
}

type Provider struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Type     string            `json:"type"`     // openai | demo | original
	Protocol string            `json:"protocol"` // openai(默认Chat Completions) | responses | anthropic | gemini
	BaseURL  string            `json:"base_url"`
	APIKey   string            `json:"api_key"`
	Models   []ModelEntry      `json:"models"`
	Headers  map[string]string `json:"headers,omitempty"`
}

type Config struct {
	Mode             string     `json:"mode"`
	DisablePrompt    bool       `json:"disable_prompt"`
	DisableStream    bool       `json:"disable_stream"`
	DebugImages      bool       `json:"debug_images"`
	Timeout          int        `json:"timeout_seconds"`
	Listen           string     `json:"listen"`
	Active           string     `json:"active"`
	Providers        []Provider `json:"providers"`
	SystemPrompt     string     `json:"system_prompt"`
	RequestLog       string     `json:"request_log"`
	MaxTokens        int        `json:"max_tokens"`
	StateDir         string     `json:"state_dir"`
	DataDir          string     `json:"data_dir"`
	StreamUsage      *bool      `json:"stream_usage"`
	UserRequirements string     `json:"-"` // 运行时从 settings.json 注入，不写回 config.json
}

func defaultConfig() *Config {
	return &Config{
		Listen:    "127.0.0.1:8787",
		Providers: defaultProviders(),
		MaxTokens: 8192,
		Mode:      "auto",
		Timeout:   300,
		StateDir:  "/userdisk/p5lab/ai-bridge",
	}
}

// 只预置国内常用渠道和模型名；api_key 由用户在自己设备上的 config.json 中填写。
func defaultProviders() []Provider {
	// 不内置任何未配置的厂商；选择器只展示 config.json 中实际配置的渠道。
	return []Provider{}
}

func loadConfig(path string) (*Config, error) {
	cfg := defaultConfig()
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			if err := json.Unmarshal(b, cfg); err != nil {
				return nil, fmt.Errorf("解析配置失败 %s: %w", path, err)
			}
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	if len(cfg.Providers) == 0 {
		cfg.Providers = defaultProviders()
	}
	if cfg.SystemPrompt == "" {
		cfg.SystemPrompt = teacher
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 8192
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8787"
	}
	cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	if cfg.Mode == "" {
		cfg.Mode = "auto"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 300
	}
	if cfg.StateDir == "" {
		cfg.StateDir = "/userdisk/p5lab/ai-bridge"
	}
	if cfg.DataDir == "" {
		cfg.DataDir = filepath.Join(cfg.StateDir, "data")
	}
	return cfg, nil
}

type selection struct {
	ID string `json:"id"`
}

type peer struct {
	Provider Provider
	Model    ModelEntry
}

func (c *Config) findPeer(id string) (peer, bool) {
	id = strings.TrimSpace(id)
	for _, p := range c.Providers {
		for _, m := range p.Models {
			if p.ID+"/"+m.ID == id {
				return peer{Provider: p, Model: m}, true
			}
		}
	}
	return peer{}, false
}

func (c *Config) selectionPath() string { return filepath.Join(c.StateDir, "selected.json") }
func (c *Config) catalogPath() string   { return filepath.Join(c.StateDir, "models.json") }
func (c *Config) effortPath() string    { return filepath.Join(c.StateDir, "effort.json") }

// 选择器写入 effort.json 的思考强度；auto/缺失表示不向上游发送该参数。
func (c *Config) selectedEffort() string {
	b, err := os.ReadFile(c.effortPath())
	if err != nil {
		return "auto"
	}
	var s struct {
		Level string `json:"level"`
	}
	if json.Unmarshal(b, &s) != nil {
		return "auto"
	}
	switch s.Level {
	case "none", "low", "medium", "high", "xhigh", "max":
		return s.Level
	}
	return "auto"
}

// 只有模型在 config.json 的 efforts 数组里明确声明支持该档位时才发送，避免给其他渠道传不认识的字段。
func modelSupportsEffort(m ModelEntry, effort string) bool {
	if effort == "" || effort == "auto" {
		return false
	}
	for _, e := range m.Efforts {
		if e == effort {
			return true
		}
	}
	return false
}

func originalPeer() peer {
	return peer{Provider: Provider{ID: "original", Name: "默认服务", Type: "original"}, Model: ModelEntry{ID: "default", Name: "原版自带 AI（有道）"}}
}

// 选择顺序：模型选择器写入的 selected.json → config.json 的 active → 第一个已配 Key 的模型 → 默认服务（原版 AI）。
func (c *Config) activePeer() (peer, bool) {
	if b, err := os.ReadFile(c.selectionPath()); err == nil {
		var s selection
		if json.Unmarshal(b, &s) == nil {
			if s.ID == "original/default" {
				return originalPeer(), true
			}
			if s.ID == "local/demo" {
				return peer{Provider: Provider{ID: "local", Name: "本地演示", Type: "demo"}, Model: ModelEntry{ID: "demo", Name: "本地演示"}}, true
			}
			if p, ok := c.findPeer(s.ID); ok {
				return p, true
			}
		}
	}
	if c.Active == "original/default" {
		return originalPeer(), true
	}
	if c.Active == "local/demo" {
		return peer{Provider: Provider{ID: "local", Name: "本地演示", Type: "demo"}, Model: ModelEntry{ID: "demo", Name: "本地演示"}}, true
	}
	if p, ok := c.findPeer(c.Active); ok {
		return p, true
	}
	for _, p := range c.Providers {
		if p.Type == "openai" && strings.TrimSpace(p.APIKey) != "" && len(p.Models) > 0 {
			return peer{Provider: p, Model: p.Models[0]}, true
		}
	}
	return originalPeer(), true
}

type catalogModel struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Efforts []string `json:"efforts,omitempty"`
}
type catalogProvider struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Available bool           `json:"available"`
	Models    []catalogModel `json:"models"`
}
type catalog struct {
	Version   string            `json:"version"`
	Active    string            `json:"active"`
	Providers []catalogProvider `json:"providers"`
}

func catalogID(p peer) string { return p.Provider.ID + "/" + p.Model.ID }

// 写出供选择器显示的目录；不含任何 API Key。
func (b *bridge) writeCatalog() {
	p, ok := b.cfg.activePeer()
	if !ok {
		p = peer{Provider: Provider{ID: "local", Name: "本地演示"}, Model: ModelEntry{ID: "demo", Name: "未配置模型"}}
	}
	cat := catalog{Version: version, Active: catalogID(p)}
	cat.Providers = append(cat.Providers, catalogProvider{ID: "original", Name: "默认服务", Available: true, Models: []catalogModel{{ID: "default", Name: "原版自带 AI（有道）"}}})
	for _, pr := range b.cfg.Providers {
		cp := catalogProvider{ID: pr.ID, Name: pr.Name, Available: pr.Type == "demo" || strings.TrimSpace(pr.APIKey) != ""}
		for _, m := range pr.Models {
			cp.Models = append(cp.Models, catalogModel{ID: m.ID, Name: m.Name, Efforts: m.Efforts})
		}
		cat.Providers = append(cat.Providers, cp)
	}
	cat.Providers = append(cat.Providers, catalogProvider{ID: "local", Name: "本地演示", Available: true, Models: []catalogModel{{ID: "demo", Name: "未配置模型提示"}}})
	_ = os.MkdirAll(b.cfg.StateDir, 0o755)
	if data, err := json.MarshalIndent(cat, "", "  "); err == nil {
		_ = os.WriteFile(b.cfg.catalogPath(), data, 0o644)
	}
}

// SSE 文本行示例：event:message\ndata:{"content":"..."}\n\n
// 冒号后的第一个字符必须是事件名或负载本身；有道原生 YAppSSE 解析器不做空格 trim。
func sseWrite(w io.Writer, name, data string) error {
	var b strings.Builder
	b.WriteString("event:")
	b.WriteString(name)
	b.WriteString("\n")
	for _, line := range strings.Split(data, "\n") {
		b.WriteString("data:")
		b.WriteString(line)
		b.WriteString("\n")
	}
	b.WriteString("\n")
	if _, err := io.WriteString(w, b.String()); err != nil {
		return err
	}
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	return nil
}

func jsonSSE(w io.Writer, name string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return sseWrite(w, name, string(b))
}

// pickText 从 App 发来的请求中提取 qtext/imageUrls。原 App 原生层用 multipart/form-data，
// 此函数也兼容 JSON 与 x-www-form-urlencoded，便于用 curl 自检。
func pickText(raw []byte, contentType string) (qtext string, imageURLs []string, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", nil, errors.New("空请求体")
	}
	var values url.Values
	ct, params, _ := mime.ParseMediaType(contentType)
	switch {
	case ct == "application/x-www-form-urlencoded":
		values, err = url.ParseQuery(string(trimmed))
		if err != nil {
			return "", nil, err
		}
	case ct == "multipart/form-data":
		mr := multipart.NewReader(bytes.NewReader(raw), params["boundary"])
		values = url.Values{}
		for {
			part, e := mr.NextPart()
			if e == io.EOF {
				break
			}
			if e != nil {
				return "", nil, e
			}
			body, _ := io.ReadAll(io.LimitReader(part, 4<<20))
			if part.FormName() != "" {
				values.Set(part.FormName(), string(body))
			}
		}
	default:
		var obj map[string]any
		if e := json.Unmarshal(trimmed, &obj); e != nil {
			return "", nil, e
		}
		values = url.Values{}
		for k, v := range obj {
			switch t := v.(type) {
			case string:
				values.Set(k, t)
			case []any:
				if k == "imageUrls" {
					for _, x := range t {
						if s, ok := x.(string); ok {
							imageURLs = append(imageURLs, s)
						}
					}
				}
			default:
				if bb, e := json.Marshal(t); e == nil {
					values.Set(k, string(bb))
				}
			}
		}
	}
	qtext = values.Get("qtext")
	if qtext == "" {
		qtext = values.Get("qText")
	}
	if qtext == "" {
		for _, k := range []string{"question", "text", "prompt", "query"} {
			if values.Get(k) != "" {
				qtext = values.Get(k)
				break
			}
		}
	}
	if len(imageURLs) == 0 {
		if rawURLs := values.Get("imageUrls"); rawURLs != "" {
			if e := json.Unmarshal([]byte(rawURLs), &imageURLs); e != nil {
				imageURLs = []string{rawURLs}
			}
		}
	}
	return qtext, imageURLs, nil
}

type bridge struct {
	cfg       *Config
	client    *http.Client
	mu        sync.Mutex
	loggedReq bool
	store     *Store
	usage     *usageStore
	prompts   *promptStore
	jobs      *jobManager
	genSem    chan struct{}
	reading   *readingService
}

func (b *bridge) logRequest(r *http.Request, raw []byte) {
	if b.cfg.RequestLog == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.loggedReq {
		return
	}
	_ = os.MkdirAll(filepath.Dir(b.cfg.RequestLog), 0o755)
	// 只记录请求元数据，不把题目正文或请求头里的登录凭据落盘。
	entry := map[string]any{
		"method":       r.Method,
		"path":         r.URL.Path,
		"content_type": r.Header.Get("Content-Type"),
		"body_bytes":   len(raw),
		"received_at":  time.Now().Format(time.RFC3339),
	}
	if f, err := os.OpenFile(b.cfg.RequestLog+".debug", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
		_ = json.NewEncoder(f).Encode(entry)
		_ = f.Close()
	}
	b.loggedReq = true
}

func (b *bridge) handleSSE(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		http.Error(w, "读取请求失败", http.StatusBadRequest)
		return
	}
	b.logRequest(r, raw)
	b.handleScan(w, r, raw)
}

// proxyOriginal 把当前请求（含原生层带上的登录 Cookie 与 multipart 表单）透明转发给有道原服务，
// 再把它的事件流原样回传给 App，因此切回默认服务后的行为、次数限制都与原版一致。
func (b *bridge) proxyOriginal(w http.ResponseWriter, r *http.Request, raw []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, originalServiceURL, bytes.NewReader(raw))
	if err != nil {
		b.writeProxyMessage(w, "默认服务请求构建失败："+friendlyError(err))
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if cookie := r.Header.Get("Cookie"); cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if ua := r.Header.Get("User-Agent"); ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	if b.cfg.DisableStream {
		req.Header.Set("Accept", "application/json")
	} else {
		req.Header.Set("Accept", "text/event-stream")
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := b.client.Do(req)
	if err != nil {
		log.Printf("默认服务转发失败: %v", err)
		b.writeProxyMessage(w, "默认服务连接失败："+friendlyError(err))
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1000))
		log.Printf("默认服务返回 HTTP %d: %s", resp.StatusCode, preview(strings.TrimSpace(string(body)), 200))
		b.writeProxyMessage(w, fmt.Sprintf("默认服务返回 HTTP %d，请确认词典笔已联网且原版账号登录正常。", resp.StatusCode))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 4096)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := w.Write(buf[:n]); writeErr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if readErr == io.EOF {
			return
		}
		if readErr != nil {
			log.Printf("默认服务事件流中断: %v", readErr)
			return
		}
	}
}

// writeProxyMessage 在尚未开始转发时，用 App 可识别的格式显示失败原因。
func (b *bridge) writeProxyMessage(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusOK)
	_ = jsonSSE(w, "begin", map[string]any{"showAnswer": true})
	_ = jsonSSE(w, "message", map[string]any{"type": "text", "content": text + "\n\n"})
	_ = sseWrite(w, "end", "[DONE]")
}

func preview(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func friendlyError(err error) string {
	if err == nil {
		return ""
	}
	var rejected *imageInputError
	if errors.As(err, &rejected) {
		msg := "接口拒绝了图片输入（HTTP " + fmt.Sprintf("%d", rejected.Status) + "）"
		if rejected.Detail != "" {
			msg += "：" + rejected.Detail
		}
		return msg + "。可切换到 OCR 模式、减少扫描页数，或更换支持图片的模型"
	}
	var n notice
	if errors.As(err, &n) {
		return string(n)
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "401"):
		return "API Key 无效或未通过验证"
	case strings.Contains(msg, "402"):
		return "模型账户余额不足"
	case strings.Contains(msg, "403"):
		return "模型账户无权限调用该模型"
	case strings.Contains(msg, "404"):
		return "接口地址或模型名称不正确，请检查配置"
	case strings.Contains(msg, "429"):
		return "请求过于频繁或额度受限，请稍后再试"
	case strings.Contains(msg, "HTTP 413") || strings.Contains(msg, "request too large"):
		return "本次扫描图片或内容过大，请分题扫描后重试"
	case strings.Contains(msg, "HTTP 400") || strings.Contains(msg, "HTTP 422"):
		return "接口拒绝请求，请检查模型、输出长度或输入格式（" + msg + "）"
	case strings.Contains(msg, "HTTP 5"):
		return "模型服务暂时异常，请稍后再试（" + msg + "）"
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "Timeout") || strings.Contains(msg, "deadline"):
		return "模型响应超时，请检查网络后重试"
	default:
		return "网络连接或接口响应异常，请检查配置后重试"
	}
}

func (b *bridge) streamDemo(w http.ResponseWriter, sel peer, qtext string) {
	text := "【本地演示 · 未调用外部 AI】\n\n扫描与桥接链路已经正常工作，已收到题目（" + fmt.Sprintf("%d", len([]rune(qtext))) + " 字）：" + preview(qtext, 120) + "\n\n请在「AI答疑模型」应用中选择已配置 Key 的渠道和模型，或把 API Key 填入桥接配置后重新提问。"
	runes := []rune(text)
	step := 36
	for i := 0; i < len(runes); i += step {
		j := i + step
		if j > len(runes) {
			j = len(runes)
		}
		if err := jsonSSE(w, "message", map[string]any{"type": "text", "content": string(runes[i:j])}); err != nil {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func (b *bridge) streamOpenAI(parent context.Context, w http.ResponseWriter, sel peer, qtext, effort string, urls []string, forcedMode string) error {
	timeout := b.cfg.Timeout
	if timeout <= 0 {
		timeout = 180
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(timeout)*time.Second)
	defer cancel()
	input, usedMode, err := b.input(ctx, sel.Model, qtext, urls, forcedMode)
	if err != nil {
		return err
	}
	messages := []any{}
	if !b.cfg.DisablePrompt {
		messages = append(messages, map[string]string{"role": "system", "content": b.cfg.SystemPrompt})
	}
	messages = append(messages, map[string]any{"role": "user", "content": input})
	reqBody := map[string]any{"model": sel.Model.ID, "stream": !b.cfg.DisableStream, "max_tokens": b.cfg.MaxTokens, "messages": messages}
	if effort != "" && effort != "auto" {
		reqBody["reasoning_effort"] = effort
	}
	payload, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sel.Provider.BaseURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if b.cfg.DisableStream {
		req.Header.Set("Accept", "application/json")
	} else {
		req.Header.Set("Accept", "text/event-stream")
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(sel.Provider.APIKey))
	for k, v := range sel.Provider.Headers {
		req.Header.Set(k, v)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		detail := providerErrorDetail(body)
		log.Printf("模型 %s 返回 HTTP %d（模式=%s）: %s", catalogID(sel), resp.StatusCode, usedMode, preview(detail, 240))
		if (resp.StatusCode == 400 || resp.StatusCode == 422) && (usedMode == "image" || usedMode == "joint") {
			return &imageInputError{Status: resp.StatusCode, Detail: detail}
		}
		if resp.StatusCode == 400 || resp.StatusCode == 422 {
			if detail != "" {
				return fmt.Errorf("HTTP %d: %s", resp.StatusCode, detail)
			}
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, detail)
	}
	done, truncated := false, false
	var source io.Reader = resp.Body
	if b.cfg.DisableStream || strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		var raw json.RawMessage
		if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw) != nil {
			return notice("接口响应格式异常")
		}
		var buf bytes.Buffer
		buf.WriteString("data:")
		if json.Compact(&buf, raw) != nil {
			return notice("响应无效")
		}
		source = &buf
		done = true
	}
	scanner := bufio.NewScanner(source)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	sentAny := false
	var pending strings.Builder
	pendingRunes := 0
	flush := func() error {
		if pending.Len() == 0 {
			return nil
		}
		text := pending.String()
		pending.Reset()
		pendingRunes = 0
		return jsonSSE(w, "message", map[string]any{"type": "text", "content": nativeMath(text)})
	}
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") || strings.HasPrefix(line, "id:") || strings.HasPrefix(line, "retry:") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			done = true
			break
		}
		var chunk struct {
			Choices []struct {
				Finish string `json:"finish_reason"`
				Delta  struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"delta"`
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			return notice("模型服务返回错误，请检查模型和额度")
		}
		for _, c := range chunk.Choices {
			if c.Finish == "stop" {
				done = true
			}
			if c.Finish == "length" {
				truncated = true
			}
			text := c.Delta.Content
			if text == "" {
				text = c.Message.Content
			}
			if text == "" {
				continue
			}
			// 部分中转接口按单字符返回增量；合并为小段再发给 App，避免每个字都触发整段 Markdown 重排。
			pending.WriteString(text)
			pendingRunes += utf8.RuneCountInString(text)
			sentAny = true
			if pendingRunes >= 24 && ready(pending.String()) {
				if err := flush(); err != nil {
					return err
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if !sentAny {
		return errors.New("模型没有返回正文内容")
	}
	if !ready(pending.String() + " ") {
		return notice("公式未完整生成，请重试")
	}
	if err := flush(); err != nil {
		return err
	}
	if truncated {
		return notice("回答达到输出上限，请提高最大输出长度")
	}
	if !done {
		return notice("连接提前结束，回答不完整")
	}
	return nil
}

func (b *bridge) handleModels(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	data, err := os.ReadFile(b.cfg.catalogPath())
	if err != nil {
		b.writeCatalog()
		data, _ = os.ReadFile(b.cfg.catalogPath())
	}
	_, _ = w.Write(data)
}

type selectRequest struct {
	ID string `json:"id"`
}

func (b *bridge) handleSelect(w http.ResponseWriter, r *http.Request) {
	var req selectRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if _, ok := b.cfg.findPeer(req.ID); !ok && req.ID != "local/demo" && req.ID != "original/default" {
		http.Error(w, "unknown model id", http.StatusNotFound)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	_ = os.MkdirAll(b.cfg.StateDir, 0o755)
	data, _ := json.Marshal(selection{ID: req.ID})
	if err := os.WriteFile(b.cfg.selectionPath(), data, 0o600); err != nil {
		http.Error(w, "write selection failed", http.StatusInternalServerError)
		return
	}
	b.writeCatalog()
	log.Printf("已切换模型: %s", req.ID)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte("{\"ok\":true}"))
}

func (b *bridge) handlePing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "pong")
}

func main() {
	cfgPath := flag.String("config", "", "config json path")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("qt-bridge " + version)
		return
	}
	if *cfgPath == "" {
		exe, _ := os.Executable()
		candidates := []string{}
		if exe != "" {
			candidates = append(candidates, filepath.Join(filepath.Dir(exe), "config.json"))
		}
		candidates = append(candidates, "/userdisk/p5lab/ai-bridge/config.json")
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				*cfgPath = c
				break
			}
		}
	}
	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	if cfg.RequestLog == "" {
		cfg.RequestLog = filepath.Join(cfg.StateDir, "last-request.json")
	}
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	transport := &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},

		IdleConnTimeout:    90 * time.Second,
		ForceAttemptHTTP2:  true,
		DisableCompression: true,
	}
	store, err := newStore(cfg.DataDir)
	if err != nil {
		log.Fatalf("初始化本地数据目录失败: %v", err)
	}
	us, err := loadUsageStore(filepath.Join(cfg.DataDir, "usage", "usage.json"))
	if err != nil {
		log.Fatalf("加载用量账本失败: %v", err)
	}
	ps, err := loadPromptStore(filepath.Join(cfg.DataDir, "prompts.json"))
	if err != nil {
		log.Fatalf("加载提示词配置失败: %v", err)
	}
	b := &bridge{cfg: cfg, client: &http.Client{Transport: transport}, store: store, usage: us, prompts: ps, jobs: newJobManager(), genSem: make(chan struct{}, 1)}
	if rs, e := newReadingService(b); e != nil {
		log.Printf("初始化 AI 精读服务失败: %v", e)
	} else {
		b.reading = rs
	}
	b.writeCatalog()
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", b.handlePing)
	mux.HandleFunc("/api/models", b.handleModels)
	mux.HandleFunc("/api/select", b.handleSelect)
	b.registerAPI(mux)
	b.registerReadingAPI(mux)
	mux.HandleFunc("/smart/llm/stream", b.handleSSE)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			b.handleSSE(w, r)
			return
		}
		b.handlePing(w, r)
	})
	srv := &http.Server{Addr: cfg.Listen, Handler: mux, ReadHeaderTimeout: 15 * time.Second}
	p, ok := cfg.activePeer()
	active := "未选择"
	configured := 0
	if ok {
		active = catalogID(p)
	}
	for _, pr := range cfg.Providers {
		if strings.TrimSpace(pr.APIKey) != "" {
			configured++
		}
	}
	log.Printf("qt-bridge %s 监听 %s (config=%s, 渠道=%d, 已配置Key=%d, 当前=%s)", version, cfg.Listen, *cfgPath, len(cfg.Providers), configured, active)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("服务退出: %v", err)
	}
}
