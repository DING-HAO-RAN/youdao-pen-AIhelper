package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type ReadingFollowup struct {
	ID           string    `json:"id"`
	Question     string    `json:"question"`
	Answer       string    `json:"answer"`
	Status       string    `json:"status"` // generating | done | error | cancelled
	Error        string    `json:"error,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	ChannelName  string    `json:"channel_name,omitempty"`
	ModelName    string    `json:"model_name,omitempty"`
	FallbackUsed bool      `json:"fallback_used,omitempty"`
}

type ReadingRecord struct {
	ID                string            `json:"id"`
	ArticleID         string            `json:"article_id"`
	Title             string            `json:"title"`
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
	RawText           string            `json:"raw_text"`
	CleanedText       string            `json:"cleaned_text"`
	EditedText        string            `json:"edited_text,omitempty"`
	Edited            bool              `json:"edited"`
	SubmittedText     string            `json:"submitted_text,omitempty"`
	TextWarnings      []string          `json:"text_warnings,omitempty"`
	TextComplete      bool              `json:"text_complete"`
	TextIncompleteWhy []string          `json:"text_incomplete_why,omitempty"`
	Translation       string            `json:"translation"`
	TranslationStatus string            `json:"translation_status"` // pending | generating | done | error | cancelled | interrupted
	TranslationError  string            `json:"translation_error,omitempty"`
	Mode              string            `json:"mode"`
	AutoStrategy      string            `json:"auto_strategy,omitempty"`
	Depth             string            `json:"depth"`
	SourceLang        string            `json:"source_lang"`
	TargetLang        string            `json:"target_lang"`
	Style             string            `json:"style"`
	Grammar           *GrammarResult    `json:"grammar,omitempty"`
	GrammarStatus     string            `json:"grammar_status"` // "" | pending | generating | done | error | cancelled | interrupted
	GrammarError      string            `json:"grammar_error,omitempty"`
	TranslationModel  *ModelRef         `json:"translation_model,omitempty"`
	TranslationFallback bool            `json:"translation_fallback,omitempty"`
	GrammarFallback   bool              `json:"grammar_fallback,omitempty"`
	ContextEnabled    bool              `json:"context_enabled"`
	ContextUsedIDs    []string          `json:"context_used_ids,omitempty"`
	ContextCount      int               `json:"context_count,omitempty"`
	Followups         []ReadingFollowup `json:"followups,omitempty"`
	Source            string            `json:"source,omitempty"` // native_scan | input | append
	FavoriteID        string            `json:"favorite_id,omitempty"`
}

type ModelRef struct {
	ChannelID   string `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	ModelID     string `json:"model_id"`
	ModelName   string `json:"model_name"`
}

type FavoriteWord struct {
	Word           string   `json:"word"`
	Phonetic       string   `json:"phonetic,omitempty"`
	POS            string   `json:"pos,omitempty"`
	Meaning        string   `json:"meaning"`
	Collocations   []string `json:"collocations,omitempty"`
}

type Favorite struct {
	ID           string          `json:"id"`
	RecordID     string          `json:"record_id"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
	Note         string          `json:"note,omitempty"`
	Snapshot     ReadingRecord   `json:"snapshot"`
	KeyWords     []FavoriteWord  `json:"key_words,omitempty"`
}

type WordEntry struct {
	ID              string   `json:"id"`
	Word            string   `json:"word"`
	Normalized      string   `json:"normalized"`
	Phonetic        string   `json:"phonetic,omitempty"`
	POS             string   `json:"pos,omitempty"`
	ContextMeaning  string   `json:"context_meaning,omitempty"`
	CommonMeaning   string   `json:"common_meaning,omitempty"`
	Collocations    []string `json:"collocations,omitempty"`
	Note            string   `json:"note,omitempty"`
	SourceSentence  string   `json:"source_sentence,omitempty"`
	SourceRecordID  string   `json:"source_record_id,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type GrammarCacheEntry struct {
	Raw          string             `json:"raw"`
	Structured   *GrammarStructured `json:"structured,omitempty"`
	GeneratedAt  time.Time          `json:"generated_at"`
	ChannelName  string             `json:"channel_name,omitempty"`
	ModelID      string             `json:"model_id,omitempty"`
	ModelName    string             `json:"model_name,omitempty"`
	Depth        string             `json:"depth,omitempty"`
	RecordID     string             `json:"record_id,omitempty"`
	LastUsedAt   time.Time          `json:"last_used_at"`
	UsedCount    int                `json:"used_count"`
	CreatedAt    time.Time          `json:"created_at"`
}

