package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

//go:embed prompt.md
var teacher string

type notice string

func (n notice) Error() string { return string(n) }

type imageInputError struct {
	Status int
	Detail string
}

func (e *imageInputError) Error() string {
	return fmt.Sprintf("image input rejected (HTTP %d): %s", e.Status, e.Detail)
}

// providerErrorDetail 只提取错误消息文本，便于定位 400/422 的原因，不记录请求头或凭据。
func providerErrorDetail(body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	detail := ""
	if json.Unmarshal(body, &parsed) == nil {
		if parsed.Error.Message != "" {
			detail = parsed.Error.Message
		} else if parsed.Message != "" {
			detail = parsed.Message
		}
	}
	if detail == "" {
		detail = string(body)
	}
	detail = strings.Join(strings.Fields(detail), " ")
	if len([]rune(detail)) > 300 {
		detail = string([]rune(detail)[:300]) + "…"
	}
	return detail
}

// 扫描图来自 App 的原生 OCR 回调，URL 在设备端上传后由原生 OCR 服务返回。
// 仅允许下载该域名下的 HTTPS 图片，避免把任意 URL 当作代理目标；测试时可传 data:image/...;base64。
const maxScanImagesBytes = 16 << 20

func wantsVision(m ModelEntry) bool {
	return m.Vision != nil && *m.Vision
}

// 自动模式只使用配置里明确声明的视觉能力，不根据模型名字猜测。
func (b *bridge) effectiveMode(m ModelEntry, imageCount int) string {
	mode := strings.ToLower(strings.TrimSpace(b.cfg.Mode))
	if mode == "" || mode == "auto" {
		if wantsVision(m) && imageCount > 0 {
			return "image"
		}
		return "ocr"
	}
	return mode
}

// input 构造 OpenAI Chat Completions 的 user 消息 content。
// forced 非空时优先于配置（自动模式在图片被拒绝后回退 OCR 时使用）。
// 返回实际使用的识别模式供错误提示和日志使用。
func (b *bridge) input(ctx context.Context, m ModelEntry, q string, urls []string, forced string) (any, string, error) {
	mode := forced
	if mode == "" {
		raw := strings.ToLower(strings.TrimSpace(b.cfg.Mode))
		if raw == "" || raw == "auto" {
			if wantsVision(m) && len(urls) > 0 {
				mode = "image"
			} else {
				mode = "ocr"
			}
		} else {
			mode = raw
		}
	}
	switch mode {
	case "ocr":
		q = strings.TrimSpace(q)
		if q == "" {
			return nil, "ocr", notice("没有可用的 OCR 文字；请重新扫描，或选择声明 vision 的模型后使用图片直传")
		}
		return "当前没有可用的原始扫描图片，以下是原生 OCR 文本。它可能漏掉分式、上下标、图表或跨行条件；若信息不足，请明确指出缺失并要求重新扫描，禁止猜测：\n" + q, "ocr", nil
	case "image", "joint":
		if !wantsVision(m) {
			return nil, mode, notice("当前模型未声明支持图片输入（请在 config.json 的模型项设置 vision:true），请切换视觉模型，或把识别模式设为 ocr")
		}
		if len(urls) == 0 {
			return nil, mode, notice("未收到扫描图片，请重新扫描题目，或把识别模式设为 ocr 使用 OCR 文本")
		}
		if mode == "joint" && strings.TrimSpace(q) == "" {
			mode = "image"
		}
		instruction := fmt.Sprintf("本次收到 %d 张原始扫描图片。请按扫描顺序完整阅读全部图片，把相邻图片视为同一题目区域的不同部分（可能有重叠，不要重复计题，也不要只看其中一张或只读中间一行）。请完整识别题干、选项、各小问及已知条件，特别注意分式、根号、上下标、特殊符号、表格、几何图形与辅助线、函数图像与坐标轴、物理受力图/电路图/运动示意图、化学结构式/反应方程式/实验装置图及题号对应关系。若某处确实模糊或被裁切，请指出位置并提示重新扫描，禁止编造条件。", len(urls))
		if mode == "joint" && strings.TrimSpace(q) != "" {
			instruction += "\n\n以下 OCR 文本仅供参考；若与清晰可辨的原始图片冲突，一律以原始图片为准：\n" + q
		}
		parts := []any{map[string]string{"type": "text", "text": instruction}}
		remaining := int64(maxScanImagesBytes)
		for i, rawURL := range urls {
			if remaining <= 0 {
				return nil, mode, notice("本次扫描图片总大小超过 16 MiB，请分题扫描")
			}
			data, e := b.readScanImage(ctx, strings.TrimSpace(rawURL), remaining)
			if e != nil {
				return nil, mode, fmt.Errorf("第 %d 张扫描图：%w", i+1, e)
			}
			remaining -= int64(len(data))
			mimeType, format, width, height, e := inspectImage(data)
			if e != nil {
				return nil, mode, notice(fmt.Sprintf("第 %d 张扫描图格式异常（%v），请重新扫描", i+1, e))
			}
			if b.cfg.DebugImages {
				b.saveDebugImage(i+1, extForFormat(format), data)
			}
			log.Printf("扫描图 %d/%d %s %dx%d bytes=%d", i+1, len(urls), mimeType, width, height, len(data))
			parts = append(parts, map[string]any{
				"type": "image_url",
				"image_url": map[string]string{
					"url": "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data),
				},
			})
		}
		return parts, mode, nil
	default:
		return nil, mode, notice("识别模式无效，请使用 auto、image、joint 或 ocr")
	}
}

