package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

func copyModelRef(m *ModelRef) *ModelRef {
	if m == nil {
		return nil
	}
	x := *m
	return &x
}

func (s *readingService) contextSnippetsForRecordLocked(rec *ReadingRecord) []ContextSnippet {
	if !rec.ContextEnabled || len(rec.ContextUsedIDs) == 0 {
		return nil
	}
	want := map[string]bool{}
	for _, id := range rec.ContextUsedIDs {
		want[id] = true
	}
	out := []ContextSnippet{}
	for _, r := range s.records {
		if want[r.ID] && r.ID != rec.ID {
			out = append(out, ContextSnippet{Raw: r.CurrentText(), Translation: r.Translation})
		}
	}
	return out
}

func (s *readingService) grammarCacheKeyLocked(task string, rec *ReadingRecord) string {
	binding := s.cfg.Tasks[task]
	payload := struct {
		Text          string `json:"text"`
		SourceLang    string `json:"source_lang"`
		TargetLang    string `json:"target_lang"`
		Style         string `json:"style"`
		Task          string `json:"task"`
		Depth         string `json:"depth"`
		PromptVersion string `json:"prompt_version"`
		ModelBinding  string `json:"model_binding"`
		Translation   string `json:"translation"`
		ContextIDs    string `json:"context_ids"`
	}{
		Text: normalizeInlineKey(rec.CurrentText()), SourceLang: rec.SourceLang, TargetLang: rec.TargetLang,
		Style: rec.Style, Task: task, Depth: rec.Depth, PromptVersion: promptHash(s.effectivePromptLocked(task)),
		ModelBinding: binding.Primary, Translation: rec.Translation, ContextIDs: strings.Join(rec.ContextUsedIDs, ","),
	}
	raw, _ := json.Marshal(payload)
	return sha256Hex(string(raw))
}

