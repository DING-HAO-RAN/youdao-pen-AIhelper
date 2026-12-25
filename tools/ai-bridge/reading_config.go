package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

const (
	readingConfigVersion = 1
	readingDefaultHistoryLimit = 100
	readingMaxHistoryLimit = 500
	readingDefaultCacheEntries = 200
	readingMaxContextLength = 5
)

var readingTaskKeys = []string{
	"translate", "grammar_concise", "grammar_detailed", "grammar_gaokao",
	"followup", "merged", "ocr_fix", "lookup",
}

var readingTaskLabels = map[string]string{
	"translate":        "普通翻译",
	"grammar_concise":  "语法分析 · 简明",
	"grammar_detailed": "语法分析 · 详细",
	"grammar_gaokao":   "语法分析 · 高考",
	"followup":         "多轮追问",
	"merged":           "翻译与语法合并请求",
	"ocr_fix":          "AI OCR 纠错",
	"lookup":           "词典未收录时的 AI 释义",
}

type ReadingTaskBinding struct {
	Primary    string   `json:"primary"`
	Fallbacks  []string `json:"fallbacks,omitempty"`
	MaxTokens  int      `json:"max_tokens"`
	TimeoutSec int      `json:"timeout_sec"`
	MaxRetries int      `json:"max_retries"`
}

type ReadingSettings struct {
	WorkMode          string  `json:"work_mode"`           // pure | on_demand | auto
	AutoStrategy      string  `json:"auto_strategy"`       // parallel | serial | merged
	Depth             string  `json:"depth"`               // concise | detailed | gaokao
	SourceLang        string  `json:"source_lang"`         // auto | en | zh-Hans | ...
	TargetLang        string  `json:"target_lang"`
	Style             string  `json:"style"`               // natural | faithful
	ScanMode          string  `json:"scan_mode"`           // single | continuous | manual | smart
	ContextEnabled    bool    `json:"context_enabled"`
	ContextLength     int     `json:"context_length"`
	ContextTokenBudget int    `json:"context_token_budget"`
	HistoryLimit      int     `json:"history_limit"`
	CacheEnabled      bool    `json:"cache_enabled"`
	Stream            bool    `json:"stream"`
	FallbackEnabled   bool    `json:"fallback_enabled"`
	TotalTimeoutSec   int     `json:"total_timeout_sec"`
	Theme             string  `json:"theme"`               // paper | ink
	FontScale         float64 `json:"font_scale"`          // 0.9 - 1.3
}

type ReadingConfig struct {
	Version          int                            `json:"version"`
	Providers        []Provider                     `json:"providers"`
	DisabledChannels []string                       `json:"disabled_channels,omitempty"`
	Settings         ReadingSettings                `json:"settings"`
	Tasks            map[string]ReadingTaskBinding  `json:"tasks"`
}

type readingProviderView struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Type        string       `json:"type"`
	Protocol    string       `json:"protocol"`
	BaseURL     string       `json:"base_url"`
	HasKey      bool         `json:"has_key"`
	HeaderNames []string     `json:"header_names,omitempty"`
	Models      []ModelEntry `json:"models"`
	Enabled     bool         `json:"enabled"`
	Usable      bool         `json:"usable"`
}

type readingConfigView struct {
	Version          int                           `json:"version"`
	Providers        []readingProviderView         `json:"providers"`
	DisabledChannels []string                      `json:"disabled_channels,omitempty"`
	Settings         ReadingSettings               `json:"settings"`
	Tasks            map[string]ReadingTaskBinding `json:"tasks"`
	TaskLabels       map[string]string             `json:"task_labels"`
}

func defaultReadingSettings() ReadingSettings {
	return ReadingSettings{
		WorkMode: "on_demand", AutoStrategy: "parallel", Depth: "detailed",
		SourceLang: "auto", TargetLang: "zh-Hans", Style: "natural", ScanMode: "single",
		ContextEnabled: false, ContextLength: 2, ContextTokenBudget: 1200,
		HistoryLimit: readingDefaultHistoryLimit, CacheEnabled: true, Stream: true,
		FallbackEnabled: true, TotalTimeoutSec: 150, Theme: "paper", FontScale: 1.0,
	}
}

func readingTaskMeta(task string) (tokens, timeout int) {
	switch task {
	case "translate":
		return 2048, 60
	case "grammar_concise":
		return 2048, 60
	case "grammar_detailed", "grammar_gaokao":
		return 4096, 90
	case "followup":
		return 2048, 60
	case "merged":
		return 8192, 120
	case "ocr_fix":
		return 1024, 30
	case "lookup":
		return 768, 30
	}
	return 2048, 60
}

