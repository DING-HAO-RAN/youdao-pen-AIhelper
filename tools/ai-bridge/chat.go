package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Job 是一次回答生成任务。生成在后台 goroutine 中运行，与 App 的 HTTP/SSE 连接解耦：
// 客户端断开不会丢失答案；显式取消或上游异常时会保留已收到的内容并标记为未完成。
type Job struct {
	ID         string
	SessionID  string
	UserMsgID  string
	AsstMsgID  string
	VersionID  string
	Feature    string // 基础功能（scan/text/followup/regenerate/other），作文专项在记录用量时归为 essay
	TaskType   string
	Subject    string
	TaskMode   string
	ModelID    string
	ModelName  string
	SourceID   string
	SourceName string
	Title      string
	cancel     context.CancelFunc
	Mode       string
	Vision     *bool

	mu      sync.Mutex
	Content string
	Status  string
	Error   string
	wait    chan struct{}
}

type JobView struct {
	ID            string `json:"job_id"`
	SessionID     string `json:"session_id"`
	MessageID     string `json:"answer_message_id"`
	UserMessageID string `json:"user_message_id"`
	VersionID     string `json:"version_id"`
	Status        string `json:"status"`
	Content       string `json:"content"`
	Error         string `json:"error,omitempty"`
	TaskType      string `json:"task_type"`
	Subject       string `json:"subject"`
	TaskMode      string `json:"task_mode"`
	Title         string `json:"title"`
	ModelID       string `json:"model_id"`
	ModelName     string `json:"model_name"`
	SourceID      string `json:"source_id"`
	SourceName    string `json:"source_name"`
	Feature       string `json:"feature"`
}

func newJob() *Job {
	return &Job{wait: make(chan struct{}), Status: "queued"}
}

func (j *Job) notifyLocked() {
	if j.wait == nil {
		j.wait = make(chan struct{})
		return
	}
	close(j.wait)
	j.wait = make(chan struct{})
}

func (j *Job) appendContent(s string) {
	if s == "" {
		return
	}
	j.mu.Lock()
	j.Content += s
	j.Status = "streaming"
	j.notifyLocked()
	j.mu.Unlock()
}

func (j *Job) setStatus(status, errMsg string) {
	j.mu.Lock()
	j.Status = status
	if errMsg != "" {
		j.Error = errMsg
	}
	j.notifyLocked()
	j.mu.Unlock()
}

// watch 原子返回当前内容、状态和下一次变化通知通道。
func (j *Job) watch() (content, status, errMsg string, wait <-chan struct{}) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.Content, j.Status, j.Error, j.wait
}

func (j *Job) view() JobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	return JobView{
		ID: j.ID, SessionID: j.SessionID, MessageID: j.AsstMsgID, UserMessageID: j.UserMsgID, VersionID: j.VersionID,
		Status: j.Status, Content: j.Content, Error: j.Error, TaskType: j.TaskType, Subject: j.Subject,
		TaskMode: j.TaskMode, Title: j.Title, ModelID: j.ModelID, ModelName: j.ModelName, SourceID: j.SourceID,
		SourceName: j.SourceName, Feature: j.Feature,
	}
}

func terminalJobStatus(s string) bool {
	switch s {
	case "done", "incomplete", "error", "cancelled", "interrupted":
		return true
	}
	return false
}

type jobManager struct {
	mu   sync.RWMutex
	jobs map[string]*Job
	seq  uint64
}

func newJobManager() *jobManager { return &jobManager{jobs: map[string]*Job{}} }

func (m *jobManager) add(j *Job) {
	m.mu.Lock()
	m.seq++
	if j.ID == "" {
		j.ID = fmt.Sprintf("job-%d-%d", time.Now().UnixNano(), m.seq)
	}
	m.jobs[j.ID] = j
	m.mu.Unlock()
}

func (m *jobManager) get(id string) *Job {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.jobs[id]
}

// ---- 聊天请求结构 ----