func extForFormat(format string) string {
	if format == "jpeg" {
		return "jpg"
	}
	if format == "" {
		return "img"
	}
	return format
}

func (b *bridge) saveDebugImage(index int, ext string, data []byte) {
	dir := filepath.Join(b.cfg.StateDir, "debug-scan")
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	name := fmt.Sprintf("scan-%s-%02d.%s", time.Now().Format("20060102-150405"), index, ext)
	path := filepath.Join(dir, name)
	if os.WriteFile(path, data, 0o600) == nil {
		log.Printf("调试图片已保存: %s", path)
	}
}

func inspectImage(data []byte) (mimeType, format string, width, height int, err error) {
	ct := http.DetectContentType(data)
	if parsed, _, e := mime.ParseMediaType(ct); e == nil {
		ct = parsed
	}
	switch ct {
	case "image/png", "image/jpeg", "image/gif":
		cfg, f, e := image.DecodeConfig(bytes.NewReader(data))
		if e != nil {
			return "", "", 0, 0, err
		}
		format = f
		if format == "jpeg" {
			ct = "image/jpeg"
		} else if format == "png" {
			ct = "image/png"
		} else if format == "gif" {
			ct = "image/gif"
		}
		return ct, format, cfg.Width, cfg.Height, nil
	case "image/webp":
		return ct, "webp", 0, 0, nil
	default:
		return "", "", 0, 0, notice("不是受支持的 PNG/JPEG/GIF/WebP 图片")
	}
}

