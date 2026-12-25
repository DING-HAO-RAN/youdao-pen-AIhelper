// 自研 Markdown 解析与文本折行的离线回归测试（Node 内置模块，无第三方依赖）。
// 运行：<项目 Node20>\node.exe tools/ai-bridge/selector-app/tests/render.test.js
const fs = require('fs')
const path = require('path')
const assert = require('assert')

function loadEsm(rel, exportNames) {
  let code = fs.readFileSync(path.join(__dirname, rel), 'utf8')
  code = code.replace(/export const /g, 'const ').replace(/export function /g, 'function ')
  code += '\nmodule.exports = {' + exportNames.join(', ') + '}\n'
  const mod = { exports: {} }
  new Function('module', 'exports', code)(mod, mod.exports)
  return mod.exports
}

const { renderMarkdown, parseInline, texToNode, plainTextOfMarkdown } = loadEsm('../src/utils/markdown.js', ['renderMarkdown', 'parseInline', 'texToNode', 'plainTextOfMarkdown'])
const { wrapText, charWidth, fontSizeFor } = loadEsm('../src/utils/textwrap.js', ['wrapText', 'charWidth', 'fontSizeFor'])

function kinds(blocks) { return blocks.map(b => b.kind) }
function textOf(inl) { return inl.map(s => s.t === 'text' ? s.v : (s.t === 'br' ? '\\n' : '<' + s.t + '>')).join('') }
let passed = 0
function ok(name, fn) {
  try { fn(); passed++ } catch (e) { console.error('FAIL ' + name + ': ' + e.message); process.exitCode = 1 }
}

