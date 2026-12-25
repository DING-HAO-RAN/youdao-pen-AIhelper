package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (s *readingService) exportsDir() string {
	if v := strings.TrimSpace(os.Getenv("AIREADING_EXPORT_DIR")); v != "" {
		return v
	}
	return filepath.Join(s.dir, "exports")
}

type readingExportData struct {
	Format   string
	Scope    string
	Secrets  bool
	Filename string
	MIME     string
	Content  string
}

func (s *readingService) buildExport(format, scope string, includeSecrets bool) (readingExportData, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "json"
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = "all"
	}
	if format != "json" && format != "txt" && format != "md" && format != "csv" {
		return readingExportData{}, fmt.Errorf("不支持的导出格式")
	}
	if scope != "all" && scope != "records" && scope != "favorites" && scope != "words" && scope != "usage" && scope != "config" && scope != "prompts" {
		return readingExportData{}, fmt.Errorf("不支持的导出范围")
	}
	if includeSecrets && format != "json" {
		return readingExportData{}, fmt.Errorf("含密钥的导出仅支持 JSON，请谨慎保存")
	}
	now := time.Now().UTC()
	stamp := now.Format("20060102-150405")
	secretTag := ""
	if includeSecrets {
		secretTag = "-secrets"
	}
	filename := fmt.Sprintf("ai-reading-%s-%s%s.%s", scope, stamp, secretTag, format)
	data := readingExportData{Format: format, Scope: scope, Secrets: includeSecrets, Filename: filename}

	var records []ReadingRecord
	var favs []Favorite
	var wordList []WordEntry
	var cfgView any
	var prompts []map[string]any
	var usage map[string]any
	s.mu.Lock()
	if scope == "all" || scope == "records" {
		records = make([]ReadingRecord, 0, len(s.records))
		for _, r := range s.records {
			records = append(records, readingViewOfRecord(r))
		}
	}
	if scope == "all" || scope == "favorites" {
		favs = s.sortedFavoritesLocked()
	}
	if scope == "all" || scope == "words" {
		wordList = append([]WordEntry(nil), s.words...)
	}
	if scope == "all" || scope == "config" || scope == "prompts" {
		if includeSecrets {
			cfgView = cloneReadingConfig(s.cfg)
		} else {
			cfgView = s.cfg.sanitizedView()
		}
		if scope == "all" {
			for _, id := range []string{"translate", "grammar_concise", "grammar_detailed", "grammar_gaokao", "followup", "merged", "ocr_fix"} {
				c := s.effectivePromptLocked(id)
				prompts = append(prompts, map[string]any{"id": id, "title": readingPromptTitle(id), "content": c, "is_custom": strings.TrimSpace(s.prompts[id]) != "", "version": promptHash(c)})
			}
		}
	}
	s.mu.Unlock()
	if scope == "all" || scope == "usage" {
		sum, recent := s.readingUsageSummary()
		usage = map[string]any{"summary": sum, "recent": recent}
	}
	if scope == "prompts" {
		s.mu.Lock()
		prompts = []map[string]any{}
		for _, id := range []string{"translate", "grammar_concise", "grammar_detailed", "grammar_gaokao", "followup", "merged", "ocr_fix"} {
			c := s.effectivePromptLocked(id)
			prompts = append(prompts, map[string]any{"id": id, "title": readingPromptTitle(id), "content": c, "default_content": readingPromptDefaults()[id], "is_custom": strings.TrimSpace(s.prompts[id]) != "", "version": promptHash(c)})
		}
		s.mu.Unlock()
	}

	if format == "json" {
		payload := map[string]any{"app": "AI 精读", "app_version": version, "exported_at": now, "scope": scope}
		switch scope {
		case "records":
			payload["records"] = records
		case "favorites":
			payload["favorites"] = favs
		case "words":
			payload["words"] = wordList
		case "usage":
			payload["usage"] = usage
		case "config":
			payload["config"] = cfgView
		case "prompts":
			payload["prompts"] = prompts
		default:
			payload["config"] = cfgView
			payload["prompts"] = prompts
			payload["records"] = records
			payload["favorites"] = favs
			payload["words"] = wordList
			payload["usage"] = usage
			if includeSecrets {
				payload["secret_warning"] = "此文件包含 API Key 与自定义请求头，请仅保存在可信设备并设置严格权限"
			}
		}
		raw, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return data, err
		}
		data.Content = string(append(raw, '\n'))
		data.MIME = "application/json; charset=utf-8"
		return data, nil
	}

	if format == "csv" {
		var buf bytes.Buffer
		cw := csv.NewWriter(&buf)
		switch scope {
		case "records":
			_ = cw.Write([]string{"id", "created_at", "updated_at", "title", "mode", "depth", "source_lang", "target_lang", "style", "raw_text", "cleaned_text", "edited_text", "submitted_text", "translation", "grammar_raw", "followups"})
			for _, r := range records {
				fups := []string{}
				for _, f := range r.Followups {
					fups = append(fups, "问："+f.Question+"\n答："+f.Answer)
				}
				_ = cw.Write([]string{r.ID, r.CreatedAt.Format(time.RFC3339), r.UpdatedAt.Format(time.RFC3339), r.Title, r.Mode, r.Depth, r.SourceLang, r.TargetLang, r.Style, r.RawText, r.CleanedText, r.EditedText, r.SubmittedText, r.Translation, grammarText(r.Grammar), strings.Join(fups, "\n\n")})
			}
		case "favorites":
			_ = cw.Write([]string{"id", "created_at", "note", "title", "raw_text", "translation", "grammar_raw"})
			for _, f := range favs {
				r := f.Snapshot
				_ = cw.Write([]string{f.ID, f.CreatedAt.Format(time.RFC3339), f.Note, r.Title, r.RawText, r.Translation, grammarText(r.Grammar)})
			}
		case "words":
			_ = cw.Write([]string{"id", "word", "phonetic", "pos", "context_meaning", "common_meaning", "collocations", "note", "source_sentence", "created_at"})
			for _, w := range wordList {
				_ = cw.Write([]string{w.ID, w.Word, w.Phonetic, w.POS, w.ContextMeaning, w.CommonMeaning, strings.Join(w.Collocations, "; "), w.Note, w.SourceSentence, w.CreatedAt.Format(time.RFC3339)})
			}
		case "usage":
			_ = cw.Write([]string{"kind", "key", "name", "requests", "success", "failed", "cancelled", "actual_requests", "estimated_requests", "unknown_requests", "prompt", "completion", "total", "estimated_total", "avg_duration_ms"})
			if usage != nil {
				if sum, ok := usage["summary"].(readingUsageSummary); ok {
					_ = cw.Write([]string{"summary", "all", "", strconv.Itoa(sum.Requests), strconv.Itoa(sum.Success), strconv.Itoa(sum.Failed), strconv.Itoa(sum.Cancelled), strconv.Itoa(sum.ActualRequests), strconv.Itoa(sum.EstimatedRequests), strconv.Itoa(sum.UnknownRequests), strconv.FormatInt(sum.ActualPrompt, 10), strconv.FormatInt(sum.ActualCompletion, 10), strconv.FormatInt(sum.ActualTotal, 10), strconv.FormatInt(sum.EstimatedTotal, 10), strconv.FormatInt(sum.AvgDurationMS, 10)})
					for _, b := range sum.ByChannel {
						_ = cw.Write([]string{"channel", b.Key, b.Name, strconv.Itoa(b.Requests), strconv.Itoa(b.Success), strconv.Itoa(b.Failed), strconv.Itoa(b.Cancelled), strconv.Itoa(b.ActualRequests), strconv.Itoa(b.EstimatedRequests), strconv.Itoa(b.UnknownRequests), strconv.FormatInt(b.Prompt, 10), strconv.FormatInt(b.Completion, 10), strconv.FormatInt(b.Total, 10), strconv.FormatInt(b.EstimatedTotal, 10), strconv.FormatInt(b.AvgDurationMS, 10)})
					}
					for _, b := range sum.ByModel {
						_ = cw.Write([]string{"model", b.Key, b.Name, strconv.Itoa(b.Requests), strconv.Itoa(b.Success), strconv.Itoa(b.Failed), strconv.Itoa(b.Cancelled), strconv.Itoa(b.ActualRequests), strconv.Itoa(b.EstimatedRequests), strconv.Itoa(b.UnknownRequests), strconv.FormatInt(b.Prompt, 10), strconv.FormatInt(b.Completion, 10), strconv.FormatInt(b.Total, 10), strconv.FormatInt(b.EstimatedTotal, 10), strconv.FormatInt(b.AvgDurationMS, 10)})
					}
				}
			}
		default:
			return data, fmt.Errorf("CSV 仅支持 records、favorites、words、usage 范围")
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			return data, err
		}
		data.Content = buf.String()
		data.MIME = "text/csv; charset=utf-8"
		return data, nil
	}

	// txt / md
	var b strings.Builder
	md := format == "md"
	heading := func(level int, text string) {
		if md {
			b.WriteString(strings.Repeat("#", level) + " " + text + "\n\n")
		} else {
			b.WriteString(text + "\n" + strings.Repeat("=", 12) + "\n\n")
		}
	}
	heading(1, "AI 精读导出")
	fmt.Fprintf(&b, "导出时间：%s（UTC）  范围：%s\n\n", now.Format("2006-01-02 15:04:05"), scope)
	writeRecord := func(r ReadingRecord) {
		heading(2, r.Title)
		fmt.Fprintf(&b, "原文：\n%s\n\n", r.CurrentText())
		if r.CleanedText != r.RawText && r.RawText != "" && r.CurrentText() != r.CleanedText {
			fmt.Fprintf(&b, "OCR 原始文本：\n%s\n\n", r.RawText)
		}
		if strings.TrimSpace(r.Translation) != "" {
			b.WriteString("译文：\n" + r.Translation + "\n\n")
		}
		if r.Grammar != nil && strings.TrimSpace(r.Grammar.Raw) != "" {
			b.WriteString("语法与精读：\n" + r.Grammar.Raw + "\n\n")
		}
		for _, f := range r.Followups {
			if strings.TrimSpace(f.Answer) == "" {
				continue
			}
			fmt.Fprintf(&b, "追问：%s\n回答：%s\n\n", f.Question, f.Answer)
		}
		b.WriteString("---\n\n")
	}
	switch scope {
	case "records", "all":
		if scope == "all" {
			heading(1, "阅读记录")
		}
		for _, r := range records {
			writeRecord(r)
		}
	case "favorites":
		for _, f := range favs {
			heading(2, "收藏："+f.Snapshot.Title)
			if f.Note != "" {
				b.WriteString("备注：" + f.Note + "\n\n")
			}
			writeRecord(f.Snapshot)
		}
	case "words":
		for _, w := range wordList {
			fmt.Fprintf(&b, "- **%s** %s %s：%s", w.Word, w.POS, w.Phonetic, strings.TrimSpace(w.ContextMeaning+" "+w.CommonMeaning))
			if len(w.Collocations) > 0 {
				b.WriteString("（搭配：" + strings.Join(w.Collocations, "；") + "）")
			}
			if w.Note != "" {
				b.WriteString(" 备注：" + w.Note)
			}
			b.WriteString("\n")
		}
	}
	if (scope == "usage" || scope == "all") && usage != nil {
		if sum, ok := usage["summary"].(readingUsageSummary); ok {
			heading(2, "用量与延迟")
			fmt.Fprintf(&b, "- 请求总数：%d（成功 %d，失败 %d，取消 %d）\n- 上游实际用量请求：%d；估算请求：%d；未知请求：%d\n- 实际 Token：输入 %d / 输出 %d / 合计 %d\n- 估算 Token（不混入实际）：%d\n- 平均耗时：%d ms；平均首字：%d ms\n- 语法缓存命中：%d（今日 %d）\n\n",
				sum.Requests, sum.Success, sum.Failed, sum.Cancelled, sum.ActualRequests, sum.EstimatedRequests, sum.UnknownRequests,
				sum.ActualPrompt, sum.ActualCompletion, sum.ActualTotal, sum.EstimatedTotal, sum.AvgDurationMS, sum.AvgFirstTokenMS, sum.CacheHits, sum.CacheHitsToday)
			for _, bb := range sum.ByChannel {
				fmt.Fprintf(&b, "- 渠道 %s（%s）：%d 次，实际 %d，估算 %d，未知 %d，平均 %d ms\n", bb.Name, bb.Key, bb.Requests, bb.ActualRequests, bb.EstimatedRequests, bb.UnknownRequests, bb.AvgDurationMS)
			}
			b.WriteString("\n")
		}
	}
	if scope == "config" || scope == "prompts" {
		if scope == "prompts" {
			for _, p := range prompts {
				fmt.Fprintf(&b, "## %s（%s）\n\n%s\n\n", p["title"], p["id"], p["content"])
			}
		} else {
			heading(2, "配置（已脱敏）")
			raw, _ := json.MarshalIndent(cfgView, "", "  ")
			b.WriteString("```json\n" + string(raw) + "\n```\n")
		}
	}
	data.Content = b.String()
	if md {
		data.MIME = "text/markdown; charset=utf-8"
	} else {
		data.MIME = "text/plain; charset=utf-8"
	}
	return data, nil
}

