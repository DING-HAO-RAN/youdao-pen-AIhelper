package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	readingMaxTextRunes     = 12000
	readingMaxQuestionRunes = 2000
)

// ---------------------------------------------------------------------------
// OCR / text helpers
// ---------------------------------------------------------------------------

var (
	reHyphenBreak    = regexp.MustCompile(`([A-Za-z])[-‐‑\x{2010}]\s*\n\s*([a-z])`)
	reLatinDigitWord = regexp.MustCompile(`[A-Za-z]*[0|1][A-Za-z]+|[A-Za-z]+[0|1][A-Za-z]*`)
	reSpaces         = regexp.MustCompile(`[ \t\f\v]+`)
)

// preprocessReadingText performs conservative local cleanup only. Ambiguous
// OCR confusions are reported for user confirmation instead of guessed.
func preprocessReadingText(raw string) (string, []string) {
	warnings := []string{}
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = strings.ReplaceAll(s, "\u3000", " ")
	s = strings.TrimSpace(s)
	if s == "" {
		return "", []string{"文本为空"}
	}
	s = reHyphenBreak.ReplaceAllString(s, "$1$2")
	lines := strings.Split(s, "\n")
	var b strings.Builder
	prevNonEmpty := false
	blankRun := 0
	for _, line := range lines {
		line = strings.TrimSpace(reSpaces.ReplaceAllString(line, " "))
		if line == "" {
			blankRun++
			continue
		}
		if prevNonEmpty {
			if blankRun > 0 {
				b.WriteString("\n\n")
			} else {
				lastRune := []rune(b.String())[len([]rune(b.String()))-1]
				firstRune := []rune(line)[0]
				if !(isCJK(lastRune) && isCJK(firstRune)) {
					b.WriteByte(' ')
				}
			}
		}
		b.WriteString(line)
		prevNonEmpty = true
		blankRun = 0
	}
	clean := strings.TrimSpace(b.String())
	if clean != strings.TrimSpace(raw) {
		warnings = append(warnings, "已整理换行、多余空格或跨行断词；原始文本另存")
	}
	if m := reLatinDigitWord.FindAllString(clean, 4); len(m) > 0 {
		warnings = append(warnings, "疑似 OCR 混淆，请确认："+strings.Join(m, "、"))
	}
	if strings.Contains(clean, "|") {
		warnings = append(warnings, "文本含有竖线 |，可能是 OCR 把字母 l/I 或数字识别错误，请人工确认")
	}
	return clean, warnings
}

func isCJK(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3040 && r <= 0x30FF) || (r >= 0xAC00 && r <= 0xD7AF)
}

