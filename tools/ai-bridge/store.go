package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// 本地持久化布局（默认 DataDir = StateDir/data）：
//
//	settings.json                 历史保留条数与用户长期要求
//	prompts.json                  提示词模块覆盖项
//	pending_append.json           等待原生扫描追加到指定会话的标记
//	history/<session>.json        每个会话一个 JSON 文件，原子替换写入
//	history/images/<session>/...  原始扫描图或压缩后的副本
//	usage/usage.json              独立用量账本（与历史互不关联）
//
// 不使用 SQLite：设备没有系统 SQLite 库，静态二进制引入纯 Go SQLite 会增加
// 十余 MB 体积；会话 ≤500 条、单条答案文本为主，原子 JSON 足够可靠且便于迁移。

const (
	schemaVersion        = 1
	settingsSchema       = 1
	defaultHistoryLimit  = 500
	maxHistoryLimit      = 500
	maxStoredImagesBytes = 16 << 20
)

type SessionImage struct {
	ID        string `json:"id"`
	File      string `json:"file"` // 相对 history 目录
	Mime      string `json:"mime"`
	Format    string `json:"format"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Bytes     int    `json:"bytes"`
	Origin    string `json:"origin"` // scan | append_scan | text
	MessageID string `json:"message_id,omitempty"`
	Order     int    `json:"order"`
}

type AnswerVersion struct {
	ID          string    `json:"id"`
	CreatedAt   time.Time `json:"created_at"`
	Content     string    `json:"content"`
	Status      string    `json:"status"` // generating | done | incomplete | error | cancelled | interrupted
	Error       string    `json:"error,omitempty"`
	SourceID    string    `json:"source_id"`
	SourceName  string    `json:"source_name"`
	BaseURL     string    `json:"base_url"`
	Protocol    string    `json:"protocol"`
	ModelID     string    `json:"model_id"`
	ModelName   string    `json:"model_name"`
	Feature     string    `json:"feature"`
	JobID       string    `json:"job_id,omitempty"`
	RequestIDs  []string  `json:"request_ids,omitempty"`
	UsageStatus string    `json:"usage_status,omitempty"` // actual | partial | estimated | unknown
}

type Message struct {
	ID           string          `json:"id"`
	Role         string          `json:"role"` // user | assistant
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
	Kind         string          `json:"kind,omitempty"` // question | scan | append_scan | followup | regenerate | answer
	Feature      string          `json:"feature,omitempty"`
	OCR          string          `json:"ocr,omitempty"`          // 原生扫描 OCR 文本（仅扫描题）
	Text         string          `json:"text,omitempty"`         // 用户输入文字；助手为当前版本缓存（仅清单用，真值在 versions）
	Supplemental string          `json:"supplemental,omitempty"` // 用户对本题的补充要求
	ImageIDs     []string        `json:"image_ids,omitempty"`
	TaskMode     string          `json:"task_mode,omitempty"` // 用户请求的模式（auto 或具体）
	Versions     []AnswerVersion `json:"versions,omitempty"`  // 仅 assistant
	Active       int             `json:"active_version"`
}

type Session struct {
	Schema     int            `json:"schema"`
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	Subject    string         `json:"subject"`
	TaskType   string         `json:"task_type"` // general / cn_essay_write / cn_essay_review / en_application / en_continuation / en_review
	TaskMode   string         `json:"task_mode"` // 用户选择/自动解析后的模式
	Feature    string         `json:"feature"`   // 会话来源：scan | text | followup | regenerate | essay | other
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
	Status     string         `json:"status"`
	Error      string         `json:"error,omitempty"`
	SourceID   string         `json:"source_id"`
	SourceName string         `json:"source_name"`
	BaseURL    string         `json:"base_url"`
	Protocol   string         `json:"protocol"`
	ModelID    string         `json:"model_id"`
	ModelName  string         `json:"model_name"`
	Images     []SessionImage `json:"images,omitempty"`
	Messages   []Message      `json:"messages"`
}

type HistorySummary struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Subject      string    `json:"subject"`
	TaskType     string    `json:"task_type"`
	TaskMode     string    `json:"task_mode"`
	Feature      string    `json:"feature"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	Status       string    `json:"status"`
	Error        string    `json:"error,omitempty"`
	SourceName   string    `json:"source_name"`
	ModelName    string    `json:"model_name"`
	MessageCount int       `json:"message_count"`
	AnswerRounds int       `json:"answer_rounds"`
	ThumbImageID string    `json:"thumb_image_id,omitempty"`
	Summary      string    `json:"summary"`
}

