package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

func (s *readingService) handleSettings(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	s.mu.Lock()
	next := s.cfg.Settings
	s.mu.Unlock()
	if err := readingDecodeBody(w, r, &next, 64<<10); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	// A partial settings payload must not flip booleans that were omitted.
	// Since next was initialized with current values, decoding only replaced
	// supplied keys; normalize afterwards.
	normalizeReadingSettings(&next)
	s.mu.Lock()
	old := s.cfg.Settings
	if s.cfg.Settings.HistoryLimit != next.HistoryLimit {
		s.cfg.Settings = next
		s.pruneHistoryLocked()
		_ = s.saveRecordsLocked()
	} else {
		s.cfg.Settings = next
	}
	err := s.saveConfigLocked()
	if err != nil {
		s.cfg.Settings = old
		s.mu.Unlock()
		apiError(w, http.StatusInternalServerError, "保存精读设置失败")
		return
	}
	view := s.cfg.sanitizedView()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": view})
}

func (s *readingService) handleTaskSave(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		Task    string             `json:"task"`
		Binding ReadingTaskBinding `json:"binding"`
	}
	if err := readingDecodeBody(w, r, &req, 16<<10); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Task = strings.TrimSpace(req.Task)
	if !safeTaskName(req.Task) {
		apiError(w, http.StatusBadRequest, "未知任务类型")
		return
	}
	b := req.Binding
	b.Primary = strings.TrimSpace(b.Primary)
	if b.MaxTokens <= 0 || b.MaxTokens > 32768 {
		apiError(w, http.StatusBadRequest, "max_tokens 需在 1–32768 之间")
		return
	}
	if b.TimeoutSec <= 0 || b.TimeoutSec > 600 {
		apiError(w, http.StatusBadRequest, "单次超时需在 1–600 秒之间")
		return
	}
	if b.MaxRetries < 0 || b.MaxRetries > 3 {
		apiError(w, http.StatusBadRequest, "重试次数需在 0–3 之间")
		return
	}
	s.mu.Lock()
	cfg := s.cfg
	if b.Primary != "" && !cfg.peerKnown(b.Primary) {
		s.mu.Unlock()
		apiError(w, http.StatusBadRequest, "主模型不存在")
		return
	}
	seen := map[string]bool{}
	if b.Primary != "" {
		seen[b.Primary] = true
	}
	cleanFb := []string{}
	for _, f := range b.Fallbacks {
		f = strings.TrimSpace(f)
		if f == "" || seen[f] {
			continue
		}
		if !cfg.peerKnown(f) {
			s.mu.Unlock()
			apiError(w, http.StatusBadRequest, "备用模型不存在："+f)
			return
		}
		seen[f] = true
		cleanFb = append(cleanFb, f)
	}
	b.Fallbacks = cleanFb
	old := cfg.Tasks[req.Task]
	cfg.Tasks[req.Task] = b
	err := s.saveConfigLocked()
	if err != nil {
		cfg.Tasks[req.Task] = old
		s.mu.Unlock()
		apiError(w, http.StatusInternalServerError, "保存任务模型失败")
		return
	}
	view := cfg.sanitizedView()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": view})
}

func (s *readingService) handlePrompts(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": s.readingPromptsList()})
}

func (s *readingService) readingPromptsList() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	defaults := readingPromptDefaults()
	out := []map[string]any{}
	for _, id := range []string{"translate", "grammar_concise", "grammar_detailed", "grammar_gaokao", "followup", "merged", "ocr_fix"} {
		content := s.effectivePromptLocked(id)
		out = append(out, map[string]any{
			"id": id, "title": readingPromptTitle(id), "content": content,
			"default_content": defaults[id], "is_custom": strings.TrimSpace(s.prompts[id]) != "",
			"version": promptHash(content),
		})
	}
	return out
}