func normalizeInlineKey(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// ---------------------------------------------------------------------------
// Job state
// ---------------------------------------------------------------------------

type readingJob struct {
	mu sync.Mutex
	mergedRaw string

	ID         string `json:"id"`
	Kind       string `json:"kind"` // translate | grammar | auto | followup
	RecordID   string `json:"record_id"`
	ArticleID  string `json:"article_id,omitempty"`
	Depth      string `json:"depth,omitempty"`
	Mode       string `json:"mode,omitempty"`
	Strategy   string `json:"strategy,omitempty"`
	FollowupID string `json:"followup_id,omitempty"`
	Force      bool   `json:"force,omitempty"`

	Status string `json:"status"` // queued | running | done | partial | error | cancelled | interrupted
	Phase  string `json:"phase,omitempty"`
	Error  string `json:"error,omitempty"`

	Translation         string             `json:"translation,omitempty"`
	GrammarRaw          string             `json:"grammar_raw,omitempty"`
	GrammarStructured   *GrammarStructured `json:"grammar_structured,omitempty"`
	GrammarCached       bool               `json:"grammar_cached,omitempty"`
	Content             string             `json:"content,omitempty"`
	TranslateStatus     string             `json:"translate_status,omitempty"`
	GrammarStatus       string             `json:"grammar_status,omitempty"`
	AnswerStatus        string             `json:"answer_status,omitempty"`
	TranslationError    string             `json:"translation_error,omitempty"`
	GrammarError        string             `json:"grammar_error,omitempty"`
	TranslationModel    *ModelRef          `json:"translation_model,omitempty"`
	GrammarModel        *ModelRef          `json:"grammar_model,omitempty"`
	TranslationFallback bool               `json:"translation_fallback,omitempty"`
	GrammarFallback     bool               `json:"grammar_fallback,omitempty"`

	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`

	cancel context.CancelFunc
}

type readingJobView struct {
	readingJob
	cancel context.CancelFunc `json:"-"`
}

func (j *readingJob) view() readingJobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := readingJobView{readingJob: *j}
	v.cancel = nil
	return v
}

func (j *readingJob) appendTranslation(delta string) {
	if delta == "" {
		return
	}
	j.mu.Lock()
	j.Translation += delta
	j.TranslateStatus = "running"
	j.UpdatedAt = time.Now().UTC()
	j.mu.Unlock()
}

func (j *readingJob) appendGrammar(delta string) {
	if delta == "" {
		return
	}
	j.mu.Lock()
	j.GrammarRaw += delta
	j.GrammarStatus = "running"
	j.UpdatedAt = time.Now().UTC()
	j.mu.Unlock()
}

func (j *readingJob) appendContent(delta string) {
	if delta == "" {
		return
	}
	j.mu.Lock()
	j.Content += delta
	j.AnswerStatus = "running"
	j.UpdatedAt = time.Now().UTC()
	j.mu.Unlock()
}

func (j *readingJob) setPhase(phase string) {
	j.mu.Lock()
	if !j.isTerminalLocked() {
		j.Phase = phase
		j.Status = "running"
		j.UpdatedAt = time.Now().UTC()
	}
	j.mu.Unlock()
}

func (j *readingJob) finish(status, errMsg string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Status = status
	j.Error = errMsg
	j.Phase = "done"
	now := time.Now().UTC()
	j.UpdatedAt = now
	j.FinishedAt = &now
}

func (j *readingJob) isTerminalLocked() bool {
	switch j.Status {
	case "done", "partial", "error", "cancelled", "interrupted":
		return true
	}
	return false
}

func (s *readingService) newJob(kind, recordID, articleID, depth, mode, strategy, followupID string, force bool) *readingJob {
	now := time.Now().UTC()
	return &readingJob{
		ID: s.nextID("rjob"), Kind: kind, RecordID: recordID, ArticleID: articleID, Depth: depth,
		Mode: mode, Strategy: strategy, FollowupID: followupID, Force: force,
		Status: "queued", Phase: "queued", CreatedAt: now, UpdatedAt: now,
	}
}

func (s *readingService) startJob(j *readingJob, runner func(context.Context, *readingJob)) {
	s.mu.Lock()
	s.jobs[j.ID] = j
	if len(s.jobs) > 80 {
		type kv struct {
			id string
			t  time.Time
		}
		list := []kv{}
		for id, jj := range s.jobs {
			jj.mu.Lock()
			if jj.isTerminalLocked() {
				list = append(list, kv{id, jj.UpdatedAt})
			}
			jj.mu.Unlock()
		}
		for i := 1; i < len(list); i++ {
			for k := i; k > 0 && list[k].t.Before(list[k-1].t); k-- {
				list[k], list[k-1] = list[k-1], list[k]
			}
		}
		for len(s.jobs) > 60 && len(list) > 0 {
			delete(s.jobs, list[0].id)
			list = list[1:]
		}
	}
	timeout := s.cfg.Settings.TotalTimeoutSec
	if timeout <= 0 {
		timeout = 150
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	j.mu.Lock()
	j.cancel = cancel
	j.Status = "running"
	j.UpdatedAt = time.Now().UTC()
	j.mu.Unlock()
	go func() {
		defer cancel()
		runner(ctx, j)
	}()
}

func (s *readingService) getJob(id string) (readingJobView, bool) {
	s.mu.Lock()
	j, ok := s.jobs[id]
	s.mu.Unlock()
	if !ok {
		return readingJobView{}, false
	}
	return j.view(), true
}

func (s *readingService) cancelJob(id string) bool {
	s.mu.Lock()
	j, ok := s.jobs[id]
	s.mu.Unlock()
	if !ok {
		return false
	}
	j.mu.Lock()
	cancel := j.cancel
	j.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return true
}

// ---------------------------------------------------------------------------
// Context and prompt helpers
// ---------------------------------------------------------------------------

func (s *readingService) buildContextForRecordLocked(rec *ReadingRecord) ([]ContextSnippet, []string) {
	limit := s.cfg.Settings.ContextLength
	if limit <= 0 {
		limit = 2
	}
	budgetChars := s.cfg.Settings.ContextTokenBudget * 2
	if budgetChars < 400 {
		budgetChars = 2400
	}
	type item struct{ rec ReadingRecord }
	items := []item{}
	idx := s.findRecordLocked(rec.ID)
	if idx >= 0 {
		for i := idx - 1; i >= 0 && len(items) < limit; i-- {
			prev := s.records[i]
			if prev.ArticleID != rec.ArticleID || strings.TrimSpace(prev.Translation) == "" || strings.TrimSpace(prev.CurrentText()) == "" {
				continue
			}
			items = append(items, item{rec: prev})
		}
	}
	total := 0
	out := []ContextSnippet{}
	ids := []string{}
	for i := len(items) - 1; i >= 0; i-- { // restore chronological order
		p := items[i].rec
		raw, tr := p.CurrentText(), p.Translation
		if len(tr) > 1800 {
			tr = tr[:1800] + "…"
		}
		if len(raw) > 1200 {
			raw = raw[:1200] + "…"
		}
		cost := len(raw) + len(tr)
		if total+cost > budgetChars && len(out) > 0 {
			continue
		}
		total += cost
		out = append(out, ContextSnippet{Raw: raw, Translation: tr})
		ids = append(ids, p.ID)
	}
	return out, ids
}

func (s *readingService) effectivePromptLocked(id string) string {
	if v := strings.TrimSpace(s.prompts[id]); v != "" {
		return v
	}
	return readingPromptDefaults()[id]
}

func (s *readingService) effectivePrompt(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.effectivePromptLocked(id)
}

func isReadingPromptID(id string) bool {
	if id == "translate" || id == "followup" || id == "merged" || id == "ocr_fix" {
		return true
	}
	return id == "grammar_concise" || id == "grammar_detailed" || id == "grammar_gaokao"
}

// ---------------------------------------------------------------------------
// Unified upstream call and bounded failover
// ---------------------------------------------------------------------------

type callAttemptView struct {
	Attempt     int    `json:"attempt"`
	ChannelID   string `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	ModelID     string `json:"model_id"`
	ModelName   string `json:"model_name"`
	Status      string `json:"status"` // ok | error | cancelled
	Error       string `json:"error,omitempty"`
	DurationMS  int64  `json:"duration_ms,omitempty"`
}

type modelCallResult struct {
	Text         string
	Model        *ModelRef
	FallbackUsed bool
	Attempts     []callAttemptView
	Err          error
	Cancelled    bool
	TimedOut     bool
}

func (r modelCallResult) errorText() string {
	if r.Err != nil {
		return r.Err.Error()
	}
	return ""
}

func isTerminalContextError(ctx context.Context) (cancelled, timedOut bool) {
	if ctx.Err() == nil {
		return false, false
	}
	if ctx.Err() == context.DeadlineExceeded {
		return false, true
	}
	return true, false
}

func retryableStatus(code int) bool {
	switch code {
	case 408, 425, 429, 500, 502, 503, 504, 520, 521, 522, 523, 524, 529:
		return true
	}
	return false
}

func (s *readingService) taskCandidatesLocked(task string) (ReadingTaskBinding, []string, ReadingSettings) {
	b := s.cfg.Tasks[task]
	settings := s.cfg.Settings
	raw := []string{}
	if strings.TrimSpace(b.Primary) != "" {
		raw = append(raw, b.Primary)
	}
	if settings.FallbackEnabled {
		raw = append(raw, b.Fallbacks...)
	}
	if len(raw) == 0 {
		// An empty primary is not auto-filled here: the user must choose a model.
		raw = s.cfg.availablePeerIDs()
	}
	out := []string{}
	seen := map[string]bool{}
	for _, id := range raw {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if _, ok := s.cfg.findEnabledPeer(id); ok {
			out = append(out, id)
		}
	}
	return b, out, settings
}

func (s *readingService) readingCall(ctx context.Context, task, recordID, systemPrompt, userPrompt string, onDelta func(string)) modelCallResult {
	res := modelCallResult{}
	s.mu.Lock()
	binding, candidateIDs, settings := s.taskCandidatesLocked(task)
	cfgCopy := *s.cfg
	s.mu.Unlock()
	if len(candidateIDs) == 0 {
		res.Err = fmt.Errorf("任务「%s」没有可用模型，请在设置中启用渠道并选择模型", readingTaskLabels[task])
		return res
	}
	primaryID := strings.TrimSpace(binding.Primary)
	if primaryID == "" {
		primaryID = candidateIDs[0]
	}
	maxAttempts := 1 + binding.MaxRetries
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	if maxAttempts > 4 {
		maxAttempts = 4
	}
	feature := "read_" + task
	var lastErr error
	// Each loop iteration is one upstream request. Attempts are bounded; at most
	// one fallback channel is attempted when the first fails before emitting text.
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			wait := time.Duration(250<<uint(minInt(attempt-1, 2))) * time.Millisecond
			select {
			case <-ctx.Done():
				if cancelled, timedOut := isTerminalContextError(ctx); cancelled || timedOut {
					res.Cancelled, res.TimedOut = cancelled, timedOut
					if timedOut {
						res.Err = fmt.Errorf("总请求超时，已保留已得内容")
					} else {
						res.Err = fmt.Errorf("已取消生成")
					}
					return res
				}
			case <-time.After(wait):
			}
		}
		if cancelled, timedOut := isTerminalContextError(ctx); cancelled || timedOut {
			res.Cancelled, res.TimedOut = cancelled, timedOut
			if timedOut {
				res.Err = fmt.Errorf("总请求超时，已保留已得内容")
			} else {
				res.Err = fmt.Errorf("已取消生成")
			}
			return res
		}
		candID := candidateIDs[minInt(attempt, len(candidateIDs)-1)]
		sel, ok := cfgCopy.findEnabledPeer(candID)
		if !ok {
			lastErr = fmt.Errorf("模型不可用：%s", candID)
			continue
		}
		attemptView := callAttemptView{Attempt: attempt + 1, ChannelID: sel.Provider.ID, ChannelName: sel.Provider.Name, ModelID: sel.Model.ID, ModelName: sel.Model.Name}
		// Clone per-call configuration and bridge value. Token caps and streaming
		// mode can then differ per task without any shared mutable state.
		callBridge := *s.b
		callCfg := *s.b.cfg
		if binding.MaxTokens > 0 {
			callCfg.MaxTokens = binding.MaxTokens
		}
		callCfg.DisableStream = !settings.Stream
		callBridge.cfg = &callCfg
		msgs := []contentMessage{{Role: "system", Text: systemPrompt}, {Role: "user", Text: userPrompt}}
		timeout := time.Duration(binding.TimeoutSec) * time.Second
		if timeout <= 0 {
			timeout = 60 * time.Second
		}
		attemptCtx, cancelAttempt := context.WithTimeout(ctx, timeout)
		req, err := callBridge.buildUpstreamRequest(attemptCtx, sel, msgs, "")
		if err != nil {
			cancelAttempt()
			attemptView.Status = "error"
			attemptView.Error = err.Error()
			res.Attempts = append(res.Attempts, attemptView)
			lastErr = err
			// Configuration / protocol construction errors are not retryable.
			break
		}
		started := time.Now()
		rec := UsageRecord{
			SourceID: sel.Provider.ID, SourceName: sel.Provider.Name, BaseURL: sel.Provider.BaseURL,
			Protocol: protoOf(sel.Provider), ModelID: sel.Model.ID, ModelName: sel.Model.Name,
			Feature: feature, SessionID: recordID, Context: "reading", Task: task, Attempt: attempt + 1,
		}
		reqID, uerr := s.b.usage.BeginRequest(rec)
		if uerr != nil {
			s.logReading("用量登记失败: %v", uerr)
		}
		rec.ReqID = reqID
		resp, err := callBridge.client.Do(req)
		if err != nil {
			cancelAttempt()
			attemptView.Status = "error"
			attemptView.Error = friendlyError(err)
			attemptView.DurationMS = time.Since(started).Milliseconds()
			rec.Status, rec.UsageStatus, rec.Error = "error", UsageUnknown, attemptView.Error
			rec.DurationMS = attemptView.DurationMS
			s.b.usage.FinalizeRequest(rec)
			res.Attempts = append(res.Attempts, attemptView)
			lastErr = fmt.Errorf("%s", attemptView.Error)
			if cancelled, timedOut := isTerminalContextError(ctx); cancelled || timedOut {
				res.Cancelled, res.TimedOut = cancelled, timedOut
				if timedOut {
					res.Err = fmt.Errorf("总请求超时，已保留已得内容")
				} else {
					res.Err = fmt.Errorf("已取消生成")
				}
				return res
			}
			// A per-attempt timeout or network error before any text is retryable.
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			cancelAttempt()
			detail := providerErrorDetail(body)
			if strings.TrimSpace(detail) == "" {
				detail = resp.Status
			}
			attemptView.Status = "error"
			attemptView.Error = fmt.Sprintf("HTTP %d：%s", resp.StatusCode, detail)
			attemptView.DurationMS = time.Since(started).Milliseconds()
			rec.Status, rec.UsageStatus, rec.Error = "error", UsageUnknown, attemptView.Error
			rec.DurationMS = attemptView.DurationMS
			s.b.usage.FinalizeRequest(rec)
			res.Attempts = append(res.Attempts, attemptView)
			lastErr = fmt.Errorf("%s", attemptView.Error)
			if cancelled, timedOut := isTerminalContextError(ctx); cancelled || timedOut {
				res.Cancelled, res.TimedOut = cancelled, timedOut
				if timedOut {
					res.Err = fmt.Errorf("总请求超时，已保留已得内容")
				} else {
					res.Err = fmt.Errorf("已取消生成")
				}
				return res
			}
			if resp.StatusCode == 401 || resp.StatusCode == 403 {
				res.Err = fmt.Errorf("鉴权失败（HTTP %d）：请检查渠道 API Key 与权限，不会自动重试", resp.StatusCode)
				return res
			}
			if !retryableStatus(resp.StatusCode) {
				res.Err = fmt.Errorf("%s", attemptView.Error)
				return res
			}
			continue
		}
		var buf strings.Builder
		var firstAt time.Time
		outcome, consumeErr := callBridge.consumeUpstream(resp, sel, func(chunk string) error {
			if chunk == "" {
				return nil
			}
			if firstAt.IsZero() {
				firstAt = time.Now()
			}
			buf.WriteString(chunk)
			if onDelta != nil {
				onDelta(chunk)
			}
			return nil
		})
		resp.Body.Close()
		cancelAttempt()
		elapsed := time.Since(started).Milliseconds()
		rec.DurationMS = elapsed
		if !firstAt.IsZero() {
			rec.FirstTokenMS = firstAt.Sub(started).Milliseconds()
		}
		finalText := buf.String()
		if consumeErr != nil {
			if ctx.Err() != nil {
				cancelled, timedOut := isTerminalContextError(ctx)
				rec.Status = "cancelled"
				if timedOut {
					rec.Status = "error"
				}
				rec.Error = "请求中断，保留已得内容"
				rec.UsageStatus = UsageUnknown
				BuildRecordUsage(&rec, outcome.Usage, systemPrompt+"\n"+userPrompt, finalText, false)
				s.b.usage.FinalizeRequest(rec)
				attemptView.Status = "error"
				attemptView.Error = friendlyError(consumeErr)
				attemptView.DurationMS = elapsed
				res.Attempts = append(res.Attempts, attemptView)
				res.Text = finalText
				res.Cancelled, res.TimedOut = cancelled, timedOut
				if timedOut {
					res.Err = fmt.Errorf("总请求超时，已保留已得内容")
				} else {
					res.Err = fmt.Errorf("已取消生成，已保留已得内容")
				}
				return res
			}
			rec.Status, rec.Error = "error", friendlyError(consumeErr)
			if finalText != "" {
				rec.Status = "ok"
				rec.Error = "stream ended early"
			}
			BuildRecordUsage(&rec, outcome.Usage, systemPrompt+"\n"+userPrompt, finalText, false)
			s.b.usage.FinalizeRequest(rec)
			attemptView.Status = "error"
			attemptView.Error = friendlyError(consumeErr)
			attemptView.DurationMS = elapsed
			res.Attempts = append(res.Attempts, attemptView)
			if finalText != "" {
				// Never mix a second model's output into a partial stream.
				res.Text = finalText
				res.Model = &ModelRef{ChannelID: sel.Provider.ID, ChannelName: sel.Provider.Name, ModelID: sel.Model.ID, ModelName: sel.Model.Name}
				res.FallbackUsed = candID != primaryID
				res.Err = fmt.Errorf("连接提前结束，已保留已生成的内容")
				return res
			}
			lastErr = fmt.Errorf("%s", friendlyError(consumeErr))
			continue
		}
		if strings.TrimSpace(finalText) == "" {
			rec.Status, rec.UsageStatus, rec.Error = "error", UsageUnknown, "empty response"
			s.b.usage.FinalizeRequest(rec)
			attemptView.Status = "error"
			attemptView.Error = "模型返回空内容"
			attemptView.DurationMS = elapsed
			res.Attempts = append(res.Attempts, attemptView)
			lastErr = fmt.Errorf("模型返回空内容")
			continue
		}
		if !outcome.Done {
			// Some gateways close an SSE connection without a finish reason or
			// [DONE]. Keep what arrived for the user, surface it as partial,
			// and never append a second model's text to this attempt.
			rec.Status = "error"
			rec.Error = "stream ended early"
			BuildRecordUsage(&rec, outcome.Usage, systemPrompt+"\n"+userPrompt, finalText, false)
			if rec.UsageStatus == UsageUnknown {
				rec.UsageStatus = UsageEstimated
			}
			s.b.usage.FinalizeRequest(rec)
			attemptView.Status = "error"
			attemptView.Error = "连接提前结束，输出不完整"
			attemptView.DurationMS = elapsed
			res.Attempts = append(res.Attempts, attemptView)
			res.Text = finalText
			res.Model = &ModelRef{ChannelID: sel.Provider.ID, ChannelName: sel.Provider.Name, ModelID: sel.Model.ID, ModelName: sel.Model.Name}
			res.FallbackUsed = candID != primaryID
			if outcome.Truncated {
				res.Err = fmt.Errorf("回答可能达到输出上限，内容可能不完整")
			} else {
				res.Err = fmt.Errorf("连接提前结束，回答可能不完整，已保留已生成内容")
			}
			return res
		}
		rec.Status = "ok"
		rec.Error = ""
		BuildRecordUsage(&rec, outcome.Usage, systemPrompt+"\n"+userPrompt, finalText, false)
		if rec.UsageStatus == UsageUnknown {
			rec.UsageStatus = UsageEstimated
		}
		s.b.usage.FinalizeRequest(rec)
		attemptView.Status = "ok"
		if outcome.Truncated {
			attemptView.Status = "error"
			attemptView.Error = "可能达到输出上限，内容被截断"
		}
		attemptView.DurationMS = elapsed
		res.Attempts = append(res.Attempts, attemptView)
		res.Text = finalText
		res.Model = &ModelRef{ChannelID: sel.Provider.ID, ChannelName: sel.Provider.Name, ModelID: sel.Model.ID, ModelName: sel.Model.Name}
		res.FallbackUsed = candID != primaryID
		if outcome.Truncated {
			res.Err = fmt.Errorf("回答可能达到输出上限，内容可能不完整")
		}
		return res
	}
	if res.Err == nil {
		if lastErr != nil {
			res.Err = fmt.Errorf("%s", lastErr.Error())
		} else {
			res.Err = fmt.Errorf("模型调用失败，请检查渠道配置后重试")
		}
	}
	return res
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
