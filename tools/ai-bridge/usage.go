package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// TokenUsage 是某个协议从服务端响应中解析出的用量快照。
// 缓存 Token（CachedRead/CachedWrite）与推理 Token（Reasoning）是与 Prompt/Completion/Total
// 并列展示的子集口径，绝不再次累加到总量中；不同协议在各自适配器里换算成统一口径。
type TokenUsage struct {
	Prompt         int64
	Completion     int64
	Total          int64
	CachedRead     int64
	CachedWrite    int64
	Reasoning      int64
	HasPrompt      bool
	HasCompletion  bool
	HasTotal       bool
	HasCachedRead  bool
	HasCachedWrite bool
	HasReasoning   bool
}

func (u *TokenUsage) Any() bool {
	return u.HasPrompt || u.HasCompletion || u.HasTotal || u.HasCachedRead || u.HasReasoning
}

// MergeSnapshot 用新快照覆盖已有字段，不累加。服务端流式 usage 通常只在末块给出或为累计值，
// 因此多次出现时以后出现的值为准，避免把累计值重复相加。
func (u *TokenUsage) MergeSnapshot(v TokenUsage) {
	if v.HasPrompt {
		u.Prompt, u.HasPrompt = v.Prompt, true
	}
	if v.HasCompletion {
		u.Completion, u.HasCompletion = v.Completion, true
	}
	if v.HasTotal {
		u.Total, u.HasTotal = v.Total, true
	}
	if v.HasCachedRead {
		u.CachedRead, u.HasCachedRead = v.CachedRead, true
	}
	if v.HasCachedWrite {
		u.CachedWrite, u.HasCachedWrite = v.CachedWrite, true
	}
	if v.HasReasoning {
		u.Reasoning, u.HasReasoning = v.Reasoning, true
	}
}

// Finalize 在流式结束后补齐可推导字段。只有确实推得出来的值才补齐。
func (u *TokenUsage) Finalize() {
	if !u.HasTotal && u.HasPrompt && u.HasCompletion {
		u.Total = u.Prompt + u.Completion
		u.HasTotal = true
	}
}

// UsageStatus 常量
const (
	UsagePending   = "pending"
	UsageActual    = "actual"
	UsagePartial   = "partial"
	UsageEstimated = "estimated"
	UsageUnknown   = "unknown"
)

type UsageRecord struct {
	ReqID          string    `json:"req_id"`
	Time           time.Time `json:"time"`
	Day            string    `json:"day"`
	SourceID       string    `json:"source_id"`
	SourceName     string    `json:"source_name"`
	BaseURL        string    `json:"base_url"`
	Protocol       string    `json:"protocol"`
	ModelID        string    `json:"model_id"`
	ModelName      string    `json:"model_name"`
	Feature        string    `json:"feature"`
	SessionID      string    `json:"session_id,omitempty"`
	MessageID      string    `json:"message_id,omitempty"`
	VersionID      string    `json:"version_id,omitempty"`
	Attempt        int       `json:"attempt"`
	UpstreamID     string    `json:"upstream_id,omitempty"`
	Status         string    `json:"status"` // pending | ok | error | cancelled
	UsageStatus    string    `json:"usage_status"`
	Prompt         int64     `json:"prompt,omitempty"`
	Completion     int64     `json:"completion,omitempty"`
	Total          int64     `json:"total,omitempty"`
	CachedRead     int64     `json:"cached_read,omitempty"`
	CachedWrite    int64     `json:"cached_write,omitempty"`
	Reasoning      int64     `json:"reasoning,omitempty"`
	EstimateMethod string    `json:"estimate_method,omitempty"`
	Images         int       `json:"images,omitempty"`
	Error          string    `json:"error,omitempty"`
	DurationMS     int64     `json:"duration_ms,omitempty"`
	Context        string    `json:"context,omitempty"`
	Task           string    `json:"task,omitempty"`
	FirstTokenMS   int64     `json:"first_token_ms,omitempty"`
}