func (s *readingService) handlePromptSave(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		ID      string `json:"id"`
		Content string `json:"content"`
	}
	if err := readingDecodeBody(w, r, &req, 128<<10); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	req.Content = strings.TrimSpace(req.Content)
	if !isReadingPromptID(req.ID) {
		apiError(w, http.StatusBadRequest, "未知提示词")
		return
	}
	if req.Content == "" {
		apiError(w, http.StatusBadRequest, "提示词不能为空；恢复默认请使用重置")
		return
	}
	if len([]rune(req.Content)) > 30000 {
		apiError(w, http.StatusBadRequest, "提示词过长（最多 30000 字）")
		return
	}
	s.mu.Lock()
	old, had := s.prompts[req.ID]
	s.prompts[req.ID] = req.Content
	err := s.savePromptsLocked()
	if err != nil {
		if had {
			s.prompts[req.ID] = old
		} else {
			delete(s.prompts, req.ID)
		}
		s.mu.Unlock()
		apiError(w, http.StatusInternalServerError, "保存提示词失败")
		return
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": s.readingPromptsList()})
}

func (s *readingService) handlePromptReset(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		ID      string `json:"id,omitempty"`
		Confirm bool   `json:"confirm,omitempty"`
	}
	if err := readingDecodeBody(w, r, &req, 4096); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	s.mu.Lock()
	if req.ID != "" {
		if !isReadingPromptID(req.ID) {
			s.mu.Unlock()
			apiError(w, http.StatusBadRequest, "未知提示词")
			return
		}
		delete(s.prompts, req.ID)
	} else {
		if !req.Confirm {
			s.mu.Unlock()
			apiError(w, http.StatusBadRequest, "恢复全部默认提示词需要确认")
			return
		}
		s.prompts = map[string]string{}
	}
	err := s.savePromptsLocked()
	s.mu.Unlock()
	if err != nil {
		apiError(w, http.StatusInternalServerError, "重置提示词失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": s.readingPromptsList()})
}

type readingChannelSaveRequest struct {
	ID       string       `json:"id,omitempty"`
	Name     string       `json:"name"`
	Type     string       `json:"type,omitempty"`
	Protocol string       `json:"protocol,omitempty"`
	BaseURL  string       `json:"base_url"`
	APIKey   *string      `json:"api_key,omitempty"`
	Headers  *map[string]string `json:"headers,omitempty"`
	Models   *[]ModelEntry `json:"models,omitempty"`
	ClearKey bool         `json:"clear_key,omitempty"`
}

var headerNameRe = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