type chatStartRequest struct {
	Text     string   `json:"text"`
	Images   []string `json:"images"` // data:image/...;base64 或仅测试用的本机文件路径不读取，仅 data URL
	TaskMode string   `json:"task_mode"`
	Mode     string   `json:"mode"`   // 可选识别模式覆盖 auto/image/joint/ocr（测试与临时使用）
	Simple   bool     `json:"simple"` // 用户只要简洁答案：仅作为当前要求文本提示
}

type chatFollowupRequest struct {
	SessionID string   `json:"session_id"`
	Text      string   `json:"text"`
	Images    []string `json:"images"`
	TaskMode  string   `json:"task_mode"`
	Mode      string   `json:"mode"`
}

type chatRegenerateRequest struct {
	SessionID   string `json:"session_id"`
	Instruction string `json:"instruction"`
	TaskMode    string `json:"task_mode"`
	Mode        string `json:"mode"`
}

// 内部准备函数：解析 data URL 图片，返回 ImageInput 列表。
func decodeDataURLImages(urls []string) ([]ImageInput, error) {
	out := make([]ImageInput, 0, len(urls))
	for i, raw := range urls {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if !strings.HasPrefix(raw, "data:") {
			return nil, fmt.Errorf("第 %d 张图片仅支持 data:image 格式", i+1)
		}
		comma := strings.IndexByte(raw, ',')
		if comma < 0 || !strings.Contains(strings.ToLower(raw[:comma]), ";base64") {
			return nil, fmt.Errorf("第 %d 张图片数据格式无效", i+1)
		}
		data, err := base64DecodeString(raw[comma+1:])
		if err != nil {
			return nil, fmt.Errorf("第 %d 张图片 base64 解码失败", i+1)
		}
		if len(data) == 0 || len(data) > maxStoredImagesBytes {
			return nil, fmt.Errorf("第 %d 张图片大小超出限制", i+1)
		}
		mime, format, w, h, err := inspectImage(data)
		if err != nil {
			return nil, fmt.Errorf("第 %d 张图片格式不受支持", i+1)
		}
		out = append(out, ImageInput{Data: data, Mime: mime, Format: format, Width: w, Height: h})
	}
	return out, nil
}

// resolveSessionTask 确定本次生成使用的任务类型、学科与用量功能分类。
func resolveSessionTask(sess *Session, text, taskMode string, isFollowup bool) (taskType, subject string) {
	mode := strings.ToLower(strings.TrimSpace(taskMode))
	task := ResolveTask(text, mode)
	if isFollowup && mode == "" || mode == "auto" || mode == "" {
		if task == TaskGeneral && sess != nil && isEssayTask(sess.TaskType) {
			// 作文会话中的追问（如“再帮我改一下这一段”）沿用作文专项上下文
			task = sess.TaskType
		}
	}
	if mode == "" || mode == "auto" {
		if task == TaskGeneral && sess != nil && isEssayTask(sess.TaskType) && isFollowup {
			task = sess.TaskType
		}
		if task == TaskGeneral && sess != nil && sess.Subject != "" && isFollowup {
			subject = sess.Subject
		} else {
			subject = taskSubject(task, text)
		}
	} else {
		subject = taskSubject(task, text)
	}
	if subject == "" {
		subject = "通用"
	}
	return task, subject
}

func usageFeatureFor(task, base string) string {
	if isEssayTask(task) {
		return "essay"
	}
	if base == "" {
		return "other"
	}
	return base
}

func makeTitle(text, ocr, subject string) string {
	src := strings.TrimSpace(text)
	if src == "" {
		src = strings.TrimSpace(ocr)
	}
	src = cleanMarkdownForTitle(src)
	if src == "" {
		if subject != "" && subject != "通用" {
			return subject + "题目"
		}
		return "扫描题目"
	}
	r := []rune(src)
	if len(r) > 26 {
		return string(r[:26]) + "…"
	}
	return src
}