func jobStatusForCall(res modelCallResult, text string) (string, string) {
	if res.Cancelled {
		return "cancelled", firstNonEmpty(res.errorText(), "已取消生成")
	}
	if res.TimedOut {
		return "error", firstNonEmpty(res.errorText(), "请求超时")
	}
	if res.Err != nil {
		return "error", res.Err.Error()
	}
	if strings.TrimSpace(text) == "" {
		return "error", "模型没有返回有效内容，请重试"
	}
	return "done", ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (s *readingService) startGeneration(recID, modeOpt, strategyOpt, depthOpt string, force bool) (*readingJob, error) {
	rec, ok := s.getRecordCopy(recID)
	if !ok {
		return nil, fmt.Errorf("阅读记录不存在")
	}
	s.mu.Lock()
	settings := s.cfg.Settings
	s.mu.Unlock()
	mode := strings.TrimSpace(modeOpt)
	if mode == "" {
		mode = rec.Mode
	}
	if mode == "" {
		mode = settings.WorkMode
	}
	if mode != "pure" && mode != "on_demand" && mode != "auto" {
		return nil, fmt.Errorf("未知工作模式：%s", mode)
	}
	depth := strings.TrimSpace(depthOpt)
	if depth != "concise" && depth != "detailed" && depth != "gaokao" {
		depth = rec.Depth
	}
	if depth != "concise" && depth != "detailed" && depth != "gaokao" {
		depth = settings.Depth
	}
	if depth != "concise" && depth != "detailed" && depth != "gaokao" {
		depth = "detailed"
	}
	strategy := strings.TrimSpace(strategyOpt)
	if mode != "auto" {
		strategy = ""
	} else {
		if strategy != "parallel" && strategy != "serial" && strategy != "merged" {
			strategy = rec.AutoStrategy
		}
		if strategy != "parallel" && strategy != "serial" && strategy != "merged" {
			strategy = settings.AutoStrategy
		}
		if strategy != "parallel" && strategy != "serial" && strategy != "merged" {
			strategy = "parallel"
		}
	}
	current := rec.CurrentText()
	textChanged := strings.TrimSpace(rec.SubmittedText) != "" && normalizeInlineKey(rec.SubmittedText) != normalizeInlineKey(current)
	depthChanged := rec.Depth != "" && rec.Depth != depth
	_, ok = s.updateRecord(recID, func(r *ReadingRecord) {
		r.Mode = mode
		r.Depth = depth
		r.AutoStrategy = strategy
		r.SubmittedText = current
		r.TranslationStatus = "queued"
		r.TranslationError = ""
		if textChanged || depthChanged {
			r.Grammar = nil
			r.GrammarStatus = ""
			r.GrammarError = ""
		}
		if mode == "auto" {
			r.GrammarStatus = "queued"
			r.GrammarError = ""
		}
	}, false)
	if !ok {
		return nil, fmt.Errorf("阅读记录不存在")
	}
	kind := "translate"
	if mode == "auto" {
		kind = "auto"
	}
	j := s.newJob(kind, recID, rec.ArticleID, depth, mode, strategy, "", force)
	j.TranslateStatus = "pending"
	if mode == "auto" {
		j.GrammarStatus = "pending"
	}
	if mode == "auto" {
		s.startJob(j, func(ctx context.Context, job *readingJob) { s.runAutoJob(ctx, job) })
	} else {
		s.startJob(j, func(ctx context.Context, job *readingJob) { s.runTranslateJob(ctx, job) })
	}
	return j, nil
}

func (s *readingService) startGrammar(recID, depthOpt string, force bool) (*readingJob, error) {
	rec, ok := s.getRecordCopy(recID)
	if !ok {
		return nil, fmt.Errorf("阅读记录不存在")
	}
	s.mu.Lock()
	settings := s.cfg.Settings
	s.mu.Unlock()
	depth := strings.TrimSpace(depthOpt)
	if depth != "concise" && depth != "detailed" && depth != "gaokao" {
		depth = rec.Depth
	}
	if depth != "concise" && depth != "detailed" && depth != "gaokao" {
		depth = settings.Depth
	}
	if depth != "concise" && depth != "detailed" && depth != "gaokao" {
		depth = "detailed"
	}
	j := s.newJob("grammar", recID, rec.ArticleID, depth, rec.Mode, "", "", force)
	j.GrammarStatus = "pending"
	s.startJob(j, func(ctx context.Context, job *readingJob) { s.runGrammarJob(ctx, job) })
	return j, nil
}

func (s *readingService) startFollowup(recID, question string) (*readingJob, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, fmt.Errorf("请输入要追问的问题")
	}
	if len([]rune(question)) > readingMaxQuestionRunes {
		return nil, fmt.Errorf("问题过长，请控制在 %d 字以内", readingMaxQuestionRunes)
	}
	rec, ok := s.getRecordCopy(recID)
	if !ok {
		return nil, fmt.Errorf("阅读记录不存在")
	}
	now := time.Now().UTC()
	fid := s.nextID("qa")
	_, ok = s.updateRecord(recID, func(r *ReadingRecord) {
		r.Followups = append(r.Followups, ReadingFollowup{ID: fid, Question: question, Status: "queued", CreatedAt: now, UpdatedAt: now})
	}, false)
	if !ok {
		return nil, fmt.Errorf("阅读记录不存在")
	}
	j := s.newJob("followup", recID, rec.ArticleID, rec.Depth, rec.Mode, "", fid, false)
	j.AnswerStatus = "pending"
	s.startJob(j, func(ctx context.Context, job *readingJob) { s.runFollowupJob(ctx, job) })
	return j, nil
}

func (s *readingService) runTranslateJob(ctx context.Context, j *readingJob) {
	j.setPhase("translating")
	s.executeTranslation(ctx, j, j.RecordID)
	j.mu.Lock()
	status, errMsg := j.TranslateStatus, j.TranslationError
	j.mu.Unlock()
	switch status {
	case "done":
		j.finish("done", "")
	case "cancelled":
		j.finish("cancelled", firstNonEmpty(errMsg, "已取消生成，已保留已有译文"))
	default:
		j.finish("error", firstNonEmpty(errMsg, "翻译失败，请重试"))
	}
}

func (s *readingService) runGrammarJob(ctx context.Context, j *readingJob) {
	j.setPhase("analyzing")
	s.executeGrammar(ctx, j, j.RecordID, j.Depth, j.Force)
	j.mu.Lock()
	status, errMsg := j.GrammarStatus, j.GrammarError
	j.mu.Unlock()
	switch status {
	case "done":
		j.finish("done", "")
	case "cancelled":
		j.finish("cancelled", firstNonEmpty(errMsg, "已取消语法分析，已保留译文"))
	default:
		j.finish("error", firstNonEmpty(errMsg, "语法分析失败，请重试"))
	}
}