func (c *ReadingConfig) channelEnabled(id string) bool {
	for _, x := range c.DisabledChannels {
		if x == id {
			return false
		}
	}
	return true
}

func (c *ReadingConfig) setChannelEnabled(id string, enabled bool) {
	out := c.DisabledChannels[:0]
	seen := false
	for _, x := range c.DisabledChannels {
		if x == id {
			if !enabled && !seen {
				out = append(out, id)
				seen = true
			}
			continue
		}
		out = append(out, x)
	}
	if !enabled && !seen {
		out = append(out, id)
	}
	c.DisabledChannels = out
}

func isChatProvider(p Provider) bool {
	if strings.TrimSpace(p.BaseURL) == "" || len(p.Models) == 0 {
		return false
	}
	switch protoOf(p) {
	case "openai", "responses", "anthropic", "gemini":
		return true
	default:
		return false
	}
}

func (c *ReadingConfig) availablePeerIDs() []string {
	var preferred, rest []string
	for _, p := range c.Providers {
		if !isChatProvider(p) || !c.channelEnabled(p.ID) {
			continue
		}
		for _, m := range p.Models {
			id := p.ID + "/" + m.ID
			if (p.ID == "workbuddy" && m.ID == "deepseek-v4.1-flash") ||
				(p.ID == "borui" && m.ID == "gpt-6.2-sol") {
				preferred = append(preferred, id)
			} else {
				rest = append(rest, id)
			}
		}
	}
	return append(preferred, rest...)
}

func defaultTasksFor(c *ReadingConfig) map[string]ReadingTaskBinding {
	avail := c.availablePeerIDs()
	primary := ""
	fallbacks := []string{}
	if len(avail) > 0 {
		primary = avail[0]
		limit := len(avail)
		if limit > 4 {
			limit = 4
		}
		for _, id := range avail[1:limit] {
			fallbacks = append(fallbacks, id)
		}
	}
	out := map[string]ReadingTaskBinding{}
	for _, task := range readingTaskKeys {
		tok, timeout := readingTaskMeta(task)
		b := ReadingTaskBinding{Primary: primary, MaxTokens: tok, TimeoutSec: timeout, MaxRetries: 1}
		if len(fallbacks) > 0 {
			b.Fallbacks = append([]string(nil), fallbacks...)
		}
		out[task] = b
	}
	return out
}

func defaultReadingConfig(base *Config) *ReadingConfig {
	c := &ReadingConfig{Version: readingConfigVersion, Settings: defaultReadingSettings(), Tasks: map[string]ReadingTaskBinding{}}
	if base != nil {
		for _, p := range base.Providers {
			if isChatProvider(p) {
				c.Providers = append(c.Providers, copyProvider(p))
			}
		}
	}
	c.Tasks = defaultTasksFor(c)
	return c
}

func copyProvider(p Provider) Provider {
	out := p
	out.Models = append([]ModelEntry(nil), p.Models...)
	if p.Headers != nil {
		out.Headers = make(map[string]string, len(p.Headers))
		for k, v := range p.Headers {
			out.Headers[k] = v
		}
	}
	return out
}

func normalizeReadingSettings(s *ReadingSettings) {
	d := defaultReadingSettings()
	switch s.WorkMode {
	case "pure", "on_demand", "auto":
	default:
		s.WorkMode = d.WorkMode
	}
	switch s.AutoStrategy {
	case "parallel", "serial", "merged":
	default:
		s.AutoStrategy = d.AutoStrategy
	}
	switch s.Depth {
	case "concise", "detailed", "gaokao":
	default:
		s.Depth = d.Depth
	}
	switch s.ScanMode {
	case "single", "continuous", "manual", "smart":
	default:
		s.ScanMode = d.ScanMode
	}
	if !validSourceLang(s.SourceLang) {
		s.SourceLang = d.SourceLang
	}
	if !validTargetLang(s.TargetLang) {
		s.TargetLang = d.TargetLang
	}
	if s.Style != "natural" && s.Style != "faithful" {
		s.Style = d.Style
	}
	if s.ContextLength < 0 {
		s.ContextLength = 0
	}
	if s.ContextLength > readingMaxContextLength {
		s.ContextLength = readingMaxContextLength
	}
	if s.ContextLength == 0 {
		s.ContextLength = d.ContextLength
	}
	if s.ContextTokenBudget < 200 {
		s.ContextTokenBudget = d.ContextTokenBudget
	}
	if s.ContextTokenBudget > 8000 {
		s.ContextTokenBudget = 8000
	}
	if s.HistoryLimit <= 0 {
		s.HistoryLimit = d.HistoryLimit
	}
	if s.HistoryLimit > readingMaxHistoryLimit {
		s.HistoryLimit = readingMaxHistoryLimit
	}
	if s.TotalTimeoutSec < 10 {
		s.TotalTimeoutSec = d.TotalTimeoutSec
	}
	if s.TotalTimeoutSec > 600 {
		s.TotalTimeoutSec = 600
	}
	if s.Theme != "paper" && s.Theme != "ink" {
		s.Theme = "paper"
	}
	if s.FontScale < 0.9 {
		s.FontScale = 0.9
	}
	if s.FontScale > 1.3 {
		s.FontScale = 1.3
	}
}