func (s *readingService) writeExportFile(data readingExportData) (string, error) {
	dir := s.exportsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := filepath.Base(data.Filename)
	if name == "." || name == "" || !strings.HasPrefix(name, "ai-reading-") {
		return "", fmt.Errorf("导出文件名无效")
	}
	full := filepath.Join(dir, name)
	if err := atomicWrite(full, []byte(data.Content), 0o600); err != nil {
		return "", err
	}
	return full, nil
}

func (s *readingService) handleExport(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodGet) {
		return
	}
	q := r.URL.Query()
	format := q.Get("format")
	scope := q.Get("scope")
	secrets := q.Get("secrets") == "1" || q.Get("secrets") == "true"
	if secrets && strings.TrimSpace(q.Get("confirm")) != "EXPORT_SECRETS" {
		apiError(w, http.StatusBadRequest, "导出密钥需要明确确认")
		return
	}
	data, err := s.buildExport(format, scope, secrets)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if q.Get("save") == "1" || q.Get("save") == "true" {
		full, err := s.writeExportFile(data)
		if err != nil {
			apiError(w, http.StatusInternalServerError, "写入导出文件失败："+err.Error())
			return
		}
		info, _ := os.Stat(full)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "filename": data.Filename, "path": full, "bytes": info.Size(), "format": data.Format, "scope": data.Scope, "secrets": data.Secrets})
		return
	}
	if q.Get("download") == "1" {
		w.Header().Set("Content-Type", data.MIME)
		w.Header().Set("Content-Disposition", `attachment; filename="`+data.Filename+`"`)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(data.Content))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "filename": data.Filename, "mime": data.MIME, "content": data.Content, "bytes": len(data.Content), "format": data.Format, "scope": data.Scope, "secrets": data.Secrets})
}
