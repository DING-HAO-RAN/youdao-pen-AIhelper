package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func apiError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func readJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 24<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return errors.New("请求体为空")
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return errors.New("请求 JSON 格式无效")
	}
	return nil
}

func normalizeTaskMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "general", "cn_essay", "en_application", "en_continuation", "essay_review":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return "auto"
	}
}

func normalizeRecognitionMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "auto", "image", "joint", "ocr":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return ""
	}
}

func (b *bridge) registerAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/status", b.handleStatus)
	mux.HandleFunc("/api/chat/start", b.handleChatStart)
	mux.HandleFunc("/api/chat/followup", b.handleChatFollowup)
	mux.HandleFunc("/api/chat/regenerate", b.handleChatRegenerate)
	mux.HandleFunc("/api/chat/job", b.handleChatJob)
	mux.HandleFunc("/api/chat/cancel", b.handleChatCancel)
	mux.HandleFunc("/api/chat/append-scan", b.handleAppendScan)
	mux.HandleFunc("/api/history/list", b.handleHistoryList)
	mux.HandleFunc("/api/history/get", b.handleHistoryGet)
	mux.HandleFunc("/api/history/image", b.handleHistoryImage)
	mux.HandleFunc("/api/history/delete", b.handleHistoryDelete)
	mux.HandleFunc("/api/history/clear", b.handleHistoryClear)
	mux.HandleFunc("/api/usage", b.handleUsage)
	mux.HandleFunc("/api/usage/records", b.handleUsageRecords)
	mux.HandleFunc("/api/usage/reset", b.handleUsageReset)
	mux.HandleFunc("/api/settings", b.handleSettings)
	mux.HandleFunc("/api/prompts", b.handlePromptsList)
	mux.HandleFunc("/api/prompts/update", b.handlePromptsUpdate)
	mux.HandleFunc("/api/prompts/reset", b.handlePromptsReset)
}

func (b *bridge) handleStatus(w http.ResponseWriter, r *http.Request) {
	sess, _ := b.store.ListSessions()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "version": version, "time": time.Now().Format(time.RFC3339), "sessions": len(sess),
	})
}

func (b *bridge) activeSelectionView() map[string]any {
	sel, ok := b.cfg.activePeer()
	if !ok {
		return map[string]any{}
	}
	return map[string]any{
		"id": catalogID(sel), "source_id": sel.Provider.ID, "source_name": sel.Provider.Name,
		"model_id": sel.Model.ID, "model_name": sel.Model.Name, "protocol": protoOf(sel.Provider),
		"effort": b.cfg.selectedEffort(),
	}
}

func (b *bridge) handleChatStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req chatStartRequest
	if err := readJSON(r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Text = strings.TrimSpace(req.Text)
	if len([]rune(req.Text)) > 20000 {
		apiError(w, http.StatusBadRequest, "提问文字过长（最多 20000 字）")
		return
	}
	if req.Text == "" && len(req.Images) == 0 {
		apiError(w, http.StatusBadRequest, "请输入要提问的文字")
		return
	}
	inputs, err := decodeDataURLImages(req.Images)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	mode := normalizeTaskMode(req.TaskMode)
	recMode := normalizeRecognitionMode(req.Mode)
	sel, _ := b.cfg.activePeer()
	now := time.Now()
	sess := &Session{ID: newID("s"), CreatedAt: now, Messages: []Message{}, Images: []SessionImage{}}
	userMsg := Message{ID: newID("m"), Role: "user", Kind: "question", Feature: "text", Text: req.Text, TaskMode: mode, CreatedAt: now}
	for _, in := range inputs {
		img, e := b.store.AddImage(sess, in, "text", userMsg.ID)
		if e != nil {
			apiError(w, http.StatusInternalServerError, "保存图片失败："+e.Error())
			return
		}
		userMsg.ImageIDs = append(userMsg.ImageIDs, img.ID)
	}
	classText := req.Text
	task, subject := resolveSessionTask(nil, classText, mode, false)
	baseFeature := "text"
	sess.Title = makeTitle(req.Text, "", subject)
	sess.Subject, sess.TaskType, sess.TaskMode = subject, task, mode
	if isEssayTask(task) {
		sess.Feature = "essay"
	} else {
		sess.Feature = baseFeature
	}
	assistantMsg, version, job := b.newGenerationPlaceholders(sess, baseFeature, mode, recMode, sel, task, subject)
	version.JobID = job.ID
	assistantMsg.Versions = []AnswerVersion{version}
	sess.Messages = append(sess.Messages, userMsg, assistantMsg)
	sess.SourceID, sess.SourceName, sess.ModelID, sess.ModelName = sel.Provider.ID, sel.Provider.Name, sel.Model.ID, sel.Model.Name
	sess.BaseURL, sess.Protocol, sess.Status, sess.Error = sel.Provider.BaseURL, protoOf(sel.Provider), "generating", ""
	sess.UpdatedAt = now
	if err := b.store.PutSession(sess); err != nil {
		apiError(w, http.StatusInternalServerError, "保存答疑记录失败："+err.Error())
		return
	}
	job.SessionID, job.UserMsgID, job.AsstMsgID, job.VersionID = sess.ID, userMsg.ID, assistantMsg.ID, version.ID
	b.startJob(job)
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": sess.ID, "job_id": job.ID, "message_id": assistantMsg.ID, "user_message_id": userMsg.ID,
		"version_id": version.ID, "status": "queued",
	})
}