func (s *readingService) executeTranslation(ctx context.Context, j *readingJob, recID string) {
	s.mu.Lock()
	ri := s.findRecordLocked(recID)
	if ri < 0 {
		s.mu.Unlock()
		j.mu.Lock()
		j.TranslateStatus, j.TranslationError = "error", "阅读记录不存在"
		j.mu.Unlock()
		return
	}
	rec := cloneReadingRecord(s.records[ri])
	settings := s.cfg.Settings
	var snippets []ContextSnippet
	var ctxIDs []string
	if settings.ContextEnabled {
		snippets, ctxIDs = s.buildContextForRecordLocked(&rec)
	}
	systemPrompt := s.effectivePromptLocked("translate")
	s.mu.Unlock()

	_, ok := s.updateRecord(recID, func(r *ReadingRecord) {
		r.TranslationStatus = "generating"
		r.TranslationError = ""
		r.SubmittedText = rec.CurrentText()
		r.ContextEnabled = settings.ContextEnabled
		r.ContextUsedIDs = ctxIDs
		r.ContextCount = len(snippets)
	}, false)
	if !ok {
		j.mu.Lock()
		j.TranslateStatus, j.TranslationError = "error", "阅读记录不存在"
		j.mu.Unlock()
		return
	}
	j.mu.Lock()
	j.TranslateStatus = "running"
	j.UpdatedAt = time.Now().UTC()
	j.mu.Unlock()
	userPrompt := buildTranslateUserRequest(rec.CurrentText(), rec.SourceLang, rec.TargetLang, rec.Style, snippets)
	res := s.readingCall(ctx, "translate", recID, systemPrompt, userPrompt, func(delta string) { j.appendTranslation(delta) })
	s.commitTranslation(recID, j, res)
}

func (s *readingService) commitTranslation(recID string, j *readingJob, res modelCallResult) {
	text := res.Text
	if text == "" && j != nil {
		j.mu.Lock()
		text = j.Translation
		j.mu.Unlock()
	}
	status, errMsg := jobStatusForCall(res, text)
	preserveOld := text == "" && status != "done"
	_, _ = s.updateRecord(recID, func(r *ReadingRecord) {
		if !preserveOld {
			r.Translation = text
			if res.Model != nil {
				r.TranslationModel = copyModelRef(res.Model)
				r.TranslationFallback = res.FallbackUsed
			}
		}
		r.TranslationStatus = status
		r.TranslationError = errMsg
		if preserveOld {
			if r.Translation != "" {
				r.TranslationError = "本次生成失败，保留上次译文：" + errMsg
			}
		}
	}, true)
	if j != nil {
		j.mu.Lock()
		if text != "" {
			j.Translation = text
		}
		j.TranslateStatus = status
		j.TranslationError = errMsg
		if res.Model != nil {
			j.TranslationModel = copyModelRef(res.Model)
			j.TranslationFallback = res.FallbackUsed
		}
		j.UpdatedAt = time.Now().UTC()
		j.mu.Unlock()
	}
}