func cleanMarkdownForTitle(s string) string {
	repl := strings.NewReplacer("**", "", "__", "", "`", "", "#", "", "\r", " ", "\n", " ", "\t", " ")
	s = repl.Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func (b *bridge) effectiveConfigForPrompt() *Config {
	cfg := *b.cfg
	st := b.store.Settings()
	cfg.UserRequirements = st.UserRequirements
	return &cfg
}

// startJob 创建并启动后台生成。调用前版本已写入会话。
func (b *bridge) startJob(j *Job) *Job {
	j.mu.Lock()
	if j.wait == nil {
		j.wait = make(chan struct{})
	}
	if j.Status == "" {
		j.Status = "queued"
	}
	j.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	if j.ID == "" {
		jobID := newID("job")
		j.ID = jobID
	}
	b.jobs.add(j)
	go b.runJob(ctx, j)
	return j
}

func (j *Job) cancelJob() {
	if j.cancel != nil {
		j.cancel()
	}
}

func (b *bridge) runJob(ctx context.Context, j *Job) {
	// 小设备一次只生成一个回答，其余任务排队，避免 QuickJS/内存与上游并发过载。
	select {
	case b.genSem <- struct{}{}:
	case <-ctx.Done():
		j.setStatus("cancelled", "已停止生成")
		b.finishJob(j, "cancelled", "已停止生成", nil)
		return
	}
	defer func() { <-b.genSem }()

	j.setStatus("streaming", "")
	sel, ok := b.cfg.activePeer()
	if !ok {
		sel = originalPeer()
	}
	j.SourceID, j.SourceName, j.ModelID, j.ModelName = sel.Provider.ID, sel.Provider.Name, sel.Model.ID, sel.Model.Name
	j.Vision = sel.Model.Vision

	if ctx.Err() != nil {
		b.finishJob(j, "cancelled", "已停止生成", nil)
		return
	}

	// 本地演示与默认服务在聊天引擎中的行为
	switch sel.Provider.Type {
	case "demo":
		j.appendContent("【本地演示 · 未调用外部 AI】\n\n文字提问链路已连通。请在「AI学习助手」的模型页选择已配置 Key 的渠道和模型后重新提问。")
		b.finishJob(j, "done", "", nil)
		return
	case "original":
		b.finishJob(j, "error", "默认服务仅支持原扫题解析入口，文字提问请切换到已配置 API Key 的模型", nil)
		return
	}
	if strings.TrimSpace(sel.Provider.APIKey) == "" {
		b.finishJob(j, "error", "当前选择的模型渠道还没有配置 API Key，请在桥接配置中填写或切换已配置的渠道", nil)
		return
	}

	sess, err := b.store.GetSession(j.SessionID)
	if err != nil {
		b.finishJob(j, "error", "会话不存在或已被删除", nil)
		return
	}
	userIdx := messageIndexByID(sess, j.UserMsgID)
	if userIdx < 0 {
		b.finishJob(j, "error", "提问消息不存在或已被删除", nil)
		return
	}
	taskType := j.TaskType
	if taskType == "" {
		taskType = sess.TaskType
	}
	if j.Subject == "" {
		j.Subject = sess.Subject
	}
	if j.TaskMode == "" {
		j.TaskMode = sess.TaskMode
	}
	isFollowup := j.Feature == "followup"
	ps := b.prompts
	cfg := b.effectiveConfigForPrompt()
	effort := "auto"
	if requested := b.cfg.selectedEffort(); modelSupportsEffort(sel.Model, requested) {
		effort = requested
	}

	forcedMode := strings.ToLower(strings.TrimSpace(j.Mode))
	if forcedMode == "auto" {
		forcedMode = ""
	}
	attempt := 0
	var usageRecs []UsageRecord
	var finalText string
	for {
		attempt++
		if ctx.Err() != nil {
			b.finishJob(j, "cancelled", "已停止生成", usageRecs)
			return
		}
		msgs, mode, nImages, err := b.buildContextMessages(sess, userIdx, j, taskType, cfg, forcedMode)
		if err != nil {
			b.finishJob(j, "error", friendlyError(err), usageRecs)
			return
		}
		system := BuildSystemPrompt(ps, cfg, taskType, j.Subject, j.Feature, isFollowup)
		wire := make([]contentMessage, 0, len(msgs)+1)
		if strings.TrimSpace(system) != "" {
			wire = append(wire, contentMessage{Role: "system", Text: system})
		}
		wire = append(wire, msgs...)
		promptText := flattenPromptText(wire, system, cfg)

		// 提前判断是否应回退 OCR：只有当前请求因为带图片被 400/422 拒绝时尝试一次
		reqBody, err := b.buildUpstreamRequest(ctx, sel, wire, effort)
		if err != nil {
			log.Printf("构建上游请求失败（%s，图片=%d）: %v", catalogID(sel), nImages, err)
			b.finishJob(j, "error", friendlyError(err), usageRecs)
			return
		}
		timeout := b.cfg.Timeout
		if timeout <= 0 {
			timeout = 300
		}
		reqCtx, cancelReq := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
		reqBody = reqBody.WithContext(reqCtx)
		rec := UsageRecord{
			SourceID: sel.Provider.ID, SourceName: sel.Provider.Name, BaseURL: sel.Provider.BaseURL,
			Protocol: protoOf(sel.Provider), ModelID: sel.Model.ID, ModelName: sel.Model.Name,
			Feature: usageFeatureFor(taskType, j.Feature), SessionID: j.SessionID, MessageID: j.AsstMsgID, VersionID: j.VersionID,
			Attempt: attempt, Images: nImages,
		}
		reqID, e := b.usage.BeginRequest(rec)
		if e != nil {
			log.Printf("用量登记失败: %v", e)
		}
		rec.ReqID = reqID
		attemptStart := time.Now()
		resp, err := b.client.Do(reqBody)
		if err != nil {
			log.Printf("上游请求失败（%s，图片=%d）: %v", catalogID(sel), nImages, err)
			cancelReq()
			rec.Status, rec.DurationMS = "error", time.Since(attemptStart).Milliseconds()
			rec.UsageStatus = UsageUnknown
			rec.Error = friendlyError(err)
			b.finalizeUsage(reqID, rec)
			usageRecs = append(usageRecs, rec)
			if ctx.Err() != nil {
				b.finishJob(j, "cancelled", "已停止生成", usageRecs)
				return
			}
			// 网络错误不自动重试（自动重试可能额外计费）
			b.finishJob(j, "error", friendlyError(err), usageRecs)
			return
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			cancelReq()
			detail := providerErrorDetail(body)
			log.Printf("模型 %s 返回 HTTP %d（模式=%s，尝试=%d）: %s", catalogID(sel), resp.StatusCode, mode, attempt, preview(detail, 200))
			rec.Status, rec.DurationMS, rec.UsageStatus = "error", time.Since(attemptStart).Milliseconds(), UsageUnknown
			rec.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
			b.finalizeUsage(reqID, rec)
			usageRecs = append(usageRecs, rec)
			if (resp.StatusCode == 400 || resp.StatusCode == 422) && (mode == "image" || mode == "joint") && attempt == 1 {
				// 仅当会话存在 OCR 文本可回退时尝试一次，第二次真实请求单独计用量。
				if sessionHasOCR(sess) {
					log.Printf("图片输入被接口拒绝（HTTP %d），自动改用 OCR 文本重试一次", resp.StatusCode)
					forcedMode = "ocr"
					continue
				}
				b.finishJob(j, "error", friendlyError(&imageInputError{Status: resp.StatusCode, Detail: detail}), usageRecs)
				return
			}
			if resp.StatusCode == 400 || resp.StatusCode == 422 {
				b.finishJob(j, "error", friendlyError(fmt.Errorf("HTTP %d: %s", resp.StatusCode, detail)), usageRecs)
				return
			}
			b.finishJob(j, "error", friendlyError(fmt.Errorf("HTTP %d: %s", resp.StatusCode, detail)), usageRecs)
			return
		}

		// 成功收到 2xx 响应：读取流
		var contentBuf strings.Builder
		var lastSave time.Time
		consumeStart := attemptStart
		out, consumeErr := b.consumeUpstream(resp, sel, func(text string) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			contentBuf.WriteString(text)
			j.appendContent(text)
			if time.Since(lastSave) > 650*time.Millisecond {
				lastSave = time.Now()
				if e := b.saveJobProgress(j, contentBuf.String(), "generating", ""); e != nil {
					return e
				}
			}
			return nil
		})
		resp.Body.Close()
		cancelReq()
		rec.Status = "ok"
		rec.UpstreamID = out.UpstreamID
		rec.DurationMS = time.Since(consumeStart).Milliseconds()
		rec.Error = ""
		status := "done"
		errMsg := ""
		if consumeErr != nil {
			if ctx.Err() != nil {
				rec.Status = "cancelled"
				status = "cancelled"
				errMsg = "已停止生成"
			} else {
				rec.Status = "error"
				status = "incomplete"
				errMsg = friendlyError(consumeErr)
			}
		} else if ctx.Err() != nil {
			rec.Status, status, errMsg = "cancelled", "cancelled", "已停止生成"
		} else {
			switch {
			case contentBuf.Len() == 0:
				rec.Status = "error"
				rec.Error = "empty response"
				status, errMsg = "error", "模型没有返回正文内容，请重试"
			case out.Truncated:
				status = "incomplete"
				errMsg = "回答达到输出上限，内容可能不完整"
			case !out.Done:
				rec.Error = "stream ended early"
				status = "incomplete"
				errMsg = "连接提前结束，回答不完整"
			}
		}
		finalText = contentBuf.String()
		BuildRecordUsage(&rec, out.Usage, promptText, finalText, nImages > 0)
		if status == "cancelled" && rec.UsageStatus == UsageUnknown {
			rec.Error = "用户中止生成，上游可能已产生消耗"
		}
		if status == "done" || status == "incomplete" {
			// 完成/截断的中断都保留 Usage 信息；status 由内容完整性决定
		}
		b.finalizeUsage(reqID, rec)
		usageRecs = append(usageRecs, rec)
		_ = consumeStart
		b.finishJob(j, status, errMsg, usageRecs)
		return
	}
}