type AppSettings struct {
	Schema           int    `json:"schema,omitempty"`
	HistoryLimit     int    `json:"history_limit"`
	UserRequirements string `json:"user_requirements"`
}

type PendingAppend struct {
	SessionID string    `json:"session_id"`
	CreatedAt time.Time `json:"created_at"`
}

type Store struct {
	mu      sync.RWMutex
	dataDir string
	nowFn   func() time.Time
}

func newStore(dataDir string) (*Store, error) {
	s := &Store{dataDir: dataDir, nowFn: time.Now}
	for _, d := range []string{s.historyDir(), s.imagesDir(), s.usageDir()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	_ = s.recoverInterrupted()
	return s, nil
}

func (s *Store) historyDir() string   { return filepath.Join(s.dataDir, "history") }
func (s *Store) imagesDir() string    { return filepath.Join(s.dataDir, "history", "images") }
func (s *Store) usageDir() string     { return filepath.Join(s.dataDir, "usage") }
func (s *Store) settingsPath() string { return filepath.Join(s.dataDir, "settings.json") }
func (s *Store) promptsPath() string  { return filepath.Join(s.dataDir, "prompts.json") }
func (s *Store) pendingPath() string  { return filepath.Join(s.dataDir, "pending_append.json") }
func (s *Store) sessionPath(id string) string {
	return filepath.Join(s.historyDir(), id+".json")
}

var validIDRe = func(id string) bool {
	if id == "" || len(id) > 80 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

func newID(prefix string) string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return fmt.Sprintf("%s-%s-%s", prefix, time.Now().Format("20060102-150405"), hex.EncodeToString(b))
}

func atomicWrite(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func (s *Store) loadSettingsLocked() AppSettings {
	st := AppSettings{HistoryLimit: defaultHistoryLimit}
	if b, err := os.ReadFile(s.settingsPath()); err == nil {
		_ = json.Unmarshal(b, &st)
		// 旧版没有 schema 字段：把旧默认 100 一次性提升到 500，其他自定义值保持不变。
		if st.Schema < settingsSchema {
			if st.HistoryLimit == 100 {
				st.HistoryLimit = defaultHistoryLimit
			}
			st.Schema = settingsSchema
		}
	} else {
		st.Schema = settingsSchema
	}
	if st.HistoryLimit < 1 {
		st.HistoryLimit = defaultHistoryLimit
	}
	if st.HistoryLimit > maxHistoryLimit {
		st.HistoryLimit = maxHistoryLimit
	}
	return st
}

func (s *Store) Settings() AppSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadSettingsLocked()
}

func (s *Store) UpdateSettings(fn func(*AppSettings)) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.loadSettingsLocked()
	fn(&st)
	if st.HistoryLimit < 1 {
		st.HistoryLimit = 1
	}
	if st.HistoryLimit > maxHistoryLimit {
		st.HistoryLimit = maxHistoryLimit
	}
	if len([]rune(st.UserRequirements)) > 4000 {
		st.UserRequirements = string([]rune(st.UserRequirements)[:4000])
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := atomicWrite(s.settingsPath(), b, 0o600); err != nil {
		return st, err
	}
	if _, err := s.pruneLocked(st.HistoryLimit); err != nil {
		return st, err
	}
	return st, nil
}

// recoverInterrupted 在启动时把上次进程退出时仍在生成的回答标记为中断，保留已收到的原始内容。
func (s *Store) recoverInterrupted() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, _ := filepath.Glob(filepath.Join(s.historyDir(), "*.json"))
	now := s.nowFn()
	for _, f := range files {
		var sess Session
		b, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(b, &sess) != nil || sess.ID == "" {
			continue
		}
		changed := false
		for i := range sess.Messages {
			m := &sess.Messages[i]
			if m.Role != "assistant" {
				continue
			}
			for j := range m.Versions {
				v := &m.Versions[j]
				if v.Status == "generating" || v.Status == "queued" {
					v.Status = "interrupted"
					v.Error = "上一次生成被意外中断，已保留收到的内容，可重新生成"
					changed = true
				}
			}
		}
		if !changed {
			continue
		}
		if m := lastAssistant(&sess); m != nil {
			setSessionStatus(&sess, m)
		}
		sess.UpdatedAt = now
		b, _ = json.MarshalIndent(&sess, "", "  ")
		_ = atomicWrite(f, b, 0o600)
	}
	return nil
}

