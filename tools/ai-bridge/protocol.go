package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// contentMessage 是发送给任意协议适配器的中间消息结构。
type contentMessage struct {
	Role   string // system | user | assistant
	Text   string
	Images []imageContent
}

type imageContent struct {
	Data []byte
	Mime string
}

type streamOutcome struct {
	Usage        TokenUsage
	UpstreamID   string
	FinishReason string
	Done         bool
	Truncated    bool
}

func protoOf(p Provider) string {
	proto := strings.ToLower(strings.TrimSpace(p.Protocol))
	if proto == "" {
		proto = strings.ToLower(strings.TrimSpace(p.Type))
	}
	switch proto {
	case "responses", "anthropic", "gemini":
		return proto
	case "openai", "":
		return "openai"
	default:
		return proto
	}
}

func (b *bridge) includeStreamUsage() bool {
	if b.cfg.StreamUsage == nil {
		return true
	}
	return *b.cfg.StreamUsage
}

func dataURL(mime string, data []byte) string {
	if mime == "" {
		mime = "image/jpeg"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func (b *bridge) buildUpstreamRequest(ctx context.Context, sel peer, msgs []contentMessage, effort string) (*http.Request, error) {
	proto := protoOf(sel.Provider)
	stream := !b.cfg.DisableStream
	var body map[string]any
	var endpoint string
	switch proto {
	case "openai":
		endpoint = sel.Provider.BaseURL
		items := make([]any, 0, len(msgs))
		for _, m := range msgs {
			switch m.Role {
			case "system":
				items = append(items, map[string]any{"role": "system", "content": m.Text})
			case "assistant":
				items = append(items, map[string]any{"role": "assistant", "content": m.Text})
			default:
				if len(m.Images) > 0 {
					parts := []any{map[string]any{"type": "text", "text": m.Text}}
					for _, img := range m.Images {
						parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": dataURL(img.Mime, img.Data)}})
					}
					items = append(items, map[string]any{"role": "user", "content": parts})
				} else {
					items = append(items, map[string]any{"role": "user", "content": m.Text})
				}
			}
		}
		body = map[string]any{"model": sel.Model.ID, "messages": items, "stream": stream, "max_tokens": b.cfg.MaxTokens}
		if stream && b.includeStreamUsage() {
			body["stream_options"] = map[string]any{"include_usage": true}
		}
		if effort != "" && effort != "auto" {
			body["reasoning_effort"] = effort
		}
	case "responses":
		endpoint = sel.Provider.BaseURL
		input := make([]any, 0, len(msgs))
		for _, m := range msgs {
			role := m.Role
			parts := make([]any, 0, len(m.Images)+1)
			textType := "input_text"
			if role == "assistant" {
				textType = "output_text"
			}
			if m.Text != "" || len(m.Images) == 0 {
				parts = append(parts, map[string]any{"type": textType, "text": m.Text})
			}
			if role == "user" {
				for _, img := range m.Images {
					parts = append(parts, map[string]any{"type": "input_image", "image_url": dataURL(img.Mime, img.Data)})
				}
			}
			input = append(input, map[string]any{"role": role, "content": parts})
		}
		body = map[string]any{"model": sel.Model.ID, "input": input, "stream": stream, "max_output_tokens": b.cfg.MaxTokens}
		if effort != "" && effort != "auto" {
			body["reasoning"] = map[string]any{"effort": effort}
		}
	case "anthropic":
		endpoint = sel.Provider.BaseURL
		var systemParts []string
		items := make([]any, 0, len(msgs))
		for _, m := range msgs {
			switch m.Role {
			case "system":
				if strings.TrimSpace(m.Text) != "" {
					systemParts = append(systemParts, m.Text)
				}
			case "assistant":
				items = append(items, map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": m.Text}}})
			default:
				parts := make([]any, 0, len(m.Images)+1)
				if strings.TrimSpace(m.Text) != "" || len(m.Images) == 0 {
					parts = append(parts, map[string]any{"type": "text", "text": m.Text})
				}
				for _, img := range m.Images {
					parts = append(parts, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": img.Mime, "data": base64.StdEncoding.EncodeToString(img.Data)}})
				}
				items = append(items, map[string]any{"role": "user", "content": parts})
			}
		}
		body = map[string]any{"model": sel.Model.ID, "max_tokens": b.cfg.MaxTokens, "messages": items, "stream": stream}
		if len(systemParts) > 0 {
			body["system"] = strings.Join(systemParts, "\n\n")
		}
	case "gemini":
		endpoint = geminiEndpoint(sel.Provider.BaseURL, sel.Model.ID, stream)
		var sysParts []any
		contents := make([]any, 0, len(msgs))
		for _, m := range msgs {
			if m.Role == "system" {
				if strings.TrimSpace(m.Text) != "" {
					sysParts = append(sysParts, map[string]any{"text": m.Text})
				}
				continue
			}
			role := "user"
			if m.Role == "assistant" {
				role = "model"
			}
			parts := make([]any, 0, len(m.Images)+1)
			if strings.TrimSpace(m.Text) != "" || len(m.Images) == 0 {
				parts = append(parts, map[string]any{"text": m.Text})
			}
			for _, img := range m.Images {
				parts = append(parts, map[string]any{"inline_data": map[string]any{"mime_type": img.Mime, "data": base64.StdEncoding.EncodeToString(img.Data)}})
			}
			contents = append(contents, map[string]any{"role": role, "parts": parts})
		}
		body = map[string]any{"contents": contents, "generationConfig": map[string]any{"maxOutputTokens": b.cfg.MaxTokens}}
		if len(sysParts) > 0 {
			body["system_instruction"] = map[string]any{"parts": sysParts}
		}
	default:
		return nil, notice("暂不支持该接口协议：" + proto)
	}
	if endpoint == "" {
		return nil, notice("接口地址未配置")
	}
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	key := strings.TrimSpace(sel.Provider.APIKey)
	switch proto {
	case "openai", "responses":
		req.Header.Set("Authorization", "Bearer "+key)
	case "anthropic":
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
	case "gemini":
		req.Header.Set("x-goog-api-key", key)
	}
	for k, v := range sel.Provider.Headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

func geminiEndpoint(base, model string, stream bool) string {
	base = strings.TrimSpace(base)
	if strings.Contains(base, "{model}") {
		ep := strings.ReplaceAll(base, "{model}", url.PathEscape(model))
		if !stream {
			ep = strings.Replace(ep, ":streamGenerateContent", ":generateContent", 1)
			ep = strings.Replace(ep, "alt=sse", "alt=json", 1)
		}
		return ep
	}
	if strings.Contains(base, ":streamGenerateContent") || strings.Contains(base, ":generateContent") {
		if !stream {
			return strings.Replace(base, ":streamGenerateContent", ":generateContent", 1)
		}
		return base
	}
	trimmed := strings.TrimRight(base, "/")
	if strings.HasSuffix(trimmed, "/models") {
		if stream {
			return trimmed + "/" + url.PathEscape(model) + ":streamGenerateContent?alt=sse"
		}
		return trimmed + "/" + url.PathEscape(model) + ":generateContent"
	}
	if strings.HasSuffix(trimmed, "/v1beta") || strings.HasSuffix(trimmed, "/v1") || strings.HasSuffix(trimmed, "/v1alpha") {
		if stream {
			return trimmed + "/models/" + url.PathEscape(model) + ":streamGenerateContent?alt=sse"
		}
		return trimmed + "/models/" + url.PathEscape(model) + ":generateContent"
	}
	return base
}

// consumeUpstream 读取上游响应并回调增量正文，统一汇总协议差异到 TokenUsage。
func (b *bridge) consumeUpstream(resp *http.Response, sel peer, onText func(string) error) (out streamOutcome, err error) {
	proto := protoOf(sel.Provider)
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if b.cfg.DisableStream || (strings.Contains(ct, "application/json") && !strings.Contains(ct, "event-stream")) {
		raw, e := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if e != nil {
			return out, e
		}
		switch proto {
		case "openai":
			return parseOpenAINonStream(raw, onText)
		case "responses":
			return parseResponsesNonStream(raw, onText)
		case "anthropic":
			return parseAnthropicNonStream(raw, onText)
		case "gemini":
			return parseGeminiNonStream(raw, onText)
		}
		return out, notice("该协议不支持非流式响应解析")
	}
	switch proto {
	case "openai":
		return parseOpenAISSE(resp.Body, onText)
	case "responses":
		return parseResponsesSSE(resp.Body, onText)
	case "anthropic":
		return parseAnthropicSSE(resp.Body, onText)
	case "gemini":
		return parseGeminiSSE(resp.Body, onText)
	}
	return out, notice("暂不支持该接口协议：" + proto)
}

// ---- 通用 SSE 扫描 ----

func scanSSE(r io.Reader, fn func(event, data string) (stop bool, err error)) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	event := ""
	var dataLines []string
	flush := func() (bool, error) {
		if len(dataLines) == 0 {
			event = ""
			return false, nil
		}
		data := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		ev := event
		event = ""
		stop, err := fn(ev, data)
		if err != nil {
			return true, err
		}
		return stop, nil
	}
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			stop, err := flush()
			if err != nil || stop {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			continue
		}
		// 兼容极少数每行一个 data 负载、缺少空行的中转
		if strings.HasPrefix(line, "{") {
			dataLines = append(dataLines, strings.TrimSpace(line))
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	_, err := flush()
	return err
}

func providerErrorMessage(body []byte) string {
	return providerErrorDetail(body)
}

// ---- OpenAI Chat Completions ----

type openAIUsageWire struct {
	PromptTokens        *int64 `json:"prompt_tokens"`
	CompletionTokens    *int64 `json:"completion_tokens"`
	TotalTokens         *int64 `json:"total_tokens"`
	PromptTokensDetails *struct {
		CachedTokens *int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails *struct {
		ReasoningTokens *int64 `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
	PromptCacheHitTokens  *int64 `json:"prompt_cache_hit_tokens"`
	PromptCacheMissTokens *int64 `json:"prompt_cache_miss_tokens"`
}

func parseOpenAIUsage(u *openAIUsageWire) TokenUsage {
	var t TokenUsage
	if u == nil {
		return t
	}
	if u.PromptTokens != nil {
		t.Prompt, t.HasPrompt = *u.PromptTokens, true
	}
	if u.CompletionTokens != nil {
		t.Completion, t.HasCompletion = *u.CompletionTokens, true
	}
	if u.TotalTokens != nil {
		t.Total, t.HasTotal = *u.TotalTokens, true
	}
	if u.PromptTokensDetails != nil && u.PromptTokensDetails.CachedTokens != nil {
		t.CachedRead, t.HasCachedRead = *u.PromptTokensDetails.CachedTokens, true
	} else if u.PromptCacheHitTokens != nil {
		// DeepSeek 的 prompt_cache_hit_tokens 已包含在 prompt_tokens 中，只记录为缓存命中子集。
		t.CachedRead, t.HasCachedRead = *u.PromptCacheHitTokens, true
	}
	if u.CompletionTokensDetails != nil && u.CompletionTokensDetails.ReasoningTokens != nil {
		t.Reasoning, t.HasReasoning = *u.CompletionTokensDetails.ReasoningTokens, true
	}
	return t
}

type openAIChunk struct {
	ID      string `json:"id"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Delta        struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"delta"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage *openAIUsageWire `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *openAIChunk) apply(out *streamOutcome, onText func(string) error) error {
	if c.ID != "" && out.UpstreamID == "" {
		out.UpstreamID = c.ID
	}
	if c.Usage != nil {
		out.Usage.MergeSnapshot(parseOpenAIUsage(c.Usage))
	}
	if c.Error != nil && c.Error.Message != "" {
		return fmt.Errorf("upstream error: %s", c.Error.Message)
	}
	for _, ch := range c.Choices {
		text := ch.Delta.Content
		if text == "" {
			text = ch.Message.Content
		}
		if text != "" {
			if err := onText(text); err != nil {
				return err
			}
		}
		switch ch.FinishReason {
		case "stop", "end_turn":
			out.Done = true
			out.FinishReason = ch.FinishReason
		case "length":
			out.Truncated = true
			out.Done = true
			out.FinishReason = "length"
		case "content_filter":
			out.FinishReason = "content_filter"
			return notice("回答被模型服务的内容安全策略中止")
		}
	}
	return nil
}

func parseOpenAISSE(r io.Reader, onText func(string) error) (streamOutcome, error) {
	var out streamOutcome
	err := scanSSE(r, func(event, data string) (bool, error) {
		if data == "[DONE]" {
			out.Done = true
			return true, nil
		}
		var c openAIChunk
		if json.Unmarshal([]byte(data), &c) != nil {
			return false, nil
		}
		if e := c.apply(&out, onText); e != nil {
			return true, e
		}
		return false, nil
	})
	if err != nil {
		return out, err
	}
	return out, nil
}

func parseOpenAINonStream(raw []byte, onText func(string) error) (streamOutcome, error) {
	var out streamOutcome
	var c openAIChunk
	if err := json.Unmarshal(raw, &c); err != nil {
		return out, fmt.Errorf("响应格式异常")
	}
	if err := c.apply(&out, onText); err != nil {
		return out, err
	}
	if len(c.Choices) == 0 && c.Error == nil {
		return out, fmt.Errorf("模型没有返回正文内容")
	}
	// 非流式 JSON 在 finish_reason 缺失时也视为完整响应
	if !out.Truncated {
		out.Done = true
	}
	return out, nil
}

// ---- OpenAI Responses API ----

func parseResponsesUsage(raw json.RawMessage) TokenUsage {
	var t TokenUsage
	if len(raw) == 0 {
		return t
	}
	var u struct {
		InputTokens        *int64 `json:"input_tokens"`
		OutputTokens       *int64 `json:"output_tokens"`
		TotalTokens        *int64 `json:"total_tokens"`
		InputTokensDetails *struct {
			CachedTokens *int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
		OutputTokensDetails *struct {
			ReasoningTokens *int64 `json:"reasoning_tokens"`
		} `json:"output_tokens_details"`
	}
	if json.Unmarshal(raw, &u) != nil {
		return t
	}
	if u.InputTokens != nil {
		t.Prompt, t.HasPrompt = *u.InputTokens, true
	}
	if u.OutputTokens != nil {
		t.Completion, t.HasCompletion = *u.OutputTokens, true
	}
	if u.TotalTokens != nil {
		t.Total, t.HasTotal = *u.TotalTokens, true
	}
	if u.InputTokensDetails != nil && u.InputTokensDetails.CachedTokens != nil {
		t.CachedRead, t.HasCachedRead = *u.InputTokensDetails.CachedTokens, true
	}
	if u.OutputTokensDetails != nil && u.OutputTokensDetails.ReasoningTokens != nil {
		t.Reasoning, t.HasReasoning = *u.OutputTokensDetails.ReasoningTokens, true
	}
	return t
}

type responsesEvent struct {
	Type        string          `json:"type"`
	Delta       string          `json:"delta"`
	ResponseID  string          `json:"response_id"`
	Message     string          `json:"message"`
	Response    json.RawMessage `json:"response"`
	OutputIndex *int            `json:"output_index"`
}

type responsesResponse struct {
	ID                string          `json:"id"`
	Status            string          `json:"status"`
	Output            []responsesItem `json:"output"`
	Usage             json.RawMessage `json:"usage"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type responsesItem struct {
	Type    string `json:"type"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

func (r *responsesResponse) finish(out *streamOutcome, onText func(string) error) error {
	if r.ID != "" && out.UpstreamID == "" {
		out.UpstreamID = r.ID
	}
	if len(r.Usage) > 0 {
		out.Usage.MergeSnapshot(parseResponsesUsage(r.Usage))
	}
	if r.Error != nil && r.Error.Message != "" {
		return fmt.Errorf("upstream error: %s", r.Error.Message)
	}
	switch r.Status {
	case "completed":
		// 非流式响应正文在 output 里；流式已通过 delta 交付，勿重复追加。
		out.Done = true
	case "incomplete":
		out.Done = true
		out.Truncated = true
		out.FinishReason = "incomplete"
		if r.IncompleteDetails != nil && r.IncompleteDetails.Reason != "" && r.IncompleteDetails.Reason != "max_output_tokens" {
			return notice("回答被中止（" + r.IncompleteDetails.Reason + "）")
		}
	case "failed":
		return notice("模型服务返回失败")
	}
	return nil
}

func parseResponsesSSE(r io.Reader, onText func(string) error) (streamOutcome, error) {
	var out streamOutcome
	err := scanSSE(r, func(event, data string) (bool, error) {
		if data == "[DONE]" {
			out.Done = true
			return true, nil
		}
		var ev responsesEvent
		if json.Unmarshal([]byte(data), &ev) != nil {
			return false, nil
		}
		if ev.Type == "" {
			ev.Type = event
		}
		if ev.ResponseID != "" && out.UpstreamID == "" {
			out.UpstreamID = ev.ResponseID
		}
		switch ev.Type {
		case "response.output_text.delta":
			if ev.Delta != "" {
				if e := onText(ev.Delta); e != nil {
					return true, e
				}
			}
		case "response.completed", "response.incomplete", "response.failed":
			var rr responsesResponse
			if json.Unmarshal(ev.Response, &rr) == nil {
				if rr.ID != "" && out.UpstreamID == "" {
					out.UpstreamID = rr.ID
				}
				if len(rr.Usage) > 0 {
					out.Usage.MergeSnapshot(parseResponsesUsage(rr.Usage))
				}
				if ev.Type == "response.failed" {
					msg := "模型服务返回失败"
					if rr.Error != nil && rr.Error.Message != "" {
						msg += "：" + preview(rr.Error.Message, 160)
					}
					return true, notice(msg)
				}
				if ev.Type == "response.incomplete" {
					out.Done = true
					out.Truncated = true
					out.FinishReason = "incomplete"
					if rr.IncompleteDetails != nil && rr.IncompleteDetails.Reason != "" && rr.IncompleteDetails.Reason != "max_output_tokens" {
						return true, notice("回答被中止（" + rr.IncompleteDetails.Reason + "）")
					}
					return true, nil
				}
				out.Done = true
				out.FinishReason = "completed"
				return true, nil
			}
		case "error":
			msg := ev.Message
			if msg == "" {
				msg = preview(data, 160)
			}
			return true, notice("模型服务返回错误：" + msg)
		}
		return false, nil
	})
	return out, err
}

func parseResponsesNonStream(raw []byte, onText func(string) error) (streamOutcome, error) {
	var out streamOutcome
	var rr responsesResponse
	if err := json.Unmarshal(raw, &rr); err != nil {
		return out, fmt.Errorf("响应格式异常")
	}
	if err := rr.finish(&out, onText); err != nil {
		return out, err
	}
	for _, item := range rr.Output {
		for _, c := range item.Content {
			if c.Type == "output_text" && c.Text != "" {
				if err := onText(c.Text); err != nil {
					return out, err
				}
			}
		}
	}
	return out, nil
}

// ---- Anthropic Messages ----

type anthropicUsageRaw struct {
	InputTokens              *int64 `json:"input_tokens"`
	OutputTokens             *int64 `json:"output_tokens"`
	CacheCreationInputTokens *int64 `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     *int64 `json:"cache_read_input_tokens"`
}

func (a *anthropicUsageRaw) mergeFrom(b *anthropicUsageRaw) {
	if b == nil {
		return
	}
	// 流式 message_start 给输入，message_delta 给累计输出；均以最新非空快照覆盖。
	if b.InputTokens != nil {
		a.InputTokens = b.InputTokens
	}
	if b.OutputTokens != nil {
		a.OutputTokens = b.OutputTokens
	}
	if b.CacheCreationInputTokens != nil {
		a.CacheCreationInputTokens = b.CacheCreationInputTokens
	}
	if b.CacheReadInputTokens != nil {
		a.CacheReadInputTokens = b.CacheReadInputTokens
	}
}

// toTokenUsage：Anthropic 的 input_tokens 不包含缓存读取与缓存写入，
// 因此有效输入 = input_tokens + cache_creation_input_tokens + cache_read_input_tokens；
// 缓存字段作为展示子类保留，但不再二次加到已合并的 Prompt 上。
func (a *anthropicUsageRaw) toTokenUsage() TokenUsage {
	var t TokenUsage
	if a == nil {
		return t
	}
	if a.InputTokens != nil || a.CacheCreationInputTokens != nil || a.CacheReadInputTokens != nil {
		t.Prompt = deref(a.InputTokens) + deref(a.CacheCreationInputTokens) + deref(a.CacheReadInputTokens)
		t.HasPrompt = true
	}
	if a.OutputTokens != nil {
		t.Completion, t.HasCompletion = *a.OutputTokens, true
	}
	if a.CacheReadInputTokens != nil {
		t.CachedRead, t.HasCachedRead = *a.CacheReadInputTokens, true
	}
	if a.CacheCreationInputTokens != nil {
		t.CachedWrite, t.HasCachedWrite = *a.CacheCreationInputTokens, true
	}
	if t.HasPrompt && t.HasCompletion {
		t.Total, t.HasTotal = t.Prompt+t.Completion, true
	}
	return t
}

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

type anthropicEvent struct {
	Type    string `json:"type"`
	Message struct {
		ID    string             `json:"id"`
		Usage *anthropicUsageRaw `json:"usage"`
	} `json:"message"`
	Index int `json:"index"`
	Delta struct {
		Type       string `json:"type"`
		Text       string `json:"text"`
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
	Usage        *anthropicUsageRaw `json:"usage"`
	ContentBlock struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content_block"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func parseAnthropicSSE(r io.Reader, onText func(string) error) (streamOutcome, error) {
	var out streamOutcome
	var usage anthropicUsageRaw
	stopReason := ""
	err := scanSSE(r, func(event, data string) (bool, error) {
		var ev anthropicEvent
		if json.Unmarshal([]byte(data), &ev) != nil {
			return false, nil
		}
		if ev.Type == "" {
			ev.Type = event
		}
		switch ev.Type {
		case "message_start":
			if ev.Message.ID != "" {
				out.UpstreamID = ev.Message.ID
			}
			usage.mergeFrom(ev.Message.Usage)
		case "content_block_start":
			if ev.ContentBlock.Type == "text" && ev.ContentBlock.Text != "" {
				if e := onText(ev.ContentBlock.Text); e != nil {
					return true, e
				}
			}
		case "content_block_delta":
			if ev.Delta.Type == "text_delta" && ev.Delta.Text != "" {
				if e := onText(ev.Delta.Text); e != nil {
					return true, e
				}
			}
		case "message_delta":
			usage.mergeFrom(ev.Usage)
			if ev.Delta.StopReason != "" {
				stopReason = ev.Delta.StopReason
			}
		case "message_stop":
			out.Done = true
			return true, nil
		case "error":
			msg := ""
			if ev.Error != nil {
				msg = ev.Error.Message
			}
			if msg == "" {
				msg = preview(data, 160)
			}
			return true, notice("模型服务返回错误：" + msg)
		}
		return false, nil
	})
	out.FinishReason = stopReason
	out.Usage.MergeSnapshot(usage.toTokenUsage())
	if stopReason == "max_tokens" {
		out.Truncated = true
	}
	if stopReason == "refusal" {
		return out, notice("回答被模型服务拒绝")
	}
	return out, err
}

func parseAnthropicNonStream(raw []byte, onText func(string) error) (streamOutcome, error) {
	var out streamOutcome
	var rr struct {
		ID         string `json:"id"`
		Type       string `json:"type"`
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage *anthropicUsageRaw `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &rr); err != nil {
		return out, fmt.Errorf("响应格式异常")
	}
	if rr.Type == "error" && rr.Error != nil {
		return out, notice("模型服务返回错误：" + rr.Error.Message)
	}
	out.UpstreamID = rr.ID
	out.FinishReason = rr.StopReason
	out.Usage.MergeSnapshot(rr.Usage.toTokenUsage())
	for _, c := range rr.Content {
		if c.Type == "text" && c.Text != "" {
			if err := onText(c.Text); err != nil {
				return out, err
			}
		}
	}
	if rr.StopReason == "max_tokens" {
		out.Truncated = true
	}
	out.Done = true
	return out, nil
}

// ---- Google Gemini ----

func parseGeminiUsage(raw json.RawMessage) TokenUsage {
	var t TokenUsage
	if len(raw) == 0 {
		return t
	}
	var u struct {
		PromptTokenCount        *int64 `json:"promptTokenCount"`
		CandidatesTokenCount    *int64 `json:"candidatesTokenCount"`
		TotalTokenCount         *int64 `json:"totalTokenCount"`
		CachedContentTokenCount *int64 `json:"cachedContentTokenCount"`
		ThoughtsTokenCount      *int64 `json:"thoughtsTokenCount"`
	}
	if json.Unmarshal(raw, &u) != nil {
		return t
	}
	if u.PromptTokenCount != nil {
		t.Prompt, t.HasPrompt = *u.PromptTokenCount, true
	}
	if u.CandidatesTokenCount != nil {
		t.Completion, t.HasCompletion = *u.CandidatesTokenCount, true
	}
	if u.CachedContentTokenCount != nil {
		// 缓存 Token 已包含在 promptTokenCount 中，只作为子集记录。
		t.CachedRead, t.HasCachedRead = *u.CachedContentTokenCount, true
	}
	if u.ThoughtsTokenCount != nil {
		t.Reasoning, t.HasReasoning = *u.ThoughtsTokenCount, true
	}
	if u.TotalTokenCount != nil {
		t.Total, t.HasTotal = *u.TotalTokenCount, true
	} else if t.HasPrompt && t.HasCompletion {
		// Gemini 的 total 包含 thoughtsTokenCount；仅在接口未给 total 时推导。
		t.Total = t.Prompt + t.Completion
		if t.HasReasoning {
			t.Total += t.Reasoning
		}
		t.HasTotal = true
	}
	return t
}

type geminiChunk struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	UsageMetadata  json.RawMessage `json:"usageMetadata"`
	ModelVersion   string          `json:"modelVersion"`
	ResponseID     string          `json:"responseId"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *geminiChunk) apply(out *streamOutcome, onText func(string) error) error {
	if c.ResponseID != "" && out.UpstreamID == "" {
		out.UpstreamID = c.ResponseID
	}
	if len(c.UsageMetadata) > 0 {
		out.Usage.MergeSnapshot(parseGeminiUsage(c.UsageMetadata))
	}
	if c.Error != nil && c.Error.Message != "" {
		return fmt.Errorf("upstream error: %s", c.Error.Message)
	}
	if c.PromptFeedback != nil && c.PromptFeedback.BlockReason != "" {
		return notice("请求被模型安全策略拦截（" + c.PromptFeedback.BlockReason + "）")
	}
	for _, cand := range c.Candidates {
		for _, p := range cand.Content.Parts {
			if p.Text != "" {
				if err := onText(p.Text); err != nil {
					return err
				}
			}
		}
		switch cand.FinishReason {
		case "STOP", "FINISH_REASON_STOP":
			out.Done = true
			out.FinishReason = "STOP"
		case "MAX_TOKENS":
			out.Done = true
			out.Truncated = true
			out.FinishReason = "MAX_TOKENS"
		case "":
		default:
			return notice("回答被中止（" + cand.FinishReason + "）")
		}
	}
	return nil
}

func parseGeminiSSE(r io.Reader, onText func(string) error) (streamOutcome, error) {
	var out streamOutcome
	err := scanSSE(r, func(event, data string) (bool, error) {
		if data == "[DONE]" {
			out.Done = true
			return true, nil
		}
		var arr []geminiChunk
		trim := strings.TrimSpace(data)
		if strings.HasPrefix(trim, "[") {
			if json.Unmarshal([]byte(trim), &arr) != nil {
				return false, nil
			}
		} else {
			var c geminiChunk
			if json.Unmarshal([]byte(trim), &c) != nil {
				return false, nil
			}
			arr = []geminiChunk{c}
		}
		for _, c := range arr {
			if e := c.apply(&out, onText); e != nil {
				return true, e
			}
		}
		return false, nil
	})
	return out, err
}

func parseGeminiNonStream(raw []byte, onText func(string) error) (streamOutcome, error) {
	var out streamOutcome
	var c geminiChunk
	if err := json.Unmarshal(raw, &c); err != nil {
		return out, fmt.Errorf("响应格式异常")
	}
	if err := c.apply(&out, onText); err != nil {
		return out, err
	}
	out.Done = true
	return out, nil
}

var _ = errors.Is