func (s *readingService) commitGrammar(recID string, j *readingJob, depth, task string, cacheKey string, useCache bool, res modelCallResult) {
	raw := res.Text
	if raw == "" && j != nil {
		j.mu.Lock()
		raw = j.GrammarRaw
		j.mu.Unlock()
	}
	status, errMsg := jobStatusForCall(res, raw)
	// Empty diagnostics from a protocol-level error must not erase an earlier
	// completed grammar analysis; the translation is never touched here.
	structured := parseGrammarStructured(raw)
	now := time.Now().UTC()
	var modelRef *ModelRef
	if res.Model != nil {
		modelRef = copyModelRef(res.Model)
	}
	var saved GrammarResult
	_, _ = s.updateRecord(recID, func(r *ReadingRecord) {
		if raw != "" || status == "done" {
			entry := GrammarResult{Raw: raw, Structured: structured, GeneratedAt: now, Partial: status != "done", Error: errMsg}
			if modelRef != nil {
				entry.ModelID, entry.ModelName, entry.ChannelName = modelRef.ModelID, modelRef.ModelName, modelRef.ChannelName
			}
			r.Grammar = &entry
			r.Depth = depth
			if modelRef != nil {
				r.GrammarFallback = res.FallbackUsed
			}
		}
		r.GrammarStatus = status
		r.GrammarError = errMsg
		if raw != "" || status == "done" {
			saved = GrammarResult{Raw: raw, Structured: structured, GeneratedAt: now, Partial: status != "done", Error: errMsg}
			if modelRef != nil {
				saved.ModelID, saved.ModelName, saved.ChannelName = modelRef.ModelID, modelRef.ModelName, modelRef.ChannelName
			}
		}
	}, true)
	if status == "done" && useCache && raw != "" && cacheKey != "" {
		entry := GrammarCacheEntry{Raw: raw, Structured: structured, GeneratedAt: now, Depth: depth, RecordID: recID}
		if modelRef != nil {
			entry.ModelID, entry.ModelName, entry.ChannelName = modelRef.ModelID, modelRef.ModelName, modelRef.ChannelName
		}
		s.cacheSet(cacheKey, entry)
	}
	if j != nil {
		j.mu.Lock()
		if raw != "" || status == "done" {
			j.GrammarRaw = raw
			j.GrammarStructured = structured
		}
		j.GrammarStatus = status
		j.GrammarError = errMsg
		if modelRef != nil {
			j.GrammarModel = modelRef
			j.GrammarFallback = res.FallbackUsed
		}
		j.UpdatedAt = time.Now().UTC()
		j.mu.Unlock()
	}
}

func (s *readingService) executeGrammar(ctx context.Context, j *readingJob, recID, depth string, force bool) {
	s.mu.Lock()
	ri := s.findRecordLocked(recID)
	if ri < 0 {
		s.mu.Unlock()
		j.mu.Lock()
		j.GrammarStatus, j.GrammarError = "error", "阅读记录不存在"
		j.mu.Unlock()
		return
	}
	rec := cloneReadingRecord(s.records[ri])
	settings := s.cfg.Settings
	if depth != "concise" && depth != "detailed" && depth != "gaokao" {
		depth = rec.Depth
		if depth != "concise" && depth != "detailed" && depth != "gaokao" {
			depth = settings.Depth
		}
	}
	if depth != "concise" && depth != "detailed" && depth != "gaokao" {
		depth = "detailed"
	}
	rec.Depth = depth
	task := grammarTaskForDepth(depth)
	systemPrompt := s.effectivePromptLocked(task)
	useCache := settings.CacheEnabled && !force
	cacheKey := ""
	if useCache {
		cacheKey = s.grammarCacheKeyLocked(task, &rec)
	}
	snippets := s.contextSnippetsForRecordLocked(&rec)
	s.mu.Unlock()

	if useCache {
		if entry, ok := s.cacheGet(cacheKey); ok {
			now := time.Now().UTC()
			_, _ = s.updateRecord(recID, func(r *ReadingRecord) {
				g := GrammarResult{Raw: entry.Raw, Structured: entry.Structured, GeneratedAt: entry.GeneratedAt, ModelID: entry.ModelID, ModelName: entry.ModelName, ChannelName: entry.ChannelName, Cached: true}
				r.Grammar = &g
				r.Depth = depth
				r.GrammarStatus = "done"
				r.GrammarError = ""
			}, true)
			j.mu.Lock()
			j.GrammarRaw = entry.Raw
			j.GrammarStructured = entry.Structured
			j.GrammarCached = true
			j.GrammarStatus = "done"
			j.GrammarError = ""
			j.GrammarModel = &ModelRef{ChannelName: entry.ChannelName, ModelID: entry.ModelID, ModelName: entry.ModelName}
			j.UpdatedAt = now
			j.mu.Unlock()
			return
		}
	}

	_, ok := s.updateRecord(recID, func(r *ReadingRecord) {
		r.GrammarStatus = "generating"
		r.GrammarError = ""
		r.SubmittedText = rec.CurrentText()
	}, false)
	if !ok {
		j.mu.Lock()
		j.GrammarStatus, j.GrammarError = "error", "阅读记录不存在"
		j.mu.Unlock()
		return
	}
	j.mu.Lock()
	j.GrammarStatus = "running"
	j.UpdatedAt = time.Now().UTC()
	j.mu.Unlock()
	userPrompt := buildGrammarUserRequest(rec.CurrentText(), rec.Translation, rec.SourceLang, rec.TargetLang, depth, snippets)
	res := s.readingCall(ctx, task, recID, systemPrompt, userPrompt, func(delta string) { j.appendGrammar(delta) })
	s.commitGrammar(recID, j, depth, task, cacheKey, useCache, res)
}

