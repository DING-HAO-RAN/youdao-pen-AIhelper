package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoreHistoryPruneDeleteClearAndUsageIndependent(t *testing.T) {
	dir := t.TempDir()
	store, err := newStore(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	us, _ := loadUsageStore(filepath.Join(dir, "data", "usage", "usage.json"))
	now := time.Now()
	// 创建 5 个会话，上限改为 3 应删最早 2 个及其图片
	for i := 0; i < 5; i++ {
		sess := &Session{ID: "s" + string(rune('a'+i)), Title: "题" + string(rune('A'+i)), CreatedAt: now.Add(time.Duration(i) * time.Second), Messages: []Message{{ID: "u", Role: "user", Text: "hello " + string(rune('a'+i))}}}
		img, err := store.AddImage(sess, ImageInput{Data: []byte{0xff, 0xd8, 0xff, 0xd9}, Mime: "image/jpeg", Format: "jpeg"}, "scan", "u")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.ReadImage(sess, img.ID); err != nil {
			t.Fatalf("stored image unreadable: %v", err)
		}
		// 每记录一次真实使用量
		rec := UsageRecord{ReqID: "req-" + sess.ID, SourceID: "src", SourceName: "来源", BaseURL: "http://x", ModelID: "m", ModelName: "模型", Feature: "scan", UsageStatus: UsageActual, Prompt: 10, Completion: 5, Total: 15}
		if err := us.FinalizeRequest(rec); err != nil {
			t.Fatal(err)
		}
		if err := store.CreateSession(sess); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.UpdateSettings(func(st *AppSettings) { st.HistoryLimit = 3 }); err != nil {
		t.Fatal(err)
	}
	sessions, _ := store.ListSessions()
	if len(sessions) != 3 {
		t.Fatalf("history limit not applied: %d", len(sessions))
	}
	if _, err := os.Stat(filepath.Join(store.imagesDir(), "sa")); !os.IsNotExist(err) {
		t.Fatalf("pruned session images not cleaned")
	}
	if _, err := os.Stat(filepath.Join(store.imagesDir(), "se")); err != nil {
		t.Fatalf("newest session images should remain: %v", err)
	}
	// 搜索答案/标题
	list, total, _ := store.SearchHistory(HistoryQuery{Query: "题D", Sort: "updated_desc"})
	if total != 1 || len(list) != 1 || list[0].ID != "sd" {
		t.Fatalf("search failed: %+v", list)
	}
	// 删除单条，再清空：用量保持不变
	if err := store.DeleteSession("sd"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(store.imagesDir(), "sd")); !os.IsNotExist(err) {
		t.Fatalf("deleted session images remain")
	}
	st := us.Stats(UsageFilter{RangeKey: "all"})
	if st.Requests != 5 || st.Total != 75 {
		t.Fatalf("usage must be independent from history: %+v", st)
	}
	if err := store.ClearHistory(); err != nil {
		t.Fatal(err)
	}
	sessions, _ = store.ListSessions()
	if len(sessions) != 0 {
		t.Fatalf("history not cleared: %d", len(sessions))
	}
	st = us.Stats(UsageFilter{RangeKey: "all"})
	if st.Requests != 5 || st.Total != 75 {
		t.Fatalf("clear history touched usage: %+v", st)
	}
}

func TestHistoryLimitDefaultsAndLegacyMigration(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// 旧版设置文件没有 schema：旧默认 100 一次性提升为 500，其他字段保持不变。
	if err := os.WriteFile(filepath.Join(dataDir, "settings.json"), []byte(`{"history_limit":100,"user_requirements":"保持简洁"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := newStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	st := store.Settings()
	if st.HistoryLimit != 500 || st.UserRequirements != "保持简洁" || st.Schema != settingsSchema {
		t.Fatalf("legacy settings migration: %+v", st)
	}
	// 旧版自定义值不被覆盖。
	if err := os.WriteFile(filepath.Join(dataDir, "settings.json"), []byte(`{"history_limit":50}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := store.Settings(); got.HistoryLimit != 50 {
		t.Fatalf("custom limit lost: %+v", got)
	}
	// 新 schema 下 100 是用户主动选择，不再迁移。
	if err := os.WriteFile(filepath.Join(dataDir, "settings.json"), []byte(`{"schema":1,"history_limit":100}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := store.Settings(); got.HistoryLimit != 100 {
		t.Fatalf("new schema limit changed: %+v", got)
	}
	if got, err := store.UpdateSettings(func(s *AppSettings) { s.HistoryLimit = 500 }); err != nil || got.HistoryLimit != 500 {
		t.Fatalf("save 500: %+v %v", got, err)
	}
	if got, _ := store.UpdateSettings(func(s *AppSettings) { s.HistoryLimit = 9000 }); got.HistoryLimit != maxHistoryLimit {
		t.Fatalf("clamp max: %+v", got)
	}
	// 新建 store 的默认上限。
	store2, _ := newStore(filepath.Join(dir, "data2"))
	if got := store2.Settings(); got.HistoryLimit != 500 {
		t.Fatalf("default history limit: %+v", got)
	}
}

func TestRecoverInterruptedKeepsPartial(t *testing.T) {
	dir := t.TempDir()
	store, _ := newStore(filepath.Join(dir, "data"))
	sess := &Session{ID: "sint", Title: "中断", Messages: []Message{
		{ID: "u", Role: "user", Text: "问题"},
		{ID: "a", Role: "assistant", Active: 0, Versions: []AnswerVersion{{ID: "v1", Status: "generating", Content: "已经收到的一半", ModelID: "m"}}},
	}}
	if err := store.CreateSession(sess); err != nil {
		t.Fatal(err)
	}
	store2, _ := newStore(filepath.Join(dir, "data"))
	got, err := store2.GetSession("sint")
	if err != nil {
		t.Fatal(err)
	}
	v := got.Messages[1].Versions[0]
	if v.Status != "interrupted" || v.Content != "已经收到的一半" || v.Error == "" {
		t.Fatalf("recover failed: %+v", v)
	}
}

func TestPrepareImageKeepsSmallOriginalAndCompressesLargeJPEG(t *testing.T) {
	small := []byte{0xff, 0xd8, 0xff, 0xd9}
	out, err := prepareImage(ImageInput{Data: small, Mime: "image/jpeg", Format: "jpeg"})
	if err != nil || !bytes.Equal(out.Data, small) {
		t.Fatalf("small image must stay byte-identical: %v", err)
	}
	// 生成大于 360 KiB 的噪声 JPEG
	img := image.NewRGBA(image.Rect(0, 0, 500, 500))
	seed := uint32(1)
	for y := 0; y < 500; y++ {
		for x := 0; x < 500; x++ {
			seed = seed*1664525 + 1013904223
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(seed>>24), byte(seed>>16), byte(seed>>8), 255
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 100})
	if buf.Len() <= 360<<10 {
		t.Skipf("noise jpeg only %d bytes", buf.Len())
	}
	big, err := prepareImage(ImageInput{Data: buf.Bytes(), Mime: "image/jpeg", Format: "jpeg"})
	if err != nil {
		t.Fatal(err)
	}
	if len(big.Data) >= buf.Len() {
		t.Fatalf("large jpeg should be compressed: %d -> %d", buf.Len(), len(big.Data))
	}
	if big.Width != 500 || big.Height != 500 {
		t.Fatalf("dimensions changed: %dx%d", big.Width, big.Height)
	}
}

func TestUsageStatsRangesFiltersRollupIdempotent(t *testing.T) {
	us := &usageStore{nowFn: time.Now, path: filepath.Join(t.TempDir(), "usage.json")}
	now := time.Now()
	loc := time.Local
	today := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, loc)
	us.nowFn = func() time.Time { return today }
	// 今日：两个来源，两条实际，一条估算，一条未知
	records := []UsageRecord{
		{ReqID: "r1", Time: today, SourceID: "a", SourceName: "A", BaseURL: "u1", ModelID: "m1", ModelName: "M1", Feature: "scan", UsageStatus: UsageActual, Prompt: 100, Completion: 20, Total: 120, CachedRead: 30, Reasoning: 5, Status: "ok"},
		{ReqID: "r2", Time: today, SourceID: "a", SourceName: "A", BaseURL: "u2", ModelID: "m1", ModelName: "M1", Feature: "text", UsageStatus: UsageActual, Prompt: 50, Completion: 10, Total: 60, Status: "ok"},
		{ReqID: "r3", Time: today, SourceID: "b", SourceName: "B", BaseURL: "u3", ModelID: "m2", ModelName: "M2", Feature: "essay", UsageStatus: UsageEstimated, Prompt: 40, Completion: 10, Total: 50, Status: "ok"},
		{ReqID: "r4", Time: today, SourceID: "b", SourceName: "B", BaseURL: "u3", ModelID: "m2", ModelName: "M2", Feature: "scan", UsageStatus: UsageUnknown, Images: 2, Status: "ok"},
	}
	reqIDs := make([]string, 0, len(records))
	for i := range records {
		// 模拟真实请求：先登记 pending，再以实际/估算/未知结果完成
		r0 := records[i]
		r0.UsageStatus = ""
		id, err := us.BeginRequest(r0)
		if err != nil {
			t.Fatal(err)
		}
		reqIDs = append(reqIDs, id)
		r := records[i]
		r.ReqID = id
		if err := us.FinalizeRequest(r); err != nil {
			t.Fatal(err)
		}
	}
	_ = reqIDs
	// 幂等：同一 ReqID 完成两次只算一次
	done := records[0]
	done.ReqID = reqIDs[0]
	done.Status = "ok"
	for i := 0; i < 2; i++ {
		if err := us.FinalizeRequest(done); err != nil {
			t.Fatal(err)
		}
	}
	st := us.Stats(UsageFilter{RangeKey: "today"})
	if st.Requests != 4 || st.ActualRequests != 2 || st.EstimatedRequests != 1 || st.UnknownRequests != 1 {
		t.Fatalf("stats counts: %+v", st)
	}
	if st.Total != 180 || st.Prompt != 150 || st.Completion != 30 || st.CachedRead != 30 || st.Reasoning != 5 || st.EstimatedTotal != 50 {
		t.Fatalf("stats token sums: %+v", st)
	}
	if len(st.BySource) != 3 {
		t.Fatalf("same source different base_url must be separate: %+v", st.BySource)
	}
	if len(st.ByModel) != 2 || len(st.ByFeature) != 3 {
		t.Fatalf("model/feature buckets: %+v / %+v", st.ByModel, st.ByFeature)
	}
	// 过滤模型
	filtered := us.Stats(UsageFilter{RangeKey: "today", ModelID: "m2"})
	if filtered.Requests != 2 || filtered.Total != 0 || filtered.EstimatedTotal != 50 {
		t.Fatalf("model filter: %+v", filtered)
	}
	// 过滤来源
	filtered = us.Stats(UsageFilter{RangeKey: "today", SourceID: "a"})
	if filtered.Requests != 2 || filtered.Total != 180 {
		t.Fatalf("source filter: %+v", filtered)
	}
	// 7 天与今天一致；30 天一致
	if d7 := us.Stats(UsageFilter{RangeKey: "7d"}); d7.Total != 180 {
		t.Fatalf("7d: %+v", d7)
	}
	// 聚合：把时钟推到 40 天后，旧明细折叠为 daily，仍可查 all
	us.nowFn = func() time.Time { return today.AddDate(0, 0, 40) }
	stAll := us.Stats(UsageFilter{RangeKey: "all"})
	if stAll.Requests != 4 || stAll.Total != 180 || stAll.EstimatedTotal != 50 || stAll.UnknownRequests != 1 {
		t.Fatalf("rolled stats: %+v", stAll)
	}
	// 新的一天不应把旧数据算进 today
	if d := us.Stats(UsageFilter{RangeKey: "today"}); d.Requests != 0 {
		t.Fatalf("today after roll should be 0: %+v", d)
	}
	// 自定义范围包含旧日期
	oldDay := today.Format("2006-01-02")
	if c := us.Stats(UsageFilter{RangeKey: "custom", From: oldDay, To: oldDay}); c.Requests != 4 || c.Total != 180 {
		t.Fatalf("custom historical range: %+v", c)
	}
	// 重置只清用量
	if err := us.Reset(); err != nil {
		t.Fatal(err)
	}
	if all := us.Stats(UsageFilter{RangeKey: "all"}); all.Requests != 0 || all.Total != 0 {
		t.Fatalf("reset failed: %+v", all)
	}
}

func TestPendingAppendValidation(t *testing.T) {
	dir := t.TempDir()
	store, _ := newStore(filepath.Join(dir, "data"))
	sess := &Session{ID: "s1", Messages: []Message{}}
	_ = store.CreateSession(sess)
	if err := store.SetPendingAppend("s1"); err != nil {
		t.Fatal(err)
	}
	if p := store.PendingAppend(); p == nil || p.SessionID != "s1" {
		t.Fatalf("pending=%+v", p)
	}
	store.ClearPendingAppend()
	if p := store.PendingAppend(); p != nil {
		t.Fatalf("pending should clear")
	}
	if err := store.SetPendingAppend("nope"); err == nil {
		t.Fatalf("unknown session must fail")
	}
}

func TestSessionSearchInAnswerAndOCR(t *testing.T) {
	store, _ := newStore(t.TempDir())
	_ = store.CreateSession(&Session{ID: "s1", Title: "数学", Messages: []Message{
		{ID: "u", Role: "user", OCR: "已知抛物线焦点", Text: ""},
		{ID: "a", Role: "assistant", Active: 0, Versions: []AnswerVersion{{ID: "v", Content: "使用韦达定理求解", Status: "done"}}},
	}})
	_, total, _ := store.SearchHistory(HistoryQuery{Query: "韦达定理"})
	if total != 1 {
		t.Fatalf("search in answer failed")
	}
	_, total, _ = store.SearchHistory(HistoryQuery{Query: "抛物线"})
	if total != 1 {
		t.Fatalf("search in OCR failed")
	}
	if !strings.Contains(sessionSummary(&Session{Messages: []Message{{ID: "u", Role: "user", Text: "摘要"}}}).Summary, "摘要") {
		t.Fatalf("summary")
	}
}
