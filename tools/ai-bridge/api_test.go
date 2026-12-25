package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type mockUpstream struct {
	mu       sync.Mutex
	requests []map[string]any
	auth     []string
	mode     string // normal | image-reject | slow | no-usage
	srv      *httptest.Server
}

func newMockUpstream(mode string) *mockUpstream {
	m := &mockUpstream{mode: mode}
	m.srv = httptest.NewServer(http.HandlerFunc(m.handle))
	return m
}

func (m *mockUpstream) handle(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	m.mu.Lock()
	m.requests = append(m.requests, body)
	m.auth = append(m.auth, r.Header.Get("Authorization"))
	mode := m.mode
	m.mu.Unlock()
	bodyText, _ := json.Marshal(body)
	hasImage := strings.Contains(string(bodyText), "image_url")
	if mode == "image-reject" && hasImage {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":{"message":"image input not supported"}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	fl, _ := w.(http.Flusher)
	if mode == "slow" {
		_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-slow\",\"choices\":[{\"delta\":{\"content\":\"部分内容\"}}]}\n\n")
		if fl != nil {
			fl.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(800 * time.Millisecond):
		}
		_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-slow\",\"choices\":[{\"delta\":{\"content\":\"完整内容\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":50,\"total_tokens\":150}}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		return
	}
	answer := "## 答案\n\n由条件可得 $x=2$。\n\n## 解题思路\n\n使用韦达定理。"
	// 中文分片并包含未闭合公式跨块：第一块停在 $ 前
	part1 := "## 答案\n\n由条件可得 $x="
	part2 := "2$。\n\n## 解题思路\n\n使用韦达定理。"
	_, _ = io.WriteString(w, fmt.Sprintf("data: {\"id\":\"chatcmpl-test\",\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", part1))
	if fl != nil {
		fl.Flush()
	}
	time.Sleep(5 * time.Millisecond)
	_, _ = io.WriteString(w, fmt.Sprintf("data: {\"id\":\"chatcmpl-test\",\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", part2))
	if mode == "no-usage" {
		_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-test\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		return
	}
	_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-test\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":111,\"completion_tokens\":22,\"total_tokens\":133,\"prompt_tokens_details\":{\"cached_tokens\":11},\"completion_tokens_details\":{\"reasoning_tokens\":4}}}\n\n")
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
	_ = answer
}

func (m *mockUpstream) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.requests)
}

func (m *mockUpstream) lastRequest() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.requests) == 0 {
		return nil
	}
	return m.requests[len(m.requests)-1]
}

func (m *mockUpstream) close() { m.srv.Close() }

func testBridge(t *testing.T, upstreamURL string) (*bridge, *httptest.Server) {
	t.Helper()
	dir := t.TempDir()
	cfg := &Config{
		Listen: "127.0.0.1:0", Mode: "auto", MaxTokens: 512, Timeout: 10, StateDir: dir, DataDir: filepath.Join(dir, "data"),
		Providers: []Provider{{ID: "mock", Name: "模拟渠道", Type: "openai", BaseURL: upstreamURL, APIKey: "test-secret-key", Models: []ModelEntry{{ID: "mock-model", Name: "模拟模型", Vision: boolPtr(true), Efforts: []string{"low", "high"}}}}},
	}
	store, err := newStore(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	us, _ := loadUsageStore(filepath.Join(cfg.DataDir, "usage", "usage.json"))
	ps, _ := loadPromptStore(filepath.Join(cfg.DataDir, "prompts.json"))
	b := &bridge{cfg: cfg, client: &http.Client{}, store: store, usage: us, prompts: ps, jobs: newJobManager(), genSem: make(chan struct{}, 1)}
	b.writeCatalog()
	mux := http.NewServeMux()
	b.registerAPI(mux)
	mux.HandleFunc("/smart/llm/stream", b.handleSSE)
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		for _, j := range b.jobsSnapshot() {
			j.cancelJob()
		}
		srv.Close()
	})
	return b, srv
}

func boolPtr(b bool) *bool { return &b }