// ---- 块级换行与公式 ----
ok('段落内换行保留', () => {
  const b = renderMarkdown('第一行\n第二行')
  assert.deepStrictEqual(kinds(b), ['paragraph'])
  assert.strictEqual(textOf(b[0].inl), '第一行\\n第二行')
})
ok('行中 $$ 公式独立成块', () => {
  const b = renderMarkdown('由题意得 $$x^2+1=0$$ 所以无实数根。')
  assert.deepStrictEqual(kinds(b), ['paragraph', 'formula', 'paragraph'])
  assert.strictEqual(textOf(b[0].inl), '由题意得')
  assert.strictEqual(b[1].raw, 'x^2+1=0')
  assert.strictEqual(textOf(b[2].inl), '所以无实数根。')
})
ok('跨行 $$ 公式与后文分开', () => {
  const b = renderMarkdown('所以\n$$\nx=1\n$$\n因此成立。')
  assert.deepStrictEqual(kinds(b), ['paragraph', 'formula', 'paragraph'])
  assert.strictEqual(b[1].raw.trim(), 'x=1')
  assert.strictEqual(textOf(b[2].inl), '因此成立。')
})
ok('同行闭合后还有文字', () => {
  const b = renderMarkdown('$$x=1$$ 所以成立。')
  assert.deepStrictEqual(kinds(b), ['formula', 'paragraph'])
  assert.strictEqual(textOf(b[1].inl), '所以成立。')
})
ok('\\[ 公式独立成块', () => {
  const b = renderMarkdown('因为 \\[a+b=c\\] 所以成立。')
  assert.deepStrictEqual(kinds(b), ['paragraph', 'formula', 'paragraph'])
  assert.strictEqual(b[1].raw, 'a+b=c')
})
ok('未闭合 $$ 不吞后文', () => {
  const b = renderMarkdown('$$\nx=1\n后面文字')
  assert.deepStrictEqual(kinds(b), ['paragraph'])
  assert.ok(textOf(b[0].inl).indexOf('后面文字') >= 0)
})
ok('列表项续行归入同一项', () => {
  const b = renderMarkdown('1. 第一步\n   说明文字\n2. 第二步')
  assert.deepStrictEqual(kinds(b), ['list', 'list'])
  assert.strictEqual(b[0].marker, '1.')
  assert.strictEqual(textOf(b[0].inl), '第一步\\n说明文字')
})
ok('标题', () => {
  const b = renderMarkdown('## 小结')
  assert.deepStrictEqual(kinds(b), ['heading'])
  assert.strictEqual(b[0].level, 2)
})
ok('粗体与正文', () => {
  const b = renderMarkdown('**重点**：内容')
  assert.strictEqual(b[0].inl[0].c, 'ir-b')
  assert.strictEqual(b[0].inl[0].v, '重点')
  assert.strictEqual(textOf(b[0].inl), '重点：内容')
})
ok('乘号不被当斜体', () => {
  const b = renderMarkdown('a*b*c 与 2 * 3')
  assert.strictEqual(textOf(b[0].inl), 'a*b*c 与 2 * 3')
})
ok('不等式不被当 HTML 标签', () => {
  const b = renderMarkdown('当 a<b 且 c>d 时')
  assert.strictEqual(textOf(b[0].inl), '当 a<b 且 c>d 时')
})
ok('实体解码后保留字面标签', () => {
  const b = renderMarkdown('&lt;b&gt;不是粗体&lt;/b&gt;')
  assert.strictEqual(textOf(b[0].inl), '<b>不是粗体</b>')
})
ok('代码块内 $$ 不抽取', () => {
  const b = renderMarkdown('```\n$$x=1$$\n```')
  assert.deepStrictEqual(kinds(b), ['code'])
  assert.strictEqual(b[0].text, '$$x=1$$')
})
ok('行内 $ 公式不抽取', () => {
  const b = renderMarkdown('设 $x=1$ 则成立')
  assert.deepStrictEqual(kinds(b), ['paragraph'])
  assert.strictEqual(b[0].inl.filter(s => s.t === 'math').length, 1)
  assert.strictEqual(textOf(b[0].inl), '设 <math> 则成立')
})
ok('表格行合并', () => {
  const b = renderMarkdown('| 项目 | 数值 |\n| --- | --- |\n| 甲 | 1 |')
  assert.deepStrictEqual(kinds(b), ['paragraph'])
  assert.strictEqual(textOf(b[0].inl), '项目 ｜ 数值\\n甲 ｜ 1')
})
ok('空行分段', () => {
  const b = renderMarkdown('第一段\n\n第二段')
  assert.deepStrictEqual(kinds(b), ['paragraph', 'paragraph'])
})
ok('单行 $$ 公式', () => {
  assert.deepStrictEqual(kinds(renderMarkdown('$$x=1$$')), ['formula'])
})
ok('<br> 转成换行', () => {
  const b = renderMarkdown('第一行<br>第二行')
  assert.strictEqual(textOf(b[0].inl), '第一行\\n第二行')
})
ok('无序列表', () => {
  const b = renderMarkdown('- 甲\n- 乙')
  assert.deepStrictEqual(kinds(b), ['list', 'list'])
  assert.strictEqual(b[0].marker, '•')
})
ok('引用多行', () => {
  const b = renderMarkdown('> 第一行\n> 第二行')
  assert.deepStrictEqual(kinds(b), ['quote'])
  assert.strictEqual(textOf(b[0].inl), '第一行\\n第二行')
})
ok('公式后有标题', () => {
  const b = renderMarkdown('$$x=1$$\n### 结论\n内容')
  assert.deepStrictEqual(kinds(b), ['formula', 'heading', 'paragraph'])
})
ok('未闭合 \\( 行内公式不崩', () => {
  const b = renderMarkdown('测试 \\(x+1 内容')
  assert.deepStrictEqual(kinds(b), ['paragraph'])
  assert.ok(textOf(b[0].inl).indexOf('内容') >= 0)
})
ok('复杂 LaTeX 不崩', () => {
  const b = renderMarkdown('$$\\begin{pmatrix} a & b \\\\ c & d \\end{pmatrix}$$')
  assert.deepStrictEqual(kinds(b), ['formula'])
  assert.strictEqual(b[0].node.t, 'mat')
})
ok('纯文本', () => {
  assert.strictEqual(plainTextOfMarkdown('# 标题\n\n正文 **粗**'), '标题\n正文 粗')
})
ok('删除线', () => {
  const b = renderMarkdown('~~旧~~新')
  assert.strictEqual(b[0].inl[0].c, 'ir-s')
  assert.strictEqual(textOf(b[0].inl), '旧新')
})
ok('常见 LaTeX 变体命令不露出命令名', () => {
  const b = renderMarkdown('因为 $x,y\\geqslant0$，所以 $a\\leqslant b$。')
  const json = JSON.stringify(b)
  assert.ok(json.indexOf('geqslant') < 0 && json.indexOf('leqslant') < 0, json)
  assert.ok(json.indexOf('≥') >= 0 && json.indexOf('≤') >= 0, json)
  const m = renderMarkdown('$$\\begin{aligned} x &\\geqslant 0 \\\\ y &\\leqslant 1 \\end{aligned}$$')
  assert.ok(JSON.stringify(m[0].node).indexOf('geqslant') < 0, JSON.stringify(m[0].node))
  const t = renderMarkdown('$$\\overline{AB}\\quad \\overrightarrow{a}\\quad \\hline$$')
  assert.ok(JSON.stringify(t[0].node).indexOf('hline') < 0, JSON.stringify(t[0].node))
})
ok('行内代码保留标签文本', () => {
  const b = renderMarkdown('用 `<b>` 标签')
  assert.strictEqual(textOf(b[0].inl), '用 <b> 标签')
  assert.strictEqual(b[0].inl[1].c, 'ir-code')
})