func (b *bridge) newGenerationPlaceholders(sess *Session, baseFeature, mode, recMode string, sel peer, task, subject string) (Message, AnswerVersion, *Job) {
	now := time.Now()
	assistantMsg := Message{ID: newID("m"), Role: "assistant", Kind: "answer", Feature: baseFeature, CreatedAt: now, Active: 0}
	version := AnswerVersion{
		ID: newID("v"), CreatedAt: now, Status: "generating", Feature: baseFeature,
		SourceID: sel.Provider.ID, SourceName: sel.Provider.Name, BaseURL: sel.Provider.BaseURL,
		Protocol: protoOf(sel.Provider), ModelID: sel.Model.ID, ModelName: sel.Model.Name,
	}
	job := &Job{
		ID: newID("job"), SessionID: sess.ID, Feature: baseFeature, TaskType: task, Subject: subject,
		TaskMode: mode, Title: sess.Title, ModelID: sel.Model.ID, ModelName: sel.Model.Name,
		SourceID: sel.Provider.ID, SourceName: sel.Provider.Name, Mode: recMode, Vision: sel.Model.Vision,
	}
	return assistantMsg, version, job
}

func (b *bridge) sessionHasGenerating(sess *Session) bool {
	for i := range sess.Messages {
		m := &sess.Messages[i]
		if m.Role != "assistant" {
			continue
		}
		for j := range m.Versions {
			if m.Versions[j].Status == "generating" || m.Versions[j].Status == "queued" {
				return true
			}
		}
	}
	return false
}

func (b *bridge) handleChatFollowup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req chatFollowupRequest
	if err := readJSON(r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Text = strings.TrimSpace(req.Text)
	if req.SessionID == "" || (req.Text == "" && len(req.Images) == 0) {
		apiError(w, http.StatusBadRequest, "请先打开一个会话并输入追问内容")
		return
	}
	if len([]rune(req.Text)) > 8000 {
		apiError(w, http.StatusBadRequest, "追问文字过长（最多 8000 字）")
		return
	}
	inputs, err := decodeDataURLImages(req.Images)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	sess, err := b.store.GetSession(req.SessionID)
	if err != nil {
		apiError(w, http.StatusNotFound, "答疑记录不存在")
		return
	}
	if b.sessionHasGenerating(sess) {
		apiError(w, http.StatusConflict, "当前回答仍在生成，请等待完成或先停止生成")
		return
	}
	mode := normalizeTaskMode(req.TaskMode)
	recMode := normalizeRecognitionMode(req.Mode)
	sel, _ := b.cfg.activePeer()
	now := time.Now()
	userMsg := Message{ID: newID("m"), Role: "user", Kind: "followup", Feature: "followup", Text: req.Text, TaskMode: mode, CreatedAt: now}
	for _, in := range inputs {
		img, e := b.store.AddImage(sess, in, "text", userMsg.ID)
		if e != nil {
			apiError(w, http.StatusInternalServerError, "保存图片失败："+e.Error())
			return
		}
		userMsg.ImageIDs = append(userMsg.ImageIDs, img.ID)
	}
	classText := req.Text
	if classText == "" {
		classText = sess.Title
	}
	task, subject := resolveSessionTask(sess, classText, mode, true)
	if isEssayTask(task) {
		sess.TaskType, sess.Subject = task, subject
	}
	assistantMsg, version, job := b.newGenerationPlaceholders(sess, "followup", mode, recMode, sel, task, subject)
	version.JobID = job.ID
	assistantMsg.Versions = []AnswerVersion{version}
	sess.Messages = append(sess.Messages, userMsg, assistantMsg)
	sess.SourceID, sess.SourceName, sess.ModelID, sess.ModelName = sel.Provider.ID, sel.Provider.Name, sel.Model.ID, sel.Model.Name
	sess.BaseURL, sess.Protocol, sess.Status, sess.Error = sel.Provider.BaseURL, protoOf(sel.Provider), "generating", ""
	sess.UpdatedAt = now
	if err := b.store.PutSession(sess); err != nil {
		apiError(w, http.StatusInternalServerError, "保存答疑记录失败："+err.Error())
		return
	}
	job.SessionID, job.UserMsgID, job.AsstMsgID, job.VersionID = sess.ID, userMsg.ID, assistantMsg.ID, version.ID
	b.startJob(job)
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": sess.ID, "job_id": job.ID, "message_id": assistantMsg.ID, "user_message_id": userMsg.ID, "version_id": version.ID, "status": "queued",
	})
}