func (s *readingService) runAutoJob(ctx context.Context, j *readingJob) {
	switch j.Strategy {
	case "serial":
		j.setPhase("translating")
		s.executeTranslation(ctx, j, j.RecordID)
		j.mu.Lock()
		ts := j.TranslateStatus
		j.mu.Unlock()
		if ts == "done" {
			j.setPhase("analyzing")
			s.executeGrammar(ctx, j, j.RecordID, j.Depth, false)
		} else {
			_, _ = s.updateRecord(j.RecordID, func(r *ReadingRecord) {
				if r.GrammarStatus == "queued" || r.GrammarStatus == "pending" {
					r.GrammarStatus = "skipped"
					r.GrammarError = "翻译未成功，串行语法分析未执行"
				}
			}, false)
			j.mu.Lock()
			if j.GrammarStatus == "pending" || j.GrammarStatus == "" {
				j.GrammarStatus = "skipped"
			}
			j.UpdatedAt = time.Now().UTC()
			j.mu.Unlock()
		}
	case "merged":
		s.executeMerged(ctx, j)
	default:
		j.setPhase("parallel")
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			s.executeTranslation(ctx, j, j.RecordID)
		}()
		go func() {
			defer wg.Done()
			s.executeGrammar(ctx, j, j.RecordID, j.Depth, false)
		}()
		wg.Wait()
	}
	s.finishAutoJob(ctx, j)
}

func (s *readingService) finishAutoJob(ctx context.Context, j *readingJob) {
	j.mu.Lock()
	ts, gs := j.TranslateStatus, j.GrammarStatus
	ter, ger := j.TranslationError, j.GrammarError
	j.mu.Unlock()
	var status, errMsg string
	switch {
	case ctx.Err() == context.Canceled:
		status = "cancelled"
		errMsg = firstNonEmpty(ter, ger, "已取消生成，已保留已有内容")
	case ctx.Err() == context.DeadlineExceeded:
		if ts == "done" || gs == "done" {
			status = "partial"
		} else {
			status = "error"
		}
		errMsg = firstNonEmpty(ter, ger, "总请求超时，已保留已得内容")
	case ts == "done" && gs == "done":
		status, errMsg = "done", ""
	case ts == "done" || gs == "done":
		status = "partial"
		errMsg = firstNonEmpty(ter, ger, "部分任务未完成，已保留成功结果")
	default:
		status = "error"
		errMsg = firstNonEmpty(ter, ger, "自动精读未完成，请重试")
	}
	j.finish(status, errMsg)
}

