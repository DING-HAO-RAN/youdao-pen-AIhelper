package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"testing"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 40, B: 60, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAutoModeRequiresExplicitVision(t *testing.T) {
	b := &bridge{cfg: &Config{Mode: "auto"}}
	yes := true
	if got := b.effectiveMode(ModelEntry{Vision: &yes}, 2); got != "image" {
		t.Fatalf("vision=true auto mode = %q, want image", got)
	}
	if got := b.effectiveMode(ModelEntry{}, 2); got != "ocr" {
		t.Fatalf("unknown vision auto mode = %q, want ocr", got)
	}
	if got := b.effectiveMode(ModelEntry{Vision: &yes}, 0); got != "ocr" {
		t.Fatalf("no images auto mode = %q, want ocr", got)
	}
}

func TestInputBuildsDataURLImageParts(t *testing.T) {
	yes := true
	raw := testPNG(t)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
	b := &bridge{cfg: &Config{StateDir: t.TempDir()}}
	content, mode, err := b.input(context.Background(), ModelEntry{Vision: &yes}, "ocr text", []string{dataURL, dataURL}, "")
	if err != nil {
		t.Fatal(err)
	}
	if mode != "image" {
		t.Fatalf("mode = %q, want image", mode)
	}
	parts, ok := content.([]any)
	if !ok || len(parts) != 3 {
		t.Fatalf("parts = %#v, want text + 2 images", content)
	}
	img := parts[1].(map[string]any)["image_url"].(map[string]string)["url"]
	if !strings.HasPrefix(img, "data:image/png;base64,") {
		t.Fatalf("unexpected image url prefix: %.40s", img)
	}
}

func TestInputRefusesVisionWhenNotDeclared(t *testing.T) {
	raw := testPNG(t)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
	b := &bridge{cfg: &Config{Mode: "image", StateDir: t.TempDir()}}
	_, mode, err := b.input(context.Background(), ModelEntry{}, "", []string{dataURL}, "")
	if err == nil || mode != "image" || !strings.Contains(err.Error(), "未声明支持图片输入") {
		t.Fatalf("err=%v mode=%q", err, mode)
	}
}

func TestReadyFormulaBoundaries(t *testing.T) {
	cases := []struct {
		s    string
		want bool
	}{
		{"## 答案\n\n$7+8=15$", true},
		{"## 答案\n\n$7+8=", false},
		{"$$\\frac{1}{2}$$", true},
		{"$$\\frac{1}{2}$", false},
		{"先算乘法，再算加法：", true},
		{"价格 \\$5", true},
		{"公式结尾 \\\\", false},
		{"双曲线 \\(C\\) 的焦点", true},
		{"双曲线 \\(C", false},
		{"\\[\n\\frac{c}{a}\n\\]", true},
		{"\\[\n\\frac{c}{a}", false},
	}
	for _, tc := range cases {
		if got := ready(tc.s); got != tc.want {
			t.Errorf("ready(%q) = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestReadScanImageRejectsForeignHost(t *testing.T) {
	b := &bridge{client: &http.Client{}}
	_, err := b.readScanImage(context.Background(), "https://example.com/a.png", 1<<20)
	if err == nil {
		t.Fatal("foreign host should be rejected")
	}
}

func TestProviderErrorDetail(t *testing.T) {
	got := providerErrorDetail([]byte(`{"error":{"message":"image input not supported","type":"invalid_request_error"}}`))
	if got != "image input not supported" {
		t.Fatalf("detail = %q", got)
	}
}

func TestNativeMathConvertsInlineAndDisplayFormulas(t *testing.T) {
	in := "双曲线 $C$ 的离心率为 $\\frac{c}{a}$。\n\n$$\nx=\\frac{-b\\pm\\sqrt{b^2-4ac}}{2a}\n$$"
	got := nativeMath(in)
	wantTag := `<latex style="font-size: 30px;lineSpacing: 16px;" value="\breakEverywhere{true} $`
	if !strings.Contains(got, wantTag+`C$"/> 的离心率为 `+wantTag+`\frac{c}{a}$"/>`) {
		t.Fatalf("inline conversion failed: %q", got)
	}
	if !strings.Contains(got, wantTag+`x=\frac{-b\pm\sqrt{b^2-4ac}}{2a}$"/>`) {
		t.Fatalf("display conversion failed: %q", got)
	}
	if strings.Count(got, "<latex ") != 3 {
		t.Fatalf("formula count = %d in %q", strings.Count(got, "<latex "), got)
	}
}

func TestNativeMathEscapesAndPreservesPlainText(t *testing.T) {
	in := "价格 \\$5，且 $a < b & c > d$。"
	got := nativeMath(in)
	if !strings.HasPrefix(got, "价格 \\$5，且 ") {
		t.Fatalf("escaped dollar changed: %q", got)
	}
	if !strings.Contains(got, `$a &lt; b &amp; c &gt; d$"/>`) {
		t.Fatalf("attribute not escaped: %q", got)
	}
}

func TestNativeMathConvertsParenAndBracketDelimiters(t *testing.T) {
	in := "双曲线 \\(C\\)，且\n\\[\n\\boxed{\\frac{\\sqrt5}{2}}\n\\]\n完成。"
	got := nativeMath(in)
	if strings.Contains(got, `\(`) || strings.Contains(got, `\[`) || strings.Contains(got, `\]`) {
		t.Fatalf("raw math delimiters remain: %q", got)
	}
	if strings.Count(got, "<latex ") != 2 {
		t.Fatalf("latex tags = %d in %q", strings.Count(got, "<latex "), got)
	}
	if !strings.Contains(got, `value="\breakEverywhere{true} $C$"/>`) ||
		!strings.Contains(got, `value="\breakEverywhere{true} $\boxed{\frac{\sqrt5}{2}}$"/>`) {
		t.Fatalf("unexpected conversion: %q", got)
	}
	if !strings.HasSuffix(got, "完成。") {
		t.Fatalf("trailing text lost: %q", got)
	}
}