type UsageDaily struct {
	Day           string `json:"day"`
	SourceID      string `json:"source_id"`
	SourceName    string `json:"source_name"`
	BaseURL       string `json:"base_url"`
	Protocol      string `json:"protocol"`
	ModelID       string `json:"model_id"`
	ModelName     string `json:"model_name"`
	Feature       string `json:"feature"`
	Requests      int    `json:"requests"`
	Actual        int    `json:"actual"`
	Estimated     int    `json:"estimated"`
	Unknown       int    `json:"unknown"`
	Prompt        int64  `json:"prompt,omitempty"`
	Completion    int64  `json:"completion,omitempty"`
	Total         int64  `json:"total,omitempty"`
	CachedRead    int64  `json:"cached_read,omitempty"`
	CachedWrite   int64  `json:"cached_write,omitempty"`
	Reasoning     int64  `json:"reasoning,omitempty"`
	EstPrompt     int64  `json:"est_prompt,omitempty"`
	EstCompletion int64  `json:"est_completion,omitempty"`
	EstTotal      int64  `json:"est_total,omitempty"`
}

type usageFile struct {
	Schema   int           `json:"schema"`
	Requests []UsageRecord `json:"requests"`
	Daily    []UsageDaily  `json:"daily"`
}

type usageStore struct {
	mu      sync.Mutex
	path    string
	nowFn   func() time.Time
	records []UsageRecord
	daily   []UsageDaily
}

func loadUsageStore(path string) (*usageStore, error) {
	us := &usageStore{path: path, nowFn: time.Now}
	if b, err := os.ReadFile(path); err == nil {
		var f usageFile
		if json.Unmarshal(b, &f) == nil {
			us.records = f.Requests
			us.daily = f.Daily
		}
	}
	us.mu.Lock()
	us.rollLocked(us.nowFn())
	us.mu.Unlock()
	return us, nil
}

func (us *usageStore) saveLocked() error {
	f := usageFile{Schema: 1, Requests: us.records, Daily: us.daily}
	b, _ := json.MarshalIndent(&f, "", "  ")
	return atomicWrite(us.path, b, 0o600)
}

func dayOf(t time.Time) string { return t.In(time.Local).Format("2006-01-02") }

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// rollLocked 把早于“最近30天”窗口的明细记录聚合为按日统计，保留来源/模型/功能/状态维度。
func (us *usageStore) rollLocked(now time.Time) {
	cutoff := startOfDay(now).AddDate(0, 0, -29)
	cutoffDay := dayOf(cutoff)
	kept := us.records[:0]
	for _, r := range us.records {
		if r.Day != "" && r.Day < cutoffDay {
			us.addToDailyLocked(r)
			continue
		}
		kept = append(kept, r)
	}
	us.records = kept
}

func (us *usageStore) addToDailyLocked(r UsageRecord) {
	key := func(d *UsageDaily) bool {
		return d.Day == r.Day && d.SourceID == r.SourceID && d.BaseURL == r.BaseURL && d.Protocol == r.Protocol &&
			d.ModelID == r.ModelID && d.Feature == r.Feature
	}
	var d *UsageDaily
	for i := range us.daily {
		if key(&us.daily[i]) {
			d = &us.daily[i]
			break
		}
	}
	if d == nil {
		us.daily = append(us.daily, UsageDaily{Day: r.Day, SourceID: r.SourceID, SourceName: r.SourceName, BaseURL: r.BaseURL,
			Protocol: r.Protocol, ModelID: r.ModelID, ModelName: r.ModelName, Feature: r.Feature})
		d = &us.daily[len(us.daily)-1]
	}
	d.Requests++
	switch r.UsageStatus {
	case UsageActual, UsagePartial:
		d.Actual++
		d.Prompt += r.Prompt
		d.Completion += r.Completion
		d.Total += r.Total
		d.CachedRead += r.CachedRead
		d.CachedWrite += r.CachedWrite
		d.Reasoning += r.Reasoning
	case UsageEstimated:
		d.Estimated++
		d.EstPrompt += r.Prompt
		d.EstCompletion += r.Completion
		d.EstTotal += r.Total
	default:
		d.Unknown++
	}
}

// BeginRequest 在真正向上游发起请求前登记一条 pending 记录。若进程中途退出，
// 记录会保留为未知用量，而不是被丢弃或伪造成估算。
var usageSeq atomic.Uint64

func (us *usageStore) BeginRequest(r UsageRecord) (string, error) {
	us.mu.Lock()
	defer us.mu.Unlock()
	now := us.nowFn()
	if r.ReqID == "" {
		r.ReqID = fmt.Sprintf("req-%d-%d", now.UnixNano(), usageSeq.Add(1))
	}
	if r.Time.IsZero() {
		r.Time = now
	}
	r.Day = dayOf(r.Time)
	r.Status = "pending"
	r.UsageStatus = UsagePending
	us.rollLocked(now)
	us.records = append(us.records, r)
	return r.ReqID, us.saveLocked()
}