func (s *readingService) executeMerged(ctx context.Context, j *readingJob) {
	recID := j.RecordID
	s.mu.Lock()
	ri := s.findRecordLocked(recID)
	if ri < 0 {
		s.mu.Unlock()
		j.mu.Lock()
		j.TranslateStatus, j.GrammarStatus = "error", "error"
		j.TranslationError, j.GrammarError = "阅读记录不存在", "阅读记录不存在"
		j.mu.Unlock()
		return
	}
	rec := cloneReadingRecord(s.records[ri])
	settings := s.cfg.Settings
	systemPrompt := s.effectivePromptLocked("merged")
	var snippets []ContextSnippet
	var ctxIDs []string
	if settings.ContextEnabled {
		snippets, ctxIDs = s.buildContextForRecordLocked(&rec)
	}
	s.mu.Unlock()
	_, ok := s.updateRecord(recID, func(r *ReadingRecord) {
		r.TranslationStatus = "generating"
		r.GrammarStatus = "generating"
		r.TranslationError = ""
		r.GrammarError = ""
		r.SubmittedText = rec.CurrentText()
		r.ContextEnabled = settings.ContextEnabled
		r.ContextUsedIDs = ctxIDs
		r.ContextCount = len(snippets)
	}, false)
	if !ok {
		j.mu.Lock()
		j.TranslateStatus, j.GrammarStatus = "error", "error"
		j.TranslationError, j.GrammarError = "阅读记录不存在", "阅读记录不存在"
		j.mu.Unlock()
		return
	}
	j.mu.Lock()
	j.TranslateStatus, j.GrammarStatus = "running", "pending"
	j.UpdatedAt = time.Now().UTC()
	j.mu.Unlock()
	j.setPhase("merged")
	userPrompt := formatContextBlock(snippets) + buildMergedUserRequest(rec.CurrentText(), rec.SourceLang, rec.TargetLang, rec.Style, j.Depth)
	res := s.readingCall(ctx, "merged", recID, systemPrompt, userPrompt, func(delta string) {
		j.mu.Lock()
		j.mergedRaw += delta
		parts := parseMergedOutput(j.mergedRaw, false)
		if parts.HasTranslation {
			j.Translation = parts.Translation
			j.TranslateStatus = "running"
		} else if strings.TrimSpace(j.mergedRaw) != "" {
			j.Translation = strings.TrimSpace(j.mergedRaw)
		}
		if parts.HasGrammar {
			j.GrammarRaw = parts.Grammar
			j.GrammarStatus = "running"
		}
		j.UpdatedAt = time.Now().UTC()
		j.mu.Unlock()
	})
	raw := res.Text
	j.mu.Lock()
	if raw == "" {
		raw = j.mergedRaw
	}
	j.mu.Unlock()
	parts := parseMergedOutput(raw, true)
	translation := parts.Translation
	grammarRaw := parts.Grammar
	if !parts.HasTranslation && strings.TrimSpace(raw) != "" {
		// A model that ignored the tags still yields its translation, never
		// silently mixing it into a fabricated grammar section.
		translation = strings.TrimSpace(raw)
		grammarRaw = ""
	}
	translationErr := res.Err
	tStatus := "done"
	tErr := ""
	if res.Cancelled {
		tStatus, tErr = "cancelled", firstNonEmpty(res.errorText(), "已取消生成")
	} else if res.TimedOut {
		tStatus, tErr = "error", firstNonEmpty(res.errorText(), "请求超时")
	} else if res.Err != nil {
		tStatus, tErr = "error", res.Err.Error()
	} else if strings.TrimSpace(translation) == "" {
		tStatus, tErr = "error", "模型没有返回有效译文"
	}
	_ = translationErr
	gStatus := "done"
	gErr := ""
	if strings.TrimSpace(grammarRaw) == "" {
		if res.Cancelled {
			gStatus, gErr = "cancelled", "已取消，未生成语法分析"
		} else if tStatus == "error" || tStatus == "cancelled" {
			gStatus, gErr = tStatus, "未获得语法分析结果"
		} else {
			gStatus, gErr = "error", "模型未按 <translation>/<grammar> 标签返回语法分析，可单独点击语法分析重试"
		}
	} else if tStatus != "done" {
		gStatus = tStatus
		gErr = firstNonEmpty(tErr, "生成中断，已保留部分语法分析")
	}
	now := time.Now().UTC()
	structured := parseGrammarStructured(grammarRaw)
	_, _ = s.updateRecord(recID, func(r *ReadingRecord) {
		if strings.TrimSpace(translation) != "" || tStatus == "done" {
			if strings.TrimSpace(translation) != "" {
				r.Translation = translation
				if res.Model != nil {
					r.TranslationModel = copyModelRef(res.Model)
					r.TranslationFallback = res.FallbackUsed
				}
			}
		}
		r.TranslationStatus = tStatus
		r.TranslationError = tErr
		if strings.TrimSpace(grammarRaw) != "" {
			g := GrammarResult{Raw: grammarRaw, Structured: structured, GeneratedAt: now, Partial: gStatus != "done", Error: gErr}
			if res.Model != nil {
				g.ModelID, g.ModelName, g.ChannelName = res.Model.ModelID, res.Model.ModelName, res.Model.ChannelName
				r.GrammarFallback = res.FallbackUsed
			}
			r.Grammar = &g
			r.Depth = j.Depth
		}
		r.GrammarStatus = gStatus
		r.GrammarError = gErr
	}, true)
	j.mu.Lock()
	if strings.TrimSpace(translation) != "" {
		j.Translation = translation
	}
	j.TranslateStatus, j.TranslationError = tStatus, tErr
	j.GrammarRaw = grammarRaw
	j.GrammarStructured = structured
	j.GrammarStatus, j.GrammarError = gStatus, gErr
	if res.Model != nil {
		j.TranslationModel = copyModelRef(res.Model)
		j.GrammarModel = copyModelRef(res.Model)
		j.TranslationFallback = res.FallbackUsed
		j.GrammarFallback = res.FallbackUsed
	}
	j.UpdatedAt = now
	j.mu.Unlock()
}

