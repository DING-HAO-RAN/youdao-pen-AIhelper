package main

import (
	"embed"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

//go:embed prompts/*.md
var promptFS embed.FS

type promptMeta struct {
	ID, Title, Category string
	Order               int
}

var promptCatalog = []promptMeta{
	{"global", "全局学习答疑", "基础", 10},
	{"subject_math", "数学", "学科专项", 20},
	{"subject_physics", "物理", "学科专项", 21},
	{"subject_chemistry", "化学", "学科专项", 22},
	{"subject_biology", "生物", "学科专项", 23},
	{"subject_english", "英语", "学科专项", 24},
	{"subject_chinese", "语文", "学科专项", 25},
	{"subject_general", "通用/跨学科", "学科专项", 26},
	{"task_solve", "常规解题输出结构", "任务专项", 30},
	{"task_followup", "多轮追问", "任务专项", 31},
	{"essay_cn_write", "语文作文写作与指导", "作文专项·语文", 40},
	{"essay_cn_review", "语文作文60分制批改", "作文专项·语文", 41},
	{"essay_en_write", "英语应用文写作（双版本）", "作文专项·英语", 50},
	{"essay_en_continuation", "英语读后续写", "作文专项·英语", 51},
	{"essay_en_review", "英语作文批改与表达升级", "作文专项·英语", 52},
}

type promptOverride struct {
	Enabled *bool   `json:"enabled,omitempty"`
	Content *string `json:"content,omitempty"`
}

type promptOverrideFile struct {
	Modules map[string]promptOverride `json:"modules"`
}

type PromptModule struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Category       string `json:"category"`
	Order          int    `json:"order"`
	Enabled        bool   `json:"enabled"`
	Customized     bool   `json:"customized"`
	Content        string `json:"content"`
	DefaultContent string `json:"default_content"`
}

type promptStore struct {
	mu        sync.RWMutex
	path      string
	overrides map[string]promptOverride
}

func loadPromptStore(path string) (*promptStore, error) {
	ps := &promptStore{path: path, overrides: map[string]promptOverride{}}
	if b, err := os.ReadFile(path); err == nil {
		var f promptOverrideFile
		if json.Unmarshal(b, &f) == nil && f.Modules != nil {
			for id, o := range f.Modules {
				if _, ok := promptMetaByID(id); ok {
					ps.overrides[id] = o
				}
			}
		}
	}
	return ps, nil
}

func promptMetaByID(id string) (promptMeta, bool) {
	for _, m := range promptCatalog {
		if m.ID == id {
			return m, true
		}
	}
	return promptMeta{}, false
}

func promptDefault(id string) string {
	b, err := promptFS.ReadFile("prompts/" + id + ".md")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (ps *promptStore) saveLocked() error {
	b, _ := json.MarshalIndent(promptOverrideFile{Modules: ps.overrides}, "", "  ")
	return atomicWrite(ps.path, b, 0o600)
}

func (ps *promptStore) List() []PromptModule {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	out := make([]PromptModule, 0, len(promptCatalog))
	for _, m := range promptCatalog {
		mod := PromptModule{ID: m.ID, Title: m.Title, Category: m.Category, Order: m.Order, Enabled: true, DefaultContent: promptDefault(m.ID)}
		mod.Content = mod.DefaultContent
		if o, ok := ps.overrides[m.ID]; ok {
			if o.Enabled != nil {
				mod.Enabled = *o.Enabled
			}
			if o.Content != nil {
				mod.Content = *o.Content
				mod.Customized = strings.TrimSpace(*o.Content) != strings.TrimSpace(mod.DefaultContent)
			}
		}
		out = append(out, mod)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Order < out[j].Order })
	return out
}