func lastAssistant(sess *Session) *Message {
	for i := len(sess.Messages) - 1; i >= 0; i-- {
		if sess.Messages[i].Role == "assistant" {
			return &sess.Messages[i]
		}
	}
	return nil
}

func (m *Message) ActiveVersion() *AnswerVersion {
	if m == nil || len(m.Versions) == 0 {
		return nil
	}
	i := m.Active
	if i < 0 || i >= len(m.Versions) {
		i = len(m.Versions) - 1
	}
	return &m.Versions[i]
}

func setSessionStatus(sess *Session, m *Message) {
	if v := m.ActiveVersion(); v != nil {
		sess.Status = v.Status
		sess.Error = v.Error
		sess.SourceID = v.SourceID
		sess.SourceName = v.SourceName
		sess.BaseURL = v.BaseURL
		sess.Protocol = v.Protocol
		sess.ModelID = v.ModelID
		sess.ModelName = v.ModelName
	}
}

// CreateSession 新建会话并立即落盘。
func (s *Store) CreateSession(sess *Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess.ID == "" {
		sess.ID = newID("s")
	}
	sess.Schema = schemaVersion
	now := s.nowFn()
	if sess.CreatedAt.IsZero() {
		sess.CreatedAt = now
	}
	sess.UpdatedAt = now
	if sess.Status == "" {
		sess.Status = "generating"
	}
	if sess.Images == nil {
		sess.Images = []SessionImage{}
	}
	if sess.Messages == nil {
		sess.Messages = []Message{}
	}
	b, _ := json.MarshalIndent(sess, "", "  ")
	if err := atomicWrite(s.sessionPath(sess.ID), b, 0o600); err != nil {
		return err
	}
	st := s.loadSettingsLocked()
	_, err := s.pruneLocked(st.HistoryLimit)
	return err
}

// PutSession 原子替换整个会话并执行数量裁剪；调用方须持有独立副本。
func (s *Store) PutSession(sess *Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validIDRe(sess.ID) {
		return errors.New("invalid session id")
	}
	sess.Schema = schemaVersion
	sess.UpdatedAt = s.nowFn()
	b, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWrite(s.sessionPath(sess.ID), b, 0o600); err != nil {
		return err
	}
	st := s.loadSettingsLocked()
	_, err = s.pruneLocked(st.HistoryLimit)
	return err
}

// GetSession 返回深拷贝，避免调用方修改共享缓存。
func (s *Store) GetSession(id string) (*Session, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getSessionLocked(id)
}

func (s *Store) getSessionLocked(id string) (*Session, error) {
	if !validIDRe(id) {
		return nil, errors.New("invalid session id")
	}
	b, err := os.ReadFile(s.sessionPath(id))
	if err != nil {
		return nil, err
	}
	var sess Session
	if err := json.Unmarshal(b, &sess); err != nil {
		return nil, err
	}
	if sess.ID == "" {
		return nil, errors.New("corrupt session")
	}
	return &sess, nil
}