func (us *usageStore) Find(reqID string) (UsageRecord, bool) {
	us.mu.Lock()
	defer us.mu.Unlock()
	for _, r := range us.records {
		if r.ReqID == reqID {
			return r, true
		}
	}
	return UsageRecord{}, false
}

// FinalizeRequest 按 ReqID 幂等更新同一条记录；重复调用不会新增请求数或重复累计 Token。
func (us *usageStore) FinalizeRequest(r UsageRecord) error {
	us.mu.Lock()
	defer us.mu.Unlock()
	now := us.nowFn()
	if r.ReqID == "" {
		return errors.New("missing req id")
	}
	us.rollLocked(now)
	for i := range us.records {
		if us.records[i].ReqID == r.ReqID {
			// 保留原始定位字段，只接受完成状态与用量
			orig := &us.records[i]
			orig.Status = r.Status
			orig.UpstreamID = r.UpstreamID
			orig.UsageStatus = r.UsageStatus
			orig.Prompt = r.Prompt
			orig.Completion = r.Completion
			orig.Total = r.Total
			orig.CachedRead = r.CachedRead
			orig.CachedWrite = r.CachedWrite
			orig.Reasoning = r.Reasoning
			orig.EstimateMethod = r.EstimateMethod
			orig.Error = r.Error
			orig.DurationMS = r.DurationMS
			orig.Context = r.Context
			orig.Task = r.Task
			orig.FirstTokenMS = r.FirstTokenMS
			return us.saveLocked()
		}
	}
	// 记录未找到（例如已被聚合）时补登一条
	if r.Time.IsZero() {
		r.Time = now
	}
	r.Day = dayOf(r.Time)
	us.records = append(us.records, r)
	return us.saveLocked()
}

func (us *usageStore) Reset() error {
	us.mu.Lock()
	defer us.mu.Unlock()
	us.records = nil
	us.daily = nil
	return us.saveLocked()
}

// EstimateTokens 仅用于服务端没有返回 usage 的纯文本请求，是故意保守的字符启发式估算：
// 汉字/假名/谚文及全角符号按 1 token/字，ASCII 非空白字符按 4 字符/token，其他符号按 1 token/字符。
// 该值不是任何特定模型分词器的精确计数，界面与账本中始终标记为“估算”。
func EstimateTokens(text string) int64 {
	if text == "" {
		return 0
	}
	var cjk, other, ascii int64
	for _, r := range text {
		switch {
		case r == '\n' || r == '\r' || r == '\t' || r == ' ':
			continue
		case r < 128:
			ascii++
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) || (r >= 0xFF00 && r <= 0xFFEF) || (r >= 0x3000 && r <= 0x303F):
			cjk++
		default:
			other++
		}
	}
	total := cjk + other + (ascii+3)/4
	if total == 0 {
		total = 1
	}
	return total
}

// BuildRecordUsage 根据上游 TokenUsage、输出文本与是否包含图片决定最终用量口径。
// 规则：
//   - 上游返回了任意 usage → actual（缺字段时为 partial），数值只采用服务端返回值，可推导 total 时推导；
//   - 未返回且无图片 → estimated（启发式，明确标注）；
//   - 未返回且含图片 → unknown（视觉 Token 无可靠依据，不伪造数值）。
func BuildRecordUsage(rec *UsageRecord, up TokenUsage, promptText, completionText string, hasImages bool) {
	rec.Prompt, rec.Completion, rec.Total, rec.CachedRead, rec.CachedWrite, rec.Reasoning = 0, 0, 0, 0, 0, 0
	rec.EstimateMethod = ""
	if up.Any() {
		up.Finalize()
		rec.Prompt = up.Prompt
		rec.Completion = up.Completion
		rec.Total = up.Total
		rec.CachedRead = up.CachedRead
		rec.CachedWrite = up.CachedWrite
		rec.Reasoning = up.Reasoning
		if up.HasPrompt && up.HasCompletion && up.HasTotal {
			rec.UsageStatus = UsageActual
		} else {
			rec.UsageStatus = UsagePartial
		}
		return
	}
	if hasImages || rec.Images > 0 {
		rec.UsageStatus = UsageUnknown
		return
	}
	if strings.TrimSpace(promptText) == "" && strings.TrimSpace(completionText) == "" {
		rec.UsageStatus = UsageUnknown
		return
	}
	pt := EstimateTokens(promptText)
	ct := EstimateTokens(completionText)
	rec.Prompt, rec.Completion, rec.Total = pt, ct, pt+ct
	rec.UsageStatus = UsageEstimated
	rec.EstimateMethod = "字符启发式估算：汉字等1/字，ASCII 4字符/token；仅供参考"
}

