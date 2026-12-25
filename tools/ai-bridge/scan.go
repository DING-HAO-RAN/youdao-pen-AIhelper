package main

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// prepareScanImages 下载/解码原生 App 上传的全部扫描图片，校验格式与总大小并写入历史副本。
// 原请求上下文只用于下载阶段；之后生成使用后台上下文，客户端断开不会丢答案。
func (b *bridge) prepareScanImages(ctx context.Context, urls []string) ([]ImageInput, error) {
	out := make([]ImageInput, 0, len(urls))
	remaining := int64(maxScanImagesBytes)
	for i, raw := range urls {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		data, err := b.readScanImage(ctx, raw, remaining)
		if err != nil {
			return nil, notice("第 " + itoa(i+1) + " 张扫描图：" + errText(err))
		}
		remaining -= int64(len(data))
		mimeType, format, width, height, err := inspectImage(data)
		if err != nil {
			return nil, notice("第 " + itoa(i+1) + " 张扫描图格式异常（" + err.Error() + "），请重新扫描")
		}
		if b.cfg.DebugImages {
			b.saveDebugImage(i+1, extForFormat(format), data)
		}
		log.Printf("扫描图 %d/%d %s %dx%d bytes=%d", i+1, len(urls), mimeType, width, height, len(data))
		out = append(out, ImageInput{Data: data, Mime: mimeType, Format: format, Width: width, Height: height})
	}
	return out, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [24]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func writeNativeError(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusOK)
	_ = jsonSSE(w, "begin", map[string]any{"showAnswer": true})
	_ = jsonSSE(w, "message", map[string]any{"type": "text", "content": text + "\n\n"})
	_ = sseWrite(w, "end", "[DONE]")
}