func (s *Store) ListSessions() ([]*Session, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.listLocked()
}

func (s *Store) listLocked() ([]*Session, error) {
	files, err := filepath.Glob(filepath.Join(s.historyDir(), "*.json"))
	if err != nil {
		return nil, err
	}
	out := make([]*Session, 0, len(files))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var sess Session
		if json.Unmarshal(b, &sess) != nil || sess.ID == "" {
			continue
		}
		out = append(out, &sess)
	}
	return out, nil
}

func sessionSummary(sess *Session) HistorySummary {
	h := HistorySummary{
		ID: sess.ID, Title: sess.Title, Subject: sess.Subject, TaskType: sess.TaskType,
		TaskMode: sess.TaskMode, Feature: sess.Feature, CreatedAt: sess.CreatedAt, UpdatedAt: sess.UpdatedAt,
		Status: sess.Status, Error: sess.Error, SourceName: sess.SourceName, ModelName: sess.ModelName,
		MessageCount: len(sess.Messages),
	}
	for i := range sess.Messages {
		m := &sess.Messages[i]
		if m.Role == "assistant" {
			h.AnswerRounds++
		}
		if m.Role == "assistant" {
			if v := m.ActiveVersion(); v != nil && h.Summary == "" {
				h.Summary = plainSnippet(v.Content, 60)
			}
		}
	}
	if len(sess.Images) > 0 {
		h.ThumbImageID = sess.Images[0].ID
	}
	if h.Summary == "" {
		for i := range sess.Messages {
			if sess.Messages[i].Role == "user" {
				text := sess.Messages[i].Text
				if text == "" {
					text = sess.Messages[i].OCR
				}
				h.Summary = plainSnippet(text, 60)
				break
			}
		}
	}
	return h
}

func plainSnippet(s string, max int) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			r = ' '
		}
		b.WriteRune(r)
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if utf8.RuneCountInString(out) <= max {
		return out
	}
	r := []rune(out)
	return string(r[:max]) + "…"
}

// HistoryQuery 搜索与排序在内存中完成（最多 500 条会话，读取扫描约数百 KB，适合 RK3566）。
type HistoryQuery struct {
	Query  string `json:"query"`
	Sort   string `json:"sort"` // updated_desc | updated_asc | created_desc | created_asc
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
}

func (s *Store) SearchHistory(q HistoryQuery) ([]HistorySummary, int, error) {
	sessions, err := s.ListSessions()
	if err != nil {
		return nil, 0, err
	}
	needle := strings.ToLower(strings.TrimSpace(q.Query))
	matched := make([]*Session, 0, len(sessions))
	for _, sess := range sessions {
		if needle == "" || sessionMatches(sess, needle) {
			matched = append(matched, sess)
		}
	}
	switch q.Sort {
	case "updated_asc":
		sort.SliceStable(matched, func(i, j int) bool { return matched[i].UpdatedAt.Before(matched[j].UpdatedAt) })
	case "created_desc":
		sort.SliceStable(matched, func(i, j int) bool { return matched[i].CreatedAt.After(matched[j].CreatedAt) })
	case "created_asc":
		sort.SliceStable(matched, func(i, j int) bool { return matched[i].CreatedAt.Before(matched[j].CreatedAt) })
	default:
		sort.SliceStable(matched, func(i, j int) bool { return matched[i].UpdatedAt.After(matched[j].UpdatedAt) })
	}
	total := len(matched)
	if q.Offset < 0 {
		q.Offset = 0
	}
	if q.Limit <= 0 {
		q.Limit = 50
	}
	if q.Offset > len(matched) {
		matched = nil
	} else {
		matched = matched[q.Offset:]
	}
	if len(matched) > q.Limit {
		matched = matched[:q.Limit]
	}
	out := make([]HistorySummary, 0, len(matched))
	for _, sess := range matched {
		out = append(out, sessionSummary(sess))
	}
	return out, total, nil
}