type UsageFilter struct {
	RangeKey string
	From     string
	To       string
	SourceID string
	BaseURL  string
	ModelID  string
	Feature  string
}

type UsageBucket struct {
	Key                 string `json:"key"`
	SourceID            string `json:"source_id,omitempty"`
	SourceName          string `json:"source_name,omitempty"`
	BaseURL             string `json:"base_url,omitempty"`
	Protocol            string `json:"protocol,omitempty"`
	ModelID             string `json:"model_id,omitempty"`
	ModelName           string `json:"model_name,omitempty"`
	Feature             string `json:"feature,omitempty"`
	Requests            int    `json:"requests"`
	ActualRequests      int    `json:"actual_requests"`
	EstimatedRequests   int    `json:"estimated_requests"`
	UnknownRequests     int    `json:"unknown_requests"`
	Prompt              int64  `json:"prompt"`
	Completion          int64  `json:"completion"`
	Total               int64  `json:"total"`
	CachedRead          int64  `json:"cached_read"`
	CachedWrite         int64  `json:"cached_write"`
	Reasoning           int64  `json:"reasoning"`
	EstimatedPrompt     int64  `json:"estimated_prompt"`
	EstimatedCompletion int64  `json:"estimated_completion"`
	EstimatedTotal      int64  `json:"estimated_total"`
}

type UsageTrendPoint struct {
	Day             string `json:"day"`
	Total           int64  `json:"total"`
	EstimatedTotal  int64  `json:"estimated_total"`
	Requests        int    `json:"requests"`
	UnknownRequests int    `json:"unknown_requests"`
}

type UsageStats struct {
	RangeKey            string            `json:"range"`
	From                string            `json:"from"`
	To                  string            `json:"to"`
	Requests            int               `json:"requests"`
	ActualRequests      int               `json:"actual_requests"`
	EstimatedRequests   int               `json:"estimated_requests"`
	UnknownRequests     int               `json:"unknown_requests"`
	Prompt              int64             `json:"prompt"`
	Completion          int64             `json:"completion"`
	Total               int64             `json:"total"`
	CachedRead          int64             `json:"cached_read"`
	CachedWrite         int64             `json:"cached_write"`
	Reasoning           int64             `json:"reasoning"`
	EstimatedPrompt     int64             `json:"estimated_prompt"`
	EstimatedCompletion int64             `json:"estimated_completion"`
	EstimatedTotal      int64             `json:"estimated_total"`
	BySource            []UsageBucket     `json:"by_source"`
	ByModel             []UsageBucket     `json:"by_model"`
	ByFeature           []UsageBucket     `json:"by_feature"`
	Trend               []UsageTrendPoint `json:"trend"`
	Note                string            `json:"note"`
}

type agg struct {
	b UsageBucket
}

func (a *agg) addRecord(r UsageRecord) {
	a.b.Requests++
	switch r.UsageStatus {
	case UsageActual, UsagePartial:
		a.b.ActualRequests++
		a.b.Prompt += r.Prompt
		a.b.Completion += r.Completion
		a.b.Total += r.Total
		a.b.CachedRead += r.CachedRead
		a.b.CachedWrite += r.CachedWrite
		a.b.Reasoning += r.Reasoning
	case UsageEstimated:
		a.b.EstimatedRequests++
		a.b.EstimatedPrompt += r.Prompt
		a.b.EstimatedCompletion += r.Completion
		a.b.EstimatedTotal += r.Total
	default:
		a.b.UnknownRequests++
	}
}

func (a *agg) addDaily(d UsageDaily) {
	a.b.Requests += d.Requests
	a.b.ActualRequests += d.Actual
	a.b.EstimatedRequests += d.Estimated
	a.b.UnknownRequests += d.Unknown
	a.b.Prompt += d.Prompt
	a.b.Completion += d.Completion
	a.b.Total += d.Total
	a.b.CachedRead += d.CachedRead
	a.b.CachedWrite += d.CachedWrite
	a.b.Reasoning += d.Reasoning
	a.b.EstimatedPrompt += d.EstPrompt
	a.b.EstimatedCompletion += d.EstCompletion
	a.b.EstimatedTotal += d.EstTotal
}