// handleScan 承接原扫题解析 App 的 /smart/llm/stream：每次独立扫描新建会话；
// 用户先在 MiniApp 里点“追加扫描”时，本次扫描并入该会话作为追问并保留上下文。
func (b *bridge) handleScan(w http.ResponseWriter, r *http.Request, raw []byte) {
	qtext, imageURLs, err := pickText(raw, r.Header.Get("Content-Type"))
	qtext = strings.TrimSpace(qtext)
	if err != nil {
		log.Printf("解析请求失败: %v (body=%d bytes)", err, len(raw))
	}
	sel, ok := b.cfg.activePeer()
	if !ok {
		sel = originalPeer()
	}
	effort := "auto"
	if requested := b.cfg.selectedEffort(); modelSupportsEffort(sel.Model, requested) {
		effort = requested
	}
	mode := b.effectiveMode(sel.Model, len(imageURLs))
	log.Printf("SSE 请求: 题目=%d字 图片=%d 识别模式=%s 模型=%s 思考强度=%s", len([]rune(qtext)), len(imageURLs), mode, catalogID(sel), effort)

	if sel.Provider.Type == "original" {
		b.handleOriginalScan(w, r, raw, qtext, imageURLs)
		return
	}
	if sel.Provider.Type != "openai" && sel.Provider.Type != "responses" && sel.Provider.Type != "anthropic" && sel.Provider.Type != "gemini" && sel.Provider.Type != "demo" {
		writeNativeError(w, "当前模型渠道类型不支持："+sel.Provider.Type)
		return
	}
	if qtext == "" && len(imageURLs) == 0 {
		writeNativeError(w, "没有收到可识别的题目文字。请退出后重新扫描，或检查桥接日志。")
		return
	}

	// 先把图片落地，避免生成阶段依赖请求上下文。
	inputs, err := b.prepareScanImages(r.Context(), imageURLs)
	if err != nil {
		writeNativeError(w, "扫描图片读取失败："+errText(err))
		return
	}

	now := time.Now()
	pending := b.store.PendingAppend()
	appendMode := false
	var sess *Session
	if pending != nil {
		if s, e := b.store.GetSession(pending.SessionID); e == nil {
			sess, appendMode = s, true
			b.store.ClearPendingAppend()
		}
	}
	baseFeature := "scan"
	var userMsg Message
	if appendMode {
		baseFeature = "followup"
		userMsg = Message{ID: newID("m"), Role: "user", Kind: "append_scan", Feature: "followup", OCR: qtext, CreatedAt: now}
	} else {
		sess = &Session{ID: newID("s"), CreatedAt: now, Messages: []Message{}, Images: []SessionImage{}}
		userMsg = Message{ID: newID("m"), Role: "user", Kind: "scan", Feature: "scan", OCR: qtext, CreatedAt: now}
	}
	for _, in := range inputs {
		origin := "scan"
		if appendMode {
			origin = "append_scan"
		}
		img, e := b.store.AddImage(sess, in, origin, userMsg.ID)
		if e != nil {
			writeNativeError(w, "扫描图片保存失败："+errText(e))
			return
		}
		userMsg.ImageIDs = append(userMsg.ImageIDs, img.ID)
	}
	classText := qtext
	task, subject := resolveSessionTask(sess, classText, "", appendMode)
	if appendMode && sess.Title != "" {
		task, subject = resolveSessionTask(sess, sess.Title+" "+qtext, "", true)
	}
	if sess.ID != "" && !appendMode {
		// 新会话
	}
	if !appendMode {
		sess.Title = makeTitle("", qtext, subject)
		sess.Subject = subject
		sess.TaskType = task
		sess.TaskMode = "auto"
		if isEssayTask(task) {
			sess.Feature = "essay"
		} else {
			sess.Feature = "scan"
		}
	} else {
		if sess.Title == "" {
			sess.Title = makeTitle("", qtext, subject)
		}
		if isEssayTask(task) {
			sess.TaskType = task
			sess.Subject = subject
		}
	}
	assistantMsg := Message{ID: newID("m"), Role: "assistant", Kind: "answer", Feature: baseFeature, CreatedAt: now, Active: 0}
	version := AnswerVersion{
		ID: newID("v"), CreatedAt: now, Status: "generating", Feature: baseFeature,
		SourceID: sel.Provider.ID, SourceName: sel.Provider.Name, BaseURL: sel.Provider.BaseURL, Protocol: protoOf(sel.Provider),
		ModelID: sel.Model.ID, ModelName: sel.Model.Name,
	}
	job := &Job{
		ID: newID("job"), SessionID: sess.ID, UserMsgID: userMsg.ID, AsstMsgID: assistantMsg.ID, VersionID: version.ID,
		Feature: baseFeature, TaskType: task, Subject: subject, TaskMode: "auto", Title: sess.Title,
		ModelID: sel.Model.ID, ModelName: sel.Model.Name, SourceID: sel.Provider.ID, SourceName: sel.Provider.Name,
		Mode: b.cfg.Mode, Vision: sel.Model.Vision,
	}
	version.JobID = job.ID
	assistantMsg.Versions = []AnswerVersion{version}
	sess.Messages = append(sess.Messages, userMsg, assistantMsg)
	sess.SourceID, sess.SourceName, sess.BaseURL, sess.Protocol = sel.Provider.ID, sel.Provider.Name, sel.Provider.BaseURL, protoOf(sel.Provider)
	sess.ModelID, sess.ModelName, sess.Status, sess.Error = sel.Model.ID, sel.Model.Name, "generating", ""
	sess.UpdatedAt = now
	if err := b.store.PutSession(sess); err != nil {
		writeNativeError(w, "保存答疑记录失败："+errText(err))
		return
	}
	if sel.Provider.Type == "demo" {
		// 演示模式也走同一个作业与历史记录，便于自检记录/渲染链路
		b.startJob(job)
		b.streamJobNative(w, r, job)
		return
	}
	b.startJob(job)
	b.streamJobNative(w, r, job)
}

