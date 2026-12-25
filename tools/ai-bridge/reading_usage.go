package main

import (
	"net/http"
	"sort"
	"time"
)

type readingUsageBucket struct {
	Key               string `json:"key"`
	Name              string `json:"name,omitempty"`
	Requests          int    `json:"requests"`
	Success           int    `json:"success"`
	Failed            int    `json:"failed"`
	Cancelled         int    `json:"cancelled"`
	ActualRequests    int    `json:"actual_requests"`
	EstimatedRequests int    `json:"estimated_requests"`
	UnknownRequests   int    `json:"unknown_requests"`
	Prompt            int64  `json:"prompt"`
	Completion        int64  `json:"completion"`
	Total             int64  `json:"total"`
	EstimatedTotal    int64  `json:"estimated_total"`
	AvgDurationMS     int64  `json:"avg_duration_ms"`
}

type readingUsageSummary struct {
	Requests          int                  `json:"requests"`
	Success           int                  `json:"success"`
	Failed            int                  `json:"failed"`
	Cancelled         int                  `json:"cancelled"`
	ActualRequests    int                  `json:"actual_requests"`
	EstimatedRequests int                  `json:"estimated_requests"`
	UnknownRequests   int                  `json:"unknown_requests"`
	ActualPrompt      int64                `json:"actual_prompt"`
	ActualCompletion  int64                `json:"actual_completion"`
	ActualTotal       int64                `json:"actual_total"`
	EstimatedPrompt   int64                `json:"estimated_prompt"`
	EstimatedCompletion int64              `json:"estimated_completion"`
	EstimatedTotal    int64                `json:"estimated_total"`
	AvgDurationMS     int64                `json:"avg_duration_ms"`
	AvgFirstTokenMS   int64                `json:"avg_first_token_ms"`
	CacheHits         int64                `json:"cache_hits"`
	CacheHitsToday    int64                `json:"cache_hits_today"`
	CacheEntries      int                  `json:"cache_entries"`
	ByChannel         []readingUsageBucket `json:"by_channel"`
	ByModel           []readingUsageBucket `json:"by_model"`
	ByFeature         []readingUsageBucket `json:"by_feature"`
	ByDay             []readingUsageBucket `json:"by_day"`
	Note              string               `json:"note"`
}

type readingUsageAttempt struct {
	Time          time.Time `json:"time"`
	Task          string    `json:"task"`
	Feature       string    `json:"feature"`
	ChannelID     string    `json:"channel_id"`
	ChannelName   string    `json:"channel_name"`
	ModelID       string    `json:"model_id"`
	ModelName     string    `json:"model_name"`
	Status        string    `json:"status"`
	UsageStatus   string    `json:"usage_status"`
	Prompt        int64     `json:"prompt,omitempty"`
	Completion    int64     `json:"completion,omitempty"`
	Total         int64     `json:"total,omitempty"`
	DurationMS    int64     `json:"duration_ms,omitempty"`
	FirstTokenMS  int64     `json:"first_token_ms,omitempty"`
	Error         string    `json:"error,omitempty"`
	Attempt       int       `json:"attempt"`
	Context       string    `json:"context,omitempty"`
}

type usageAcc struct {
	b readingUsageBucket
	durationSum int64
	durationN   int64
}

func (a *usageAcc) add(r UsageRecord) {
	a.b.Requests++
	switch r.Status {
	case "ok":
		a.b.Success++
	case "error":
		a.b.Failed++
	case "cancelled":
		a.b.Cancelled++
	}
	switch r.UsageStatus {
	case UsageActual:
		a.b.ActualRequests++
		a.b.Prompt += r.Prompt
		a.b.Completion += r.Completion
		total := r.Total
		if total <= 0 {
			total = r.Prompt + r.Completion
		}
		a.b.Total += total
	case UsageEstimated:
		a.b.EstimatedRequests++
		a.b.EstimatedTotal += r.Total
	default:
		a.b.UnknownRequests++
	}
	if r.DurationMS > 0 {
		a.durationSum += r.DurationMS
		a.durationN++
	}
	a.b.AvgDurationMS = 0
}