func TestHistoryLimitSettingsAPI(t *testing.T) {
	_, srv := testBridge(t, "")
	_, st := getJSON(t, srv.URL+"/api/settings")
	if int(st["history_limit"].(float64)) != 500 || int(st["max_history_limit"].(float64)) != 500 {
		t.Fatalf("settings defaults: %v", st)
	}
	code, res := postJSON(t, srv.URL+"/api/settings", map[string]any{"history_limit": 500})
	if code != 200 || int(res["history_limit"].(float64)) != 500 {
		t.Fatalf("save 500: %d %v", code, res)
	}
	code, res = postJSON(t, srv.URL+"/api/settings", map[string]any{"history_limit": 321})
	if code != 200 || int(res["history_limit"].(float64)) != 321 {
		t.Fatalf("save 321: %d %v", code, res)
	}
	code, _ = postJSON(t, srv.URL+"/api/settings", map[string]any{"history_limit": 501})
	if code != 400 {
		t.Fatalf("501 should be rejected: %d", code)
	}
	code, _ = postJSON(t, srv.URL+"/api/settings", map[string]any{"history_limit": 0})
	if code != 400 {
		t.Fatalf("0 should be rejected: %d", code)
	}
}

func postJSON(t *testing.T, url string, payload any) (int, map[string]any) {
	t.Helper()
	buf, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func getJSON(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func waitJob(t *testing.T, base, jobID string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		code, out := getJSON(t, base+"/api/chat/job?id="+jobID)
		if code != 200 {
			t.Fatalf("job poll %d: %v", code, out)
		}
		switch out["status"] {
		case "done", "incomplete", "error", "cancelled", "interrupted":
			return out
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish", jobID)
	return nil
}

func TestChatFlowHistoryFollowupRegenerateUsage(t *testing.T) {
	up := newMockUpstream("normal")
	defer up.close()
	_, srv := testBridge(t, up.srv.URL)

	// 1. 新建独立文字答疑
	code, start := postJSON(t, srv.URL+"/api/chat/start", map[string]any{"text": "已知椭圆焦点为 F1、F2，过 F1 的直线交椭圆于 A、B，求离心率范围。"})
	if code != 200 || start["job_id"] == "" || start["session_id"] == "" {
		t.Fatalf("start failed: %d %v", code, start)
	}
	job := waitJob(t, srv.URL, start["job_id"].(string))
	if job["status"] != "done" || !strings.Contains(job["content"].(string), "韦达定理") {
		t.Fatalf("job: %v", job)
	}
	if job["task_type"] != "general" || job["subject"] != "数学" {
		t.Fatalf("classification: %v / %v", job["task_type"], job["subject"])
	}
	// 上游应收到 system（数学模块）与用户问题，含 stream_options
	req1 := up.lastRequest()
	if req1 == nil || req1["stream_options"] == nil || req1["reasoning_effort"] != nil {
		t.Fatalf("upstream body: %v", req1)
	}
	req1JSON, _ := json.Marshal(req1)
	if !strings.Contains(string(req1JSON), "数学学科规范") || strings.Contains(string(req1JSON), "60分制") {
		t.Fatalf("system prompt modules wrong: %s", preview(string(req1JSON), 300))
	}
	if up.auth[0] != "Bearer test-secret-key" {
		t.Fatalf("auth header")
	}
	sid := start["session_id"].(string)
	_, hs := getJSON(t, srv.URL+"/api/history/list")
	if hs["total"].(float64) != 1 {
		t.Fatalf("history total: %v", hs)
	}
	_, g := getJSON(t, srv.URL+"/api/history/get?id="+sid)
	sess := g["session"].(map[string]any)
	if len(sess["messages"].([]any)) != 2 {
		t.Fatalf("messages: %v", sess)
	}
	msgs := sess["messages"].([]any)
	av := msgs[1].(map[string]any)["versions"].([]any)[0].(map[string]any)
	if av["status"] != "done" || av["source_id"] != "mock" || av["model_id"] != "mock-model" || !strings.Contains(av["content"].(string), "$x=2$") {
		t.Fatalf("answer version: %v", av)
	}
	if av["usage_status"] != "actual" {
		t.Fatalf("usage_status: %v", av)
	}
	_, us1 := getJSON(t, srv.URL+"/api/usage?range=today")
	if us1["requests"].(float64) != 1 || us1["total"].(float64) != 133 || us1["prompt"].(float64) != 111 || us1["completion"].(float64) != 22 || us1["cached_read"].(float64) != 11 || us1["reasoning"].(float64) != 4 {
		t.Fatalf("usage stats: %v", us1)
	}
	if us1["actual_requests"].(float64) != 1 || us1["unknown_requests"].(float64) != 0 {
		t.Fatalf("usage classification: %v", us1)
	}

	// 2. 多轮追问：不新增历史条数；上游包含原题、上一轮答案与追问
	code, fu := postJSON(t, srv.URL+"/api/chat/followup", map[string]any{"session_id": sid, "text": "为什么这里要使用韦达定理？"})
	if code != 200 {
		t.Fatalf("followup: %d %v", code, fu)
	}
	job2 := waitJob(t, srv.URL, fu["job_id"].(string))
	if job2["status"] != "done" {
		t.Fatalf("followup job: %v", job2)
	}
	req2, _ := json.Marshal(up.lastRequest())
	s := string(req2)
	if !strings.Contains(s, "已知椭圆焦点") || !strings.Contains(s, "使用韦达定理") || !strings.Contains(s, "为什么这里要使用韦达定理") || !strings.Contains(s, "多轮追问任务") {
		t.Fatalf("followup context missing: %s", preview(s, 600))
	}
	_, hs = getJSON(t, srv.URL+"/api/history/list")
	if hs["total"].(float64) != 1 {
		t.Fatalf("followup must not add history record: %v", hs)
	}
	_, g = getJSON(t, srv.URL+"/api/history/get?id="+sid)
	sess = g["session"].(map[string]any)
	if len(sess["messages"].([]any)) != 4 {
		t.Fatalf("followup messages: %d", len(sess["messages"].([]any)))
	}
	_, us2 := getJSON(t, srv.URL+"/api/usage?range=today")
	if us2["requests"].(float64) != 2 || us2["total"].(float64) != 266 {
		t.Fatalf("usage after followup: %v", us2)
	}
	// 用量按功能分类含 scan? 此处 text+followup
	feat := map[string]float64{}
	for _, x := range us2["by_feature"].([]any) {
		m := x.(map[string]any)
		feat[m["feature"].(string)] = m["requests"].(float64)
	}
	if feat["text"] != 1 || feat["followup"] != 1 {
		t.Fatalf("feature buckets: %v", feat)
	}
	// 按模型/来源
	if len(us2["by_model"].([]any)) != 1 || len(us2["by_source"].([]any)) != 1 {
		t.Fatalf("buckets")
	}

	// 3. 新会话重新生成：只携带原问题与补充要求，不把旧回答作为上下文
	code, s2 := postJSON(t, srv.URL+"/api/chat/start", map[string]any{"text": "求函数 f(x)=x^3-3x 的单调区间。"})
	if code != 200 {
		t.Fatalf("start2")
	}
	waitJob(t, srv.URL, s2["job_id"].(string))
	sid2 := s2["session_id"].(string)
	code, rg := postJSON(t, srv.URL+"/api/chat/regenerate", map[string]any{"session_id": sid2, "instruction": "用高中阶段的方法，先给结论。"})
	if code != 200 {
		t.Fatalf("regenerate: %d %v", code, rg)
	}
	jr := waitJob(t, srv.URL, rg["job_id"].(string))
	if jr["status"] != "done" {
		t.Fatalf("regen job: %v", jr)
	}
	var rgBody map[string]any
	_ = json.Unmarshal([]byte(mustJSON(up.lastRequest())), &rgBody)
	msgsArr := rgBody["messages"].([]any)
	// system + user only（不含旧 assistant 回答）
	if len(msgsArr) != 2 {
		t.Fatalf("regenerate context should not include old answer: %s", preview(mustJSON(msgsArr), 500))
	}
	if !strings.Contains(mustJSON(msgsArr), "用高中阶段的方法") {
		t.Fatalf("supplement missing in regenerate")
	}
	_, g2 := getJSON(t, srv.URL+"/api/history/get?id="+sid2)
	vs := g2["session"].(map[string]any)["messages"].([]any)[1].(map[string]any)["versions"].([]any)
	if len(vs) != 2 || vs[0].(map[string]any)["status"] != "done" || vs[1].(map[string]any)["feature"] != "regenerate" {
		t.Fatalf("versions: %v", vs)
	}
	// 4. 删除历史不影响用量；清空历史不影响用量
	code, _ = postJSON(t, srv.URL+"/api/history/delete", map[string]any{"id": sid})
	if code != 200 {
		t.Fatalf("delete")
	}
	_, us3 := getJSON(t, srv.URL+"/api/usage?range=all")
	if us3["requests"].(float64) != 4 {
		t.Fatalf("usage after delete: %v", us3["requests"])
	}
	code, _ = postJSON(t, srv.URL+"/api/history/clear", map[string]any{"confirm": true})
	if code != 200 {
		t.Fatalf("clear history")
	}
	_, hs2 := getJSON(t, srv.URL+"/api/history/list")
	if hs2["total"].(float64) != 0 {
		t.Fatalf("history not cleared")
	}
	_, us4 := getJSON(t, srv.URL+"/api/usage?range=all")
	if us4["total"].(float64) != 4*133 {
		t.Fatalf("clear history must not touch usage: %v", us4)
	}
	// 重置用量需要确认
	code, _ = postJSON(t, srv.URL+"/api/usage/reset", map[string]any{"confirm": false})
	if code != 400 {
		t.Fatalf("reset without confirm should fail")
	}
	code, _ = postJSON(t, srv.URL+"/api/usage/reset", map[string]any{"confirm": true})
	if code != 200 {
		t.Fatalf("reset usage")
	}
	_, us5 := getJSON(t, srv.URL+"/api/usage?range=all")
	if us5["requests"].(float64) != 0 {
		t.Fatalf("usage not reset")
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func roleSummary(req map[string]any) string {
	if req == nil {
		return "nil"
	}
	var out []string
	for _, m := range req["messages"].([]any) {
		mm := m.(map[string]any)
		content := mm["content"]
		switch c := content.(type) {
		case string:
			out = append(out, mm["role"].(string)+":"+preview(c, 60))
		default:
			b, _ := json.Marshal(c)
			out = append(out, mm["role"].(string)+":"+preview(string(b), 120))
		}
	}
	return strings.Join(out, " || ")
}

func TestEssayClassificationAndFeatureUsage(t *testing.T) {
	up := newMockUpstream("normal")
	defer up.close()
	_, srv := testBridge(t, up.srv.URL)
	essayPrompt := "阅读下面的材料，根据要求写作。有人说，人工智能时代，人更要学会提问。请结合材料写一篇文章，体现你的感悟与思考。要求：选准角度，确定立意，明确文体，自拟标题；不少于800字。"
	code, start := postJSON(t, srv.URL+"/api/chat/start", map[string]any{"text": essayPrompt, "task_mode": "auto"})
	if code != 200 {
		t.Fatalf("start: %v", start)
	}
	job := waitJob(t, srv.URL, start["job_id"].(string))
	if job["task_type"] != TaskCNEssayWrite || job["subject"] != "语文" {
		t.Fatalf("essay classification: %v", job)
	}
	_, sget := getJSON(t, srv.URL+"/api/history/get?id="+job["session_id"].(string))
	if sget["session"].(map[string]any)["feature"] != "essay" {
		t.Fatalf("essay session feature: %v", sget)
	}
	body := mustJSON(up.lastRequest())
	if !strings.Contains(body, "语文课程标准") || !strings.Contains(body, "不少于800字") == false {
		// 只验证专项已被加载且没有混入英语专项
	}
	if !strings.Contains(body, "审题与立意") || strings.Contains(body, "读后续写") {
		t.Fatalf("essay prompt modules wrong: %s", preview(body, 400))
	}
	_, us := getJSON(t, srv.URL+"/api/usage?range=today")
	feat := map[string]float64{}
	for _, x := range us["by_feature"].([]any) {
		m := x.(map[string]any)
		feat[m["feature"].(string)] = m["requests"].(float64)
	}
	if feat["essay"] != 1 || feat["text"] != 0 {
		t.Fatalf("essay feature usage: %v", feat)
	}
	// 手动切换为英语应用文
	code, start2 := postJSON(t, srv.URL+"/api/chat/start", map[string]any{"text": "写一封建议信，帮助朋友提高学习效率。", "task_mode": "en_application"})
	job2 := waitJob(t, srv.URL, start2["job_id"].(string))
	if job2["task_type"] != TaskENApplication || job2["subject"] != "英语" {
		t.Fatalf("manual task mode: %v", job2)
	}
	body2 := mustJSON(up.lastRequest())
	if !strings.Contains(body2, "双版本范文") || !strings.Contains(body2, "100至130词") {
		t.Fatalf("en application module missing")
	}
}

func TestImageRejectFallbackCountsTwoAttemptsAndSavesImage(t *testing.T) {
	up := newMockUpstream("image-reject")
	defer up.close()
	b, srv := testBridge(t, up.srv.URL)
	png := testPNG(t)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	code, start := postJSON(t, srv.URL+"/api/chat/start", map[string]any{"text": "已知函数 f(x)=x^2，求 f(2)。", "images": []string{dataURL}})
	if code != 200 {
		t.Fatalf("start: %d %v", code, start)
	}
	job := waitJob(t, srv.URL, start["job_id"].(string))
	if job["status"] != "done" {
		t.Fatalf("fallback job: %v", job)
	}
	if up.count() != 2 {
		t.Fatalf("expected 2 real upstream attempts, got %d", up.count())
	}
	// 第二次请求不应再带图片
	if strings.Contains(mustJSON(up.requests[1]), "image_url") {
		t.Fatalf("fallback request still contains image")
	}
	sid := start["session_id"].(string)
	_, g := getJSON(t, srv.URL+"/api/history/get?id="+sid)
	sess := g["session"].(map[string]any)
	imgs := sess["images"].([]any)
	if len(imgs) != 1 {
		t.Fatalf("image not saved: %v", imgs)
	}
	imgID := imgs[0].(map[string]any)["id"].(string)
	resp, err := http.Get(srv.URL + "/api/history/image?session_id=" + sid + "&image_id=" + imgID)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("image fetch: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(raw, png) {
		t.Fatalf("image bytes changed for small png")
	}
	// 两条真实尝试分别记录：第一次 400 → unknown，第二次 → actual
	_, us := getJSON(t, srv.URL+"/api/usage?range=today")
	if us["requests"].(float64) != 2 || us["actual_requests"].(float64) != 1 || us["unknown_requests"].(float64) != 1 || us["total"].(float64) != 133 {
		t.Fatalf("fallback usage: %v", us)
	}
	_, recs := getJSON(t, srv.URL+"/api/usage/records?range=today")
	list := recs["items"].([]any)
	if len(list) != 2 {
		t.Fatalf("records: %v", list)
	}
	// 确认 API 响应不含密钥
	if strings.Contains(mustJSON(us), "test-secret-key") || strings.Contains(mustJSON(g), "test-secret-key") {
		t.Fatalf("api key leaked")
	}
	_ = b
}

func TestCancelKeepsPartialAndMarksIncomplete(t *testing.T) {
	up := newMockUpstream("slow")
	defer up.close()
	_, srv := testBridge(t, up.srv.URL)
	code, start := postJSON(t, srv.URL+"/api/chat/start", map[string]any{"text": "请写一段很长的解析。"})
	if code != 200 {
		t.Fatalf("start %v", start)
	}
	jid := start["job_id"].(string)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, j := getJSON(t, srv.URL+"/api/chat/job?id="+jid)
		if c, _ := j["content"].(string); strings.Contains(c, "部分内容") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	code, _ = postJSON(t, srv.URL+"/api/chat/cancel", map[string]any{"job_id": jid})
	if code != 200 {
		t.Fatalf("cancel failed")
	}
	j := waitJob(t, srv.URL, jid)
	if j["status"] != "cancelled" || !strings.Contains(j["content"].(string), "部分内容") {
		t.Fatalf("cancel job: %v", j)
	}
	sid := start["session_id"].(string)
	_, g := getJSON(t, srv.URL+"/api/history/get?id="+sid)
	av := g["session"].(map[string]any)["messages"].([]any)[1].(map[string]any)["versions"].([]any)[0].(map[string]any)
	if av["status"] != "cancelled" || !strings.Contains(av["content"].(string), "部分内容") {
		t.Fatalf("cancelled version not saved with partial: %v", av)
	}
	_, us := getJSON(t, srv.URL+"/api/usage?range=today")
	if us["requests"].(float64) != 1 {
		t.Fatalf("cancelled request should still be recorded once: %v", us)
	}
}

func TestNoUsageTextEstimatedAndImageUnknown(t *testing.T) {
	up := newMockUpstream("no-usage")
	defer up.close()
	_, srv := testBridge(t, up.srv.URL)
	_, start := postJSON(t, srv.URL+"/api/chat/start", map[string]any{"text": "解释一下动量定理。"})
	job := waitJob(t, srv.URL, start["job_id"].(string))
	if job["status"] != "done" {
		t.Fatalf("job %v", job)
	}
	_, us := getJSON(t, srv.URL+"/api/usage?range=today")
	if us["actual_requests"].(float64) != 0 || us["estimated_requests"].(float64) != 1 || us["total"].(float64) != 0 || us["estimated_total"].(float64) <= 0 {
		t.Fatalf("estimated should not pollute actual: %v", us)
	}
	// 图片请求无 usage → unknown 且不给估算数字
	png := testPNG(t)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	_, start2 := postJSON(t, srv.URL+"/api/chat/start", map[string]any{"text": "看图作答", "images": []string{dataURL}})
	waitJob(t, srv.URL, start2["job_id"].(string))
	_, us2 := getJSON(t, srv.URL+"/api/usage?range=today")
	if us2["unknown_requests"].(float64) != 1 || us2["estimated_requests"].(float64) != 1 || us2["estimated_total"] != us["estimated_total"] {
		t.Fatalf("image unknown usage: %v", us2)
	}
}

func TestAppendScanJoinsExistingSession(t *testing.T) {
	up := newMockUpstream("normal")
	defer up.close()
	_, srv := testBridge(t, up.srv.URL)
	// 先建一个文字会话
	_, start := postJSON(t, srv.URL+"/api/chat/start", map[string]any{"text": "已知抛物线 y^2=4x，直线 l 过焦点 F 交抛物线于 A、B。"})
	waitJob(t, srv.URL, start["job_id"].(string))
	sid := start["session_id"].(string)
	// 标记下一次原生扫描追加到该会话
	code, _ := postJSON(t, srv.URL+"/api/chat/append-scan", map[string]any{"session_id": sid})
	if code != 200 {
		t.Fatalf("set pending")
	}
	png := testPNG(t)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	payload := map[string]any{"qtext": "这是我的解题过程，请检查第二行。", "imageUrls": []string{dataURL}}
	buf, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/smart/llm/stream", bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	sseRaw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(sseRaw), "event:begin") || !strings.Contains(string(sseRaw), "event:message") || !strings.Contains(string(sseRaw), "event:end") {
		t.Fatalf("native SSE malformed: %s", preview(string(sseRaw), 400))
	}
	_, hist := getJSON(t, srv.URL+"/api/history/list")
	if hist["total"].(float64) != 1 {
		t.Fatalf("append scan must not create new record: %v", hist)
	}
	_, g := getJSON(t, srv.URL+"/api/history/get?id="+sid)
	sess := g["session"].(map[string]any)
	if len(sess["messages"].([]any)) != 4 {
		t.Fatalf("append scan messages: %d", len(sess["messages"].([]any)))
	}
	if len(sess["images"].([]any)) != 1 {
		t.Fatalf("append scan image not saved")
	}
	// 追加扫描请求应带原始上下文图片与本次图片（视觉模型 auto）
	last := mustJSON(up.lastRequest())
	if strings.Count(last, "data:image/") != 1 || !strings.Contains(last, "检查第二行") || !strings.Contains(last, "已知抛物线") {
		t.Fatalf("append context wrong: imageparts=%d hasCheck=%v hasParabola=%v roles=%v", strings.Count(last, "data:image/"), strings.Contains(last, "检查第二行"), strings.Contains(last, "已知抛物线"), roleSummary(up.lastRequest()))
	}
	// pending 已清除
	if g["pending_append"] != nil {
		t.Fatalf("pending should be cleared")
	}
}

func TestNativeStreamFormulaConversionAndJobPersist(t *testing.T) {
	up := newMockUpstream("normal")
	defer up.close()
	_, srv := testBridge(t, up.srv.URL)
	png := testPNG(t)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	payload := map[string]any{"qtext": "已知椭圆焦点为 F1、F2，过 F1 的直线交椭圆于 A、B。", "imageUrls": []string{dataURL}}
	buf, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/smart/llm/stream", bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	text := string(raw)
	if !strings.Contains(text, "event:begin") || strings.Contains(text, "event: begin") {
		t.Fatalf("native SSE framing wrong: %s", preview(text, 300))
	}
	// 逐条解析 event:message 的 JSON 负载，确认公式转换成了原生 <latex> 标签
	var nativeContent strings.Builder
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		var ev map[string]any
		if json.Unmarshal([]byte(payload), &ev) == nil {
			if c, ok := ev["content"].(string); ok {
				nativeContent.WriteString(c)
			}
		}
	}
	decoded := nativeContent.String()
	if !strings.Contains(decoded, `<latex style=`) || !strings.Contains(decoded, `$x=2$`) {
		t.Fatalf("native formula conversion failed: %s", decoded)
	}
	if strings.Contains(decoded, "$x=2$") && !strings.Contains(decoded, `<latex style=`) {
		t.Fatalf("dollar math leaked to native")
	}
	// 原生流结束后应立即能查到历史记录（生成已完成）
	deadline := time.Now().Add(2 * time.Second)
	found := false
	for time.Now().Before(deadline) {
		_, hist := getJSON(t, srv.URL+"/api/history/list")
		if hist["total"].(float64) == 1 {
			items := hist["items"].([]any)
			st := items[0].(map[string]any)["status"].(string)
			if st == "done" {
				found = true
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !found {
		t.Fatalf("scan session not saved done")
	}
}