func (ps *promptStore) Update(id string, enabled *bool, content *string) error {
	if _, ok := promptMetaByID(id); !ok {
		return errors.New("unknown prompt module")
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	o := ps.overrides[id]
	if enabled != nil {
		v := *enabled
		o.Enabled = &v
	}
	if content != nil {
		c := *content
		if len([]rune(c)) > 30000 {
			return errors.New("prompt content too long")
		}
		if strings.TrimSpace(c) == strings.TrimSpace(promptDefault(id)) {
			o.Content = nil
		} else {
			o.Content = &c
		}
	}
	if o.Enabled != nil && *o.Enabled && o.Content == nil {
		delete(ps.overrides, id)
	} else if o.Enabled == nil && o.Content == nil {
		delete(ps.overrides, id)
	} else {
		ps.overrides[id] = o
	}
	return ps.saveLocked()
}

func (ps *promptStore) Reset(id string) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if id == "" {
		ps.overrides = map[string]promptOverride{}
	} else {
		if _, ok := promptMetaByID(id); !ok {
			return errors.New("unknown prompt module")
		}
		delete(ps.overrides, id)
	}
	return ps.saveLocked()
}

func (ps *promptStore) effective(id string) (string, bool) {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	enabled := true
	content := promptDefault(id)
	if o, ok := ps.overrides[id]; ok {
		if o.Enabled != nil {
			enabled = *o.Enabled
		}
		if o.Content != nil {
			content = *o.Content
		}
	}
	return content, enabled
}

// 任务类型（解析后的具体任务）
const (
	TaskGeneral        = "general"
	TaskCNEssayWrite   = "cn_essay_write"
	TaskCNEssayReview  = "cn_essay_review"
	TaskENApplication  = "en_application"
	TaskENContinuation = "en_continuation"
	TaskENReview       = "en_review"
)

func isEssayTask(t string) bool {
	switch t {
	case TaskCNEssayWrite, TaskCNEssayReview, TaskENApplication, TaskENContinuation, TaskENReview:
		return true
	}
	return false
}

func taskTypeLabel(t string) string {
	switch t {
	case TaskCNEssayWrite:
		return "语文作文"
	case TaskCNEssayReview:
		return "语文作文批改"
	case TaskENApplication:
		return "英语应用文"
	case TaskENContinuation:
		return "英语读后续写"
	case TaskENReview:
		return "英语作文批改"
	default:
		return "通用答疑"
	}
}

var (
	reReviewCues    = []string{"批改", "评分", "打分", "模拟评", "阅卷", "给多少分", "得多少分", "打几分", "修改我的作文", "修改作文", "润色", "逐句修改", "高分参考范文", "点评", "看看我能得", "帮我看看这篇", "帮忙改", "作文提升", "高级表达", "普通表达与高级表达"}
	reReviewExclude = []string{"不要评分", "不用评分", "只写一篇", "只要范文", "不用批改", "不要批改"}
)

func containsAny(s string, cues []string) bool {
	for _, c := range cues {
		if strings.Contains(s, c) {
			return true
		}
	}
	return false
}

func isReviewRequest(text string) bool {
	if containsAny(text, reReviewExclude) {
		return false
	}
	if containsAny(text, reReviewCues) {
		return true
	}
	return false
}

func asciiLetterRatio(s string) float64 {
	letters, ascii := 0, 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
			if r < 128 {
				ascii++
			}
		}
	}
	if letters == 0 {
		return 0
	}
	return float64(ascii) / float64(letters)
}

var (
	cnEssayCues = []string{"作文", "不少于800字", "不少于８００字", "800字", "８００字", "议论文", "记叙文", "材料作文", "根据以下材料", "阅读下面的材料", "自拟标题", "选准角度", "写一篇文章", "写一篇作文", "字数不少于", "文体不限", "文体明确"}
	enAppCues   = []string{"应用文", "邀请信", "建议信", "感谢信", "道歉信", "求助信", "推荐信", "投稿", "新闻报道", "活动通知", "倡议书", "演讲稿", "发言稿", "假定你是李华", "假设你是李华", "假定你是新华中学", "假如你是李华", "写一封", "电子邮件", "e-mail", "email", "英文信", "英语信", "英语通知", "英语演讲稿", "英语发言稿"}
	enContCues  = []string{"读后续写", "续写", "Paragraph 1", "Paragraph 2", "所给的两段段首句", "两段开头语", "续写两段"}
	enCues      = []string{"英语", "英文", "English", "english", "高考英语", "词数", "words", "假定你是李华"}
	cnCues      = []string{"语文", "高考语文", "语文作文"}
)