func (b *bridge) handleChatRegenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req chatRegenerateRequest
	if err := readJSON(r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	sess, err := b.store.GetSession(req.SessionID)
	if err != nil {
		apiError(w, http.StatusNotFound, "答疑记录不存在")
		return
	}
	if b.sessionHasGenerating(sess) {
		apiError(w, http.StatusConflict, "当前回答仍在生成，请先停止或等待完成")
		return
	}
	userIdx := -1
	for i := len(sess.Messages) - 1; i >= 0; i-- {
		if sess.Messages[i].Role == "user" {
			userIdx = i
			break
		}
	}
	if userIdx < 0 {
		apiError(w, http.StatusBadRequest, "该会话没有可重新生成的问题")
		return
	}
	asstIdx := -1
	for i := userIdx + 1; i < len(sess.Messages); i++ {
		if sess.Messages[i].Role == "assistant" {
			asstIdx = i
			break
		}
	}
	if asstIdx < 0 {
		apiError(w, http.StatusBadRequest, "该问题没有可重新生成的回答")
		return
	}
	user := &sess.Messages[userIdx]
	instr := strings.TrimSpace(req.Instruction)
	if len([]rune(instr)) > 4000 {
		apiError(w, http.StatusBadRequest, "补充要求过长（最多 4000 字）")
		return
	}
	if instr != "" {
		// 重新生成/补充说明后重新解答：补充要求附在原始问题上，不携带旧回答进入上下文
		if strings.Contains(user.Supplemental, instr) {
			// 已存在同样的要求时不重复追加
		} else if user.Supplemental == "" {
			user.Supplemental = instr
		} else {
			user.Supplemental += "\n" + instr
		}
	}
	if tm := strings.TrimSpace(req.TaskMode); tm != "" && strings.ToLower(tm) != "auto" {
		user.TaskMode = normalizeTaskMode(tm)
	}
	classText := user.Text
	if classText == "" {
		classText = user.OCR
	}
	if classText == "" {
		classText = sess.Title
	}
	if instr != "" {
		classText += " " + instr
	}
	mode := user.TaskMode
	if strings.TrimSpace(req.TaskMode) == "" {
		mode = ""
	}
	task, subject := resolveSessionTask(sess, classText, mode, user.Kind == "followup" || user.Kind == "append_scan")
	if user.Kind == "scan" || user.Kind == "question" {
		// 首题重答时仍以原题/session 为主；如果用户补充了新的任务模式则按新模式
		if mode == "" || mode == "auto" {
			if sess.TaskType != "" {
				task = sess.TaskType
				subject = sess.Subject
			}
		}
	}
	if isEssayTask(task) {
		sess.TaskType, sess.Subject = task, subject
	}
	recMode := normalizeRecognitionMode(req.Mode)
	sel, _ := b.cfg.activePeer()
	now := time.Now()
	baseFeature := "regenerate"
	assistantMsg := &sess.Messages[asstIdx]
	newVersion := AnswerVersion{
		ID: newID("v"), CreatedAt: now, Status: "generating", Feature: baseFeature,
		SourceID: sel.Provider.ID, SourceName: sel.Provider.Name, BaseURL: sel.Provider.BaseURL, Protocol: protoOf(sel.Provider),
		ModelID: sel.Model.ID, ModelName: sel.Model.Name,
	}
	job := &Job{
		ID: newID("job"), SessionID: sess.ID, Feature: baseFeature, TaskType: task, Subject: subject,
		TaskMode: strings.TrimSpace(req.TaskMode), Title: sess.Title, ModelID: sel.Model.ID, ModelName: sel.Model.Name,
		SourceID: sel.Provider.ID, SourceName: sel.Provider.Name, Mode: recMode, Vision: sel.Model.Vision,
	}
	newVersion.JobID = job.ID
	assistantMsg.Versions = append(assistantMsg.Versions, newVersion)
	assistantMsg.Active = len(assistantMsg.Versions) - 1
	assistantMsg.UpdatedAt = now
	sess.SourceID, sess.SourceName, sess.ModelID, sess.ModelName = sel.Provider.ID, sel.Provider.Name, sel.Model.ID, sel.Model.Name
	sess.BaseURL, sess.Protocol, sess.Status, sess.Error = sel.Provider.BaseURL, protoOf(sel.Provider), "generating", ""
	sess.UpdatedAt = now
	if err := b.store.PutSession(sess); err != nil {
		apiError(w, http.StatusInternalServerError, "保存答疑记录失败："+err.Error())
		return
	}
	job.UserMsgID, job.AsstMsgID, job.VersionID = user.ID, assistantMsg.ID, newVersion.ID
	b.startJob(job)
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": sess.ID, "job_id": job.ID, "message_id": assistantMsg.ID, "version_id": newVersion.ID, "status": "queued",
	})
}