func (s *readingService) handleChannelSave(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req readingChannelSaveRequest
	if err := readingDecodeBody(w, r, &req, 128<<10); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	req.Name = strings.TrimSpace(req.Name)
	req.Type = strings.ToLower(strings.TrimSpace(req.Type))
	if req.Type == "" {
		req.Type = strings.ToLower(strings.TrimSpace(req.Protocol))
	}
	req.BaseURL = strings.TrimSpace(req.BaseURL)
	if req.Name == "" {
		apiError(w, http.StatusBadRequest, "请填写渠道名称")
		return
	}
	if len([]rune(req.Name)) > 60 {
		apiError(w, http.StatusBadRequest, "渠道名称过长")
		return
	}
	if req.Type == "" {
		req.Type = "openai"
	}
	switch req.Type {
	case "openai", "responses", "anthropic", "gemini":
	default:
		apiError(w, http.StatusBadRequest, "仅支持 openai、responses、anthropic、gemini 协议")
		return
	}
	s.mu.Lock()
	cfg := s.cfg
	idx := -1
	for i := range cfg.Providers {
		if cfg.Providers[i].ID == req.ID {
			idx = i
			break
		}
	}
	if req.ID != "" && !readingIDRe.MatchString(req.ID) {
		s.mu.Unlock()
		apiError(w, http.StatusBadRequest, "渠道 ID 只能使用字母、数字、下划线和连字符，最长 48 字符")
		return
	}
	if req.ID == "" {
		req.ID = s.nextID("ch")
	}
	var p Provider
	if idx >= 0 {
		p = copyProvider(cfg.Providers[idx])
	} else {
		for _, e := range cfg.Providers {
			if e.ID == req.ID {
				s.mu.Unlock()
				apiError(w, http.StatusBadRequest, "渠道 ID 已存在")
				return
			}
		}
		p = Provider{ID: req.ID}
	}
	p.Name = req.Name
	p.Type = req.Type
	p.BaseURL = req.BaseURL
	if req.Models != nil {
		p.Models = append([]ModelEntry(nil), (*req.Models)...)
	}
	if len(p.Models) == 0 {
		s.mu.Unlock()
		apiError(w, http.StatusBadRequest, "请至少配置一个模型")
		return
	}
	seenModels := map[string]bool{}
	for i := range p.Models {
		p.Models[i].ID = strings.TrimSpace(p.Models[i].ID)
		p.Models[i].Name = strings.TrimSpace(p.Models[i].Name)
		if p.Models[i].ID == "" || seenModels[p.Models[i].ID] {
			s.mu.Unlock()
			apiError(w, http.StatusBadRequest, "模型 ID 不能为空或重复")
			return
		}
		seenModels[p.Models[i].ID] = true
		if p.Models[i].Name == "" {
			p.Models[i].Name = p.Models[i].ID
		}
	}
	if req.ClearKey {
		p.APIKey = ""
	} else if req.APIKey != nil && strings.TrimSpace(*req.APIKey) != "" {
		key := strings.TrimSpace(*req.APIKey)
		if strings.ContainsAny(key, "\r\n") {
			s.mu.Unlock()
			apiError(w, http.StatusBadRequest, "API Key 格式无效")
			return
		}
		p.APIKey = key
	}
	if req.Headers != nil {
		headers := map[string]string{}
		for k, v := range *req.Headers {
			k = strings.TrimSpace(k)
			if k == "" || !headerNameRe.MatchString(k) || strings.ContainsAny(v, "\r\n") {
				s.mu.Unlock()
				apiError(w, http.StatusBadRequest, "自定义请求头名称或值无效")
				return
			}
			headers[k] = strings.TrimSpace(v)
		}
		if len(headers) == 0 {
			p.Headers = nil
		} else {
			p.Headers = headers
		}
	}
	// Validate by constructing the exact config that will be saved.
	next := cloneReadingConfig(cfg)
	if idx >= 0 {
		next.Providers[idx] = copyProvider(p)
	} else {
		next.Providers = append(next.Providers, copyProvider(p))
	}
	if err := validateReadingConfig(next); err != nil {
		s.mu.Unlock()
		apiError(w, http.StatusBadRequest, "渠道配置无效："+err.Error())
		return
	}
	_, _ = s.writeBackupLocked()
	s.cfg = next
	if err := s.saveConfigLocked(); err != nil {
		s.cfg = cfg
		s.mu.Unlock()
		apiError(w, http.StatusInternalServerError, "保存渠道失败")
		return
	}
	view := s.cfg.sanitizedView()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": p.ID, "config": view})
}