// streamJobNative 把后台作业的原始 Markdown 增量转成原 App 可识别的 SSE。
// 公式未闭合时暂存，避免原生解析器显示半截公式；客户端断开只停止转发，后台生成继续保存。
func (b *bridge) streamJobNative(w http.ResponseWriter, r *http.Request, job *Job) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusOK)
	if err := jsonSSE(w, "begin", map[string]any{"showAnswer": true}); err != nil {
		return
	}
	var pending strings.Builder
	pendingRunes := 0
	lastPos := 0
	flusher, _ := w.(http.Flusher)
	flush := func() error {
		if pending.Len() == 0 {
			return nil
		}
		text := pending.String()
		pending.Reset()
		pendingRunes = 0
		if err := jsonSSE(w, "message", map[string]any{"type": "text", "content": nativeMath(text)}); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	}
	for {
		content, status, errMsg, wait := job.watch()
		if len(content) > lastPos {
			delta := content[lastPos:]
			lastPos = len(content)
			pending.WriteString(delta)
			pendingRunes += len([]rune(delta))
			if pendingRunes >= 24 && ready(pending.String()) {
				if flush() != nil {
					return
				}
			}
		}
		if terminalJobStatus(status) {
			// 完整公式输出；若末尾公式始终未闭合，保留警告而不是伪装成完整公式
			if pending.Len() > 0 {
				if ready(pending.String() + " ") {
					_ = flush()
				} else {
					_ = jsonSSE(w, "message", map[string]any{"type": "text", "content": "\n\n⚠️ 公式未完整生成，请重试"})
					pending.Reset()
				}
			}
			if errMsg != "" && status != "done" {
				_ = jsonSSE(w, "message", map[string]any{"type": "text", "content": "\n\n⚠️ " + errMsg + "\n\n"})
			}
			_ = sseWrite(w, "end", "[DONE]")
			return
		}
		select {
		case <-wait:
		case <-r.Context().Done():
			return
		}
	}
}

// ---- 默认服务（原版 AI）经桥接转发时同样记录历史与未知用量 ----

var reNativeLatexTag = regexp.MustCompile(`(?s)<latex\s+[^>]*?value="([^"]*)"[^>]*/?>`)

func nativeLatexToMarkdown(s string) string {
	return reNativeLatexTag.ReplaceAllStringFunc(s, func(tag string) string {
		m := reNativeLatexTag.FindStringSubmatch(tag)
		if len(m) < 2 {
			return tag
		}
		val := html.UnescapeString(m[1])
		val = strings.TrimSpace(strings.TrimPrefix(val, `\breakEverywhere{true}`))
		return val
	})
}

func extractNativeSSEText(raw []byte) string {
	var sb strings.Builder
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimRight(line, "\r")
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" || !strings.HasPrefix(payload, "{") {
			continue
		}
		var ev struct {
			Type    string `json:"type"`
			Content string `json:"content"`
		}
		if json.Unmarshal([]byte(payload), &ev) != nil {
			continue
		}
		if ev.Content != "" {
			sb.WriteString(ev.Content)
		}
	}
	return sb.String()
}