func finalizeBuckets(m map[string]*usageAcc) []readingUsageBucket {
	out := []readingUsageBucket{}
	for k, a := range m {
		a.b.Key = k
		if a.durationN > 0 {
			a.b.AvgDurationMS = a.durationSum / a.durationN
		}
		out = append(out, a.b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Requests != out[j].Requests {
			return out[i].Requests > out[j].Requests
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func (s *readingService) readingUsageSummary() (readingUsageSummary, []readingUsageAttempt) {
	sum := readingUsageSummary{Note: "actual 为上游明确返回的用量；estimated 为本地字符估算；unknown 表示上游未提供用量，三者不混算。", ByChannel: []readingUsageBucket{}, ByModel: []readingUsageBucket{}, ByFeature: []readingUsageBucket{}, ByDay: []readingUsageBucket{}}
	recent := []readingUsageAttempt{}
	now := time.Now()
	today := now.Format("2006-01-02")
	s.mu.Lock()
	sum.CacheHits = s.cacheMeta.Hits
	sum.CacheHitsToday = s.cacheMeta.HitsByDay[today]
	sum.CacheEntries = len(s.cache)
	s.mu.Unlock()
	if s.b == nil || s.b.usage == nil {
		return sum, recent
	}
	channels := map[string]*usageAcc{}
	models := map[string]*usageAcc{}
	features := map[string]*usageAcc{}
	days := map[string]*usageAcc{}
	accMap := func(m map[string]*usageAcc, key string) *usageAcc {
		a := m[key]
		if a == nil {
			a = &usageAcc{b: readingUsageBucket{Key: key}}
			m[key] = a
		}
		return a
	}
	var durationSum, ftSum int64
	var durationN, ftN int64
	us := s.b.usage
	us.mu.Lock()
	records := append([]UsageRecord(nil), us.records...)
	us.mu.Unlock()
	for _, r := range records {
		if r.Context != "reading" {
			continue
		}
		sum.Requests++
		switch r.Status {
		case "ok":
			sum.Success++
		case "error":
			sum.Failed++
		case "cancelled":
			sum.Cancelled++
		}
		switch r.UsageStatus {
		case UsageActual:
			sum.ActualRequests++
			sum.ActualPrompt += r.Prompt
			sum.ActualCompletion += r.Completion
			total := r.Total
			if total <= 0 {
				total = r.Prompt + r.Completion
			}
			sum.ActualTotal += total
		case UsageEstimated:
			sum.EstimatedRequests++
			sum.EstimatedPrompt += r.Prompt
			sum.EstimatedCompletion += r.Completion
			sum.EstimatedTotal += r.Total
		default:
			sum.UnknownRequests++
		}
		if r.DurationMS > 0 {
			durationSum += r.DurationMS
			durationN++
		}
		if r.FirstTokenMS > 0 {
			ftSum += r.FirstTokenMS
			ftN++
		}
		ck := r.SourceID
		acc := accMap(channels, ck)
		acc.b.Name = r.SourceName
		acc.add(r)
		mk := r.SourceID + "/" + r.ModelID
		ma := accMap(models, mk)
		ma.b.Name = r.ModelName
		ma.add(r)
		fk := r.Task
		if fk == "" {
			fk = r.Feature
		}
		accMap(features, fk).add(r)
		dk := r.Time.Local().Format("2006-01-02")
		if r.Time.IsZero() {
			dk = "unknown"
		}
		accMap(days, dk).add(r)
		recent = append(recent, readingUsageAttempt{
			Time: r.Time, Task: r.Task, Feature: r.Feature, ChannelID: r.SourceID, ChannelName: r.SourceName,
			ModelID: r.ModelID, ModelName: r.ModelName, Status: r.Status, UsageStatus: r.UsageStatus,
			Prompt: r.Prompt, Completion: r.Completion, Total: r.Total, DurationMS: r.DurationMS,
			FirstTokenMS: r.FirstTokenMS, Error: r.Error, Attempt: r.Attempt, Context: r.Context,
		})
	}
	if durationN > 0 {
		sum.AvgDurationMS = durationSum / durationN
	}
	if ftN > 0 {
		sum.AvgFirstTokenMS = ftSum / ftN
	}
	sum.ByChannel = finalizeBuckets(channels)
	sum.ByModel = finalizeBuckets(models)
	sum.ByFeature = finalizeBuckets(features)
	sum.ByDay = finalizeBuckets(days)
	sort.SliceStable(recent, func(i, j int) bool { return recent[i].Time.After(recent[j].Time) })
	if len(recent) > 50 {
		recent = recent[:50]
	}
	return sum, recent
}

func (s *readingService) handleUsage(w http.ResponseWriter, r *http.Request) {
	if !readingRequireMethod(w, r, http.MethodGet) {
		return
	}
	sum, recent := s.readingUsageSummary()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "summary": sum, "recent": recent, "generated_at": time.Now().UTC()})
}