func (b *bridge) readScanImage(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	if strings.HasPrefix(rawURL, "data:") {
		comma := strings.IndexByte(rawURL, ',')
		if comma < 0 || !strings.Contains(strings.ToLower(rawURL[:comma]), ";base64") {
			return nil, notice("图片数据格式无效，请重新扫描")
		}
		if int64(len(rawURL)) > limit*4/3+1024 {
			return nil, notice("本次扫描图片总大小超过 16 MiB，请分题扫描")
		}
		data, err := base64.StdEncoding.DecodeString(rawURL[comma+1:])
		if err != nil {
			return nil, notice("图片数据解码失败，请重新扫描")
		}
		if int64(len(data)) > limit {
			return nil, notice("本次扫描图片总大小超过 16 MiB，请分题扫描")
		}
		return data, nil
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Hostname() == "" {
		return nil, notice("扫描图片来源异常，请重新扫描")
	}
	if port := parsed.Port(); port != "" && port != "443" {
		return nil, notice("扫描图片来源异常，请重新扫描")
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "nosdn.127.net" && !strings.HasSuffix(host, ".nosdn.127.net") {
		return nil, notice("扫描图片来源异常，请重新扫描")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, notice("扫描图片地址无效，请重新扫描")
	}
	client := *b.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, notice("扫描图片下载失败，请检查网络后重新扫描")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, notice(fmt.Sprintf("扫描图片服务返回 HTTP %d，请重新扫描", resp.StatusCode))
	}
	if resp.ContentLength > limit {
		return nil, notice("本次扫描图片总大小超过 16 MiB，请分题扫描")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, notice("扫描图片下载中断，请重新扫描")
	}
	if int64(len(data)) > limit {
		return nil, notice("本次扫描图片总大小超过 16 MiB，请分题扫描")
	}
	return data, nil
}

func mathDelimiter(s string, i int) (open, close string) {
	switch {
	case strings.HasPrefix(s[i:], "$$"):
		return "$$", "$$"
	case s[i] == '$':
		return "$", "$"
	case strings.HasPrefix(s[i:], `\(`):
		return `\(`, `\)`
	case strings.HasPrefix(s[i:], `\[`):
		return `\[`, `\]`
	}
	return "", ""
}

// findMathEnd 从 i 处的开定界符找到对应的未转义闭定界符，返回公式内容结束位置与闭定界符之后的位置。
func findMathEnd(s string, i int) (contentEnd, after int, ok bool) {
	open, close := mathDelimiter(s, i)
	if open == "" {
		return 0, i, false
	}
	j := i + len(open)
	for j < len(s) {
		if s[j] == '\\' {
			if open == `\(` || open == `\[` {
				if strings.HasPrefix(s[j:], close) {
					return j, j + len(close), true
				}
			}
			j += 2
			continue
		}
		if open == "$$" {
			if strings.HasPrefix(s[j:], "$$") {
				return j, j + 2, true
			}
		} else if open == "$" && s[j] == '$' {
			return j, j + 1, true
		}
		j++
	}
	return 0, 0, false
}

// ready 判断增量缓冲当前是否处在完整的公式边界外，避免把尚未闭合的 LaTeX 提前交给答案页渲染。
func ready(s string) bool {
	for i := 0; i < len(s); {
		if s[i] == '\\' && !(i+1 < len(s) && (s[i+1] == '(' || s[i+1] == '[')) {
			i += 2
			continue
		}
		if _, after, ok := findMathEnd(s, i); ok {
			i = after
			continue
		}
		if open, _ := mathDelimiter(s, i); open != "" {
			return false
		}
		i++
	}
	// 末尾单独的反斜杠可能是下一块 \( 或 \[ 的一半。
	return !strings.HasSuffix(s, "\\")
}

// 原生答案页的 YDRichText 不把 $...$ 当公式；原版服务实际返回的是自闭合的 <latex> 标签。
// 在原协议层把模型输出的 LaTeX 转成原生标签，避免修改 App 字节码。
func nativeLatexTag(expr string) string {
	expr = strings.Join(strings.Fields(expr), " ")
	var b strings.Builder
	for _, r := range expr {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '"':
			b.WriteString("&quot;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(r)
		}
	}
	return `<latex style="font-size: 30px;lineSpacing: 16px;" value="\breakEverywhere{true} $` + b.String() + `$"/>`
}

// nativeMath 只转换已经闭合的公式；调用前必须经过 ready/pending 缓冲。
// 支持 $...$、$$...$$、\(...\)、\[...\]；它们都转成原版同一种自闭合 <latex> 节点（value 内保留 $...$ 定界）。
func nativeMath(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] != '(' && s[i+1] != '[' {
			out.WriteString(s[i : i+2])
			i += 2
			continue
		}
		open, _ := mathDelimiter(s, i)
		if open == "" {
			out.WriteByte(s[i])
			i++
			continue
		}
		contentEnd, after, ok := findMathEnd(s, i)
		if !ok {
			out.WriteString(s[i:])
			break
		}
		expr := strings.TrimSpace(s[i+len(open) : contentEnd])
		if expr == "" {
			out.WriteString(s[i:after])
		} else {
			out.WriteString(nativeLatexTag(expr))
		}
		i = after
	}
	return out.String()
}