// ---- 宽度折行 ----
function widthOf(parts, cls, extra) {
  const fs = fontSizeFor(cls, extra)
  return parts.map(p => { let w = 0; for (const ch of p.v) w += charWidth(ch, fs); return w })
}
const zh = '由题意可得，函数的单调递增区间为（负无穷，零）和（一，正无穷）。因此当参数大于零时，方程有两个不相等的实数根，需要分类讨论并检验边界条件是否满足题意。'
for (const w of [430, 323, 754, 576]) {
  ok('中文宽度 ' + w + ' 不溢出且不丢字', () => {
    const parts = wrapText(zh, '', '', w)
    assert.ok(parts.length > 1)
    assert.strictEqual(parts.map(p => p.v).join(''), zh)
    const ws = widthOf(parts, '', '')
    for (let i = 0; i < ws.length; i++) assert.ok(ws[i] <= w + 0.01, '片段超宽 ' + ws[i] + ' > ' + w)
    for (let i = 1; i < parts.length; i++) assert.ok('，。；：！？、）》】」』”’…—,.!?;:)]}%'.indexOf(parts[i].v[0]) < 0, '行首标点: ' + parts[i].v)
  })
}
ok('英文不拆词', () => {
  const en = 'The quick brown fox jumps over the lazy dog and then runs away quickly because it is afraid of the hunter in the forest.'
  const parts = wrapText(en, '', '', 200)
  assert.strictEqual(parts.map(p => p.v).join(''), en)
  for (let i = 0; i < parts.length - 1; i++) {
    const last = parts[i].v[parts[i].v.length - 1]
    const next = parts[i + 1].v[0]
    assert.ok(!(/[A-Za-z0-9]/.test(last) && /[A-Za-z0-9]/.test(next)), '拆词: ' + parts[i].v + ' | ' + parts[i + 1].v)
  }
})
ok('超长单词强制拆', () => {
  const s = 'a'.repeat(100)
  const parts = wrapText(s, '', '', 100)
  assert.ok(parts.length > 1)
  assert.strictEqual(parts.map(p => p.v).join(''), s)
})
ok('宽度为 0 不切', () => {
  assert.strictEqual(wrapText(zh, '', '', 0).length, 1)
})
ok('粗体折行更保守且末字不贴边', () => {
  const fs = fontSizeFor('ir-b', '')
  const boldW = s => { let w = 0; for (const ch of s) w += charWidth(ch, fs, true); return w }
  const parts = wrapText(zh, 'ir-b', '', 323)
  assert.strictEqual(parts.map(p => p.v).join(''), zh)
  for (const p of parts) assert.ok(boldW(p.v) <= 323 * 0.96 + 0.01, '粗体片段过宽: ' + p.v + ' ' + boldW(p.v))
  assert.ok(parts.length >= wrapText(zh, '', '', 323).length)
})