func parseDayParam(s string, end bool) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		return time.Time{}, false
	}
	if end {
		t = t.AddDate(0, 0, 1)
	}
	return t, true
}

func (us *usageStore) Stats(f UsageFilter) UsageStats {
	us.mu.Lock()
	us.rollLocked(us.nowFn())
	now := us.nowFn()
	records := append([]UsageRecord(nil), us.records...)
	daily := append([]UsageDaily(nil), us.daily...)
	us.mu.Unlock()

	loc := time.Local
	today := startOfDay(now.In(loc))
	var from, to time.Time
	rangeKey := strings.ToLower(strings.TrimSpace(f.RangeKey))
	if rangeKey == "" {
		rangeKey = "all"
	}
	switch rangeKey {
	case "today":
		from, to = today, now
	case "7d":
		from, to = today.AddDate(0, 0, -6), now
	case "30d":
		from, to = today.AddDate(0, 0, -29), now
	case "custom":
		ft, ok1 := parseDayParam(f.From, false)
		tt, ok2 := parseDayParam(f.To, true)
		if !ok1 || !ok2 || tt.Before(ft) {
			rangeKey = "all"
			from, to = time.Time{}, now
		} else {
			if tt.After(now) {
				tt = now
			}
			from, to = ft, tt
		}
	case "all":
		rangeKey = "all"
		to = now
	default:
		rangeKey = "all"
		to = now
	}
	fromDay, toDay := "", dayOf(to)
	if !from.IsZero() {
		fromDay = dayOf(from)
	}

	match := func(sourceID, baseURL, modelID, feature string) bool {
		if f.SourceID != "" && sourceID != f.SourceID {
			return false
		}
		if f.BaseURL != "" && baseURL != f.BaseURL {
			return false
		}
		if f.ModelID != "" && modelID != f.ModelID {
			return false
		}
		if f.Feature != "" && feature != f.Feature {
			return false
		}
		return true
	}

	totalAgg := &agg{b: UsageBucket{Key: "all"}}
	bySource := map[string]*agg{}
	byModel := map[string]*agg{}
	byFeature := map[string]*agg{}
	trend := map[string]*UsageTrendPoint{}

	getAgg := func(m map[string]*agg, key string, init func(b *UsageBucket)) *agg {
		if a, ok := m[key]; ok {
			return a
		}
		a := &agg{b: UsageBucket{Key: key}}
		if init != nil {
			init(&a.b)
		}
		m[key] = a
		return a
	}

	addAll := func(r *UsageRecord, d *UsageDaily) {
		totalAgg.addRecordOrDaily(r, d)
		var day string
		if r != nil {
			day = r.Day
		} else {
			day = d.Day
		}
		tp := trend[day]
		if tp == nil {
			tp = &UsageTrendPoint{Day: day}
			trend[day] = tp
		}
		tp.Requests++
		if r != nil {
			switch r.UsageStatus {
			case UsageActual, UsagePartial:
				tp.Total += r.Total
			case UsageEstimated:
				tp.EstimatedTotal += r.Total
			default:
				tp.UnknownRequests++
			}
		} else {
			tp.Total += d.Total
			tp.EstimatedTotal += d.EstTotal
			tp.UnknownRequests += d.Unknown
		}
	}

	for i := range records {
		r := &records[i]
		if !from.IsZero() && r.Time.Before(from) {
			continue
		}
		if r.Time.After(to) {
			continue
		}
		if !match(r.SourceID, r.BaseURL, r.ModelID, r.Feature) {
			continue
		}
		addAll(r, nil)
		a := getAgg(bySource, r.SourceID+"|"+r.BaseURL, func(b *UsageBucket) {
			b.SourceID, b.SourceName, b.BaseURL, b.Protocol = r.SourceID, r.SourceName, r.BaseURL, r.Protocol
		})
		a.addRecord(*r)
		am := getAgg(byModel, r.ModelID, func(b *UsageBucket) { b.ModelID, b.ModelName = r.ModelID, r.ModelName })
		am.addRecord(*r)
		af := getAgg(byFeature, r.Feature, func(b *UsageBucket) { b.Feature = r.Feature })
		af.addRecord(*r)
	}
	for i := range daily {
		d := &daily[i]
		if fromDay != "" && d.Day < fromDay {
			continue
		}
		if d.Day > toDay {
			continue
		}
		if !match(d.SourceID, d.BaseURL, d.ModelID, d.Feature) {
			continue
		}
		addAll(nil, d)
		a := getAgg(bySource, d.SourceID+"|"+d.BaseURL, func(b *UsageBucket) {
			b.SourceID, b.SourceName, b.BaseURL, b.Protocol = d.SourceID, d.SourceName, d.BaseURL, d.Protocol
		})
		a.addDaily(*d)
		am := getAgg(byModel, d.ModelID, func(b *UsageBucket) { b.ModelID, b.ModelName = d.ModelID, d.ModelName })
		am.addDaily(*d)
		af := getAgg(byFeature, d.Feature, func(b *UsageBucket) { b.Feature = d.Feature })
		af.addDaily(*d)
	}
	st := UsageStats{
		RangeKey: rangeKey, Requests: totalAgg.b.Requests, ActualRequests: totalAgg.b.ActualRequests,
		EstimatedRequests: totalAgg.b.EstimatedRequests, UnknownRequests: totalAgg.b.UnknownRequests,
		Prompt: totalAgg.b.Prompt, Completion: totalAgg.b.Completion, Total: totalAgg.b.Total,
		CachedRead: totalAgg.b.CachedRead, CachedWrite: totalAgg.b.CachedWrite, Reasoning: totalAgg.b.Reasoning,
		EstimatedPrompt: totalAgg.b.EstimatedPrompt, EstimatedCompletion: totalAgg.b.EstimatedCompletion,
		EstimatedTotal: totalAgg.b.EstimatedTotal,
		Note:           "累计用量仅代表本应用能够记录的请求消耗，不代表 API 账户在其他应用中的全部消耗；实际值与估算值分开统计，未知用量请求不计入 Token 数值。",
	}
	if !from.IsZero() {
		st.From = dayOf(from)
	}
	if !to.IsZero() {
		st.To = dayOf(to)
	}
	bucketSort := func(m map[string]*agg) []UsageBucket {
		out := make([]UsageBucket, 0, len(m))
		for _, a := range m {
			out = append(out, a.b)
		}
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].Total != out[j].Total {
				return out[i].Total > out[j].Total
			}
			if out[i].EstimatedTotal != out[j].EstimatedTotal {
				return out[i].EstimatedTotal > out[j].EstimatedTotal
			}
			return out[i].Key < out[j].Key
		})
		return out
	}
	st.BySource = bucketSort(bySource)
	st.ByModel = bucketSort(byModel)
	st.ByFeature = bucketSort(byFeature)
	if st.BySource == nil {
		st.BySource = []UsageBucket{}
	}
	if st.ByModel == nil {
		st.ByModel = []UsageBucket{}
	}
	if st.ByFeature == nil {
		st.ByFeature = []UsageBucket{}
	}
	keys := make([]string, 0, len(trend))
	for k := range trend {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > 31 && rangeKey == "all" {
		keys = keys[len(keys)-31:]
	}
	st.Trend = make([]UsageTrendPoint, 0, len(keys))
	for _, k := range keys {
		st.Trend = append(st.Trend, *trend[k])
	}
	return st
}