func sessionMatches(sess *Session, needle string) bool {
	check := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(strings.ToLower(p), needle) {
				return true
			}
		}
		return false
	}
	if check(sess.Title, sess.Subject, sess.TaskType, sess.ModelName, sess.SourceName) {
		return true
	}
	for i := range sess.Messages {
		m := &sess.Messages[i]
		if m.Role == "user" {
			if check(m.Text, m.OCR, m.Supplemental) {
				return true
			}
			continue
		}
		for j := range m.Versions {
			if check(m.Versions[j].Content) {
				return true
			}
		}
	}
	return false
}

// pruneLocked 只在会话数超过上限时删除最早创建的会话及其图片，用量账本完全独立。
func (s *Store) pruneLocked(limit int) ([]string, error) {
	all, err := s.listLocked()
	if err != nil {
		return nil, err
	}
	if len(all) <= limit {
		return nil, nil
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].CreatedAt.Equal(all[j].CreatedAt) {
			return all[i].ID < all[j].ID
		}
		return all[i].CreatedAt.Before(all[j].CreatedAt)
	})
	remove := all[:len(all)-limit]
	ids := make([]string, 0, len(remove))
	for _, sess := range remove {
		_ = os.Remove(s.sessionPath(sess.ID))
		_ = os.RemoveAll(filepath.Join(s.imagesDir(), sess.ID))
		ids = append(ids, sess.ID)
	}
	return ids, nil
}

// DeleteSession 删除单条历史及其图片，不触碰用量。
func (s *Store) DeleteSession(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validIDRe(id) {
		return errors.New("invalid session id")
	}
	if err := os.Remove(s.sessionPath(id)); err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = os.RemoveAll(filepath.Join(s.imagesDir(), id))
	if p, _ := s.pendingAppendLocked(); p != nil && p.SessionID == id {
		_ = os.Remove(s.pendingPath())
	}
	return nil
}

// ClearHistory 清空全部会话和图片，不触碰用量。
func (s *Store) ClearHistory() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, _ := os.ReadDir(s.historyDir())
	for _, e := range entries {
		if e.IsDir() {
			if e.Name() == "images" {
				_ = os.RemoveAll(s.imagesDir())
				continue
			}
			_ = os.RemoveAll(filepath.Join(s.historyDir(), e.Name()))
			continue
		}
		_ = os.Remove(filepath.Join(s.historyDir(), e.Name()))
	}
	_ = os.MkdirAll(s.imagesDir(), 0o700)
	_ = os.Remove(s.pendingPath())
	return nil
}

type ImageInput struct {
	Data   []byte
	Mime   string
	Format string
	Width  int
	Height int
}

// prepareImage 仅在图片明显较大时重新编码，普通扫描条带原样保存，避免反复有损压缩损伤公式上下标。
func prepareImage(in ImageInput) (ImageInput, error) {
	const keep = 360 << 10
	if len(in.Data) <= keep {
		return in, nil
	}
	var out ImageInput
	switch in.Mime {
	case "image/jpeg":
		img, err := jpeg.Decode(bytes.NewReader(in.Data))
		if err != nil {
			return in, err
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88}); err != nil {
			return in, err
		}
		if buf.Len() < len(in.Data) {
			out = in
			out.Data = buf.Bytes()
			out.Mime = "image/jpeg"
			out.Format = "jpeg"
			out.Width = img.Bounds().Dx()
			out.Height = img.Bounds().Dy()
			return out, nil
		}
	case "image/png":
		img, err := png.Decode(bytes.NewReader(in.Data))
		if err != nil {
			return in, err
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return in, err
		}
		if buf.Len() < len(in.Data) {
			out = in
			out.Data = buf.Bytes()
			out.Mime = "image/png"
			out.Format = "png"
			out.Width = img.Bounds().Dx()
			out.Height = img.Bounds().Dy()
			return out, nil
		}
	}
	return in, nil
}

func (in *ImageInput) Bytes() int { return len(in.Data) }