func (b *bridge) finalizeUsage(reqID string, rec UsageRecord) {
	if reqID == "" {
		return
	}
	if err := b.usage.FinalizeRequest(rec); err != nil {
		log.Printf("用量写入失败: %v", err)
	}
}

func messageIndexByID(sess *Session, id string) int {
	for i := range sess.Messages {
		if sess.Messages[i].ID == id {
			return i
		}
	}
	return -1
}

func sessionHasOCR(sess *Session) bool {
	for i := range sess.Messages {
		if strings.TrimSpace(sess.Messages[i].OCR) != "" || strings.TrimSpace(sess.Messages[i].Text) != "" {
			return true
		}
	}
	return false
}

func flattenPromptText(msgs []contentMessage, system string, cfg *Config) string {
	var sb strings.Builder
	sb.WriteString(system)
	for _, m := range msgs {
		sb.WriteString("\n")
		sb.WriteString(m.Text)
	}
	return sb.String()
}

// saveJobProgress 读取最新会话并更新指定版本，防止覆盖历史/设置等其他写入。
func (b *bridge) saveJobProgress(j *Job, content, status, errMsg string) error {
	sess, err := b.store.GetSession(j.SessionID)
	if err != nil {
		return err
	}
	m := findAssistantForVersion(sess, j.AsstMsgID, j.VersionID)
	if m == nil {
		return errors.New("回答版本已被删除")
	}
	v := &m.Versions[m.Active]
	v.Content = content
	v.Status = status
	v.Error = errMsg
	m.UpdatedAt = time.Now()
	setSessionStatus(sess, m)
	return b.store.PutSession(sess)
}

