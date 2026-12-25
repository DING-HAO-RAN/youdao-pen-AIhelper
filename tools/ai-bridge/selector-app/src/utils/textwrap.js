// 文本按容器宽度折行的纯函数（不依赖 Falcon / Vue，便于 Node 单测）。
// Falcon 的 <text> 不保证长段落自动折行，旧版按固定 42 字切片在 150% 以上会溢出；
// 这里按实际可用宽度（逻辑 px）逐字累计，每个片段都不超过容器宽度，由 flex-wrap 在片段间换行。

export const BASE_SIZE = 13.5
const NO_LINE_START = '，。；：！？、）》】」』”’…—,.!?;:)]}%'
const NO_LINE_END = '（《【「『“‘([{'

export function fontSizeFor(cls, extraClass) {
  const c = (cls || '') + ' ' + (extraClass || '')
  if (c.indexOf('ir-h1') >= 0) return 15.5
  if (c.indexOf('ir-h2') >= 0) return 14.5
  if (c.indexOf('ir-h3') >= 0) return 14
  if (c.indexOf('ir-h4') >= 0) return BASE_SIZE
  if (c.indexOf('ir-code') >= 0) return 12.5
  return BASE_SIZE
}

export function isWordChar(ch) {
  if (!ch) return false
  const c = ch.charCodeAt(0)
  return (c >= 48 && c <= 57) || (c >= 65 && c <= 90) || (c >= 97 && c <= 122)
}

// 估算单个字符的显示宽度（px）。
// 实测 Falcon 的 OPPOSans 全角字渲染宽约为 CSS 字号的 1.13 倍（13.5px 字号约 15.2px），
// 按 1em 估算会让行尾最后一字超出容器被裁掉半边；粗体/标题再额外放宽 8%。
export function charWidth(ch, fs, bold) {
  let w
  if (ch === ' ') w = fs * 0.30
  else {
    const code = ch.charCodeAt(0)
    if (code > 0x7f) w = fs * 1.13
    else if (code >= 65 && code <= 90) w = fs * 0.66
    else if (code >= 48 && code <= 57) w = fs * 0.56
    else if (code >= 97 && code <= 122) w = fs * 0.54
    else if ('il.,:;|!\''.indexOf(ch) >= 0) w = fs * 0.30
    else if ('mwMW@'.indexOf(ch) >= 0) w = fs * 0.85
    else w = fs * 0.52
  }
  return bold ? w * 1.08 : w
}

export function wrapText(text, cls, extraClass, maxWidth) {
  const fs = fontSizeFor(cls, extraClass)
  const max = maxWidth || 0
  const full = (cls || '') + ' ' + (extraClass || '')
  const bold = full.indexOf('ir-b') >= 0 || full.indexOf('ir-h') >= 0 || full.indexOf('ir-code') >= 0
  const limit = max * (bold ? 0.90 : 0.94)
  const whole = [{ t: 'text', v: text, c: cls }]
  if (!text || !limit || limit < fs * 2) return whole
  const out = []
  const n = text.length
  let start = 0
  let width = 0
  let i = 0
  while (i < n) {
    const ch = text[i]
    const w = charWidth(ch, fs, bold)
    if (i > start && width + w > limit) {
      // 避头：句读等不能出现在行首。优先让本行吸收它（仍在真实容器宽度内）；
      // 吸收会超宽时，把上一字符（英文则整个单词）连同标点一起移到下一行。
      if (NO_LINE_START.indexOf(ch) >= 0 && width + w <= max * (bold ? 0.96 : 0.99)) {
        width += w
        i++
        continue
      }
      let cut = i
      if (NO_LINE_START.indexOf(ch) >= 0) {
        cut = i - 1
        while (cut > start && NO_LINE_START.indexOf(text[cut]) >= 0) cut--
        while (cut > start && isWordChar(text[cut - 1]) && isWordChar(text[cut])) cut--
      }
      if (isWordChar(ch) && isWordChar(text[i - 1])) {
        let k = i
        while (k > start && isWordChar(text[k - 1])) k--
        if (k > start) cut = k
      }
      if (cut > start && NO_LINE_END.indexOf(text[cut - 1]) >= 0) cut--
      if (cut <= start) cut = i
      out.push({ t: 'text', v: text.slice(start, cut), c: cls })
      start = cut
      width = 0
      i = cut
      continue
    }
    width += w
    i++
  }
  if (start < n) out.push({ t: 'text', v: text.slice(start), c: cls })
  return out.length ? out : whole
}