func (s *readingService) handleChannelDelete(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		ID      string `json:"id"`
		Confirm bool   `json:"confirm"`
	}
	if err := readingDecodeBody(w, r, &req, 4096); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.Confirm {
		apiError(w, http.StatusBadRequest, "删除渠道需要确认")
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	s.mu.Lock()
	cfg := s.cfg
	idx := -1
	for i := range cfg.Providers {
		if cfg.Providers[i].ID == req.ID {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		apiError(w, http.StatusNotFound, "渠道不存在")
		return
	}
	next := cloneReadingConfig(cfg)
	next.Providers = append(next.Providers[:idx], next.Providers[idx+1:]...)
	disabled := []string{}
	for _, d := range next.DisabledChannels {
		if d != req.ID {
			disabled = append(disabled, d)
		}
	}
	next.DisabledChannels = disabled
	defaults := defaultTasksFor(next)
	for _, task := range readingTaskKeys {
		b := next.Tasks[task]
		affected := strings.HasPrefix(b.Primary, req.ID+"/")
		for _, f := range b.Fallbacks {
			if strings.HasPrefix(f, req.ID+"/") {
				affected = true
			}
		}
		if affected {
			b.Primary = defaults[task].Primary
			b.Fallbacks = defaults[task].Fallbacks
		}
		next.Tasks[task] = b
	}
	if err := validateReadingConfig(next); err != nil && len(next.Providers) > 0 {
		s.mu.Unlock()
		apiError(w, http.StatusBadRequest, "无法删除渠道："+err.Error())
		return
	}
	_, _ = s.writeBackupLocked()
	s.cfg = next
	if err := s.saveConfigLocked(); err != nil {
		s.cfg = cfg
		s.mu.Unlock()
		apiError(w, http.StatusInternalServerError, "保存渠道删除失败")
		return
	}
	view := s.cfg.sanitizedView()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": view})
}

func (s *readingService) handleChannelToggle(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	if err := readingDecodeBody(w, r, &req, 4096); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	s.mu.Lock()
	cfg := s.cfg
	found := false
	for _, p := range cfg.Providers {
		if p.ID == req.ID {
			found = true
			break
		}
	}
	if !found {
		s.mu.Unlock()
		apiError(w, http.StatusNotFound, "渠道不存在")
		return
	}
	cfg.setChannelEnabled(req.ID, req.Enabled)
	if err := s.saveConfigLocked(); err != nil {
		cfg.setChannelEnabled(req.ID, !req.Enabled)
		s.mu.Unlock()
		apiError(w, http.StatusInternalServerError, "保存渠道状态失败")
		return
	}
	view := cfg.sanitizedView()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": view})
}

func (s *readingService) handleChannelTest(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		ProviderID string `json:"provider_id"`
		ModelID    string `json:"model_id"`
	}
	if err := readingDecodeBody(w, r, &req, 4096); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ProviderID = strings.TrimSpace(req.ProviderID)
	req.ModelID = strings.TrimSpace(req.ModelID)
	s.mu.Lock()
	var p *Provider
	for i := range s.cfg.Providers {
		if s.cfg.Providers[i].ID == req.ProviderID {
			cp := copyProvider(s.cfg.Providers[i])
			p = &cp
			break
		}
	}
	s.mu.Unlock()
	if p == nil {
		apiError(w, http.StatusNotFound, "渠道不存在")
		return
	}
	var model *ModelEntry
	for i := range p.Models {
		if req.ModelID == "" || p.Models[i].ID == req.ModelID {
			m := p.Models[i]
			model = &m
			break
		}
	}
	if model == nil {
		apiError(w, http.StatusBadRequest, "模型不存在")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
	defer cancel()
	out := map[string]any{"ok": false}
	started := time.Now()
	sel := peer{Provider: *p, Model: *model}
	callBridge := *s.b
	callCfg := *s.b.cfg
	callCfg.MaxTokens = 32
	callCfg.DisableStream = true
	callBridge.cfg = &callCfg
	messages := []contentMessage{{Role: "system", Text: "你是连接测试助手。只回复一个短词 OK。"}, {Role: "user", Text: "ping"}}
	reqBody, err := callBridge.buildUpstreamRequest(ctx, sel, messages, "")
	if err != nil {
		out["error"] = "构造请求失败：" + err.Error()
		out["latency_ms"] = time.Since(started).Milliseconds()
		writeJSON(w, http.StatusOK, out)
		return
	}
	rec := UsageRecord{SourceID: p.ID, SourceName: p.Name, BaseURL: p.BaseURL, Protocol: protoOf(*p), ModelID: model.ID, ModelName: model.Name, Feature: "read_test", Context: "reading_test", Task: "test", Attempt: 1}
	reqID, _ := s.b.usage.BeginRequest(rec)
	rec.ReqID = reqID
	resp, err := callBridge.client.Do(reqBody)
	if err != nil {
		rec.Status, rec.UsageStatus, rec.Error, rec.DurationMS = "error", UsageUnknown, friendlyError(err), time.Since(started).Milliseconds()
		s.b.usage.FinalizeRequest(rec)
		out["error"] = "连接失败：" + friendlyError(err)
		out["latency_ms"] = rec.DurationMS
		writeJSON(w, http.StatusOK, out)
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		detail := providerErrorDetail(body)
		if detail == "" {
			detail = resp.Status
		}
		rec.Status, rec.UsageStatus, rec.Error, rec.DurationMS = "error", UsageUnknown, fmt.Sprintf("HTTP %d", resp.StatusCode), time.Since(started).Milliseconds()
		s.b.usage.FinalizeRequest(rec)
		out["error"] = fmt.Sprintf("服务返回 HTTP %d：%s", resp.StatusCode, detail)
		out["latency_ms"] = rec.DurationMS
		writeJSON(w, http.StatusOK, out)
		return
	}
	var buf strings.Builder
	var firstAt time.Time
	outcome, consumeErr := callBridge.consumeUpstream(resp, sel, func(chunk string) error {
		if chunk != "" {
			if firstAt.IsZero() {
				firstAt = time.Now()
			}
			buf.WriteString(chunk)
		}
		return nil
	})
	resp.Body.Close()
	rec.DurationMS = time.Since(started).Milliseconds()
	if !firstAt.IsZero() {
		rec.FirstTokenMS = firstAt.Sub(started).Milliseconds()
	}
	reply := strings.TrimSpace(buf.String())
	if consumeErr != nil {
		rec.Status, rec.UsageStatus, rec.Error = "error", UsageUnknown, friendlyError(consumeErr)
		s.b.usage.FinalizeRequest(rec)
		out["error"] = "读取响应失败：" + friendlyError(consumeErr)
		out["latency_ms"] = rec.DurationMS
		writeJSON(w, http.StatusOK, out)
		return
	}
	rec.Status = "ok"
	BuildRecordUsage(&rec, outcome.Usage, "ping", reply, false)
	if rec.UsageStatus == UsageUnknown {
		rec.UsageStatus = UsageEstimated
	}
	s.b.usage.FinalizeRequest(rec)
	out["ok"] = true
	out["reply"] = truncateRunes(reply, 120)
	out["latency_ms"] = rec.DurationMS
	out["first_token_ms"] = rec.FirstTokenMS
	out["model"] = model.ID
	writeJSON(w, http.StatusOK, out)
}

func (s *readingService) handleConfigBackups(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": s.listBackups()})
}

func (s *readingService) handleConfigBackup(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		Reason string `json:"reason,omitempty"`
	}
	_ = readingDecodeBody(w, r, &req, 4096)
	s.mu.Lock()
	name, err := s.writeBackupLocked()
	s.mu.Unlock()
	if err != nil {
		apiError(w, http.StatusInternalServerError, "备份配置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": name, "items": s.listBackups()})
}