func (b *bridge) handleOriginalScan(w http.ResponseWriter, r *http.Request, raw []byte, qtext string, imageURLs []string) {
	// 默认服务不解析 usage；仍下载图片副本用于本地历史（失败不阻塞原版转发）。
	inputs, _ := b.prepareScanImages(r.Context(), imageURLs)
	now := time.Now()
	baseFeature := "scan"
	appendMode := false
	var sess *Session
	if pending := b.store.PendingAppend(); pending != nil {
		if s, e := b.store.GetSession(pending.SessionID); e == nil {
			sess, appendMode = s, true
			b.store.ClearPendingAppend()
		}
	}
	if !appendMode {
		sess = &Session{ID: newID("s"), CreatedAt: now, Messages: []Message{}, Images: []SessionImage{}}
	}
	userMsg := Message{ID: newID("m"), Role: "user", Kind: "scan", Feature: "scan", OCR: qtext, CreatedAt: now}
	if appendMode {
		userMsg.Kind, userMsg.Feature = "append_scan", "followup"
		baseFeature = "followup"
	}
	for _, in := range inputs {
		origin := "scan"
		if appendMode {
			origin = "append_scan"
		}
		if img, e := b.store.AddImage(sess, in, origin, userMsg.ID); e == nil {
			userMsg.ImageIDs = append(userMsg.ImageIDs, img.ID)
		}
	}
	task, subject := resolveSessionTask(sess, qtext, "", appendMode)
	essay := isEssayTask(task)
	if !appendMode {
		sess.Title = makeTitle("", qtext, subject)
		sess.Subject, sess.TaskType, sess.TaskMode = subject, task, "auto"
		sess.Feature = "scan"
		if essay {
			sess.Feature = "essay"
		}
	} else if sess.Title == "" {
		sess.Title = makeTitle("", qtext, subject)
	}
	assistantMsg := Message{ID: newID("m"), Role: "assistant", Kind: "answer", Feature: baseFeature, CreatedAt: now, Active: 0}
	version := AnswerVersion{
		ID: newID("v"), CreatedAt: now, Status: "generating", Feature: baseFeature,
		SourceID: "original", SourceName: "默认服务", BaseURL: originalServiceURL, Protocol: "original", ModelID: "default", ModelName: "原版自带 AI（有道）",
	}
	assistantMsg.Versions = []AnswerVersion{version}
	sess.Messages = append(sess.Messages, userMsg, assistantMsg)
	sess.SourceID, sess.SourceName, sess.BaseURL, sess.ModelID, sess.ModelName, sess.Protocol = "original", "默认服务", originalServiceURL, "default", "原版自带 AI（有道）", "original"
	sess.Status, sess.Error, sess.UpdatedAt = "generating", "", now
	_ = b.store.PutSession(sess)

	start := time.Now()
	rec := UsageRecord{SourceID: "original", SourceName: "默认服务", BaseURL: originalServiceURL, Protocol: "original", ModelID: "default", ModelName: "原版自带 AI（有道）",
		Feature: usageFeatureFor(task, baseFeature), SessionID: sess.ID, MessageID: assistantMsg.ID, VersionID: version.ID, Attempt: 1, Images: len(inputs)}
	reqID, _ := b.usage.BeginRequest(rec)

	finalize := func(status, errMsg, content string) {
		if status == "error" && strings.TrimSpace(content) != "" {
			status = "incomplete"
		}
		rec.Status, rec.UsageStatus, rec.DurationMS, rec.Error = status, UsageUnknown, time.Since(start).Milliseconds(), errMsg
		if status == "ok" {
			rec.Status = "ok"
		}
		b.finalizeUsage(reqID, rec)
		if s, e := b.store.GetSession(sess.ID); e == nil {
			if m := findAssistantForVersion(s, assistantMsg.ID, version.ID); m != nil {
				v := &m.Versions[m.Active]
				v.Content, v.Status, v.Error, v.UsageStatus = content, status, errMsg, UsageUnknown
				if v.RequestIDs == nil {
					v.RequestIDs = []string{reqID}
				}
				m.UpdatedAt = time.Now()
				setSessionStatus(s, m)
				_ = b.store.PutSession(s)
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, originalServiceURL, bytes.NewReader(raw))
	if err != nil {
		writeNativeError(w, "默认服务请求构建失败："+friendlyError(err))
		finalize("error", "默认服务请求构建失败", "")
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
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := b.client.Do(req)
	if err != nil {
		log.Printf("默认服务转发失败: %v", err)
		writeNativeError(w, "默认服务连接失败："+friendlyError(err))
		finalize("error", "默认服务连接失败："+friendlyError(err), "")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1000))
		log.Printf("默认服务返回 HTTP %d: %s", resp.StatusCode, preview(strings.TrimSpace(string(body)), 200))
		writeNativeError(w, "默认服务返回 HTTP "+itoa(resp.StatusCode)+"，请确认词典笔已联网且原版账号登录正常。")
		finalize("error", "默认服务返回 HTTP "+itoa(resp.StatusCode), "")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	var collected bytes.Buffer
	buf := make([]byte, 4096)
	clientGone := false
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if collected.Len() < 2<<20 {
				collected.Write(buf[:n])
			}
			if !clientGone {
				if _, writeErr := w.Write(buf[:n]); writeErr != nil {
					clientGone = true
				} else if flusher != nil {
					flusher.Flush()
				}
			}
		}
		if readErr == io.EOF {
			text := strings.TrimSpace(nativeLatexToMarkdown(extractNativeSSEText(collected.Bytes())))
			if text == "" {
				finalize("error", "默认服务没有返回可显示的正文", "")
			} else {
				finalize("ok", "", text)
			}
			return
		}
		if readErr != nil {
			partial := strings.TrimSpace(nativeLatexToMarkdown(extractNativeSSEText(collected.Bytes())))
			log.Printf("默认服务事件流中断: %v", readErr)
			errMsg := "默认服务事件流中断，回答不完整"
			finalize("incomplete", errMsg, partial)
			if !clientGone {
				_ = jsonSSE(w, "message", map[string]any{"type": "text", "content": "\n\n⚠️ " + errMsg})
				_ = sseWrite(w, "end", "[DONE]")
			}
			return
		}
	}
}

var _ = sync.Mutex{}