func (b *bridge) handleChatJob(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		apiError(w, http.StatusBadRequest, "缺少任务 id")
		return
	}
	j := b.jobs.get(id)
	if j == nil {
		apiError(w, http.StatusNotFound, "任务不存在或桥接已重启，请返回记录重新打开")
		return
	}
	writeJSON(w, http.StatusOK, j.view())
}

func (b *bridge) handleChatCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		JobID string `json:"job_id"`
	}
	if err := readJSON(r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	j := b.jobs.get(req.JobID)
	if j == nil {
		apiError(w, http.StatusNotFound, "任务不存在或已结束")
		return
	}
	j.cancelJob()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (b *bridge) handleAppendScan(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var req struct {
			SessionID string `json:"session_id"`
		}
		if err := readJSON(r, &req); err != nil {
			apiError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := b.store.SetPendingAppend(req.SessionID); err != nil {
			apiError(w, http.StatusBadRequest, "无法设置追加扫描："+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pending": b.store.PendingAppend()})
	case http.MethodDelete:
		b.store.ClearPendingAppend()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		apiError(w, http.StatusMethodNotAllowed, "仅支持 POST/DELETE")
	}
}

func (b *bridge) handleHistoryList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	sortKey := q.Get("sort")
	if sortKey == "" {
		sortKey = "updated_desc"
	}
	items, total, err := b.store.SearchHistory(HistoryQuery{Query: q.Get("query"), Sort: sortKey, Limit: limit, Offset: offset})
	if err != nil {
		apiError(w, http.StatusInternalServerError, "读取历史记录失败："+err.Error())
		return
	}
	st := b.store.Settings()
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": total, "query": q.Get("query"), "sort": sortKey, "history_limit": st.HistoryLimit,
		"pending_append": b.store.PendingAppend(),
	})
}

func (b *bridge) handleHistoryGet(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	sess, err := b.store.GetSession(id)
	if err != nil {
		apiError(w, http.StatusNotFound, "答疑记录不存在或已被删除")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess, "pending_append": b.store.PendingAppend()})
}

