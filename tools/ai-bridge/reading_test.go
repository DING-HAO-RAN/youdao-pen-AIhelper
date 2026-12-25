package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type testUsage struct {
	Prompt     int `json:"prompt_tokens"`
	Completion int `json:"completion_tokens"`
	Total      int `json:"total_tokens"`
}

type mockReply struct {
	Status        int
	Chunks        []string
	Usage         *testUsage
	DelayBefore   time.Duration
	ChunkDelay    time.Duration
	Cut           bool
	NoDone        bool
	NoFinish      bool
}

type mockCall struct {
	Sys    string
	User   string
	Stream bool
	Body   map[string]any
}

type readingMock struct {
	mu    sync.Mutex
	calls []mockCall
	fn    func(n int, sys, user string) mockReply
	srv   *httptest.Server
}

func newReadingMock(fn func(n int, sys, user string) mockReply) *readingMock {
	m := &readingMock{fn: fn}
	m.srv = httptest.NewServer(http.HandlerFunc(m.serve))
	return m
}

func (m *readingMock) close() { m.srv.Close() }

func extractMockMessages(body map[string]any) (string, string) {
	sys, user := "", ""
	msgs, _ := body["messages"].([]any)
	for _, raw := range msgs {
		mm, _ := raw.(map[string]any)
		role, _ := mm["role"].(string)
		text, _ := mm["content"].(string)
		if role == "system" {
			sys = text
		} else if role == "user" {
			user = text
		}
	}
	return sys, user
}

func (m *readingMock) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	sys, user := extractMockMessages(body)
	stream := true
	if v, ok := body["stream"].(bool); ok {
		stream = v
	}
	m.mu.Lock()
	m.calls = append(m.calls, mockCall{Sys: sys, User: user, Stream: stream, Body: body})
	n := len(m.calls)
	m.mu.Unlock()
	rep := m.fn(n, sys, user)
	if rep.DelayBefore > 0 {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(rep.DelayBefore):
		}
	}
	if rep.Status >= 400 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rep.Status)
		_, _ = io.WriteString(w, `{"error":{"message":"mock provider failure"}}`)
		return
	}
	full := strings.Join(rep.Chunks, "")
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"id": "cmpl-mock", "choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": full}}},
		}
		if rep.Usage != nil {
			resp["usage"] = rep.Usage
		}
		_ = json.NewEncoder(w).Encode(resp)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	fl, _ := w.(http.Flusher)
	writeChunk := func(delta map[string]any) {
		payload := map[string]any{"id": "cmpl-mock", "object": "chat.completion.chunk", "model": "mock", "choices": []any{map[string]any{"index": 0, "delta": delta}}}
		b, _ := json.Marshal(payload)
		_, _ = io.WriteString(w, "data: "+string(b)+"\n\n")
		if fl != nil {
			fl.Flush()
		}
	}
	for i, ch := range rep.Chunks {
		if i > 0 && rep.ChunkDelay > 0 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(rep.ChunkDelay):
			}
		}
		writeChunk(map[string]any{"content": ch})
	}
	if rep.Cut {
		return
	}
	if !rep.NoFinish || rep.NoDone {
		payload := map[string]any{"id": "cmpl-mock", "object": "chat.completion.chunk", "model": "mock", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}}}
		if rep.Usage != nil {
			payload["usage"] = rep.Usage
		}
		b, _ := json.Marshal(payload)
		_, _ = io.WriteString(w, "data: "+string(b)+"\n\n")
		if fl != nil {
			fl.Flush()
		}
	}
	if rep.NoDone {
		return
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
	if fl != nil {
		fl.Flush()
	}
}

func (m *readingMock) snapshotCalls() []mockCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]mockCall(nil), m.calls...)
}

func (m *readingMock) countKind() map[string]int {
	out := map[string]int{}
	for _, c := range m.snapshotCalls() {
		out[mockKind(c.Sys)]++
	}
	return out
}

func mockKind(sys string) string {
	switch {
	case strings.Contains(sys, "多语言翻译与语言精读教师"):
		return "merged"
	case strings.Contains(sys, "辅导助手"):
		return "followup"
	case strings.Contains(sys, "多语言翻译助手"):
		return "translate"
	case strings.Contains(sys, "连接测试助手"):
		return "test"
	case strings.Contains(sys, "语法") || strings.Contains(sys, "精读"):
		return "grammar"
	}
	return "other"
}

func splitRunes(s string) []string {
	r := []rune(s)
	if len(r) < 2 {
		return []string{s}
	}
	mid := len(r) / 2
	return []string{string(r[:mid]), string(r[mid:])}
}

func grammarJSONReply() string {
	obj := map[string]any{
		"summary":  "一句话概括",
		"backbone": "S + V + O",
		"chunks": []any{
			map[string]any{"label": "主语", "text": "Reading", "tone": "main"},
			map[string]any{"label": "谓语", "text": "makes", "tone": "main"},
		},
		"points": []any{map[string]any{"title": "主谓宾", "kind": "structure", "content": "说明句子主干"}},
		"words":  []any{map[string]any{"word": "reading", "pos": "n.", "meaning": "阅读", "collocations": []string{"reading comprehension"}}},
		"translation_review": "",
	}
	b, _ := json.Marshal(obj)
	return string(b)
}

func defaultReadingReply(n int, sys, user string) mockReply {
	usage := func(p, c int) *testUsage { return &testUsage{Prompt: p, Completion: c, Total: p + c} }
	switch mockKind(sys) {
	case "merged":
		return mockReply{Chunks: []string{"<translation>\n自然译文。\n</translation>\n<grammar>\n## 结构\n", "这是语法。\n</grammar>"}, Usage: usage(200, 80)}
	case "grammar":
		return mockReply{Chunks: splitRunes(grammarJSONReply()), Usage: usage(150, 50)}
	case "translate":
		return mockReply{Chunks: []string{"自然译文。"}, Usage: usage(100, 20)}
	case "followup":
		return mockReply{Chunks: []string{"这是追问回答。"}, Usage: usage(80, 15)}
	default:
		return mockReply{Chunks: []string{"OK"}, Usage: usage(10, 2)}
	}
}

type testReadingEnv struct {
	t     *testing.T
	dir   string
	b     *bridge
	s     *readingService
	srv   *httptest.Server
	base  string
	m1    *readingMock
	m2    *readingMock
}