func findAssistantForVersion(sess *Session, msgID, versionID string) *Message {
	for i := range sess.Messages {
		m := &sess.Messages[i]
		if m.ID != msgID || m.Role != "assistant" {
			continue
		}
		for k := range m.Versions {
			if m.Versions[k].ID == versionID {
				m.Active = k
				return m
			}
		}
	}
	return nil
}

// finishJob 写入最终版本、用量摘要与会话状态，并通知所有观察者。
func (b *bridge) finishJob(j *Job, status, errMsg string, usageRecs []UsageRecord) {
	content, _, _, _ := j.watch()
	usageStatus := ""
	if len(usageRecs) > 0 {
		last := usageRecs[len(usageRecs)-1]
		usageStatus = last.UsageStatus
	}
	reqIDs := make([]string, 0, len(usageRecs))
	for _, r := range usageRecs {
		reqIDs = append(reqIDs, r.ReqID)
	}
	finalStatus := status
	if status == "error" && strings.TrimSpace(content) != "" {
		// 已收到部分有效内容但流中断：仍保留内容并标为未完成
		finalStatus = "incomplete"
	}
	sess, err := b.store.GetSession(j.SessionID)
	if err == nil {
		if m := findAssistantForVersion(sess, j.AsstMsgID, j.VersionID); m != nil {
			v := &m.Versions[m.Active]
			v.Content = content
			v.Status = finalStatus
			v.Error = errMsg
			v.RequestIDs = reqIDs
			v.UsageStatus = usageStatus
			m.UpdatedAt = time.Now()
			m.Text = content
			setSessionStatus(sess, m)
			if e := b.store.PutSession(sess); e != nil {
				log.Printf("保存最终回答失败: %v", e)
			}
		}
	} else {
		log.Printf("会话在生成期间被删除，结果未保存: %s", j.SessionID)
	}
	// 更新 job 展示字段并通知
	j.mu.Lock()
	j.Content = content
	j.Status = finalStatus
	j.Error = errMsg
	j.notifyLocked()
	j.mu.Unlock()
	j.cancel = nil
	log.Printf("生成结束: job=%s session=%s status=%s 答案=%d字 尝试=%d", j.ID, j.SessionID, finalStatus, utf8.RuneCountInString(content), len(usageRecs))
}