func (b *bridge) handleHistoryImage(w http.ResponseWriter, r *http.Request) {
	sid := strings.TrimSpace(r.URL.Query().Get("session_id"))
	imgID := strings.TrimSpace(r.URL.Query().Get("image_id"))
	sess, err := b.store.GetSession(sid)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	img, data, err := b.store.ReadImage(sess, imgID)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", img.Mime)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (b *bridge) handleHistoryDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.ID) == "" {
		apiError(w, http.StatusBadRequest, "缺少记录 id")
		return
	}
	// 若该会话有正在生成的任务，先取消，避免后台继续写入已删除会话
	for _, j := range b.jobsSnapshot() {
		if j.SessionID == req.ID {
			j.cancelJob()
		}
	}
	if err := b.store.DeleteSession(req.ID); err != nil {
		apiError(w, http.StatusInternalServerError, "删除失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (b *bridge) jobsSnapshot() []*Job {
	b.jobs.mu.RLock()
	defer b.jobs.mu.RUnlock()
	out := make([]*Job, 0, len(b.jobs.jobs))
	for _, j := range b.jobs.jobs {
		out = append(out, j)
	}
	return out
}

func (b *bridge) handleHistoryClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if err := readJSON(r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.Confirm {
		apiError(w, http.StatusBadRequest, "清空全部答疑记录需要二次确认")
		return
	}
	for _, j := range b.jobsSnapshot() {
		j.cancelJob()
	}
	if err := b.store.ClearHistory(); err != nil {
		apiError(w, http.StatusInternalServerError, "清空失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "note": "已清空答疑记录；Token 用量统计保持不变"})
}

func usageFilterFromQuery(q map[string][]string) UsageFilter {
	get := func(k string) string {
		if v := q[k]; len(v) > 0 {
			return strings.TrimSpace(v[0])
		}
		return ""
	}
	return UsageFilter{RangeKey: get("range"), From: get("from"), To: get("to"), SourceID: get("source"), BaseURL: get("base_url"), ModelID: get("model"), Feature: get("feature")}
}

func (b *bridge) handleUsage(w http.ResponseWriter, r *http.Request) {
	stats := b.usage.Stats(usageFilterFromQuery(r.URL.Query()))
	writeJSON(w, http.StatusOK, stats)
}

func (b *bridge) handleUsageRecords(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	records := b.usage.RecentRecords(usageFilterFromQuery(q), limit)
	writeJSON(w, http.StatusOK, map[string]any{"items": records})
}

func (b *bridge) handleUsageReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if err := readJSON(r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.Confirm {
		apiError(w, http.StatusBadRequest, "重置用量统计需要二次确认")
		return
	}
	if err := b.usage.Reset(); err != nil {
		apiError(w, http.StatusInternalServerError, "重置失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "note": "已重置本应用的 Token 用量统计；历史答疑记录不受影响"})
}

func (b *bridge) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		st := b.store.Settings()
		sessions, _ := b.store.ListSessions()
		writeJSON(w, http.StatusOK, map[string]any{
			"history_limit": st.HistoryLimit, "max_history_limit": maxHistoryLimit, "user_requirements": st.UserRequirements,
			"history_count": len(sessions), "version": version, "active": b.activeSelectionView(),
			"pending_append": b.store.PendingAppend(), "recognition_mode": b.cfg.Mode,
		})
	case http.MethodPost:
		var req struct {
			HistoryLimit     *int    `json:"history_limit"`
			UserRequirements *string `json:"user_requirements"`
		}
		if err := readJSON(r, &req); err != nil {
			apiError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.HistoryLimit != nil && (*req.HistoryLimit < 1 || *req.HistoryLimit > maxHistoryLimit) {
			apiError(w, http.StatusBadRequest, fmt.Sprintf("保留条数必须在 1 到 %d 之间", maxHistoryLimit))
			return
		}
		st, err := b.store.UpdateSettings(func(st *AppSettings) {
			if req.HistoryLimit != nil {
				st.HistoryLimit = *req.HistoryLimit
			}
			if req.UserRequirements != nil {
				st.UserRequirements = strings.TrimSpace(*req.UserRequirements)
			}
		})
		if err != nil {
			apiError(w, http.StatusInternalServerError, "保存设置失败："+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "history_limit": st.HistoryLimit, "user_requirements": st.UserRequirements})
	default:
		apiError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST")
	}
}

func (b *bridge) handlePromptsList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"modules": b.prompts.List()})
}

func (b *bridge) handlePromptsUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		ID      string  `json:"id"`
		Enabled *bool   `json:"enabled"`
		Content *string `json:"content"`
	}
	if err := readJSON(r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := b.prompts.Update(strings.TrimSpace(req.ID), req.Enabled, req.Content); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "modules": b.prompts.List()})
}

func (b *bridge) handlePromptsReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	_ = readJSON(r, &req)
	if err := b.prompts.Reset(strings.TrimSpace(req.ID)); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "modules": b.prompts.List()})
}

var _ = fmt.Sprintf
var _ = os.ErrNotExist
