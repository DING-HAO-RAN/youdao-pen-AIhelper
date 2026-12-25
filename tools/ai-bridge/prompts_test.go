package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveTaskExamples(t *testing.T) {
	cases := []struct {
		text string
		mode string
		want string
	}{
		{"解释一下配位键的形成原理。", "", TaskGeneral},
		{"为什么洛伦兹力不做功？", "", TaskGeneral},
		{"给出一道类似的数学变式题。", "", TaskGeneral},
		{"阅读下面的材料，根据要求写作。材料：有人说，人工智能时代，人更要学会提问。请结合材料写一篇文章，体现你的感悟与思考。要求：选准角度，确定立意，明确文体，自拟标题；不少于800字。", "", TaskCNEssayWrite},
		{"写一篇关于人工智能的高考英语应用文。假定你是李华，你校将举办人工智能主题讲座，请给外教写一封邮件邀请他参加。", "", TaskENApplication},
		{"假如你是李华，你的英国朋友 Chris 想了解中国的传统节日，请给他写一封电子邮件介绍春节。词数 100 左右。", "", TaskENApplication},
		{"读后续写：阅读下面材料，根据其内容和所给段落开头语续写两段，使之构成一篇完整的短文。Paragraph 1: When Tom opened the door... Paragraph 2: The next morning...", "", TaskENContinuation},
		{"请按照山东高考语文作文60分制给我评分并批改这篇作文：\n我的作文正文：……不少于800字", "", TaskCNEssayReview},
		{"请批改我的这篇读后续写，并给出评分和修改建议。My father and I had a fight...", "", TaskENReview},
		{"请给我的英语应用文打分，并给出高级表达积累。", "essay_review", TaskENReview},
		{"帮我写一篇议论文。", "general", TaskGeneral},
		{"按语文作文模式写一篇记叙文。", "cn_essay", TaskCNEssayWrite},
		{"写一封英语建议信。", "en_application", TaskENApplication},
		{"认真批改我的作文。", "cn_essay", TaskCNEssayReview},
	}
	for _, c := range cases {
		if got := ResolveTask(c.text, c.mode); got != c.want {
			t.Errorf("ResolveTask(%q, %q)=%s, want %s", preview(c.text, 30), c.mode, got, c.want)
		}
	}
}

func TestDetectSubjectExamples(t *testing.T) {
	cases := map[string]string{
		"解释一下配位键的形成原理。":                              "化学",
		"为什么洛伦兹力不做功？请用动量定理和受力分析说明。":                  "物理",
		"已知椭圆 C 的焦点为 F1、F2，过 F1 的直线交椭圆于 A、B，求离心率范围。": "数学",
		"简述光合作用中光反应和暗反应的部位、物质变化和能量变化。":               "生物",
		"求函数 f(x)=x^3-3x 的单调区间与极值。":                  "数学",
		"请分析这句话的修辞手法。":                               "语文",
		"今天天气怎么样":                                    "通用",
	}
	for text, want := range cases {
		if got := DetectSubject(text); got != want {
			t.Errorf("DetectSubject(%q)=%s want %s", text, got, want)
		}
	}
}

func TestPromptModulesIsolationEditReset(t *testing.T) {
	ps, err := loadPromptStore(filepath.Join(t.TempDir(), "prompts.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &Config{MaxTokens: 100, UserRequirements: "答题时先写最终答案"}
	// 普通物理题不应加载任何作文专项提示词
	sys := BuildSystemPrompt(ps, cfg, TaskGeneral, "物理", "scan", false)
	if !strings.Contains(sys, "物理学科规范") || strings.Contains(sys, "读后续写") || strings.Contains(sys, "60分制") {
		t.Fatalf("general prompt isolation failed: %s", preview(sys, 200))
	}
	// 英语读后续写只加载对应专项
	sys = BuildSystemPrompt(ps, cfg, TaskENContinuation, "英语", "essay", false)
	if !strings.Contains(sys, "读后续写") || strings.Contains(sys, "60分制") || strings.Contains(sys, "15分制") {
		t.Fatalf("continuation prompt isolation failed")
	}
	sys = BuildSystemPrompt(ps, cfg, TaskENReview, "英语", "essay", false)
	if !strings.Contains(sys, "15分制") || !strings.Contains(sys, "25分制") || !strings.Contains(sys, "普通表达与高级表达") {
		t.Fatalf("english review prompt missing content")
	}
	sys = BuildSystemPrompt(ps, cfg, TaskCNEssayReview, "语文", "essay", false)
	if !strings.Contains(sys, "60分制") || strings.Contains(sys, "读后续写") {
		t.Fatalf("chinese review prompt")
	}
	if !strings.Contains(sys, "用户长期要求") || !strings.Contains(sys, "先写最终答案") {
		t.Fatalf("user requirements missing")
	}
	// 编辑并停用
	content := "自定义语文作文模块"
	disabled := false
	if err := ps.Update("essay_cn_write", nil, &content); err != nil {
		t.Fatal(err)
	}
	mods := ps.List()
	found := false
	for _, m := range mods {
		if m.ID == "essay_cn_write" {
			found = true
			if !m.Customized || m.Content != content || !m.Enabled {
				t.Fatalf("custom prompt state: %+v", m)
			}
		}
	}
	if !found {
		t.Fatal("module missing")
	}
	if err := ps.Update("essay_cn_write", &disabled, nil); err != nil {
		t.Fatal(err)
	}
	sys = BuildSystemPrompt(ps, cfg, TaskCNEssayWrite, "语文", "essay", false)
	if strings.Contains(sys, content) {
		t.Fatalf("disabled prompt still injected")
	}
	// 重新加载后仍保持自定义与停用
	ps2, _ := loadPromptStore(ps.path)
	sys = BuildSystemPrompt(ps2, cfg, TaskCNEssayWrite, "语文", "essay", false)
	if strings.Contains(sys, content) {
		t.Fatalf("disabled prompt not persisted")
	}
	// 恢复默认
	if err := ps2.Reset("essay_cn_write"); err != nil {
		t.Fatal(err)
	}
	sys = BuildSystemPrompt(ps2, cfg, TaskCNEssayWrite, "语文", "essay", false)
	if !strings.Contains(sys, "审题与立意") {
		t.Fatalf("reset did not restore default")
	}
	// 关闭默认提示词
	cfgOff := &Config{DisablePrompt: true}
	if got := BuildSystemPrompt(ps2, cfgOff, TaskGeneral, "数学", "scan", false); got != "" {
		t.Fatalf("disable_prompt ignored")
	}
}

func TestFollowupPromptModule(t *testing.T) {
	ps, _ := loadPromptStore(filepath.Join(t.TempDir(), "prompts.json"))
	sys := BuildSystemPrompt(ps, &Config{}, TaskGeneral, "数学", "followup", true)
	if !strings.Contains(sys, "多轮追问任务") || !strings.Contains(sys, "数学学科规范") {
		t.Fatalf("followup modules missing")
	}
	if strings.Contains(sys, "作文60分制") {
		t.Fatalf("essay prompt leaked into followup")
	}
}