func normalizeReadingConfig(c *ReadingConfig, base *Config) {
	if c.Version <= 0 {
		c.Version = readingConfigVersion
	}
	normalizeReadingSettings(&c.Settings)
	if c.Tasks == nil {
		c.Tasks = map[string]ReadingTaskBinding{}
	}
	defaults := defaultTasksFor(c)
	for _, task := range readingTaskKeys {
		b, ok := c.Tasks[task]
		if !ok {
			b = defaults[task]
		}
		defTok, defTimeout := readingTaskMeta(task)
		if b.MaxTokens <= 0 {
			b.MaxTokens = defTok
		}
		if b.MaxTokens > 32768 {
			b.MaxTokens = 32768
		}
		if b.TimeoutSec <= 0 {
			b.TimeoutSec = defTimeout
		}
		if b.TimeoutSec > 600 {
			b.TimeoutSec = 600
		}
		if b.MaxRetries < 0 {
			b.MaxRetries = 0
		}
		if b.MaxRetries > 3 {
			b.MaxRetries = 3
		}
		b.Primary = strings.TrimSpace(b.Primary)
		seen := map[string]bool{}
		clean := make([]string, 0, len(b.Fallbacks))
		for _, f := range b.Fallbacks {
			f = strings.TrimSpace(f)
			if f != "" && f != b.Primary && !seen[f] {
				seen[f] = true
				clean = append(clean, f)
			}
		}
		b.Fallbacks = clean
		c.Tasks[task] = b
	}
	if len(c.Providers) == 0 && base != nil {
		for _, p := range base.Providers {
			if isChatProvider(p) {
				c.Providers = append(c.Providers, copyProvider(p))
			}
		}
	}
}

func (c *ReadingConfig) sanitizedView() readingConfigView {
	disabled := map[string]bool{}
	for _, id := range c.DisabledChannels {
		disabled[id] = true
	}
	view := readingConfigView{Version: c.Version, Settings: c.Settings, Tasks: c.Tasks, TaskLabels: readingTaskLabels, DisabledChannels: append([]string(nil), c.DisabledChannels...)}
	for _, p := range c.Providers {
		entry := readingProviderView{
			ID: p.ID, Name: p.Name, Type: p.Type, Protocol: protoOf(p), BaseURL: p.BaseURL,
			HasKey: strings.TrimSpace(p.APIKey) != "", Models: append([]ModelEntry(nil), p.Models...),
			Enabled: !disabled[p.ID], Usable: isChatProvider(p),
		}
		for k := range p.Headers {
			entry.HeaderNames = append(entry.HeaderNames, k)
		}
		sortStrings(entry.HeaderNames)
		view.Providers = append(view.Providers, entry)
	}
	return view
}

func safeTaskName(task string) bool {
	for _, x := range readingTaskKeys {
		if x == task {
			return true
		}
	}
	return false
}

func (c *ReadingConfig) findEnabledPeer(id string) (peer, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return peer{}, false
	}
	for _, p := range c.Providers {
		if !isChatProvider(p) || !c.channelEnabled(p.ID) {
			continue
		}
		for _, m := range p.Models {
			if p.ID+"/"+m.ID == id {
				return peer{Provider: copyProvider(p), Model: m}, true
			}
		}
	}
	return peer{}, false
}

func (c *ReadingConfig) peerKnown(id string) bool {
	id = strings.TrimSpace(id)
	for _, p := range c.Providers {
		for _, m := range p.Models {
			if p.ID+"/"+m.ID == id {
				return true
			}
		}
	}
	return false
}

var readingSourceLangs = map[string]bool{
	"auto": true, "en": true, "zh-Hans": true, "zh-Hant": true, "ja": true, "ko": true,
	"fr": true, "de": true, "es": true, "ru": true,
}
var readingTargetLangs = map[string]bool{
	"zh-Hans": true, "zh-Hant": true, "en": true, "ja": true, "ko": true,
	"fr": true, "de": true, "es": true, "ru": true,
}

