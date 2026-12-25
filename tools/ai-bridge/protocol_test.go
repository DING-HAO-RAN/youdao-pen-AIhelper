package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOpenAISSEUsageOnlyInFinalChunkAndNoDoubleCount(t *testing.T) {
	sse := "data: {\"id\":\"chatcmpl-1\",\"choices\":[{\"delta\":{\"content\":\"你\"}}]}\n\n" +
		"data: {\"id\":\"chatcmpl-1\",\"choices\":[{\"delta\":{\"content\":\"好\"}}]}\n\n" +
		"data: {\"id\":\"chatcmpl-1\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":20,\"total_tokens\":120,\"prompt_tokens_details\":{\"cached_tokens\":60},\"completion_tokens_details\":{\"reasoning_tokens\":8}}}\n\n" +
		"data: {\"id\":\"chatcmpl-1\",\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":20,\"total_tokens\":120,\"prompt_tokens_details\":{\"cached_tokens\":60},\"completion_tokens_details\":{\"reasoning_tokens\":8}}}\n\n" +
		"data: [DONE]\n\n"
	var out strings.Builder
	res, err := parseOpenAISSE(strings.NewReader(sse), func(s string) error { out.WriteString(s); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "你好" || !res.Done || res.UpstreamID != "chatcmpl-1" {
		t.Fatalf("unexpected text/done: %q %+v", out.String(), res)
	}
	if res.Usage.Prompt != 100 || res.Usage.Completion != 20 || res.Usage.Total != 120 {
		t.Fatalf("usage=%+v", res.Usage)
	}
	if res.Usage.CachedRead != 60 || res.Usage.Reasoning != 8 {
		t.Fatalf("cached/reasoning should be recorded but not added: %+v", res.Usage)
	}
	// 总量就是服务端给出的 total_tokens，不因缓存或推理加一次
	rec := UsageRecord{Images: 0}
	BuildRecordUsage(&rec, res.Usage, "题目", "你好", false)
	if rec.UsageStatus != UsageActual || rec.Total != 120 || rec.Prompt != 100 || rec.Completion != 20 {
		t.Fatalf("record=%+v", rec)
	}
}

func TestOpenAICumulativeUsageNotSummed(t *testing.T) {
	sse := "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":1,\"total_tokens\":11}}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\n" +
		"data: [DONE]\n\n"
	res, err := parseOpenAISSE(strings.NewReader(sse), func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if res.Usage.Total != 15 || res.Usage.Completion != 5 {
		t.Fatalf("cumulative usage must take latest not sum: %+v", res.Usage)
	}
}

func TestOpenAIStreamWithoutTotalDerivesFromPromptAndCompletion(t *testing.T) {
	var u TokenUsage
	u.MergeSnapshot(TokenUsage{Prompt: 30, Completion: 12, HasPrompt: true, HasCompletion: true})
	u.Finalize()
	if !u.HasTotal || u.Total != 42 {
		t.Fatalf("derive total: %+v", u)
	}
}

func TestResponsesSSEUsageAndText(t *testing.T) {
	sse := "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"答案\"}\n\n" +
		"event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"status\":\"completed\",\"usage\":{\"input_tokens\":50,\"output_tokens\":7,\"total_tokens\":57,\"input_tokens_details\":{\"cached_tokens\":20},\"output_tokens_details\":{\"reasoning_tokens\":3}}}}\n\n"
	var out strings.Builder
	res, err := parseResponsesSSE(strings.NewReader(sse), func(s string) error { out.WriteString(s); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "答案" || !res.Done || res.UpstreamID != "resp_1" || res.Usage.Total != 57 || res.Usage.CachedRead != 20 || res.Usage.Reasoning != 3 {
		t.Fatalf("unexpected: %q %+v", out.String(), res)
	}
}

func TestResponsesIncompleteIsTruncated(t *testing.T) {
	sse := "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"部分\"}\n\n" +
		"event: response.incomplete\ndata: {\"type\":\"response.incomplete\",\"response\":{\"id\":\"resp_2\",\"status\":\"incomplete\",\"incomplete_details\":{\"reason\":\"max_output_tokens\"},\"usage\":{\"input_tokens\":10,\"output_tokens\":5,\"total_tokens\":15}}}\n\n"
	res, err := parseResponsesSSE(strings.NewReader(sse), func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if !res.Truncated || !res.Done || res.Usage.Total != 15 {
		t.Fatalf("incomplete response: %+v", res)
	}
}

func TestAnthropicSSEUsageCacheAccounting(t *testing.T) {
	sse := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"usage\":{\"input_tokens\":10,\"cache_creation_input_tokens\":5,\"cache_read_input_tokens\":30,\"output_tokens\":1}}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"你好\"}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"不应显示\"}}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":9}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	var out strings.Builder
	res, err := parseAnthropicSSE(strings.NewReader(sse), func(s string) error { out.WriteString(s); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "你好" || !res.Done || res.FinishReason != "end_turn" {
		t.Fatalf("text=%q res=%+v", out.String(), res)
	}
	u := res.Usage
	if u.Prompt != 45 || u.Completion != 9 || u.Total != 54 || u.CachedRead != 30 || u.CachedWrite != 5 || !u.HasTotal {
		t.Fatalf("anthropic usage: %+v", u)
	}
}

func TestGeminiSSEUsageNotDoubleCountingCachedAndThoughts(t *testing.T) {
	sse := "data: {\"responseId\":\"gem-1\",\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"答\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":100,\"candidatesTokenCount\":20,\"thoughtsTokenCount\":15,\"cachedContentTokenCount\":40,\"totalTokenCount\":135}}\n\n"
	var out strings.Builder
	res, err := parseGeminiSSE(strings.NewReader(sse), func(s string) error { out.WriteString(s); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "答" || !res.Done {
		t.Fatalf("text=%q res=%+v", out.String(), res)
	}
	u := res.Usage
	if u.Prompt != 100 || u.Completion != 20 || u.Reasoning != 15 || u.CachedRead != 40 || u.Total != 135 {
		t.Fatalf("gemini usage: %+v", u)
	}
	if u.Total == u.Prompt+u.Completion+u.Reasoning+u.CachedRead {
		t.Fatalf("must not double count")
	}
}

func TestGeminiUsageFallbackDerivesTotalWithThoughts(t *testing.T) {
	var raw map[string]any
	_ = json.Unmarshal([]byte(`{"promptTokenCount":100,"candidatesTokenCount":20,"thoughtsTokenCount":15}`), &raw)
	b, _ := json.Marshal(raw)
	u := parseGeminiUsage(b)
	if !u.HasTotal || u.Total != 135 {
		t.Fatalf("fallback total: %+v", u)
	}
}

func TestEstimationAndUnknownWhenImagesPresent(t *testing.T) {
	rec := UsageRecord{}
	BuildRecordUsage(&rec, TokenUsage{}, "请详细解释动量定理", "动量定理的内容", false)
	if rec.UsageStatus != UsageEstimated || rec.Total <= 0 || rec.EstimateMethod == "" {
		t.Fatalf("expected estimated: %+v", rec)
	}
	rec2 := UsageRecord{Images: 2}
	BuildRecordUsage(&rec2, TokenUsage{}, "ocr text", "answer", true)
	if rec2.UsageStatus != UsageUnknown || rec2.Total != 0 || rec2.Prompt != 0 {
		t.Fatalf("image request without usage must be unknown, not guessed: %+v", rec2)
	}
	// 仅返回 prompt_tokens 时为部分实际，不伪造缺失的输出
	rec3 := UsageRecord{}
	up := TokenUsage{Prompt: 88, HasPrompt: true}
	BuildRecordUsage(&rec3, up, "x", "y", false)
	if rec3.UsageStatus != UsagePartial || rec3.Prompt != 88 || rec3.Completion != 0 || rec3.Total != 0 {
		t.Fatalf("partial actual: %+v", rec3)
	}
}

func TestBuildRequestsForProtocols(t *testing.T) {
	b := &bridge{cfg: &Config{MaxTokens: 2048}}
	msgs := []contentMessage{{Role: "system", Text: "sys"}, {Role: "user", Text: "hi", Images: []imageContent{{Mime: "image/png", Data: []byte{1, 2}}}}, {Role: "assistant", Text: "old"}, {Role: "user", Text: "next"}}
	sel := peer{Provider: Provider{ID: "p", Type: "openai", Protocol: "openai", BaseURL: "https://x/v1/chat/completions", APIKey: "k"}, Model: ModelEntry{ID: "m", Efforts: []string{"high"}}}
	req, err := b.buildUpstreamRequest(context.Background(), sel, msgs, "high")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(req.Body)
	var o map[string]any
	_ = json.Unmarshal(body, &o)
	if o["reasoning_effort"] != "high" || o["stream_options"] == nil || o["max_tokens"].(float64) != 2048 {
		t.Fatalf("openai body: %v", o)
	}
	if req.Header.Get("Authorization") != "Bearer k" {
		t.Fatalf("auth header")
	}
	// Responses
	sel.Provider.Protocol = "responses"
	req, err = b.buildUpstreamRequest(context.Background(), sel, msgs, "high")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(req.Body)
	o = map[string]any{}
	_ = json.Unmarshal(body, &o)
	if o["max_output_tokens"] == nil || o["reasoning"] == nil {
		t.Fatalf("responses body: %v", o)
	}
	// Anthropic
	sel.Provider.Protocol = "anthropic"
	sel.Provider.BaseURL = "https://api.anthropic.com/v1/messages"
	req, _ = b.buildUpstreamRequest(context.Background(), sel, msgs, "auto")
	if req.Header.Get("x-api-key") != "k" || req.Header.Get("anthropic-version") == "" {
		t.Fatalf("anthropic headers: %v", req.Header)
	}
	body, _ = io.ReadAll(req.Body)
	o = map[string]any{}
	_ = json.Unmarshal(body, &o)
	if o["system"] != "sys" || o["stream"] != true {
		t.Fatalf("anthropic body: %v", o)
	}
	// Gemini URL + request
	sel.Provider.Protocol = "gemini"
	sel.Provider.BaseURL = "https://generativelanguage.googleapis.com/v1beta"
	req, err = b.buildUpstreamRequest(context.Background(), sel, msgs, "auto")
	if err != nil {
		t.Fatal(err)
	}
	if req.URL.String() != "https://generativelanguage.googleapis.com/v1beta/models/m:streamGenerateContent?alt=sse" || req.Header.Get("x-goog-api-key") != "k" {
		t.Fatalf("gemini request: %s %v", req.URL.String(), req.Header)
	}
	body, _ = io.ReadAll(req.Body)
	o = map[string]any{}
	_ = json.Unmarshal(body, &o)
	if o["system_instruction"] == nil || o["contents"] == nil {
		t.Fatalf("gemini body: %v", o)
	}
}

func TestConsumeNonStreamJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"c1","choices":[{"message":{"content":"直接答案"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":3,"total_tokens":8}}`)
	}))
	defer srv.Close()
	b := &bridge{cfg: &Config{DisableStream: true, MaxTokens: 100}}
	sel := peer{Provider: Provider{ID: "p", Type: "openai", BaseURL: srv.URL, APIKey: "k"}, Model: ModelEntry{ID: "m"}}
	req, _ := b.buildUpstreamRequest(context.Background(), sel, []contentMessage{{Role: "user", Text: "hi"}}, "auto")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var text strings.Builder
	out, err := b.consumeUpstream(resp, sel, func(s string) error { text.WriteString(s); return nil })
	if err != nil || text.String() != "直接答案" || out.Usage.Total != 8 || !out.Done {
		t.Fatalf("text=%q out=%+v err=%v", text.String(), out, err)
	}
}

func TestNoTimeoutInShortParse(t *testing.T) {
	// 保证 SSE 解析函数对 \r\n 与无空行末块也兼容
	sse := "data: {\"choices\":[{\"delta\":{\"content\":\"a\"},\"finish_reason\":\"stop\"}]}\r\n\r\ndata: [DONE]\r\n\r\n"
	res, err := parseOpenAISSE(strings.NewReader(sse), func(string) error { return nil })
	if err != nil || !res.Done {
		t.Fatalf("crlf parse failed: %+v %v", res, err)
	}
	_ = time.Now()
}