// ---- 多轮上下文构建 ----

const (
	maxContextImages      = 10
	maxContextImagesBytes = 8 << 20
	maxHistoryChars       = 28000
)

func (b *bridge) buildContextMessages(sess *Session, userIdx int, j *Job, taskType string, cfg *Config, forcedMode string) ([]contentMessage, string, int, error) {
	model := ModelEntry{Vision: j.Vision, ID: j.ModelID, Name: j.ModelName}
	hasImages := false
	for i := 0; i <= userIdx && i < len(sess.Messages); i++ {
		if sess.Messages[i].Role == "user" && len(sess.Messages[i].ImageIDs) > 0 {
			hasImages = true
			break
		}
	}
	rawMode := strings.ToLower(strings.TrimSpace(forcedMode))
	if rawMode == "" {
		m := strings.ToLower(strings.TrimSpace(cfg.Mode))
		if m == "" || m == "auto" {
			if wantsVision(model) && hasImages {
				m = "image"
			} else {
				m = "ocr"
			}
		}
		rawMode = m
	}
	if rawMode != "image" && rawMode != "joint" && rawMode != "ocr" {
		rawMode = "ocr"
	}
	if (rawMode == "image" || rawMode == "joint") && hasImages && !wantsVision(model) {
		return nil, rawMode, 0, notice("当前模型未声明支持图片输入，请切换视觉模型，或把识别模式设为 ocr")
	}
	if !hasImages {
		rawMode = "ocr"
	}

	imageBudgetCount := maxContextImages
	imageBudgetBytes := maxContextImagesBytes
	if forcedMode == "ocr" {
		imageBudgetCount, imageBudgetBytes = 0, 0
	}
	if rawMode == "ocr" && forcedMode != "ocr" {
		// 自动/OCR 模式下不发送图片
		imageBudgetCount, imageBudgetBytes = 0, 0
	}

	msgs := make([]contentMessage, 0, userIdx+1)
	// 记录从原始消息到输出的映射，以便后续裁剪较早内容
	outMeta := make([]struct {
		Role  string
		Index int
	}, 0, userIdx+1)
	totalImages := 0
	for i := 0; i <= userIdx; i++ {
		m := &sess.Messages[i]
		if m.Role == "assistant" {
			v := m.ActiveVersion()
			if v == nil || strings.TrimSpace(v.Content) == "" {
				continue
			}
			msgs = append(msgs, contentMessage{Role: "assistant", Text: v.Content})
			outMeta = append(outMeta, struct {
				Role  string
				Index int
			}{"assistant", i})
			continue
		}
		// user message
		isCurrent := i == userIdx
		text, imgs, err := b.buildUserMessageContent(sess, m, rawMode, isCurrent, &imageBudgetCount, &imageBudgetBytes)
		if err != nil {
			return nil, rawMode, totalImages, err
		}
		totalImages += len(imgs)
		msgs = append(msgs, contentMessage{Role: "user", Text: text, Images: imgs})
		outMeta = append(outMeta, struct {
			Role  string
			Index int
		}{"user", i})
	}
	// 对较早历史做确定性裁剪：始终保留原始问题、最近 3 轮完整内容；不调用额外模型，不产生隐性费用。
	msgs = trimContextMessages(msgs, outMeta, maxHistoryChars)
	return msgs, rawMode, totalImages, nil
}