type readingCacheMeta struct {
	Hits      int64            `json:"hits"`
	HitsByDay map[string]int64 `json:"hits_by_day,omitempty"`
}

type readingActiveState struct {
	ArticleID     string    `json:"article_id"`
	PendingAppend bool      `json:"pending_append"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type readingPromptState struct {
	Overrides map[string]string `json:"overrides"`
}

type readingService struct {
	b       *bridge
	dir     string
	mu      sync.Mutex
	cfg     *ReadingConfig
	records []ReadingRecord
	favorites []Favorite
	words   []WordEntry
	cache   map[string]GrammarCacheEntry
	cacheMeta readingCacheMeta
	prompts map[string]string
	active  readingActiveState
	jobs    map[string]*readingJob
	jobSeq  atomic.Uint64
	idSeq   atomic.Uint64
	lan     *readingLAN
	resultCache map[string]string
}

func readingHomeDir(b *bridge) string {
	if v := strings.TrimSpace(os.Getenv("AIREADING_HOME")); v != "" {
		return v
	}
	base := "/userdisk/p5lab"
	if b != nil && b.cfg != nil {
		parent := filepath.Dir(strings.TrimSpace(b.cfg.StateDir))
		if parent != "" && parent != "." && parent != "/" {
			base = parent
		}
	}
	return filepath.Join(base, "ai-reading")
}

func newReadingService(b *bridge) (*readingService, error) {
	return newReadingServiceAt(b, readingHomeDir(b))
}

func newReadingServiceAt(b *bridge, dir string) (*readingService, error) {
	s := &readingService{
		b: b, dir: dir, cfg: &ReadingConfig{}, cache: map[string]GrammarCacheEntry{},
		cacheMeta: readingCacheMeta{HitsByDay: map[string]int64{}}, prompts: map[string]string{},
		jobs: map[string]*readingJob{}, resultCache: map[string]string{},
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	cfgPath := s.configPath()
	if raw, err := os.ReadFile(cfgPath); err == nil {
		var cfg ReadingConfig
		if e := json.Unmarshal(raw, &cfg); e != nil {
			return nil, fmt.Errorf("读取精读配置失败: %w", e)
		}
		s.cfg = &cfg
	} else if os.IsNotExist(err) {
		s.cfg = defaultReadingConfig(b.cfg)
	} else {
		return nil, err
	}
	normalizeReadingConfig(s.cfg, b.cfg)
	_ = s.saveConfigLocked()
	if err := s.loadPromptsLocked(); err != nil {
		return nil, err
	}
	if err := s.loadRecordsLocked(); err != nil {
		return nil, err
	}
	if err := s.loadFavoritesLocked(); err != nil {
		return nil, err
	}
	if err := s.loadWordsLocked(); err != nil {
		return nil, err
	}
	if err := s.loadCacheLocked(); err != nil {
		return nil, err
	}
	_ = s.loadStateLocked()
	s.recoverInterruptedLocked()
	s.tryImportLocked()
	return s, nil
}

func (s *readingService) configPath() string  { return filepath.Join(s.dir, "config.json") }
func (s *readingService) promptsPath() string { return filepath.Join(s.dir, "prompts.json") }
func (s *readingService) recordsPath() string { return filepath.Join(s.dir, "records.json") }
func (s *readingService) favoritesPath() string { return filepath.Join(s.dir, "favorites.json") }
func (s *readingService) wordsPath() string   { return filepath.Join(s.dir, "words.json") }
func (s *readingService) cachePath() string   { return filepath.Join(s.dir, "cache", "grammar.json") }
func (s *readingService) cacheMetaPath() string { return filepath.Join(s.dir, "cache", "meta.json") }
func (s *readingService) statePath() string   { return filepath.Join(s.dir, "state.json") }

func (s *readingService) writeJSONFile(path string, v any, perm os.FileMode) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return atomicWrite(path, raw, perm)
}

func readJSONFile(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(raw) > 16<<20 {
		return fmt.Errorf("文件过大: %s", filepath.Base(path))
	}
	return json.Unmarshal(raw, dst)
}

func (s *readingService) saveConfigLocked() error {
	return s.writeJSONFile(s.configPath(), s.cfg, 0o600)
}
func (s *readingService) saveRecordsLocked() error { return s.writeJSONFile(s.recordsPath(), s.records, 0o600) }
func (s *readingService) saveFavoritesLocked() error { return s.writeJSONFile(s.favoritesPath(), s.favorites, 0o600) }
func (s *readingService) saveWordsLocked() error { return s.writeJSONFile(s.wordsPath(), s.words, 0o600) }
func (s *readingService) saveStateLocked() error { return s.writeJSONFile(s.statePath(), s.active, 0o600) }
func (s *readingService) saveCacheMetaLocked() error { return s.writeJSONFile(s.cacheMetaPath(), s.cacheMeta, 0o600) }
func (s *readingService) savePromptsLocked() error {
	return s.writeJSONFile(s.promptsPath(), readingPromptState{Overrides: s.prompts}, 0o600)
}

func (s *readingService) loadPromptsLocked() error {
	var st readingPromptState
	if err := readJSONFile(s.promptsPath(), &st); err != nil && !os.IsNotExist(err) {
		return err
	}
	if st.Overrides != nil {
		for k, v := range st.Overrides {
			if isReadingPromptID(k) && strings.TrimSpace(v) != "" {
				s.prompts[k] = v
			}
		}
	}
	return nil
}

func (s *readingService) loadRecordsLocked() error {
	err := readJSONFile(s.recordsPath(), &s.records)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil && len(s.records) > readingDefaultHistoryLimit {
		s.pruneHistoryLocked()
	}
	return nil
}

func (s *readingService) loadFavoritesLocked() error {
	err := readJSONFile(s.favoritesPath(), &s.favorites)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *readingService) loadWordsLocked() error {
	err := readJSONFile(s.wordsPath(), &s.words)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *readingService) loadCacheLocked() error {
	if err := readJSONFile(s.cachePath(), &s.cache); err != nil && !os.IsNotExist(err) {
		return err
	}
	if s.cache == nil {
		s.cache = map[string]GrammarCacheEntry{}
	}
	if err := readJSONFile(s.cacheMetaPath(), &s.cacheMeta); err != nil && !os.IsNotExist(err) {
		return err
	}
	if s.cacheMeta.HitsByDay == nil {
		s.cacheMeta.HitsByDay = map[string]int64{}
	}
	return nil
}

func (s *readingService) loadStateLocked() error {
	if err := readJSONFile(s.statePath(), &s.active); err != nil && !os.IsNotExist(err) {
		return err
	}
	if s.active.ArticleID == "" {
		s.active.ArticleID = s.newArticleID()
		s.active.UpdatedAt = time.Now().UTC()
		_ = s.saveStateLocked()
	}
	return nil
}

func (s *readingService) recoverInterruptedLocked() {
	changed := false
	for i := range s.records {
		r := &s.records[i]
		if r.TranslationStatus == "generating" || r.TranslationStatus == "queued" {
			r.TranslationStatus = "interrupted"
			if r.Translation == "" {
				r.TranslationError = "桥接服务曾中断；可点击重新生成"
			}
			changed = true
		}
		if r.GrammarStatus == "generating" || r.GrammarStatus == "queued" {
			r.GrammarStatus = "interrupted"
			r.GrammarError = "桥接服务曾中断；可点击重新生成"
			if r.Grammar != nil {
				r.Grammar.Partial = true
			}
			changed = true
		}
		for j := range r.Followups {
			if r.Followups[j].Status == "generating" {
				r.Followups[j].Status = "interrupted"
				r.Followups[j].Error = "桥接服务曾中断；可重新提问"
				changed = true
			}
		}
	}
	if changed {
		_ = s.saveRecordsLocked()
	}
}

func (s *readingService) nextID(prefix string) string {
	n := s.idSeq.Add(1)
	return fmt.Sprintf("%s-%x-%x", prefix, time.Now().UnixNano(), n)
}

func (s *readingService) newArticleID() string { return s.nextID("art") }
func (s *readingService) newRecordID() string { return s.nextID("read") }

func (r *ReadingRecord) CurrentText() string {
	if strings.TrimSpace(r.SubmittedText) != "" {
		return r.SubmittedText
	}
	if r.Edited && strings.TrimSpace(r.EditedText) != "" {
		return r.EditedText
	}
	if strings.TrimSpace(r.CleanedText) != "" {
		return r.CleanedText
	}
	return r.RawText
}

func (r *ReadingRecord) EditableText() string {
	if r.Edited && strings.TrimSpace(r.EditedText) != "" {
		return r.EditedText
	}
	if r.CleanedText != "" {
		return r.CleanedText
	}
	return r.RawText
}

func makeReadingTitle(text string) string {
	clean := strings.Join(strings.Fields(text), " ")
	runes := []rune(clean)
	if len(runes) > 28 {
		return string(runes[:28]) + "…"
	}
	if len(runes) == 0 {
		return "未命名阅读"
	}
	return string(runes)
}

func (s *readingService) historyLimitLocked() int {
	if s.cfg.Settings.HistoryLimit > 0 {
		return s.cfg.Settings.HistoryLimit
	}
	return readingDefaultHistoryLimit
}

func (s *readingService) pruneHistoryLocked() {
	limit := s.historyLimitLocked()
	if len(s.records) <= limit {
		return
	}
	// Records are appended chronologically. Keep the most recent `limit`
	// ordinary records; favorite snapshots live in favorites.json and survive.
	s.records = append([]ReadingRecord(nil), s.records[len(s.records)-limit:]...)
}

func (s *readingService) findRecordLocked(id string) int {
	for i := range s.records {
		if s.records[i].ID == id {
			return i
		}
	}
	return -1
}

func (s *readingService) getRecordCopy(id string) (ReadingRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.findRecordLocked(id)
	if i < 0 {
		return ReadingRecord{}, false
	}
	return cloneReadingRecord(s.records[i]), true
}

func cloneReadingRecord(r ReadingRecord) ReadingRecord {
	raw, _ := json.Marshal(r)
	var out ReadingRecord
	_ = json.Unmarshal(raw, &out)
	return out
}

func (s *readingService) updateRecord(id string, fn func(r *ReadingRecord), syncFav bool) (ReadingRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.findRecordLocked(id)
	if i < 0 {
		return ReadingRecord{}, false
	}
	fn(&s.records[i])
	s.records[i].UpdatedAt = time.Now().UTC()
	if syncFav {
		s.syncFavoriteSnapshotLocked(&s.records[i])
	}
	_ = s.saveRecordsLocked()
	if syncFav {
		_ = s.saveFavoritesLocked()
	}
	return cloneReadingRecord(s.records[i]), true
}

func (s *readingService) syncFavoriteSnapshotLocked(rec *ReadingRecord) {
	for i := range s.favorites {
		if s.favorites[i].RecordID == rec.ID {
			s.favorites[i].Snapshot = cloneReadingRecord(*rec)
			s.favorites[i].Snapshot.FavoriteID = s.favorites[i].ID
			s.favorites[i].UpdatedAt = time.Now().UTC()
			if rec.Grammar != nil && rec.Grammar.Structured != nil {
				var words []FavoriteWord
				for _, w := range rec.Grammar.Structured.Words {
					words = append(words, FavoriteWord{Word: w.Word, Phonetic: w.Phonetic, POS: w.POS, Meaning: w.Meaning, Collocations: append([]string(nil), w.Collocations...)})
				}
				s.favorites[i].KeyWords = words
			}
		}
	}
}

func (s *readingService) favoriteForRecordLocked(recordID string) int {
	for i := range s.favorites {
		if s.favorites[i].RecordID == recordID {
			return i
		}
	}
	return -1
}

func (s *readingService) toggleFavorite(recordID, note string) (Favorite, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ri := s.findRecordLocked(recordID)
	if ri < 0 {
		return Favorite{}, false, fmt.Errorf("记录不存在")
	}
	rec := &s.records[ri]
	if fi := s.favoriteForRecordLocked(recordID); fi >= 0 {
		fav := s.favorites[fi]
		s.favorites = append(s.favorites[:fi], s.favorites[fi+1:]...)
		rec.FavoriteID = ""
		rec.UpdatedAt = time.Now().UTC()
		_ = s.saveFavoritesLocked()
		_ = s.saveRecordsLocked()
		return fav, false, nil
	}
	now := time.Now().UTC()
	fav := Favorite{ID: s.nextID("fav"), RecordID: recordID, CreatedAt: now, UpdatedAt: now, Note: note, Snapshot: cloneReadingRecord(*rec)}
	fav.Snapshot.FavoriteID = fav.ID
	if rec.Grammar != nil && rec.Grammar.Structured != nil {
		for _, w := range rec.Grammar.Structured.Words {
			fav.KeyWords = append(fav.KeyWords, FavoriteWord{Word: w.Word, Phonetic: w.Phonetic, POS: w.POS, Meaning: w.Meaning, Collocations: append([]string(nil), w.Collocations...)})
		}
	}
	rec.FavoriteID = fav.ID
	rec.UpdatedAt = now
	s.favorites = append([]Favorite{fav}, s.favorites...)
	if err := s.saveFavoritesLocked(); err != nil {
		s.favorites = s.favorites[1:]
		rec.FavoriteID = ""
		return Favorite{}, false, err
	}
	_ = s.saveRecordsLocked()
	return fav, true, nil
}

func (s *readingService) saveFavoriteNote(id, note string) (Favorite, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.favorites {
		if s.favorites[i].ID == id {
			s.favorites[i].Note = strings.TrimSpace(note)
			s.favorites[i].UpdatedAt = time.Now().UTC()
			_ = s.saveFavoritesLocked()
			return s.favorites[i], true
		}
	}
	return Favorite{}, false
}

func (s *readingService) deleteFavorite(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.favorites {
		if s.favorites[i].ID == id {
			rid := s.favorites[i].RecordID
			s.favorites = append(s.favorites[:i], s.favorites[i+1:]...)
			if ri := s.findRecordLocked(rid); ri >= 0 {
				s.records[ri].FavoriteID = ""
				_ = s.saveRecordsLocked()
			}
			_ = s.saveFavoritesLocked()
			return true
		}
	}
	return false
}

func (s *readingService) saveWord(req WordEntry) (WordEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req.Word = strings.TrimSpace(req.Word)
	req.Normalized = strings.ToLower(strings.TrimSpace(req.Normalized))
	if req.Normalized == "" {
		req.Normalized = strings.ToLower(req.Word)
	}
	if req.Word == "" || req.Normalized == "" {
		return WordEntry{}, fmt.Errorf("收藏单词不能为空")
	}
	req.Note = strings.TrimSpace(req.Note)
	req.ContextMeaning = strings.TrimSpace(req.ContextMeaning)
	req.CommonMeaning = strings.TrimSpace(req.CommonMeaning)
	req.SourceSentence = strings.TrimSpace(req.SourceSentence)
	if len(req.Word) > 120 || len(req.SourceSentence) > 2000 || len(req.Note) > 1000 {
		return WordEntry{}, fmt.Errorf("单词收藏字段过长")
	}
	if len(req.Collocations) > 12 {
		req.Collocations = req.Collocations[:12]
	}
	now := time.Now().UTC()
	for i := range s.words {
		if s.words[i].Normalized == req.Normalized && s.words[i].SourceSentence == req.SourceSentence {
			s.words[i].Word = req.Word
			if req.Phonetic != "" {
				s.words[i].Phonetic = req.Phonetic
			}
			if req.POS != "" {
				s.words[i].POS = req.POS
			}
			if req.ContextMeaning != "" {
				s.words[i].ContextMeaning = req.ContextMeaning
			}
			if req.CommonMeaning != "" {
				s.words[i].CommonMeaning = req.CommonMeaning
			}
			if len(req.Collocations) > 0 {
				s.words[i].Collocations = append([]string(nil), req.Collocations...)
			}
			if req.Note != "" {
				s.words[i].Note = req.Note
			}
			if req.SourceRecordID != "" {
				s.words[i].SourceRecordID = req.SourceRecordID
			}
			s.words[i].UpdatedAt = now
			_ = s.saveWordsLocked()
			return s.words[i], nil
		}
	}
	req.ID = s.nextID("word")
	req.CreatedAt, req.UpdatedAt = now, now
	s.words = append([]WordEntry{req}, s.words...)
	if len(s.words) > 5000 {
		s.words = s.words[:5000]
	}
	if err := s.saveWordsLocked(); err != nil {
		s.words = s.words[1:]
		return WordEntry{}, err
	}
	return req, nil
}

func (s *readingService) deleteWord(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.words {
		if s.words[i].ID == id {
			s.words = append(s.words[:i], s.words[i+1:]...)
			_ = s.saveWordsLocked()
			return true
		}
	}
	return false
}

func (s *readingService) saveWordNote(id, note string) (WordEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.words {
		if s.words[i].ID == id {
			s.words[i].Note = strings.TrimSpace(note)
			s.words[i].UpdatedAt = time.Now().UTC()
			_ = s.saveWordsLocked()
			return s.words[i], true
		}
	}
	return WordEntry{}, false
}

func (s *readingService) cacheGet(key string) (GrammarCacheEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.cache[key]
	if !ok {
		return GrammarCacheEntry{}, false
	}
	now := time.Now().UTC()
	e.LastUsedAt = now
	e.UsedCount++
	s.cache[key] = e
	s.cacheMeta.Hits++
	day := now.Format("2006-01-02")
	s.cacheMeta.HitsByDay[day]++
	_ = s.writeJSONFile(s.cachePath(), s.cache, 0o600)
	_ = s.saveCacheMetaLocked()
	return e, true
}

func (s *readingService) cacheSet(key string, entry GrammarCacheEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	entry.CreatedAt, entry.LastUsedAt = now, now
	entry.UsedCount = 0
	s.cache[key] = entry
	// Cap both entry count and serialized size; evict least recently used first.
	for len(s.cache) > readingDefaultCacheEntries {
		s.evictOneCacheLocked()
	}
	for {
		raw, _ := json.Marshal(s.cache)
		if len(raw) <= 2<<20 || len(s.cache) <= 1 {
			break
		}
		s.evictOneCacheLocked()
	}
	_ = s.writeJSONFile(s.cachePath(), s.cache, 0o600)
}

func (s *readingService) evictOneCacheLocked() {
	oldestKey := ""
	var oldest time.Time
	for k, e := range s.cache {
		if oldestKey == "" || e.LastUsedAt.Before(oldest) {
			oldestKey, oldest = k, e.LastUsedAt
		}
	}
	if oldestKey != "" {
		delete(s.cache, oldestKey)
	}
}

func (s *readingService) clearCache() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache = map[string]GrammarCacheEntry{}
	_ = s.writeJSONFile(s.cachePath(), s.cache, 0o600)
}

func (s *readingService) pendingInputQueue() *[]string { return nil }

func (s *readingService) latestArticleRecentRecordsLocked(articleID string, limit int) []ReadingRecord {
	if articleID == "" {
		return nil
	}
	out := []ReadingRecord{}
	for i := len(s.records) - 1; i >= 0 && len(out) < limit; i-- {
		if s.records[i].ArticleID == articleID {
			out = append(out, cloneReadingRecord(s.records[i]))
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func (s *readingService) sortedFavoritesLocked() []Favorite {
	out := append([]Favorite(nil), s.favorites...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func defaultReadingImported(timestamp string) string { return timestamp }

func (s *readingService) tryImportLocked() {
	importPath := filepath.Join(s.dir, "import.json")
	raw, err := os.ReadFile(importPath)
	if err != nil {
		return
	}
	ts := time.Now().UTC()
	backupDir := filepath.Join(s.dir, "backups")
	_ = os.MkdirAll(backupDir, 0o700)
	result := map[string]any{"time": ts, "file": "import.json"}
	finish := func(status, msg string) {
		result["status"], result["message"] = status, msg
		_ = s.writeJSONFile(filepath.Join(s.dir, "import-result.json"), result, 0o600)
		_ = os.Remove(importPath)
	}
	if len(raw) > 5<<20 {
		finish("error", "导入文件超过 5 MiB")
		return
	}
	var incoming ReadingConfig
	if err := json.Unmarshal(raw, &incoming); err != nil {
		finish("error", "JSON 格式无效："+err.Error())
		return
	}
	// Merge API keys from the current local config when a redacted export is supplied.
	oldKeys := map[string]string{}
	for _, p := range s.cfg.Providers {
		oldKeys[p.ID] = p.APIKey
	}
	for i := range incoming.Providers {
		if strings.TrimSpace(incoming.Providers[i].APIKey) == "" {
			if k, ok := oldKeys[incoming.Providers[i].ID]; ok {
				incoming.Providers[i].APIKey = k
			}
		}
	}
	if incoming.Version == 0 {
		incoming.Version = readingConfigVersion
	}
	if incoming.Tasks == nil {
		incoming.Tasks = defaultTasksFor(&incoming)
	}
	if incoming.Settings == (ReadingSettings{}) {
		incoming.Settings = s.cfg.Settings
	}
	if err := validateReadingConfig(&incoming); err != nil {
		finish("error", err.Error())
		return
	}
	normalizeReadingConfig(&incoming, s.b.cfg)
	oldRaw, _ := json.MarshalIndent(s.cfg, "", "  ")
	backupName := fmt.Sprintf("config-%s.json", ts.Format("20060102-150405"))
	if len(oldRaw) > 0 {
		_ = atomicWrite(filepath.Join(backupDir, backupName), append(oldRaw, '\n'), 0o600)
		result["backup"] = backupName
	}
	if err := s.writeJSONFile(s.configPath(), &incoming, 0o600); err != nil {
		finish("error", "写入失败，原配置未改变："+err.Error())
		return
	}
	s.cfg = &incoming
	s.restoreRotatedConfig()
	finish("applied", "配置导入成功")
}

// old config was backed up under backups/ above; writing config.json directly on
// an import must not leave the process using a half-merged value.
func (s *readingService) restoreRotatedConfig() {
	cfgPath := s.configPath()
	if raw, err := os.ReadFile(cfgPath); err == nil {
		var fresh ReadingConfig
		if json.Unmarshal(raw, &fresh) == nil {
			s.cfg = &fresh
		}
	}
}

func (s *readingService) writeBackupLocked() (string, error) {
	ts := time.Now().UTC()
	backupDir := filepath.Join(s.dir, "backups")
	_ = os.MkdirAll(backupDir, 0o700)
	name := fmt.Sprintf("config-%s.json", ts.Format("20060102-150405.000"))
	raw, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return "", err
	}
	if err := atomicWrite(filepath.Join(backupDir, name), append(raw, '\n'), 0o600); err != nil {
		return "", err
	}
	return name, nil
}

func (s *readingService) restoreBackupLocked(name string) error {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || !strings.HasSuffix(name, ".json") {
		return fmt.Errorf("备份文件名无效")
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, "backups", name))
	if err != nil {
		return fmt.Errorf("备份不存在")
	}
	if len(raw) > 5<<20 {
		return fmt.Errorf("备份文件过大")
	}
	var cfg ReadingConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("备份 JSON 无效")
	}
	normalizeReadingConfig(&cfg, s.b.cfg)
	if err := s.writeJSONFile(s.configPath(), &cfg, 0o600); err != nil {
		return err
	}
	s.cfg = &cfg
	return nil
}

func (s *readingService) listBackups() []map[string]any {
	out := []map[string]any{}
	entries, _ := os.ReadDir(filepath.Join(s.dir, "backups"))
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "config-") && strings.HasSuffix(e.Name(), ".json") {
			info, _ := e.Info()
			out = append(out, map[string]any{"name": e.Name(), "size": info.Size(), "modified_at": info.ModTime().UTC()})
		}
	}
	return out
}

func (s *readingService) logReading(format string, args ...any) {
	log.Printf("ai-reading: "+format, args...)
}