func (s *readingService) runFollowupJob(ctx context.Context, j *readingJob) {
	j.setPhase("answer")
	s.executeFollowup(ctx, j)
	j.mu.Lock()
	st, errMsg := j.AnswerStatus, ""
	if st != "done" {
		errMsg = j.Error
	}
	j.mu.Unlock()
	switch st {
	case "done":
		j.finish("done", "")
	case "cancelled":
		j.finish("cancelled", firstNonEmpty(errMsg, "已取消追问，已保留已生成内容"))
	default:
		j.finish("error", firstNonEmpty(errMsg, "追问失败，请重试"))
	}
}

func (s *readingService) executeFollowup(ctx context.Context, j *readingJob) {
	rec, ok := s.getRecordCopy(j.RecordID)
	if !ok {
		s.setFollowupResult(j, "error", "阅读记录不存在", nil, false)
		return
	}
	idx := -1
	question := ""
	for i := range rec.Followups {
		if rec.Followups[i].ID == j.FollowupID {
			idx = i
			question = rec.Followups[i].Question
			break
		}
	}
	if idx < 0 {
		s.setFollowupResult(j, "error", "追问记录不存在", nil, false)
		return
	}
	systemPrompt := s.effectivePrompt("followup")
	// Temporarily omit the in-flight question from the historical transcript.
	historyRecord := cloneReadingRecord(rec)
	historyRecord.Followups = append([]ReadingFollowup(nil), rec.Followups[:idx]...)
	userPrompt := buildFollowupUserRequest(historyRecord, question)
	_, _ = s.updateRecord(rec.ID, func(r *ReadingRecord) {
		if i := followupIndex(r, j.FollowupID); i >= 0 {
			r.Followups[i].Status = "generating"
			r.Followups[i].UpdatedAt = time.Now().UTC()
		}
	}, false)
	j.mu.Lock()
	j.AnswerStatus = "running"
	j.UpdatedAt = time.Now().UTC()
	j.mu.Unlock()
	res := s.readingCall(ctx, "followup", rec.ID, systemPrompt, userPrompt, func(delta string) { j.appendContent(delta) })
	status, errMsg := jobStatusForCall(res, res.Text)
	s.setFollowupResult(j, status, errMsg, res.Model, res.FallbackUsed)
}

func followupIndex(r *ReadingRecord, id string) int {
	for i := range r.Followups {
		if r.Followups[i].ID == id {
			return i
		}
	}
	return -1
}

func (s *readingService) setFollowupResult(j *readingJob, status, errMsg string, model *ModelRef, fallback bool) {
	j.mu.Lock()
	answer := j.Content
	if answer == "" {
		// res.Text has already been appended through the stream callback.
	}
	j.mu.Unlock()
	_, _ = s.updateRecord(j.RecordID, func(r *ReadingRecord) {
		if i := followupIndex(r, j.FollowupID); i >= 0 {
			f := &r.Followups[i]
			f.Answer = answer
			f.Status = status
			f.Error = errMsg
			f.UpdatedAt = time.Now().UTC()
			f.FallbackUsed = fallback
			if model != nil {
				f.ChannelName, f.ModelName = model.ChannelName, model.ModelName
			}
		}
	}, true)
	j.mu.Lock()
	j.AnswerStatus = status
	j.Error = errMsg
	if model != nil {
		j.TranslationModel = copyModelRef(model)
		j.TranslationFallback = fallback
	}
	j.UpdatedAt = time.Now().UTC()
	j.mu.Unlock()
}