func (b *bridge) buildUserMessageContent(sess *Session, m *Message, mode string, isCurrent bool, budgetCount, budgetBytes *int) (string, []imageContent, error) {
	// 读取可用图片
	type loaded struct {
		img  SessionImage
		data []byte
	}
	loadedImgs := make([]loaded, 0, len(m.ImageIDs))
	skipped := 0
	if mode == "image" || mode == "joint" {
		for _, id := range m.ImageIDs {
			img, data, err := b.store.ReadImage(sess, id)
			if err != nil {
				skipped++
				continue
			}
			if *budgetCount <= 0 || *budgetBytes <= 0 || len(data) > *budgetBytes {
				skipped++
				continue
			}
			(*budgetCount)--
			(*budgetBytes) -= len(data)
			loadedImgs = append(loadedImgs, loaded{img: *img, data: data})
		}
	}
	imgs := make([]imageContent, 0, len(loadedImgs))
	for _, l := range loadedImgs {
		imgs = append(imgs, imageContent{Data: l.data, Mime: l.img.Mime})
	}
	ocr := strings.TrimSpace(m.OCR)
	typed := strings.TrimSpace(m.Text)
	supp := strings.TrimSpace(m.Supplemental)
	// 避免同一内容在 OCR 与 Text 中重复发送：扫描消息的 Text 可能为空；文本消息 OCR 为空。
	var sb strings.Builder
	if len(imgs) > 0 {
		fmt.Fprintf(&sb, "本次收到 %d 张原始扫描图片。请按扫描顺序完整阅读全部图片，把相邻图片视为同一题目区域的不同部分（可能有重叠，不要重复计题，也不要只看其中一张或只读中间一行）。请完整识别题干、选项、各小问及已知条件，特别注意分式、根号、上下标、特殊符号、表格、几何图形与辅助线、函数图像与坐标轴、物理受力图/电路图/运动示意图、化学结构式/反应方程式/实验装置图及题号对应关系。若某处确实模糊或被裁切，请指出位置并提示重新扫描，禁止编造条件。", len(imgs))
		if ocr != "" {
			sb.WriteString("\n\n以下原生 OCR 文本可能漏掉分式、上下标、图表或跨行条件，仅供参考；若与清晰可辨的原始图片冲突，一律以原始图片为准：\n")
			sb.WriteString(ocr)
		}
		if typed != "" && typed != ocr {
			sb.WriteString("\n\n用户输入的文字/补充内容：\n")
			sb.WriteString(typed)
		}
		if skipped > 0 {
			fmt.Fprintf(&sb, "\n\n（另有 %d 张图片因上下文图片数量或大小限制未重复上传；请基于已提供图片和 OCR 文本作答，并说明可能缺失的信息。）", skipped)
		}
	} else {
		if ocr != "" {
			sb.WriteString("以下是原生 OCR 文本。它可能漏掉分式、上下标、图表或跨行条件；若信息不足，请明确指出缺失并要求重新扫描，禁止猜测：\n")
			sb.WriteString(ocr)
			if skipped > 0 && mode != "ocr" {
				fmt.Fprintf(&sb, "\n\n（本题有 %d 张扫描图片因模型不支持视觉或上下文限制未上传。）", skipped)
			}
		}
		if typed != "" {
			if sb.Len() > 0 {
				sb.WriteString("\n\n")
			}
			sb.WriteString(typed)
		}
		if ocr == "" && typed == "" {
			if len(m.ImageIDs) > 0 {
				if mode == "image" || mode == "joint" {
					return "", nil, notice("扫描图片读取失败，请重新扫描或切换 OCR 模式")
				}
				return "", nil, notice("没有可用的题目文字；当前模型不支持图片输入，请选择声明支持视觉的模型或重新扫描")
			}
			return "", nil, notice("没有可发送的提问内容")
		}
	}
	if supp != "" {
		sb.WriteString("\n\n用户对本题的补充要求（优先于默认输出格式，务必遵循）：\n")
		sb.WriteString(supp)
	}
	if isCurrent {
		sb.WriteString("\n\n请直接完成本次请求。")
	}
	return sb.String(), imgs, nil
}