// AddImage 将图片写入会话目录并登记到会话；调用方负责随后 PutSession。
func (s *Store) AddImage(sess *Session, in ImageInput, origin, messageID string) (SessionImage, error) {
	if len(in.Data) == 0 {
		return SessionImage{}, errors.New("empty image")
	}
	if len(in.Data) > maxStoredImagesBytes {
		return SessionImage{}, errors.New("image too large")
	}
	if in.Mime == "" {
		in.Mime = "image/jpeg"
	}
	if in.Format == "" {
		if in.Mime == "image/png" {
			in.Format = "png"
		} else {
			in.Format = "jpeg"
		}
	}
	prepared, err := prepareImage(in)
	if err != nil {
		prepared = in
	}
	idx := len(sess.Images) + 1
	suffix := make([]byte, 3)
	_, _ = rand.Read(suffix)
	img := SessionImage{
		ID:     fmt.Sprintf("img-%02d-%s", idx, hex.EncodeToString(suffix)),
		Origin: origin, MessageID: messageID, Order: idx,
		Mime: prepared.Mime, Format: prepared.Format, Width: prepared.Width, Height: prepared.Height,
		Bytes: len(prepared.Data),
	}
	ext := prepared.Format
	if ext == "jpeg" {
		ext = "jpg"
	}
	rel := filepath.Join("images", sess.ID, img.ID+"."+ext)
	img.File = filepath.ToSlash(rel)
	dir := filepath.Join(s.imagesDir(), sess.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return SessionImage{}, err
	}
	if err := atomicWrite(filepath.Join(s.historyDir(), rel), prepared.Data, 0o600); err != nil {
		return SessionImage{}, err
	}
	sess.Images = append(sess.Images, img)
	return img, nil
}

func (s *Store) ReadImage(sess *Session, imgID string) (*SessionImage, []byte, error) {
	for i := range sess.Images {
		if sess.Images[i].ID == imgID {
			img := &sess.Images[i]
			p := filepath.Join(s.historyDir(), filepath.FromSlash(img.File))
			if !strings.HasPrefix(filepath.Clean(p), filepath.Clean(s.historyDir())+string(os.PathSeparator)) {
				return nil, nil, errors.New("invalid image path")
			}
			b, err := os.ReadFile(p)
			return img, b, err
		}
	}
	return nil, nil, os.ErrNotExist
}

func (s *Store) ImageReader(sess *Session, imgID string) (io.ReadCloser, *SessionImage, error) {
	img, b, err := s.ReadImage(sess, imgID)
	if err != nil {
		return nil, nil, err
	}
	return io.NopCloser(bytes.NewReader(b)), img, nil
}

// PendingAppend 允许 MiniApp 指定下一次原生扫描追加到已有会话，而不新建记录。
func (s *Store) SetPendingAppend(sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sessionID == "" {
		return os.Remove(s.pendingPath())
	}
	if !validIDRe(sessionID) {
		return errors.New("invalid session id")
	}
	if _, err := s.getSessionLocked(sessionID); err != nil {
		return err
	}
	b, _ := json.Marshal(PendingAppend{SessionID: sessionID, CreatedAt: s.nowFn()})
	return atomicWrite(s.pendingPath(), b, 0o600)
}

func (s *Store) pendingAppendLocked() (*PendingAppend, error) {
	b, err := os.ReadFile(s.pendingPath())
	if err != nil {
		return nil, err
	}
	var p PendingAppend
	if json.Unmarshal(b, &p) != nil || !validIDRe(p.SessionID) {
		return nil, errors.New("invalid pending marker")
	}
	if s.nowFn().Sub(p.CreatedAt) > 15*time.Minute {
		return nil, errors.New("expired")
	}
	return &p, nil
}

func (s *Store) PendingAppend() *PendingAppend {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, err := s.pendingAppendLocked()
	if err != nil {
		return nil
	}
	return p
}

// ClearPendingAppend 清除追加标记。
func (s *Store) ClearPendingAppend() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = os.Remove(s.pendingPath())
}