func (a *agg) addRecordOrDaily(r *UsageRecord, d *UsageDaily) {
	if r != nil {
		a.addRecord(*r)
	} else {
		a.addDaily(*d)
	}
}

// RecentRecords 返回指定过滤与时间范围内的明细（新的在前），仅含最近未聚合的请求。
func (us *usageStore) RecentRecords(f UsageFilter, limit int) []UsageRecord {
	us.mu.Lock()
	us.rollLocked(us.nowFn())
	records := append([]UsageRecord(nil), us.records...)
	us.mu.Unlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	now := us.nowFn()
	today := startOfDay(now)
	var from time.Time
	switch strings.ToLower(f.RangeKey) {
	case "today":
		from = today
	case "7d":
		from = today.AddDate(0, 0, -6)
	case "30d":
		from = today.AddDate(0, 0, -29)
	case "custom":
		if t, ok := parseDayParam(f.From, false); ok {
			from = t
		}
	}
	out := make([]UsageRecord, 0, limit)
	for i := len(records) - 1; i >= 0 && len(out) < limit; i-- {
		r := records[i]
		if !from.IsZero() && r.Time.Before(from) {
			continue
		}
		if f.SourceID != "" && r.SourceID != f.SourceID {
			continue
		}
		if f.BaseURL != "" && r.BaseURL != f.BaseURL {
			continue
		}
		if f.ModelID != "" && r.ModelID != f.ModelID {
			continue
		}
		if f.Feature != "" && r.Feature != f.Feature {
			continue
		}
		out = append(out, r)
	}
	return out
}