func validSourceLang(s string) bool { return readingSourceLangs[s] }
func validTargetLang(s string) bool { return readingTargetLangs[s] }

func languageName(code string) string {
	switch code {
	case "auto":
		return "自动识别"
	case "en":
		return "英语"
	case "zh-Hans":
		return "简体中文"
	case "zh-Hant":
		return "繁体中文"
	case "ja":
		return "日语"
	case "ko":
		return "韩语"
	case "fr":
		return "法语"
	case "de":
		return "德语"
	case "es":
		return "西班牙语"
	case "ru":
		return "俄语"
	}
	return code
}

func grammarTaskForDepth(depth string) string {
	switch depth {
	case "concise":
		return "grammar_concise"
	case "gaokao":
		return "grammar_gaokao"
	default:
		return "grammar_detailed"
	}
}

var readingIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,47}$`)

func validateReadingConfig(c *ReadingConfig) error {
	if c == nil {
		return fmt.Errorf("配置为空")
	}
	if c.Version > readingConfigVersion {
		return fmt.Errorf("配置版本过新：%d，当前支持 %d", c.Version, readingConfigVersion)
	}
	if len(c.Providers) == 0 {
		return fmt.Errorf("至少需要一个 API 渠道")
	}
	seenChannels := map[string]bool{}
	for i := range c.Providers {
		p := &c.Providers[i]
		p.ID = strings.TrimSpace(p.ID)
		p.Name = strings.TrimSpace(p.Name)
		p.BaseURL = strings.TrimSpace(p.BaseURL)
		if !readingIDRe.MatchString(p.ID) {
			return fmt.Errorf("第 %d 个渠道 id 无效", i+1)
		}
		if seenChannels[p.ID] {
			return fmt.Errorf("渠道 id 重复：%s", p.ID)
		}
		seenChannels[p.ID] = true
		if p.Name == "" {
			return fmt.Errorf("渠道 %s 缺少名称", p.ID)
		}
		if !isChatProvider(*p) {
			return fmt.Errorf("渠道 %s 的协议、服务地址或模型列表无效", p.ID)
		}
		u, err := url.Parse(p.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("渠道 %s 的 Base URL 必须是 http(s) 地址", p.ID)
		}
		seenModels := map[string]bool{}
		for j := range p.Models {
			p.Models[j].ID = strings.TrimSpace(p.Models[j].ID)
			p.Models[j].Name = strings.TrimSpace(p.Models[j].Name)
			if p.Models[j].ID == "" || seenModels[p.Models[j].ID] {
				return fmt.Errorf("渠道 %s 的模型 id 为空或重复", p.ID)
			}
			seenModels[p.Models[j].ID] = true
			if p.Models[j].Name == "" {
				p.Models[j].Name = p.Models[j].ID
			}
		}
	}
	normalizeReadingSettings(&c.Settings)
	if c.Tasks == nil {
		c.Tasks = map[string]ReadingTaskBinding{}
	}
	for _, task := range readingTaskKeys {
		b, ok := c.Tasks[task]
		if !ok {
			return fmt.Errorf("缺少任务模型配置：%s", task)
		}
		if b.MaxTokens <= 0 || b.MaxTokens > 32768 {
			return fmt.Errorf("任务 %s 的 max_tokens 超出范围", task)
		}
		if b.TimeoutSec <= 0 || b.TimeoutSec > 600 {
			return fmt.Errorf("任务 %s 的 timeout_sec 超出范围", task)
		}
		if b.MaxRetries < 0 || b.MaxRetries > 3 {
			return fmt.Errorf("任务 %s 的 max_retries 超出范围", task)
		}
		if b.Primary != "" && !c.peerKnown(b.Primary) {
			return fmt.Errorf("任务 %s 的主模型不存在：%s", task, b.Primary)
		}
		for _, f := range b.Fallbacks {
			if !c.peerKnown(f) {
				return fmt.Errorf("任务 %s 的备用模型不存在：%s", task, f)
			}
		}
		c.Tasks[task] = b
	}
	for _, id := range c.DisabledChannels {
		if !seenChannels[id] {
			return fmt.Errorf("停用列表引用了不存在的渠道：%s", id)
		}
	}
	return nil
}

func stableTaskBinding(c *ReadingConfig, task string) ReadingTaskBinding {
	b := c.Tasks[task]
	return b
}

func cloneReadingConfig(c *ReadingConfig) *ReadingConfig {
	raw, _ := json.Marshal(c)
	var out ReadingConfig
	_ = json.Unmarshal(raw, &out)
	return &out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