func newTestReadingEnv(t *testing.T, fn1, fn2 func(int, string, string) mockReply) *testReadingEnv {
	t.Helper()
	if fn1 == nil {
		fn1 = defaultReadingReply
	}
	if fn2 == nil {
		fn2 = defaultReadingReply
	}
	m1 := newReadingMock(fn1)
	m2 := newReadingMock(fn2)
	dir := t.TempDir()
	cfg := &Config{
		Listen: "127.0.0.1:0", Mode: "auto", MaxTokens: 512, Timeout: 30,
		StateDir: filepath.Join(dir, "bridge"), DataDir: filepath.Join(dir, "bridge", "data"),
		Providers: []Provider{
			{ID: "mock1", Name: "模拟一", Type: "openai", BaseURL: m1.srv.URL, APIKey: "sk-test-read-one", Models: []ModelEntry{{ID: "model1", Name: "模型一"}}},
			{ID: "mock2", Name: "模拟二", Type: "openai", BaseURL: m2.srv.URL, APIKey: "sk-test-read-two", Models: []ModelEntry{{ID: "model2", Name: "模型二"}}},
		},
	}
	store, err := newStore(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	us, _ := loadUsageStore(filepath.Join(cfg.DataDir, "usage", "usage.json"))
	ps, _ := loadPromptStore(filepath.Join(cfg.DataDir, "prompts.json"))
	b := &bridge{cfg: cfg, client: &http.Client{}, store: store, usage: us, prompts: ps, jobs: newJobManager(), genSem: make(chan struct{}, 1)}
	rs, err := newReadingServiceAt(b, filepath.Join(dir, "reading"))
	if err != nil {
		t.Fatal(err)
	}
	b.reading = rs
	mux := http.NewServeMux()
	b.registerAPI(mux)
	b.registerReadingAPI(mux)
	srv := httptest.NewServer(mux)
	env := &testReadingEnv{t: t, dir: dir, b: b, s: rs, srv: srv, base: srv.URL, m1: m1, m2: m2}
	t.Cleanup(func() {
		if env.b.reading != nil {
			for _, j := range env.b.reading.jobsSnapshot() {
				if !isTerminalStatus(j.Status) {
					env.b.reading.cancelJob(j.ID)
				}
			}
			env.b.reading.mu.Lock()
			l := env.b.reading.lan
			env.b.reading.mu.Unlock()
			if l != nil {
				env.b.reading.stopLANObject(l)
			}
		}
		srv.Close()
		m1.close()
		m2.close()
	})
	return env
}

func rRequest(t *testing.T, method, url string, payload any) (int, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if payload != nil {
		raw, _ := json.Marshal(payload)
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func rpost(t *testing.T, url string, payload any) (int, map[string]any) {
	t.Helper()
	return rRequest(t, http.MethodPost, url, payload)
}

func rget(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	return rRequest(t, http.MethodGet, url, nil)
}

func m(v any) map[string]any {
	mm, _ := v.(map[string]any)
	return mm
}

func s(v any) string {
	x, _ := v.(string)
	return x
}

func f(v any) float64 {
	x, _ := v.(float64)
	return x
}

func b(v any) bool {
	x, _ := v.(bool)
	return x
}

func list(v any) []any {
	x, _ := v.([]any)
	return x
}

func waitReadingJob(t *testing.T, base, id string, timeout time.Duration) map[string]any {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		code, out := rget(t, base+"/api/reading/job?id="+id)
		if code != 200 {
			t.Fatalf("job get %d: %v", code, out)
		}
		job := m(out["job"])
		switch s(job["status"]) {
		case "done", "partial", "error", "cancelled", "interrupted":
			return job
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("精读任务 %s 未在 %v 内结束", id, timeout)
	return nil
}

func getReadingRecord(t *testing.T, base, id string) map[string]any {
	t.Helper()
	code, out := rget(t, base+"/api/reading/record?id="+id)
	if code != 200 {
		t.Fatalf("record get %d: %v", code, out)
	}
	return m(out["record"])
}

func startReadingTranslation(t *testing.T, env *testReadingEnv, text string, extra map[string]any) (string, string, map[string]any) {
	t.Helper()
	payload := map[string]any{"text": text}
	for k, v := range extra {
		payload[k] = v
	}
	code, out := rpost(t, env.base+"/api/reading/translate", payload)
	if code != 200 {
		t.Fatalf("translate %d: %v", code, out)
	}
	return s(out["record_id"]), s(out["job_id"]), out
}

func waitReadingTranslation(t *testing.T, env *testReadingEnv, text string, extra map[string]any) (string, map[string]any, map[string]any) {
	t.Helper()
	rid, jid, _ := startReadingTranslation(t, env, text, extra)
	job := waitReadingJob(t, env.base, jid, 8*time.Second)
	rec := getReadingRecord(t, env.base, rid)
	return rid, job, rec
}

func waitReadingGrammar(t *testing.T, env *testReadingEnv, rid string, extra map[string]any) map[string]any {
	t.Helper()
	payload := map[string]any{"record_id": rid}
	for k, v := range extra {
		payload[k] = v
	}
	code, out := rpost(t, env.base+"/api/reading/grammar", payload)
	if code != 200 {
		t.Fatalf("grammar %d: %v", code, out)
	}
	return waitReadingJob(t, env.base, s(out["job_id"]), 8*time.Second)
}

func updateTestSettings(t *testing.T, env *testReadingEnv, settings map[string]any) map[string]any {
	t.Helper()
	code, out := rpost(t, env.base+"/api/reading/settings", settings)
	if code != 200 {
		t.Fatalf("settings %d: %v", code, out)
	}
	return m(out["config"])
}

func updateTestTask(t *testing.T, env *testReadingEnv, task string, binding map[string]any) map[string]any {
	t.Helper()
	code, out := rpost(t, env.base+"/api/reading/task", map[string]any{"task": task, "binding": binding})
	if code != 200 {
		t.Fatalf("task %d: %v", code, out)
	}
	return m(out["config"])
}

// ---------------------------------------------------------------------------

func TestReadingTextHelpers(t *testing.T) {
	clean, warns := preprocessReadingText("Reading\nmakes us wiser.\nhyphen-\nated")
	if clean != "Reading makes us wiser. hyphenated" {
		t.Fatalf("unexpected clean text: %q", clean)
	}
	if len(warns) == 0 || !strings.Contains(warns[0], "换行") {
		t.Fatalf("expected layout warning, got %v", warns)
	}
	_, warns = preprocessReadingText("The r0le is clear | maybe.")
	joined := strings.Join(warns, "|")
	if !strings.Contains(joined, "OCR 混淆") || !strings.Contains(joined, "竖线") {
		t.Fatalf("expected ambiguous OCR warnings, got %v", warns)
	}
	clean, _ = preprocessReadingText("第一行\n第二行")
	if clean != "第一行第二行" {
		t.Fatalf("CJK lines should stay adjacent, got %q", clean)
	}
	cases := []struct {
		text string
		ok   bool
	}{
		{"Reading makes us wiser.", true},
		{"你好。", true},
		{"Reading makes us", false},
		{"Because he was tired,", false},
		{"He said \"hello.\"", true},
		{"(unclosed", false},
		{"She waited while the", false},
		{"", false},
	}
	for _, tc := range cases {
		ok, why := isTextComplete(tc.text)
		if ok != tc.ok {
			t.Errorf("complete(%q)=%v (%v), want %v", tc.text, ok, why, tc.ok)
		}
	}
}

func TestReadingBootstrapRedactionAndPrompts(t *testing.T) {
	env := newTestReadingEnv(t, nil, nil)
	code, out := rget(t, env.base+"/api/reading/bootstrap")
	if code != 200 || out["ok"] != true {
		t.Fatalf("bootstrap %d: %v", code, out)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "sk-test-read-one") || strings.Contains(string(raw), "sk-test-read-two") {
		t.Fatalf("bootstrap leaked API keys")
	}
	cfg := m(out["config"])
	if len(list(cfg["providers"])) != 2 {
		t.Fatalf("expected imported providers, got %v", cfg["providers"])
	}
	p := m(list(cfg["providers"])[0])
	if p["api_key"] != nil || p["has_key"] != true || p["usable"] != true || p["enabled"] != true {
		t.Fatalf("unexpected sanitized provider: %v", p)
	}
	settings := m(cfg["settings"])
	if s(settings["work_mode"]) != "on_demand" || f(settings["history_limit"]) != 100 || settings["context_enabled"] != false || settings["fallback_enabled"] != true || settings["stream"] != true {
		t.Fatalf("unexpected default settings: %v", settings)
	}
	tasks := m(cfg["tasks"])
	tb := m(tasks["translate"])
	if s(tb["primary"]) != "mock1/model1" || len(list(tb["fallbacks"])) != 1 || s(list(tb["fallbacks"])[0]) != "mock2/model2" {
		t.Fatalf("unexpected default binding: %v", tb)
	}
	code, pout := rget(t, env.base+"/api/reading/prompts")
	if code != 200 || len(list(pout["items"])) != 7 {
		t.Fatalf("prompts %d: %v", code, pout)
	}
	byID := map[string]map[string]any{}
	for _, rawItem := range list(pout["items"]) {
		it := m(rawItem)
		byID[s(it["id"])] = it
	}
	if !strings.Contains(s(byID["grammar_detailed"]["content"]), "必须严格遵守") {
		t.Fatalf("grammar detailed prompt missing output contract")
	}
	code, out = rpost(t, env.base+"/api/reading/prompts/save", map[string]any{"id": "translate", "content": "自定义翻译提示词：只输出译文。"})
	if code != 200 {
		t.Fatalf("prompt save %d: %v", code, out)
	}
	_ = out
	_, pout = rget(t, env.base+"/api/reading/prompts")
	for _, rawItem := range list(pout["items"]) {
		it := m(rawItem)
		if s(it["id"]) == "translate" && (it["is_custom"] != true || s(it["content"]) != "自定义翻译提示词：只输出译文。") {
			t.Fatalf("custom prompt not stored: %v", it)
		}
	}
	code, _ = rpost(t, env.base+"/api/reading/prompts/reset", map[string]any{"id": "translate"})
	if code != 200 {
		t.Fatalf("prompt reset failed")
	}
	_, pout = rget(t, env.base+"/api/reading/prompts")
	for _, rawItem := range list(pout["items"]) {
		it := m(rawItem)
		if s(it["id"]) == "translate" && (it["is_custom"] != false || !strings.Contains(s(it["content"]), "翻译助手")) {
			t.Fatalf("prompt not reset: %v", it)
		}
	}
	code, _ = rpost(t, env.base+"/api/reading/prompts/save", map[string]any{"id": "nope", "content": "x"})
	if code != 400 {
		t.Fatalf("invalid prompt id should be rejected, got %d", code)
	}
}

func TestReadingPureAndOnDemandModes(t *testing.T) {
	env := newTestReadingEnv(t, nil, nil)
	updateTestSettings(t, env, map[string]any{"work_mode": "pure"})
	rid, job, rec := waitReadingTranslation(t, env, "Reading makes us wiser.", nil)
	if s(job["status"]) != "done" || s(job["kind"]) != "translate" || s(job["translation"]) != "自然译文。" {
		t.Fatalf("pure translate job: %v", job)
	}
	if s(rec["translation"]) != "自然译文。" || s(rec["mode"]) != "pure" || s(rec["grammar_status"]) != "" || rec["grammar"] != nil {
		t.Fatalf("pure mode record unexpected: %v", rec)
	}
	if env.m1.countKind()["grammar"] != 0 || env.m1.countKind()["translate"] != 1 {
		t.Fatalf("pure mode must not call grammar: %v", env.m1.countKind())
	}
	if len(list(env.m1.snapshotCalls()[0].Body["messages"])) == 0 {
		t.Fatal("expected messages")
	}
	_ = rid

	env2 := newTestReadingEnv(t, nil, nil)
	rid, job, rec = waitReadingTranslation(t, env2, "Reading makes us wiser.", nil)
	if s(job["status"]) != "done" || s(rec["mode"]) != "on_demand" || s(rec["translation"]) != "自然译文。" {
		t.Fatalf("on-demand translate: %v %v", job, rec)
	}
	if env2.m1.countKind()["grammar"] != 0 {
		t.Fatalf("on-demand translate must not auto call grammar")
	}
	job = waitReadingGrammar(t, env2, rid, nil)
	if s(job["status"]) != "done" || b(job["grammar_cached"]) != false {
		t.Fatalf("on-demand grammar job: %v", job)
	}
	if env2.m1.countKind()["grammar"] != 1 {
		t.Fatalf("expected one grammar call: %v", env2.m1.countKind())
	}
	rec = getReadingRecord(t, env2.base, rid)
	gr := m(rec["grammar"])
	st := m(gr["structured"])
	if s(st["summary"]) != "一句话概括" || s(m(rec["translation_model"])["channel_id"]) != "mock1" {
		t.Fatalf("grammar result not saved: %v", rec)
	}
	// Changing the explanation depth invalidates the old analysis so the UI cannot
	// present a detailed result under a newly selected concise depth.
	code, out := rpost(t, env2.base+"/api/reading/translate", map[string]any{"record_id": rid, "depth": "concise"})
	if code != 200 {
		t.Fatalf("depth change translate %d: %v", code, out)
	}
	job = waitReadingJob(t, env2.base, s(out["job_id"]), 8*time.Second)
	if s(job["status"]) != "done" {
		t.Fatalf("depth change job: %v", job)
	}
	rec = getReadingRecord(t, env2.base, rid)
	if rec["grammar"] != nil || s(rec["grammar_status"]) != "" || s(rec["depth"]) != "concise" {
		t.Fatalf("depth change should clear stale grammar: %v", rec)
	}
	job = waitReadingGrammar(t, env2, rid, nil)
	if s(job["status"]) != "done" || env2.m1.countKind()["grammar"] != 2 {
		t.Fatalf("concise grammar after depth change: %v calls=%v", job, env2.m1.countKind())
	}
}

func TestReadingAutoParallelSerialMerged(t *testing.T) {
	// Parallel strategy: one translation and one independent grammar call.
	envP := newTestReadingEnv(t, nil, nil)
	updateTestSettings(t, envP, map[string]any{"work_mode": "auto", "auto_strategy": "parallel"})
	ridP, jobP, recP := waitReadingTranslation(t, envP, "Reading makes us wiser.", nil)
	if s(jobP["status"]) != "done" || s(jobP["strategy"]) != "parallel" {
		t.Fatalf("parallel job failed: %v", jobP)
	}
	if s(recP["translation"]) != "自然译文。" || m(m(recP["grammar"])["structured"])["summary"] != "一句话概括" {
		t.Fatalf("parallel results incomplete: %v", recP)
	}
	kinds := envP.m1.countKind()
	if kinds["translate"] != 1 || kinds["grammar"] != 1 {
		t.Fatalf("parallel call counts: %v", kinds)
	}
	_ = ridP

	// Serial strategy: grammar receives the completed translation.
	envS := newTestReadingEnv(t, nil, nil)
	updateTestSettings(t, envS, map[string]any{"work_mode": "auto", "auto_strategy": "serial"})
	_, jobS, recS := waitReadingTranslation(t, envS, "Reading makes us wiser.", nil)
	if s(jobS["status"]) != "done" || s(jobS["strategy"]) != "serial" {
		t.Fatalf("serial job failed: %v", jobS)
	}
	callsS := envS.m1.snapshotCalls()
	if len(callsS) != 2 || mockKind(callsS[0].Sys) != "translate" || mockKind(callsS[1].Sys) != "grammar" {
		t.Fatalf("serial call order unexpected: %d", len(callsS))
	}
	if !strings.Contains(callsS[1].User, "自然译文。") {
		t.Fatalf("serial grammar request should include translation: %s", callsS[1].User)
	}
	if s(recS["translation"]) != "自然译文。" || recS["grammar"] == nil {
		t.Fatalf("serial results: %v", recS)
	}

	// Merged strategy: exactly one upstream call with tags.
	envM := newTestReadingEnv(t, nil, nil)
	updateTestSettings(t, envM, map[string]any{"work_mode": "auto", "auto_strategy": "merged"})
	_, jobM, recM := waitReadingTranslation(t, envM, "Reading makes us wiser.", nil)
	if s(jobM["status"]) != "done" || s(jobM["strategy"]) != "merged" {
		t.Fatalf("merged job: %v", jobM)
	}
	if envM.m1.countKind()["merged"] != 1 || len(envM.m1.snapshotCalls()) != 1 {
		t.Fatalf("merged should use one call: %v", envM.m1.countKind())
	}
	if s(recM["translation"]) != "自然译文。" || !strings.Contains(s(m(recM["grammar"])["raw"]), "这是语法") {
		t.Fatalf("merged results: %v", recM)
	}
	if envM.s.cacheLen() != 0 {
		t.Fatalf("merged mode should not create ordinary grammar cache entries silently")
	}
}

func (s *readingService) cacheLen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.cache)
}

func TestReadingPartialParallelAndFailover(t *testing.T) {
	// Translation fails, grammar succeeds in parallel -> partial job, grammar kept.
	fnFailTrans := func(n int, sys, user string) mockReply {
		if mockKind(sys) == "translate" {
			return mockReply{Status: 500}
		}
		return defaultReadingReply(n, sys, user)
	}
	env := newTestReadingEnv(t, fnFailTrans, nil)
	updateTestSettings(t, env, map[string]any{"work_mode": "auto", "auto_strategy": "parallel", "fallback_enabled": false})
	updateTestTask(t, env, "translate", map[string]any{"primary": "mock1/model1", "fallbacks": []string{}, "max_tokens": 2048, "timeout_sec": 60, "max_retries": 0})
	_, job, rec := waitReadingTranslation(t, env, "Reading makes us wiser.", nil)
	if s(job["status"]) != "partial" || s(job["translate_status"]) != "error" || s(job["grammar_status"]) != "done" {
		t.Fatalf("expected partial auto job: %v", job)
	}
	if s(rec["translation_status"]) != "error" || s(rec["grammar_status"]) != "done" || s(rec["translation"]) != "" || rec["grammar"] == nil {
		t.Fatalf("partial results not preserved correctly: %v", rec)
	}

	// Failover: primary 503 -> secondary called, actual model recorded.
	fnUnavailable := func(n int, sys, user string) mockReply { return mockReply{Status: 503} }
	env2 := newTestReadingEnv(t, fnUnavailable, nil)
	updateTestTask(t, env2, "translate", map[string]any{"primary": "mock1/model1", "fallbacks": []string{"mock2/model2"}, "max_tokens": 2048, "timeout_sec": 60, "max_retries": 1})
	_, job2, rec2 := waitReadingTranslation(t, env2, "Reading makes us wiser.", nil)
	if s(job2["status"]) != "done" || b(job2["translation_fallback"]) != true {
		t.Fatalf("failover job: %v", job2)
	}
	if len(env2.m1.snapshotCalls()) != 1 || len(env2.m2.snapshotCalls()) != 1 {
		t.Fatalf("failover call counts m1=%d m2=%d", len(env2.m1.snapshotCalls()), len(env2.m2.snapshotCalls()))
	}
	if s(m(rec2["translation_model"])["channel_id"]) != "mock2" || b(rec2["translation_fallback"]) != true {
		t.Fatalf("used model not recorded: %v", rec2["translation_model"])
	}
	_, uout := rget(t, env2.base+"/api/reading/usage")
	us := m(uout["summary"])
	if f(us["actual_total"]) != 120 || f(us["actual_requests"]) != 1 || f(us["requests"]) < 2 || f(us["failed"]) < 1 {
		t.Fatalf("failover usage accounting unexpected: %v", us)
	}

	// 401 is not retried or failed over.
	envAuth := newTestReadingEnv(t, func(n int, sys, user string) mockReply { return mockReply{Status: 401} }, nil)
	_, jobA, recA := waitReadingTranslation(t, envAuth, "Reading makes us wiser.", nil)
	if s(jobA["status"]) != "error" || !strings.Contains(s(jobA["error"]), "鉴权") {
		t.Fatalf("401 should fail clearly: %v", jobA)
	}
	if len(envAuth.m2.snapshotCalls()) != 0 || len(envAuth.m1.snapshotCalls()) != 1 {
		t.Fatalf("401 must not fail over: m1=%d m2=%d", len(envAuth.m1.snapshotCalls()), len(envAuth.m2.snapshotCalls()))
	}
	if s(recA["translation_status"]) != "error" {
		t.Fatalf("auth failure status: %v", recA["translation_status"])
	}

	// Partial stream followed by disconnect must not append another model.
	envPart := newTestReadingEnv(t, func(n int, sys, user string) mockReply {
		return mockReply{Chunks: []string{"PARTIAL_MARKER"}, Cut: true}
	}, nil)
	_, jobP, recP := waitReadingTranslation(t, envPart, "Reading makes us wiser.", nil)
	if s(jobP["status"]) != "error" || !strings.Contains(s(jobP["error"]), "保留") {
		t.Fatalf("partial stream job: %v", jobP)
	}
	if s(recP["translation"]) != "PARTIAL_MARKER" || s(recP["translation_status"]) != "error" {
		t.Fatalf("partial text not preserved: %v", recP)
	}
	if len(envPart.m1.snapshotCalls()) != 1 || len(envPart.m2.snapshotCalls()) != 0 {
		t.Fatalf("partial stream must not fail over: m1=%d m2=%d", len(envPart.m1.snapshotCalls()), len(envPart.m2.snapshotCalls()))
	}

	// Bounded retries on same primary when fallback is disabled.
	envRetry := newTestReadingEnv(t, func(n int, sys, user string) mockReply { return mockReply{Status: 503} }, nil)
	updateTestSettings(t, envRetry, map[string]any{"fallback_enabled": false})
	updateTestTask(t, envRetry, "translate", map[string]any{"primary": "mock1/model1", "fallbacks": []string{}, "max_tokens": 2048, "timeout_sec": 60, "max_retries": 2})
	_, jobR, _ := waitReadingTranslation(t, envRetry, "Reading makes us wiser.", nil)
	if s(jobR["status"]) != "error" || len(envRetry.m1.snapshotCalls()) != 3 || len(envRetry.m2.snapshotCalls()) != 0 {
		t.Fatalf("bounded retry mismatch: job=%s calls=%d", s(jobR["status"]), len(envRetry.m1.snapshotCalls()))
	}
}

func TestReadingCancelAndFollowup(t *testing.T) {
	env := newTestReadingEnv(t, func(n int, sys, user string) mockReply {
		if mockKind(sys) == "translate" {
			return mockReply{Chunks: []string{"部分译文", "完整译文"}, ChunkDelay: 700 * time.Millisecond, Usage: &testUsage{Prompt: 50, Completion: 10, Total: 60}}
		}
		return defaultReadingReply(n, sys, user)
	}, nil)
	rid, jid, _ := startReadingTranslation(t, env, "Reading makes us wiser.", nil)
	deadline := time.Now().Add(3 * time.Second)
	gotPartial := false
	for time.Now().Before(deadline) {
		_, out := rget(t, env.base+"/api/reading/job?id="+jid)
		job := m(out["job"])
		if strings.Contains(s(job["translation"]), "部分译文") {
			gotPartial = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !gotPartial {
		t.Fatalf("did not observe partial translation")
	}
	code, _ := rpost(t, env.base+"/api/reading/job/cancel", map[string]any{"job_id": jid})
	if code != 200 {
		t.Fatalf("cancel failed: %d", code)
	}
	job := waitReadingJob(t, env.base, jid, 5*time.Second)
	if s(job["status"]) != "cancelled" {
		t.Fatalf("job should be cancelled, got %v", job)
	}
	rec := getReadingRecord(t, env.base, rid)
	if s(rec["translation"]) != "部分译文" || s(rec["translation_status"]) != "cancelled" || s(rec["translation_error"]) == "" {
		t.Fatalf("cancel should preserve partial text: %v", rec)
	}

	// Followup after a completed translation/grammar (new env with fast replies).
	env2 := newTestReadingEnv(t, nil, nil)
	rid2, _, rec2 := waitReadingTranslation(t, env2, "Reading makes us wiser.", nil)
	_ = rec2
	// First ask grammar so followup can use it, then ask a question.
	waitReadingGrammar(t, env2, rid2, nil)
	code, out := rpost(t, env2.base+"/api/reading/followup", map[string]any{"record_id": rid2, "question": "为什么这里用 makes？"})
	if code != 200 {
		t.Fatalf("followup start %d: %v", code, out)
	}
	fj := waitReadingJob(t, env2.base, s(out["job_id"]), 6*time.Second)
	if s(fj["status"]) != "done" || s(fj["content"]) != "这是追问回答。" || s(fj["kind"]) != "followup" {
		t.Fatalf("followup job: %v", fj)
	}
	rec2 = getReadingRecord(t, env2.base, rid2)
	fps := list(rec2["followups"])
	if len(fps) != 1 || s(m(fps[0])["answer"]) != "这是追问回答。" || s(m(fps[0])["status"]) != "done" {
		t.Fatalf("followup not persisted: %v", fps)
	}
	// Second followup request should include the previous Q/A but not the pending one.
	code, out = rpost(t, env2.base+"/api/reading/followup", map[string]any{"record_id": rid2, "question": "第二个问题"})
	if code != 200 {
		t.Fatalf("followup 2 %d: %v", code, out)
	}
	waitReadingJob(t, env2.base, s(out["job_id"]), 6*time.Second)
	calls := env2.m1.snapshotCalls()
	var followupUsers []string
	for _, c := range calls {
		if mockKind(c.Sys) == "followup" {
			followupUsers = append(followupUsers, c.User)
		}
	}
	if len(followupUsers) != 2 || !strings.Contains(followupUsers[1], "为什么这里用 makes？") || !strings.Contains(followupUsers[1], "这是追问回答。") || !strings.Contains(followupUsers[1], "第二个问题") {
		t.Fatalf("followup history prompt unexpected: %q", followupUsers)
	}
}

func TestReadingCacheRestartAndInvalidation(t *testing.T) {
	env := newTestReadingEnv(t, nil, nil)
	rid, _, _ := waitReadingTranslation(t, env, "Reading makes us wiser.", nil)
	job := waitReadingGrammar(t, env, rid, nil)
	if s(job["status"]) != "done" || b(job["grammar_cached"]) != false || env.m1.countKind()["grammar"] != 1 {
		t.Fatalf("first grammar failed: %v", job)
	}
	job = waitReadingGrammar(t, env, rid, nil)
	if s(job["status"]) != "done" || b(job["grammar_cached"]) != true || env.m1.countKind()["grammar"] != 1 {
		t.Fatalf("second grammar should hit cache: %v calls=%v", job, env.m1.countKind())
	}
	rec := getReadingRecord(t, env.base, rid)
	if m(rec["grammar"])["cached"] != true || m(m(rec["grammar"])["structured"])["summary"] != "一句话概括" {
		t.Fatalf("cached grammar record: %v", rec["grammar"])
	}
	// Restart reading service with same directory: cache persists.
	rs2, err := newReadingServiceAt(env.b, env.s.dir)
	if err != nil {
		t.Fatal(err)
	}
	env.b.reading = rs2
	env.s = rs2
	job = waitReadingGrammar(t, env, rid, nil)
	if s(job["status"]) != "done" || b(job["grammar_cached"]) != true || env.m1.countKind()["grammar"] != 1 {
		t.Fatalf("persistent cache did not hit after restart: %v", job)
	}
	// Prompt version invalidation.
	code, _ := rpost(t, env.base+"/api/reading/prompts/save", map[string]any{"id": "grammar_detailed", "content": "自定义语法系统提示：只输出合法 JSON，分析句子结构。"})
	if code != 200 {
		t.Fatalf("save grammar prompt failed")
	}
	job = waitReadingGrammar(t, env, rid, nil)
	if b(job["grammar_cached"]) != false || env.m1.countKind()["grammar"] != 2 {
		t.Fatalf("changed prompt should miss cache: %v calls=%v", job, env.m1.countKind())
	}
	job = waitReadingGrammar(t, env, rid, nil)
	if b(job["grammar_cached"]) != true || env.m1.countKind()["grammar"] != 2 {
		t.Fatalf("changed prompt should cache new result: %v", job)
	}
	// Force skips read but refreshes cache.
	job = waitReadingGrammar(t, env, rid, map[string]any{"force": true})
	if b(job["grammar_cached"]) != false || env.m1.countKind()["grammar"] != 3 {
		t.Fatalf("force should call model: %v calls=%v", job, env.m1.countKind())
	}
	// Cache disabled: no hit, no new cache entry from subsequent call.
	updateTestSettings(t, env, map[string]any{"cache_enabled": false})
	job = waitReadingGrammar(t, env, rid, nil)
	if b(job["grammar_cached"]) != false || env.m1.countKind()["grammar"] != 4 {
		t.Fatalf("cache disabled should call model: %v calls=%v", job, env.m1.countKind())
	}
	// Depth changes the cache key (fresh env / re-enable cache).
	env3 := newTestReadingEnv(t, nil, nil)
	rid3, _, _ := waitReadingTranslation(t, env3, "Reading makes us wiser.", nil)
	waitReadingGrammar(t, env3, rid3, map[string]any{"depth": "detailed"})
	job = waitReadingGrammar(t, env3, rid3, map[string]any{"depth": "concise"})
	if b(job["grammar_cached"]) != false || env3.m1.countKind()["grammar"] != 2 {
		t.Fatalf("depth should be part of cache key: %v", job)
	}
	// LRU cap for direct cache writes.
	for i := 0; i < readingDefaultCacheEntries+15; i++ {
		env3.s.cacheSet(fmt.Sprintf("unit-key-%03d", i), GrammarCacheEntry{Raw: "{}"})
	}
	if env3.s.cacheLen() > readingDefaultCacheEntries {
		t.Fatalf("cache exceeded cap: %d", env3.s.cacheLen())
	}
}

func TestReadingContextDefaultOffAndEnable(t *testing.T) {
	fn := func(n int, sys, user string) mockReply {
		if mockKind(sys) == "translate" {
			if n == 1 {
				return mockReply{Chunks: []string{"FIRST_TRANSLATION"}, Usage: &testUsage{10, 5, 15}}
			}
			if n == 2 {
				return mockReply{Chunks: []string{"SECOND_TRANSLATION"}, Usage: &testUsage{10, 5, 15}}
			}
			return mockReply{Chunks: []string{"THIRD_TRANSLATION"}, Usage: &testUsage{10, 5, 15}}
		}
		return defaultReadingReply(n, sys, user)
	}
	env := newTestReadingEnv(t, fn, nil)
	_, _, rec1 := waitReadingTranslation(t, env, "First sentence.", map[string]any{"new_session": true})
	if s(rec1["article_id"]) == "" || s(rec1["source_lang"]) != "auto" || s(rec1["target_lang"]) != "zh-Hans" {
		t.Fatalf("first record defaults: %v", rec1)
	}
	_, _, rec2 := waitReadingTranslation(t, env, "Second sentence.", nil)
	rec2 = getReadingRecord(t, env.base, rec2["id"].(string))
	if s(rec2["article_id"]) != s(rec1["article_id"]) {
		t.Fatalf("second input should reuse active article unless new_session")
	}
	// Session recovery must return the active article's records in chronological order.
	code, sess := rget(t, env.base+"/api/reading/session")
	if code != 200 {
		t.Fatalf("session get %d: %v", code, sess)
	}
	sessRecords, _ := sess["records"].([]any)
	if len(sessRecords) != 2 || s(m(sessRecords[len(sessRecords)-1])["id"]) != s(rec2["id"]) {
		t.Fatalf("session should return both active-article records: %v", sess)
	}
	// Stored text must not include history by default.
	clean2, _ := preprocessReadingText("Second sentence.")
	if s(rec2["raw_text"]) != "Second sentence." || s(rec2["cleaned_text"]) != clean2 || s(rec2["submitted_text"]) != clean2 {
		t.Fatalf("stored text fields: %v", rec2)
	}
	code, out := rpost(t, env.base+"/api/reading/session/clear", map[string]any{})
	if code != 200 || s(m(out["active"])["article_id"]) == s(rec1["article_id"]) {
		t.Fatalf("new article failed: %v %v", code, out)
	}
	// Start a fresh article and test context disabled vs enabled.
	ridA, _, recA := waitReadingTranslation(t, env, "Context base sentence.", map[string]any{"new_session": true})
	_ = ridA
	_ = recA
	_, _, recB := waitReadingTranslation(t, env, "Context follow sentence.", nil)
	calls := env.m1.snapshotCalls()
	translateUsers := []string{}
	for _, c := range calls {
		if mockKind(c.Sys) == "translate" {
			translateUsers = append(translateUsers, c.User)
		}
	}
	if len(translateUsers) != 4 {
		t.Fatalf("unexpected translate calls: %d", len(translateUsers))
	}
	for _, u := range translateUsers {
		if strings.Contains(u, "FIRST_TRANSLATION") || strings.Contains(u, "SECOND_TRANSLATION") || strings.Contains(u, "同篇上下文") {
			t.Fatalf("context enabled by default or history leaked: %s", u)
		}
	}
	_ = recB
	cfg := updateTestSettings(t, env, map[string]any{"context_enabled": true, "context_length": 2, "context_token_budget": 1200})
	if m(cfg["settings"])["context_enabled"] != true {
		t.Fatalf("settings update didn't enable context")
	}
	// New article with two prior records, then a third within same article.
	ridC1, _, _ := waitReadingTranslation(t, env, "Alpha sentence.", map[string]any{"new_session": true})
	waitReadingGrammar(t, env, ridC1, nil)
	ridC2, _, _ := waitReadingTranslation(t, env, "Beta sentence.", nil)
	_, _, recC3 := waitReadingTranslation(t, env, "Gamma sentence.", nil)
	calls = env.m1.snapshotCalls()
	lastTranslateUser := ""
	for i := len(calls) - 1; i >= 0; i-- {
		if mockKind(calls[i].Sys) == "translate" {
			lastTranslateUser = calls[i].User
			break
		}
	}
	if !strings.Contains(lastTranslateUser, "同篇上下文") || !strings.Contains(lastTranslateUser, "Alpha sentence.") || !strings.Contains(lastTranslateUser, "Beta sentence.") {
		t.Fatalf("enabled context missing prior records: %s", lastTranslateUser)
	}
	if strings.Contains(lastTranslateUser, "Context base sentence.") || strings.Contains(lastTranslateUser, "Context follow sentence.") {
		t.Fatalf("context leaked across articles: %s", lastTranslateUser)
	}
	if f(recC3["context_count"]) != 2 || len(list(recC3["context_used_ids"])) != 2 {
		t.Fatalf("third record context fields: %v", recC3)
	}
	_ = ridC2
}

func TestReadingUsageEstimatedAndExport(t *testing.T) {
	fn := func(n int, sys, user string) mockReply {
		if mockKind(sys) == "translate" {
			if n == 1 {
				return mockReply{Chunks: []string{"自然译文。"}, Usage: &testUsage{Prompt: 100, Completion: 20, Total: 120}}
			}
			return mockReply{Chunks: []string{"估算译文。"}} // no usage object
		}
		return defaultReadingReply(n, sys, user)
	}
	env := newTestReadingEnv(t, fn, nil)
	rid1, _, _ := waitReadingTranslation(t, env, "First calculation text.", nil)
	_, _, rec2 := waitReadingTranslation(t, env, "Second calculation text with more words.", nil)
	if s(rec2["translation"]) != "估算译文。" {
		t.Fatalf("second translation missing: %v", rec2)
	}
	_ = rid1
	code, out := rget(t, env.base+"/api/reading/usage")
	if code != 200 {
		t.Fatalf("usage %d", code)
	}
	us := m(out["summary"])
	if f(us["requests"]) != 2 || f(us["actual_requests"]) != 1 || f(us["estimated_requests"]) != 1 || f(us["unknown_requests"]) != 0 {
		t.Fatalf("usage categories wrong: %v", us)
	}
	if f(us["actual_prompt"]) != 100 || f(us["actual_completion"]) != 20 || f(us["actual_total"]) != 120 || f(us["estimated_total"]) <= 0 {
		t.Fatalf("usage token totals wrong: %v", us)
	}
	if f(us["estimated_total"]) == f(us["actual_total"]) {
		t.Fatalf("estimated and actual must stay distinct: %v", us)
	}
	if len(list(out["recent"])) != 2 {
		t.Fatalf("recent usage length: %d", len(list(out["recent"])))
	}

	// Export files: default redacted; secrets only with explicit confirmation.
	code, out = rget(t, env.base+"/api/reading/export?format=json&scope=config")
	if code != 200 {
		t.Fatalf("export config %d: %v", code, out)
	}
	content := s(out["content"])
	if strings.Contains(content, "sk-test-read-one") || strings.Contains(content, "sk-test-read-two") || strings.Contains(content, `"api_key"`) {
		t.Fatalf("redacted config export leaked key material")
	}
	code, _ = rget(t, env.base+"/api/reading/export?format=json&scope=config&secrets=1")
	if code != 400 {
		t.Fatalf("secret export without confirm should be rejected, got %d", code)
	}
	code, out = rget(t, env.base+"/api/reading/export?format=json&scope=config&secrets=1&confirm=EXPORT_SECRETS")
	if code != 200 || !strings.Contains(s(out["content"]), "sk-test-read-one") || !strings.Contains(s(out["filename"]), "secrets") {
		t.Fatalf("confirmed secret export did not contain config (status %d)", code)
	}
	code, out = rget(t, env.base+"/api/reading/export?format=json&scope=all")
	if code != 200 {
		t.Fatalf("export all %d", code)
	}
	all := s(out["content"])
	if !strings.Contains(all, "Second calculation text") || !strings.Contains(all, "prompts") || !strings.Contains(all, "usage") || strings.Contains(all, "sk-test-read-one") {
		t.Fatalf("all export incomplete or leaked")
	}
	code, out = rget(t, env.base+"/api/reading/export?format=md&scope=records")
	if code != 200 || !strings.Contains(s(out["content"]), "估算译文。") {
		t.Fatalf("md export failed: %d", code)
	}
	code, out = rget(t, env.base+"/api/reading/export?format=csv&scope=records")
	if code != 200 || !strings.Contains(s(out["content"]), "raw_text") {
		t.Fatalf("csv export failed: %d", code)
	}
	code, out = rget(t, env.base+"/api/reading/export?format=json&scope=records&save=1")
	if code != 200 {
		t.Fatalf("save export failed: %d %v", code, out)
	}
	path := s(out["path"])
	if !strings.HasPrefix(path, env.s.exportsDir()) {
		t.Fatalf("unexpected export path: %s", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("export file missing or wrong perms: %v %v", err, info)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("export file perms = %o, want 600", info.Mode().Perm())
	}
	fileRaw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(fileRaw), "Estimating") && !strings.Contains(string(fileRaw), "估算译文") && !strings.Contains(string(fileRaw), "records") {
		t.Fatalf("export file content invalid: %v", err)
	}
	code, _ = rget(t, env.base+"/api/reading/export?format=xml&scope=records")
	if code != 400 {
		t.Fatalf("invalid export format must be rejected")
	}
}

func TestReadingEditFavoritesWordsHistory(t *testing.T) {
	env := newTestReadingEnv(t, nil, nil)
	rid, _, rec := waitReadingTranslation(t, env, "Reading makes us wiser.", nil)
	waitReadingGrammar(t, env, rid, nil)
	// Edit changes submitted text, keeps OCR raw text, clears stale outputs.
	code, out := rpost(t, env.base+"/api/reading/record/edit", map[string]any{"record_id": rid, "text": "Reading makes us much wiser."})
	if code != 200 {
		t.Fatalf("edit %d: %v", code, out)
	}
	rec = m(out["record"])
	if s(rec["raw_text"]) != "Reading makes us wiser." || s(rec["edited_text"]) != "Reading makes us much wiser." || rec["edited"] != true || s(rec["translation"]) != "" || rec["grammar"] != nil || s(rec["translation_status"]) != "draft" {
		t.Fatalf("edit did not preserve raw/clear stale outputs: %v", rec)
	}
	code, out = rpost(t, env.base+"/api/reading/translate", map[string]any{"record_id": rid})
	if code != 200 {
		t.Fatalf("retranslate edit %d: %v", code, out)
	}
	waitReadingJob(t, env.base, s(out["job_id"]), 6*time.Second)
	rec = getReadingRecord(t, env.base, rid)
	if s(rec["submitted_text"]) != "Reading makes us much wiser." || s(rec["translation"]) != "自然译文。" || s(rec["raw_text"]) != "Reading makes us wiser." {
		t.Fatalf("edited submission fields: %v", rec)
	}
	// Favorites snapshot independent from history clear.
	code, out = rpost(t, env.base+"/api/reading/favorite", map[string]any{"record_id": rid})
	if code != 200 || out["favorited"] != true {
		t.Fatalf("favorite toggle: %d %v", code, out)
	}
	fav := m(out["favorite"])
	favID := s(fav["id"])
	_, out = rpost(t, env.base+"/api/reading/favorite/note", map[string]any{"id": favID, "note": "重点长难句"})
	if code != 200 || s(m(m(out["favorite"])["snapshot"])["raw_text"]) == "" {
		t.Fatalf("favorite note failed")
	}
	_, favOut := rget(t, env.base+"/api/reading/favorites")
	if len(list(favOut["items"])) != 1 {
		t.Fatalf("favorites list: %v", favOut)
	}
	code, _ = rpost(t, env.base+"/api/reading/history/clear", map[string]any{"confirm": true})
	if code != 200 {
		t.Fatalf("history clear failed")
	}
	_, hist := rget(t, env.base+"/api/reading/history")
	if f(hist["total"]) != 0 {
		t.Fatalf("history clear left records: %v", hist)
	}
	_, favOut = rget(t, env.base+"/api/reading/favorites")
	if len(list(favOut["items"])) != 1 || s(m(m(list(favOut["items"])[0])["snapshot"])["raw_text"]) != "Reading makes us wiser." {
		t.Fatalf("favorite should survive history clear: %v", favOut)
	}
	// Recreate a record for word tests.
	rid2, _, _ := waitReadingTranslation(t, env, "Reading improves vocabulary.", nil)
	code, out = rpost(t, env.base+"/api/reading/words/save", map[string]any{
		"word": "reading", "phonetic": "/ˈriːdɪŋ/", "pos": "n.", "context_meaning": "阅读", "common_meaning": "阅读；读物",
		"collocations": []string{"reading comprehension"}, "source_sentence": "Reading improves vocabulary.", "source_record_id": rid2, "note": "重点词汇",
	})
	if code != 200 || s(m(out["word"])["normalized"]) != "reading" {
		t.Fatalf("word save: %d %v", code, out)
	}
	wordID := s(m(out["word"])["id"])
	code, _ = rpost(t, env.base+"/api/reading/words/save", map[string]any{"word": "reading", "context_meaning": "阅读", "source_sentence": "Reading improves vocabulary.", "note": "更新笔记"})
	if code != 200 {
		t.Fatalf("word dedupe update failed")
	}
	_, wout := rget(t, env.base+"/api/reading/words?query=reading")
	if len(list(wout["items"])) != 1 || s(m(list(wout["items"])[0])["note"]) != "更新笔记" {
		t.Fatalf("word list/update: %v", wout)
	}
	_, out = rpost(t, env.base+"/api/reading/words/note", map[string]any{"id": wordID, "note": "再次更新"})
	if s(m(out["word"])["note"]) != "再次更新" {
		t.Fatalf("word note update: %v", out)
	}
	code, _ = rpost(t, env.base+"/api/reading/words/delete", map[string]any{"id": wordID, "confirm": true})
	if code != 200 {
		t.Fatalf("word delete failed")
	}
	_, wout = rget(t, env.base+"/api/reading/words")
	if f(wout["total"]) != 0 {
		t.Fatalf("word delete left item: %v", wout)
	}
	// History search.
	_, hist = rget(t, env.base+"/api/reading/history?query=vocabulary")
	if f(hist["total"]) != 1 || s(m(list(hist["items"])[0])["id"]) != rid2 {
		t.Fatalf("history search: %v", hist)
	}
}

func TestReadingConfigChannelsBackupImport(t *testing.T) {
	env := newTestReadingEnv(t, nil, nil)
	// Save a new channel; key must not come back in the response/state.
	code, out := rpost(t, env.base+"/api/reading/channels/save", map[string]any{
		"id": "custom", "name": "自定义渠道", "type": "openai", "base_url": env.m1.srv.URL, "api_key": "sk-custom-secret-value",
		"models": []map[string]any{{"id": "cm", "name": "自定义模型"}},
	})
	if code != 200 || s(out["id"]) != "custom" {
		t.Fatalf("channel save %d: %v", code, out)
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "sk-custom-secret-value") {
		t.Fatalf("channel save response leaked API key")
	}
	// Editing with blank key keeps existing key; headers nil keeps headers.
	code, out = rpost(t, env.base+"/api/reading/channels/save", map[string]any{
		"id": "custom", "name": "自定义渠道改名", "type": "openai", "base_url": env.m1.srv.URL, "api_key": "",
		"models": []map[string]any{{"id": "cm", "name": "自定义模型"}},
	})
	if code != 200 {
		t.Fatalf("channel edit %d: %v", code, out)
	}
	env.s.mu.Lock()
	var gotKey string
	for _, p := range env.s.cfg.Providers {
		if p.ID == "custom" {
			gotKey = p.APIKey
		}
	}
	env.s.mu.Unlock()
	if gotKey != "sk-custom-secret-value" {
		t.Fatalf("blank key on edit did not preserve existing key")
	}
	// Toggle disabled and re-enable.
	code, out = rpost(t, env.base+"/api/reading/channels/toggle", map[string]any{"id": "custom", "enabled": false})
	if code != 200 {
		t.Fatalf("toggle failed")
	}
	foundDisabled := false
	for _, rawP := range list(m(out["config"])["providers"]) {
		p := m(rawP)
		if s(p["id"]) == "custom" && p["enabled"] == false {
			foundDisabled = true
		}
	}
	if !foundDisabled {
		t.Fatalf("disabled channel not reflected")
	}
	rpost(t, env.base+"/api/reading/channels/toggle", map[string]any{"id": "custom", "enabled": true})
	// Delete custom channel.
	code, out = rpost(t, env.base+"/api/reading/channels/delete", map[string]any{"id": "custom", "confirm": true})
	if code != 200 {
		t.Fatalf("channel delete %d: %v", code, out)
	}
	for _, rawP := range list(m(out["config"])["providers"]) {
		if s(m(rawP)["id"]) == "custom" {
			t.Fatalf("channel not deleted")
		}
	}
	// Test existing channel model (nonstream path).
	code, out = rpost(t, env.base+"/api/reading/channels/test", map[string]any{"provider_id": "mock1", "model_id": "model1"})
	if code != 200 || out["ok"] != true || s(out["reply"]) != "OK" {
		t.Fatalf("channel test: %d %v", code, out)
	}
	// Backups and manual backup.
	code, out = rget(t, env.base+"/api/reading/config/backups")
	if code != 200 || len(list(out["items"])) == 0 {
		t.Fatalf("expected automatic backups: %v", out)
	}
	code, out = rpost(t, env.base+"/api/reading/config/backup", map[string]any{})
	if code != 200 || s(out["name"]) == "" {
		t.Fatalf("manual backup failed: %v", out)
	}
	backupName := s(out["name"])
	// Change settings then restore backup.
	updateTestSettings(t, env, map[string]any{"depth": "concise"})
	code, out = rpost(t, env.base+"/api/reading/config/restore", map[string]any{"name": backupName, "confirm": true})
	if code != 200 || s(m(m(out["config"])["settings"])["depth"]) != "detailed" {
		t.Fatalf("restore backup failed: %d %v", code, out)
	}
	// Import valid config (redacted key should be merged from existing config).
	env.s.mu.Lock()
	cfgSnap := cloneReadingConfig(env.s.cfg)
	env.s.mu.Unlock()
	for i := range cfgSnap.Providers {
		cfgSnap.Providers[i].APIKey = ""
	}
	cfgSnap.Settings.Depth = "gaokao"
	importRaw, _ := json.Marshal(cfgSnap)
	if err := os.WriteFile(filepath.Join(env.s.dir, "import.json"), importRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	code, out = rpost(t, env.base+"/api/reading/config/import-check", map[string]any{})
	if code != 200 || s(m(out["result"])["status"]) != "applied" || s(m(m(out["config"])["settings"])["depth"]) != "gaokao" {
		t.Fatalf("import applied: %d %v", code, out)
	}
	env.s.mu.Lock()
	for _, p := range env.s.cfg.Providers {
		if p.ID == "mock1" && p.APIKey != "sk-test-read-one" {
			env.s.mu.Unlock()
			t.Fatalf("redacted import failed to preserve key")
		}
	}
	env.s.mu.Unlock()
	// Invalid import: leaves existing config in place and marks error.
	if err := os.WriteFile(filepath.Join(env.s.dir, "import.json"), []byte(`{"version":1,"providers":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out = rpost(t, env.base+"/api/reading/config/import-check", map[string]any{})
	if code != 200 || s(m(out["result"])["status"]) != "error" || len(list(m(out["config"])["providers"])) != 2 {
		t.Fatalf("invalid import handling: %d %v", code, out)
	}
	_, resOut := rget(t, env.base+"/api/reading/config/import-result")
	if s(m(resOut["result"])["status"]) != "error" || resOut["import_pending"] != false {
		t.Fatalf("import result: %v", resOut)
	}
	// Invalid channel input rejected.
	code, _ = rpost(t, env.base+"/api/reading/channels/save", map[string]any{"id": "bad id", "name": "bad", "type": "openai", "base_url": "ftp://x", "models": []any{}})
	if code != 400 {
		t.Fatalf("invalid channel should be rejected, got %d", code)
	}
}

func TestReadingLAN(t *testing.T) {
	t.Setenv("AIREADING_LAN_LISTEN", "127.0.0.1:0")
	env := newTestReadingEnv(t, nil, nil)
	code, out := rget(t, env.base+"/api/reading/lan/status")
	if code != 200 || m(out["lan"])["running"] != false {
		t.Fatalf("lan should be off by default: %d %v", code, out)
	}
	code, out = rpost(t, env.base+"/api/reading/lan/start", map[string]any{"idle_minutes": 5, "lifetime_minutes": 15})
	if code != 200 || out["ok"] != true {
		t.Fatalf("lan start %d: %v", code, out)
	}
	lan := m(out["lan"])
	pairCode := s(lan["pairing_code"])
	if matched, _ := regexp.MatchString(`^\d{6}$`, pairCode); !matched || len(list(lan["urls"])) != 1 {
		t.Fatalf("bad lan start info: %v", lan)
	}
	lanBase := strings.TrimSuffix(s(list(lan["urls"])[0]), "/")
	// Page is served without auth.
	resp, err := http.Get(lanBase + "/")
	if err != nil {
		t.Fatal(err)
	}
	pageRaw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(pageRaw), "AI 精读 · 局域网管理") {
		t.Fatalf("lan page not served: %d", resp.StatusCode)
	}
	// Cookie jar for login.
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Timeout: 10 * time.Second, Jar: jar}
	lanReq := func(method, path string, payload any, csrf string) (int, []byte) {
		var rdr io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, lanBase+path, rdr)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("lan %s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, raw
	}
	// Wrong code rejected, correct code issues cookie + csrf.
	code, raw := lanReq(http.MethodPost, "/api/lan/login", map[string]any{"code": "000000"}, "")
	if code != 401 {
		t.Fatalf("wrong code should be 401, got %d %s", code, raw)
	}
	code, raw = lanReq(http.MethodPost, "/api/lan/login", map[string]any{"code": pairCode}, "")
	if code != 200 {
		t.Fatalf("login failed: %d %s", code, raw)
	}
	var loginResp map[string]any
	_ = json.Unmarshal(raw, &loginResp)
	csrf := s(loginResp["csrf"])
	if csrf == "" {
		t.Fatalf("missing csrf")
	}
	// State requires auth, contains sanitized config, no API keys.
	code, raw = lanReq(http.MethodGet, "/api/lan/state", nil, "")
	if code != 200 {
		t.Fatalf("state %d %s", code, raw)
	}
	if strings.Contains(string(raw), "sk-test-read-one") || strings.Contains(string(raw), "sk-test-read-two") || strings.Contains(string(raw), `"api_key"`) {
		t.Fatalf("LAN state leaked secret material")
	}
	var state map[string]any
	_ = json.Unmarshal(raw, &state)
	if state["ok"] != true || s(state["csrf"]) == "" || len(list(m(state["config"])["providers"])) != 2 {
		t.Fatalf("LAN state malformed")
	}
	// Mutating request without CSRF forbidden, with CSRF allowed.
	code, _ = lanReq(http.MethodPost, "/api/reading/settings", map[string]any{"depth": "concise"}, "")
	if code != 403 {
		t.Fatalf("POST without CSRF should be 403, got %d", code)
	}
	code, raw = lanReq(http.MethodPost, "/api/reading/settings", map[string]any{"depth": "concise"}, csrf)
	if code != 200 {
		t.Fatalf("settings with CSRF %d %s", code, raw)
	}
	code, raw = lanReq(http.MethodGet, "/api/lan/state", nil, "")
	_ = json.Unmarshal(raw, &state)
	st := m(m(state["config"])["settings"])
	if s(st["depth"]) != "concise" || st["stream"] != true || st["fallback_enabled"] != true {
		t.Fatalf("LAN settings did not preserve omitted booleans: %v", st)
	}
	// Disallowed operation (translation) rejected.
	code, _ = lanReq(http.MethodPost, "/api/reading/translate", map[string]any{"text": "hello"}, csrf)
	if code != 403 {
		t.Fatalf("LAN translate should be forbidden, got %d", code)
	}
	// Secrets export forbidden; redacted export download works.
	code, _ = lanReq(http.MethodGet, "/api/reading/export?format=json&scope=config&secrets=1&confirm=EXPORT_SECRETS&download=1", nil, "")
	if code != 403 {
		t.Fatalf("LAN secret export should be 403, got %d", code)
	}
	code, raw = lanReq(http.MethodGet, "/api/reading/export?format=json&scope=config&download=1", nil, "")
	if code != 200 || strings.Contains(string(raw), "sk-test-read") || !strings.Contains(string(raw), "providers") {
		t.Fatalf("LAN redacted export failed: %d", code)
	}
	// Remote input queue drained by local app pull.
	code, raw = lanReq(http.MethodPost, "/api/lan/input", map[string]any{"text": "Remote sentence from LAN."}, csrf)
	if code != 200 {
		t.Fatalf("remote input %d %s", code, raw)
	}
	_, pullOut := rget(t, env.base+"/api/reading/lan/input")
	items := list(pullOut["items"])
	if len(items) != 1 || s(items[0]) != "Remote sentence from LAN." {
		t.Fatalf("local pull items: %v", pullOut)
	}
	_, pullOut = rget(t, env.base+"/api/reading/lan/input")
	if len(list(pullOut["items"])) != 0 {
		t.Fatalf("queue should be empty after pull")
	}
	// Logout invalidates session.
	code, _ = lanReq(http.MethodPost, "/api/lan/logout", map[string]any{}, csrf)
	if code != 200 {
		t.Fatalf("logout failed: %d", code)
	}
	code, _ = lanReq(http.MethodGet, "/api/lan/state", nil, "")
	if code != 401 {
		t.Fatalf("state after logout should be 401, got %d", code)
	}
	code, _ = rpost(t, env.base+"/api/reading/lan/stop", map[string]any{})
	if code != 200 {
		t.Fatalf("lan stop failed")
	}
	_, out = rget(t, env.base+"/api/reading/lan/status")
	if m(out["lan"])["running"] != false {
		t.Fatalf("lan still running after stop")
	}
}

func TestReadingNonStreamFlag(t *testing.T) {
	env := newTestReadingEnv(t, nil, nil)
	updateTestSettings(t, env, map[string]any{"stream": false})
	_, job, rec := waitReadingTranslation(t, env, "Reading makes us wiser.", nil)
	if s(job["status"]) != "done" || s(rec["translation"]) != "自然译文。" {
		t.Fatalf("non-stream call failed: %v %v", job, rec)
	}
	calls := env.m1.snapshotCalls()
	if len(calls) != 1 || calls[0].Stream != false {
		t.Fatalf("upstream stream flag should be false: %v", calls)
	}
}