func trimContextMessages(msgs []contentMessage, meta []struct {
	Role  string
	Index int
}, budget int) []contentMessage {
	if len(msgs) == 0 {
		return msgs
	}
	total := 0
	for _, m := range msgs {
		total += len(m.Text)
	}
	if total <= budget {
		return msgs
	}
	out := append([]contentMessage(nil), msgs...)
	n := len(out)
	// 最近 6 条消息（约 3 轮）完整保留；第一条用户原始题目始终保留。
	recentStart := n - 6
	if recentStart < 1 {
		recentStart = 1
	}
	for i := 1; i < recentStart; i++ {
		if out[i].Role != "assistant" || len(out[i].Text) <= 500 {
			continue
		}
		r := []rune(out[i].Text)
		out[i].Text = string(r[:500]) + "\n…（较早回答已省略，完整原文保留在答疑记录中）"
		out[i].Images = nil
	}
	total = 0
	for _, m := range out {
		total += len(m.Text)
	}
	if total <= budget {
		return out
	}
	// 仍然超出：从最早的中间轮次开始丢弃较早的助手回答和追问，保留原始问题与最近轮次。
	drop := make([]bool, n)
	for i := 1; i < recentStart; i++ {
		if out[i].Role == "assistant" {
			drop[i] = true
		}
	}
	// 计算剩余
	rebuild := func() []contentMessage {
		res := make([]contentMessage, 0, n)
		for i := range out {
			if !drop[i] {
				res = append(res, out[i])
			}
		}
		return res
	}
	res := rebuild()
	total = 0
	for _, m := range res {
		total += len(m.Text)
	}
	if total <= budget {
		if len(res) < len(out) {
			res = append([]contentMessage{{Role: "user", Text: "（较早的部分对话轮次因上下文长度限制已省略，原始题目与最近轮次保留。）"}}, res...)
		}
		return res
	}
	for i := 1; i < recentStart && total > budget; i++ {
		if drop[i] || i == 0 {
			continue
		}
		// 跳过原始第一条用户消息
		if i == 0 {
			continue
		}
		total -= len(out[i].Text)
		drop[i] = true
	}
	res = rebuild()
	if len(res) < len(out) {
		res = append([]contentMessage{{Role: "user", Text: "（较早的部分对话轮次因上下文长度限制已省略，原始题目与最近轮次保留。）"}}, res...)
	}
	return res
}

// base64DecodeString 封装标准 base64 解码，兼容换行。
func base64DecodeString(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	return base64.StdEncoding.DecodeString(s)
}

var _ = json.Valid
var _ = os.ErrNotExist