func detectEnglishContext(text string) bool {
	if containsAny(text, enCues) {
		return true
	}
	return asciiLetterRatio(text) > 0.55 && len([]rune(text)) > 40
}

// ResolveTask 根据用户请求的 mode（auto/general/cn_essay/en_application/en_continuation/essay_review）
// 和文本内容确定具体任务类型。分类只用规则与文本特征，不额外调用模型，避免延迟和 Token 开销。
func ResolveTask(text, mode string) string {
	text = strings.TrimSpace(text)
	mode = strings.ToLower(strings.TrimSpace(mode))
	review := isReviewRequest(text)
	switch mode {
	case "general":
		return TaskGeneral
	case "cn_essay":
		if review {
			return TaskCNEssayReview
		}
		return TaskCNEssayWrite
	case "en_application":
		if review {
			return TaskENReview
		}
		return TaskENApplication
	case "en_continuation":
		if review {
			return TaskENReview
		}
		return TaskENContinuation
	case "essay_review":
		if detectEnglishContext(text) || containsAny(text, enAppCues) || containsAny(text, []string{"读后续写", "续写"}) {
			return TaskENReview
		}
		return TaskCNEssayReview
	}
	// auto
	english := detectEnglishContext(text)
	if containsAny(text, enContCues) {
		if review {
			return TaskENReview
		}
		return TaskENContinuation
	}
	if containsAny(text, enAppCues) && (english || strings.Contains(text, "李华") || reEnglishLetterBody.MatchString(text)) {
		if review {
			return TaskENReview
		}
		return TaskENApplication
	}
	// 纯英文应用文题目（如高考应用文写作）
	if english && reEnglishWriteTask.MatchString(text) && containsAny(text, []string{"应用文", "词数", "words", "假定", "李华"}) {
		if review {
			return TaskENReview
		}
		return TaskENApplication
	}
	if containsAny(text, cnEssayCues) && !containsAny(text, []string{"英语作文", "英文作文", "英语应用文", "英语读后续写"}) {
		if review {
			return TaskCNEssayReview
		}
		return TaskCNEssayWrite
	}
	// 用户提交中文作文请求批改/润色
	if review && !detectEnglishContext(text) && len([]rune(text)) > 120 {
		return TaskCNEssayReview
	}
	if review && detectEnglishContext(text) {
		return TaskENReview
	}
	return TaskGeneral
}

var (
	reEnglishLetterBody = regexp.MustCompile(`(?i)\b(dear|yours|sincerely|notice|speech)\b`)
	reEnglishWriteTask  = regexp.MustCompile(`(?i)\b(write|writing)\b.*\b(letter|email|e-mail|notice|speech|essay|article|proposal)\b`)
)

type subjectRule struct {
	Subject string
	Words   []string
}