// ---- 化学式与常见TeX排版命令 ----
function flatText(node) {
  if (!node || typeof node !== 'object') return ''
  if (node.t === 'txt') return node.v
  if (node.t === 'row') return (node.a || []).map(flatText).join('')
  if (node.t === 'scr') return flatText(node.b) + '_' + flatText(node.sub) + '^' + flatText(node.sup)
  if (node.t === 'frac' || node.t === 'binom') return flatText(node.n) + '/' + flatText(node.d)
  if (node.t === 'sqrt') return '√' + flatText(node.b)
  if (node.t === 'acc' || node.t === 'box') return flatText(node.b)
  if (node.t === 'stack') return flatText(node.base) + '^' + flatText(node.over) + '_' + flatText(node.under)
  if (node.t === 'op') return node.v
  if (node.t === 'mat') return (node.rows || []).map(r => r.map(flatText).join(' ')).join(' ; ')
  return ''
}
ok('mathrm 解析化学式上下标与键线', () => {
  for (const src of ['\\mathrm{Cr_2O_7^{2-}}', '\\mathrm{C\\equiv O}', '\\mathrm{1s^22s^22p^2}', '\\mathrm{OH^-}', '\\mathrm{Cu^{2+}}', '\\mathrm{mol\\cdot L^{-1}}']) {
    const n = texToNode(src)
    const j = JSON.stringify(n)
    assert.ok(j.indexOf('\\') < 0, src + ' 残留反斜杠: ' + j)
    assert.ok(j.indexOf('_{') < 0 && j.indexOf('^{') < 0, src + ' 残留花括号: ' + j)
    assert.ok(j.indexOf('"s":"rm"') >= 0, src + ' 未设正体: ' + j)
  }
  assert.ok(flatText(texToNode('\\mathrm{C\\equiv O}')).indexOf('≡') >= 0)
  assert.ok(JSON.stringify(texToNode('\\mathrm{1s^22s^22p^2}')).indexOf('"t":"scr"') >= 0)
})
ok('化学平衡与反应条件符号', () => {
  const n = texToNode('2\\mathrm{CrO_4^{2-}}+2\\mathrm{H^+}\\rightleftharpoons\\mathrm{Cr_2O_7^{2-}}+\\mathrm{H_2O}')
  const j = JSON.stringify(n)
  assert.ok(j.indexOf('⇌') >= 0, j)
  assert.ok(j.indexOf('rightleftharpoons') < 0 && j.indexOf('^{') < 0, j)
  const x = texToNode('\\xrightleftharpoons[\\Delta]{加热}')
  assert.strictEqual(x.t, 'stack')
  assert.strictEqual(x.base.v, '⇌')
  assert.ok(flatText(x).indexOf('加热') >= 0)
  const eq = texToNode('\\xlongequal{\\Delta}')
  assert.strictEqual(eq.base.v, '=')
})
ok('array 中 multicolumn 与 phantom 不露命令名', () => {
  const n = texToNode('\\begin{array}{c|ccc} 2s&\\multicolumn{3}{c}{2p}\\\\ \\boxed{\\uparrow\\downarrow}& \\boxed{\\uparrow}& \\boxed{\\uparrow}& \\boxed{\\phantom{\\uparrow}} \\end{array}')
  const j = JSON.stringify(n)
  assert.ok(j.indexOf('multicolumn') < 0 && j.indexOf('phantom') < 0, j)
  assert.ok(j.indexOf('↑') >= 0 && j.indexOf('↓') >= 0, j)
  assert.strictEqual(n.t, 'mat')
  assert.strictEqual(n.rows.length, 2)
})
ok('ce 化学式下标与电荷', () => {
  const n = texToNode('\\ce{H2SO4 + 2NaOH -> Na2SO4 + 2H2O}')
  const j = JSON.stringify(n)
  assert.ok(j.indexOf('→') >= 0, j)
  assert.ok(j.indexOf('H2SO4') < 0 && j.indexOf('H2O"') < 0, j)
  assert.ok(j.indexOf('"t":"scr"') >= 0)
  const charge = texToNode('\\ce{Fe3+ + OH- -> Fe(OH)3}')
  const jc = JSON.stringify(charge)
  assert.ok(jc.indexOf('"t":"scr"') >= 0 && jc.indexOf('"v":"Fe"') >= 0, jc)
  assert.ok(jc.indexOf('"v":"OH"') >= 0 && jc.indexOf('"v":"−"') >= 0, jc)
  assert.ok(jc.indexOf('Fe3+') < 0 && jc.indexOf('OH-') < 0, jc)
})
console.log('passed ' + passed + ' cases')