func (s *readingService) handleConfigRestore(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		Name    string `json:"name"`
		Confirm bool   `json:"confirm"`
	}
	if err := readingDecodeBody(w, r, &req, 4096); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.Confirm {
		apiError(w, http.StatusBadRequest, "恢复配置需要确认")
		return
	}
	s.mu.Lock()
	if _, err := s.writeBackupLocked(); err != nil {
		s.mu.Unlock()
		apiError(w, http.StatusInternalServerError, "恢复前备份失败，已取消")
		return
	}
	err := s.restoreBackupLocked(req.Name)
	if err == nil {
		if e := s.saveConfigLocked(); e != nil {
			err = e
		}
	}
	view := s.cfg.sanitizedView()
	s.mu.Unlock()
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": view})
}

func (s *readingService) readImportResult() map[string]any {
	var res map[string]any
	if err := readJSONFile(filepath.Join(s.dir, "import-result.json"), &res); err != nil {
		return map[string]any{"status": "none", "message": "尚未导入配置"}
	}
	return res
}

func (s *readingService) handleImportResult(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": s.readImportResult(), "import_pending": fileExists(filepath.Join(s.dir, "import.json"))})
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s *readingService) handleImportCheck(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	s.mu.Lock()
	s.tryImportLocked()
	view := s.cfg.sanitizedView()
	res := s.readImportResult()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res, "config": view})
}

func (s *readingService) handleCacheClear(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if err := readingDecodeBody(w, r, &req, 4096); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.Confirm {
		apiError(w, http.StatusBadRequest, "清空语法分析缓存需要确认")
		return
	}
	s.clearCache()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func marshalPretty(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