var subjectRules = []subjectRule{
	{"语文", []string{"语文", "文言文", "文言", "古诗", "诗句", "成语", "病句", "默写", "作文", "议论文", "记叙文", "材料作文", "修辞"}},
	{"英语", []string{"英语", "英文", "English", "grammar", "单词", "完形填空", "阅读理解", "翻译", "读后续写", "应用文", "书面表达", "语法填空", "外研版"}},
	{"数学", []string{"数学", "函数", "方程", "不等式", "圆锥曲线", "椭圆", "双曲线", "抛物线", "数列", "导数", "三角函数", "向量", "复数", "立体几何", "概率", "排列组合", "二项式", "等差", "等比", "集合", "逻辑用语", "切线", "焦点", "韦达定理"}},
	{"物理", []string{"物理", "受力", "洛伦兹力", "安培力", "电场", "磁场", "电磁感应", "动量", "冲量", "加速度", "牛顿", "动能", "势能", "功率", "压强", "浮力", "电路", "欧姆", "电阻", "电动势", "机械能", "圆周运动", "平抛", "万有引力", "简谐", "光的折射", "折射率"}},
	{"化学", []string{"化学", "配位键", "化学键", "离子键", "共价键", "氧化还原", "电子转移", "摩尔", "物质的量", "浓度", "溶液", "电离", "水解", "原电池", "电解池", "有机", "官能团", "同分异构", "反应速率", "化学平衡", "氧化", "还原", "沉淀", "离子方程式", "化学方程式", "实验装置"}},
	{"生物", []string{"生物", "细胞", "基因", "遗传", "减数分裂", "有丝分裂", "光合作用", "呼吸作用", "酶", "ATP", "DNA", "RNA", "蛋白质", "氨基酸", "内环境", "稳态", "神经调节", "体液调节", "免疫", "种群", "群落", "生态系统", "基因工程"}},
}

// DetectSubject 通过学科关键词计数简单判定学科；无法可靠判断时返回“通用”。
func DetectSubject(text string) string {
	best, bestScore := "通用", 0
	for _, rule := range subjectRules {
		score := 0
		for _, w := range rule.Words {
			if strings.Contains(text, w) {
				score++
			}
		}
		if score > bestScore {
			best, bestScore = rule.Subject, score
		}
	}
	return best
}

func taskSubject(taskType, text string) string {
	switch taskType {
	case TaskCNEssayWrite, TaskCNEssayReview:
		return "语文"
	case TaskENApplication, TaskENContinuation, TaskENReview:
		return "英语"
	}
	return DetectSubject(text)
}

// BuildSystemPrompt 只注入当前任务需要的模块：global + 学科 + 任务（或作文专项）+ 用户长期要求。
func BuildSystemPrompt(ps *promptStore, cfg *Config, taskType, subject, feature string, followup bool) string {
	if cfg == nil || cfg.DisablePrompt {
		return ""
	}
	parts := []string{}
	base := strings.TrimSpace(cfg.SystemPrompt)
	if base == "" {
		if c, ok := ps.effective("global"); ok && strings.TrimSpace(c) != "" {
			parts = append(parts, strings.TrimSpace(c))
		}
	} else {
		// 兼容第一阶段 config.json 中的 system_prompt 覆盖
		parts = append(parts, base)
	}
	if isEssayTask(taskType) {
		switch taskType {
		case TaskCNEssayWrite:
			if c, ok := ps.effective("essay_cn_write"); ok {
				parts = append(parts, c)
			}
		case TaskCNEssayReview:
			if c, ok := ps.effective("essay_cn_review"); ok {
				parts = append(parts, c)
			}
		case TaskENApplication:
			if c, ok := ps.effective("essay_en_write"); ok {
				parts = append(parts, c)
			}
		case TaskENContinuation:
			if c, ok := ps.effective("essay_en_continuation"); ok {
				parts = append(parts, c)
			}
		case TaskENReview:
			if c, ok := ps.effective("essay_en_review"); ok {
				parts = append(parts, c)
			}
		}
	} else {
		subjID := map[string]string{"数学": "subject_math", "物理": "subject_physics", "化学": "subject_chemistry", "生物": "subject_biology", "英语": "subject_english", "语文": "subject_chinese"}[subject]
		if subjID == "" {
			subjID = "subject_general"
		}
		if c, ok := ps.effective(subjID); ok {
			parts = append(parts, c)
		}
		taskID := "task_solve"
		if followup || feature == "followup" {
			taskID = "task_followup"
		}
		if c, ok := ps.effective(taskID); ok {
			parts = append(parts, c)
		}
	}
	if req := strings.TrimSpace(cfg.UserRequirements); req != "" {
		parts = append(parts, "### 用户长期要求\n"+req)
	}
	return strings.Join(parts, "\n\n")
}
