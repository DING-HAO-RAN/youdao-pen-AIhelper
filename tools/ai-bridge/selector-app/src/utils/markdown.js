// 轻量 Markdown + LaTeX → 原生布局节点解析器。
// 只实现高中答疑/作文回答常见语法；输出纯数据，由 MathNode.vue / RichBlock.vue 用 Falcon 原生组件渲染。
// 不依赖 WebView、MathJax、KaTeX 或外部网络。

const SYMBOLS = {
  alpha: 'α', beta: 'β', gamma: 'γ', delta: 'δ', epsilon: 'ε', varepsilon: 'ε', zeta: 'ζ', eta: 'η', theta: 'θ', vartheta: 'ϑ', iota: 'ι', kappa: 'κ', lambda: 'λ', mu: 'μ', nu: 'ν', xi: 'ξ', pi: 'π', varpi: 'ϖ', rho: 'ρ', varrho: 'ϱ', sigma: 'σ', varsigma: 'ς', tau: 'τ', upsilon: 'υ', phi: 'φ', varphi: 'φ', chi: 'χ', psi: 'ψ', omega: 'ω',
  Gamma: 'Γ', Delta: 'Δ', Theta: 'Θ', Lambda: 'Λ', Xi: 'Ξ', Pi: 'Π', Sigma: 'Σ', Upsilon: 'Υ', Phi: 'Φ', Psi: 'Ψ', Omega: 'Ω',
  times: '×', div: '÷', cdot: '·', ast: '∗', star: '⋆', circ: '∘', bullet: '•', pm: '±', mp: '∓', le: '≤', leq: '≤', ge: '≥', geq: '≥', ne: '≠', neq: '≠', approx: '≈', equiv: '≡', nequiv: '≢', sim: '∼', simeq: '≃', cong: '≅', propto: '∝', ll: '≪', gg: '≫', infty: '∞', partial: '∂', nabla: '∇', angle: '∠', triangle: '△', perp: '⊥', parallel: '∥', because: '∵', therefore: '∴', in: '∈', notin: '∉', ni: '∋', subset: '⊂', subseteq: '⊆', supset: '⊃', supseteq: '⊇', cup: '∪', cap: '∩', emptyset: '∅', varnothing: '∅', forall: '∀', exists: '∃', nexists: '∄', neg: '¬', land: '∧', lor: '∨', wedge: '∧', vee: '∨', oplus: '⊕', otimes: '⊗', to: '→', rightarrow: '→', leftarrow: '←', gets: '←', Rightarrow: '⇒', Leftarrow: '⇐', leftrightarrow: '↔', Leftrightarrow: '⇔', longrightarrow: '⟶', longleftarrow: '⟵', longleftrightarrow: '⟷', mapsto: '↦', uparrow: '↑', downarrow: '↓', nearrow: '↗', searrow: '↘', sum: '∑', prod: '∏', coprod: '∐', int: '∫', iint: '∬', iiint: '∭', oint: '∮', bigcup: '⋃', bigcap: '⋂', ldots: '…', cdots: '⋯', dots: '…', vdots: '⋮', ddots: '⋱', prime: '′', degree: '°', hbar: 'ℏ', ell: 'ℓ', Re: 'ℜ', Im: 'ℑ', aleph: 'ℵ', langle: '⟨', rangle: '⟩', lfloor: '⌊', rfloor: '⌋', lceil: '⌈', rceil: '⌉', lbrace: '{', rbrace: '}', vert: '|', Vert: '‖', mid: '|', backslash: '\\', percent: '%', checkmark: '✓', square: '□', diamond: '◇', clubsuit: '♣', heartsuit: '♡', spadesuit: '♠', flat: '♭', natural: '♮', sharp: '♯', geqslant: '≥', leqslant: '≤', gt: '>', lt: '<', implies: '⇒', impliedby: '⇐', iff: '⇔', colon: ':', complement: '∁', lvert: '|', rvert: '|', lVert: '‖', rVert: '‖', odot: '⊙', setminus: '∖', smallsetminus: '∖', hookrightarrow: '↪', hookleftarrow: '↩', Longrightarrow: '⟹', Longleftarrow: '⟸', Longleftrightarrow: '⟺', updownarrow: '↕', Uparrow: '⇑', Downarrow: '⇓', wp: '℘', prec: '≺', succ: '≻', preceq: '≼', succeq: '≽', lnot: '¬', longmapsto: '⟼', swarrow: '↙', nwarrow: '↖', nsubseteq: '⊈', nsupseteq: '⊉', subsetneqq: '⊊', supsetneqq: '⊋', Box: '□', Diamond: '◇', oslash: '⊘', rightleftharpoons: '⇌', leftrightharpoons: '⇋', rightleftarrows: '⇄', leftrightarrows: '⇆', Mapsto: '⟼', nrightarrow: '↛', nleftarrow: '↚', nLeftrightarrow: '⇎', nRightarrow: '⇏', nLeftarrow: '⇍', dagger: '†', ddagger: '‡', Angstrom: 'Å', angstrom: 'Å', S: '§', P: '¶'
}

const FUNCTIONS = ['sin', 'cos', 'tan', 'cot', 'sec', 'csc', 'arcsin', 'arccos', 'arctan', 'sinh', 'cosh', 'tanh', 'coth', 'sech', 'csch', 'arccot', 'arcsec', 'arccsc', 'log', 'ln', 'lg', 'exp', 'lim', 'limsup', 'liminf', 'max', 'min', 'sup', 'inf', 'det', 'gcd', 'deg', 'arg', 'dim', 'ker', 'hom', 'Pr']
const BIG_ABOVE = { sum: '∑', prod: '∏', coprod: '∐', bigcup: '⋃', bigcap: '⋂', lim: 'lim', limsup: 'lim sup', liminf: 'lim inf', max: 'max', min: 'min', sup: 'sup', inf: 'inf', det: 'det', gcd: 'gcd' }
const BIG_RIGHT = { int: '∫', iint: '∬', iiint: '∭', oint: '∮' }
const ACCENTS = { overline: 'overline', bar: 'bar', underline: 'underline', vec: 'vec', overrightarrow: 'vec', overleftarrow: 'vec', hat: 'hat', widehat: 'hat', tilde: 'tilde', widetilde: 'tilde', dot: 'dot', ddot: 'ddot', mathring: 'ring', boxed: 'box' }
const STYLE_CMDS = { text: 'rm', textrm: 'rm', textnormal: 'rm', textup: 'rm', textit: 'it', textbf: 'bf', mathrm: 'rm', mathit: 'it', mathbf: 'bf', boldsymbol: 'bf', bm: 'bf', mathsf: 'rm', mathtt: 'rm', operatorname: 'rm', mbox: 'rm', pu: 'rm' }
const ENV_DELIMS = {
  cases: ['{', ''], pmatrix: ['(', ')'], bmatrix: ['[', ']'], Bmatrix: ['{', '}'], vmatrix: ['|', '|'], Vmatrix: ['‖', '‖'], matrix: ['', ''], smallmatrix: ['', ''],
  aligned: ['', ''], align: ['', ''], 'align*': ['', ''], alignat: ['', ''], 'alignat*': ['', ''], split: ['', ''], gathered: ['', ''], gather: ['', ''], 'gather*': ['', ''], equation: ['', ''], 'equation*': ['', ''], array: ['', ''], multline: ['', ''], 'multline*': ['', '']
}
const MATHBB = { R: 'R', N: 'N', Z: 'Z', Q: 'Q', C: 'C', P: 'P', H: 'H' }
const SPACES = { quad: 1, qquad: 2, enspace: 0.5, thinspace: 0.16, medspace: 0.22, thickspace: 0.28 }

function txt(v, s) {
  return { t: 'txt', v: String(v), s: s || 'rm' }
}
function sp(w) {
  return { t: 'sp', w: w }
}
function row(items) {
  const a = items.filter(Boolean)
  if (a.length === 1) return a[0]
  return { t: 'row', a: a }
}
// 给整个数学子树应用字形样式（正体/斜体/粗体），保留上下标、分式、根号等结构。
function applyStyle(node, style) {
  if (!node) return node
  if (node.t === 'txt') {
    let s = style
    if (style === 'it' && !/[A-Za-z]/.test(node.v)) s = 'rm'
    return { t: 'txt', v: node.v, s: s }
  }
  if (node.t === 'row') return { t: 'row', a: (node.a || []).map(function (x) { return applyStyle(x, style) }) }
  if (node.t === 'scr') return { t: 'scr', b: applyStyle(node.b, style), sup: applyStyle(node.sup, style), sub: applyStyle(node.sub, style) }
  if (node.t === 'frac' || node.t === 'binom') return { t: node.t, n: applyStyle(node.n, style), d: applyStyle(node.d, style) }
  if (node.t === 'sqrt') return { t: 'sqrt', b: applyStyle(node.b, style), i: applyStyle(node.i, style) }
  if (node.t === 'acc') return { t: 'acc', k: node.k, b: applyStyle(node.b, style) }
  if (node.t === 'box') return { t: 'box', b: applyStyle(node.b, style) }
  if (node.t === 'stack') return { t: 'stack', base: applyStyle(node.base, style), over: applyStyle(node.over, style), under: applyStyle(node.under, style) }
  if (node.t === 'op') return { t: 'op', v: node.v, wide: node.wide, big: node.big, sup: applyStyle(node.sup, style), sub: applyStyle(node.sub, style) }
  if (node.t === 'mat') return { t: 'mat', rows: (node.rows || []).map(function (r) { return r.map(function (c) { return applyStyle(c, style) }) }), open: node.open, close: node.close, cases: node.cases }
  return node
}
function isAsciiLetter(ch) {
  return !!ch && /[A-Za-z]/.test(ch)
}

class TexParser {
  constructor(src) {
    this.s = String(src == null ? '' : src).replace(/\r/g, '').replace(/\n/g, ' ')
    this.i = 0
  }
  eof() { return this.i >= this.s.length }
  skipSpaces() {
    while (!this.eof() && /\s/.test(this.s[this.i])) this.i++
  }
  parseRow(stopBrace) {
    const items = []
    while (!this.eof()) {
      this.skipSpaces()
      if (this.eof()) break
      const c = this.s[this.i]
      if (stopBrace && c === '}') break
      if (c === '^' || c === '_') {
        const base = items.length ? items.pop() : row([])
        items.push(this.parseScripts(base))
        continue
      }
      if (c === '&') { this.i++; continue }
      if (c === '\\' && this.s[this.i + 1] === '\\') { this.i += 2; continue }
      const atom = this.parseAtom()
      if (atom) items.push(this.parseScripts(atom))
    }
    return row(items)
  }
  parseScripts(base) {
    let sup = null
    let sub = null
    for (;;) {
      this.skipSpaces()
      const c = this.s[this.i]
      if (c === '^') {
        this.i++
        sup = this.parseArg()
      } else if (c === '_') {
        this.i++
        sub = this.parseArg()
      } else if (c === "'") {
        let ps = ''
        while (this.s[this.i] === "'") { ps += '′'; this.i++ }
        sup = txt(ps, 'rm')
      } else if (c === '\\' && (this.s.startsWith('\\limits', this.i) || this.s.startsWith('\\nolimits', this.i))) {
        if (this.s.startsWith('\\limits', this.i)) this.i += 7
        else this.i += 9
      } else break
    }
    if (!sup && !sub) return base
    if (base && base.t === 'op' && base.wide) {
      if (sup) base.sup = sup
      if (sub) base.sub = sub
      return base
    }
    if (base && base.t === 'scr') {
      if (sup) base.sup = sup
      if (sub) base.sub = sub
      return base
    }
    return { t: 'scr', b: base || row([]), sup: sup, sub: sub }
  }
  parseArg() {
    this.skipSpaces()
    if (this.eof()) return row([])
    const c = this.s[this.i]
    if (c === '{') {
      this.i++
      const n = this.parseRow(true)
      if (this.s[this.i] === '}') this.i++
      return n
    }
    if (c === '\\') {
      const a = this.parseAtom()
      return a || row([])
    }
    this.i++
    if (/[0-9]/.test(c)) return txt(c, 'rm')
    if (isAsciiLetter(c)) return txt(c, 'it')
    return txt(mapChar(c), 'rm')
  }
  parseAtom() {
    this.skipSpaces()
    if (this.eof()) return null
    const c = this.s[this.i]
    if (c === '{') {
      this.i++
      const n = this.parseRow(true)
      if (this.s[this.i] === '}') this.i++
      return n
    }
    if (c === '\\') return this.parseCommand()
    if (c === '}') { this.i++; return null }
    if (c === '~') { this.i++; return sp(0.28) }
    if (/[0-9]/.test(c)) {
      let j = this.i
      while (j < this.s.length && /[0-9]/.test(this.s[j])) j++
      if (this.s[j] === '.' && /[0-9]/.test(this.s[j + 1] || '')) {
        j++
        while (j < this.s.length && /[0-9]/.test(this.s[j])) j++
      }
      const v = this.s.slice(this.i, j)
      this.i = j
      return txt(v, 'rm')
    }
    if (isAsciiLetter(c)) {
      let j = this.i
      while (j < this.s.length && isAsciiLetter(this.s[j])) j++
      const v = this.s.slice(this.i, j)
      this.i = j
      // 多字母变量按逐字斜体排版观感一致；保留为一个文本节点
      return txt(v, 'it')
    }
    this.i++
    if (c === "'") return txt('′', 'rm')
    if (c === '-') return txt('−', 'rm')
    if (c === '*') return txt('∗', 'rm')
    if (c === ' ' || c === '\t') return null
    const code = c.charCodeAt(0)
    if (code > 0x2e7f) return txt(c, 'rm')
    return txt(mapChar(c), 'rm')
  }
  readRawGroup() {
    this.skipSpaces()
    if (this.eof()) return ''
    if (this.s[this.i] !== '{') {
      if (this.s[this.i] === '\\') {
        this.i++
        let j = this.i
        while (j < this.s.length && /[A-Za-z]/.test(this.s[j])) j++
        if (j === this.i) { const c = this.s[this.i++] || ''; return SYMBOLS[c] || c }
        const name = this.s.slice(this.i, j)
        this.i = j
        return name
      }
      return this.s[this.i++]
    }
    let depth = 0
    const start = this.i + 1
    for (; this.i < this.s.length; this.i++) {
      const c = this.s[this.i]
      if (c === '\\') { this.i++; continue }
      if (c === '{') depth++
      else if (c === '}') {
        depth--
        if (depth === 0) {
          const out = this.s.slice(start, this.i)
          this.i++
          return out
        }
      }
    }
    return this.s.slice(start)
  }
  findEnvEnd(env, from) {
    const open = '\\begin{' + env + '}'
    const close = '\\end{' + env + '}'
    let depth = 1
    let idx = from
    for (;;) {
      const nb = this.s.indexOf(open, idx)
      const ne = this.s.indexOf(close, idx)
      if (ne < 0) return { contentEnd: this.s.length, after: this.s.length }
      if (nb >= 0 && nb < ne) { depth++; idx = nb + open.length; continue }
      depth--
      if (depth === 0) return { contentEnd: ne, after: ne + close.length }
      idx = ne + close.length
    }
  }
  parseCommand() {
    this.i++ // backslash
    if (this.eof()) return null
    const c = this.s[this.i]
    if (!/[A-Za-z]/.test(c)) {
      this.i++
      if (c === '\\') return sp(0.2)
      if (c === ' ' || c === ',' || c === ':' || c === ';') return sp(c === ';' ? 0.3 : c === ',' || c === ':' ? 0.17 : 0.25)
      if (c === '!') return null
      if (c === '{') return txt('{', 'rm')
      if (c === '}') return txt('}', 'rm')
      if (c === '|') return txt('‖', 'rm')
      if (c === '%' || c === '#' || c === '_' || c === '&' || c === '$') return txt(c, 'rm')
      if (c === '(' || c === ')' || c === '[' || c === ']') return null
      return txt(c, 'rm')
    }
    let j = this.i
    while (j < this.s.length && /[A-Za-z]/.test(this.s[j])) j++
    let name = this.s.slice(this.i, j)
    this.i = j
    if (this.s[this.i] === '*') this.i++
    if (STYLE_CMDS[name]) return applyStyle(this.parseArg(), STYLE_CMDS[name])
    if (name === 'ce' || name === 'cee') return applyStyle(texToNode(ceToTex(this.readRawGroup())), 'rm')
    if (name === 'mathbb' || name === 'mathcal' || name === 'mathscr' || name === 'mathfrak') {
      const raw = this.readRawGroup()
      if (name === 'mathbb') return txt(raw.split('').map(ch => MATHBB[ch] || ch).join(''), 'bf')
      return txt(raw, 'it')
    }
    if (name === 'frac' || name === 'dfrac' || name === 'tfrac' || name === 'cfrac') {
      const n = this.parseArg()
      const d = this.parseArg()
      return { t: 'frac', n: n, d: d }
    }
    if (name === 'binom' || name === 'dbinom' || name === 'tbinom') {
      return { t: 'binom', n: this.parseArg(), d: this.parseArg() }
    }
    if (name === 'sqrt') {
      this.skipSpaces()
      let idx = null
      if (this.s[this.i] === '[') {
        const e = this.s.indexOf(']', this.i + 1)
        if (e > this.i) {
          const raw = this.s.slice(this.i + 1, e)
          this.i = e + 1
          idx = texToNode(raw)
        }
      }
      const b = this.parseArg()
      return { t: 'sqrt', b: b, i: idx }
    }
    if (ACCENTS[name]) {
      const b = this.parseArg()
      if (name === 'boxed') return { t: 'box', b: b }
      if (name === 'overline') return { t: 'acc', k: 'overline', b: b }
      if (name === 'bar') return { t: 'acc', k: 'bar', b: b }
      return { t: 'acc', k: ACCENTS[name], b: b }
    }
    if (name === 'overset' || name === 'stackrel' || name === 'underset') {
      const a = this.parseArg()
      const b = this.parseArg()
      if (name === 'underset') return { t: 'stack', base: b, under: a, over: null }
      return { t: 'stack', base: b, over: a, under: null }
    }
    if (name === 'begin') {
      const env = this.readRawGroup().trim()
      const start = this.i
      const range = this.findEnvEnd(env, start)
      let content = this.s.slice(start, range.contentEnd)
      this.i = range.after
      return this.parseEnv(env, content)
    }
    if (name === 'end') { this.readRawGroup(); return null }
    if (name === 'left' || name === 'right' || name === 'middle' || name === 'big' || name === 'Big' || name === 'bigg' || name === 'Bigg' || name === 'bigl' || name === 'bigr' || name === 'Bigl' || name === 'Bigr') {
      this.skipSpaces()
      if (this.eof()) return null
      let d = this.s[this.i]
      if (d === '\\') { this.i++; d = this.s[this.i] || ''; this.i++; const ds = SYMBOLS[d] || d; return ds === '.' ? null : txt(growDelim(ds, name), 'rm') }
      this.i++
      if (d === '.') return null
      return txt(growDelim(d, name), 'rm')
    }
    if (name === 'limits' || name === 'nolimits' || name === 'displaystyle' || name === 'textstyle' || name === 'scriptstyle' || name === 'scriptscriptstyle' || name === 'nonumber' || name === 'notag' || name === '!' || name === ',' || name === 'hline' || name === 'hdashline' || name === 'mathstrut' || name === 'strut' || name === 'relax') return null
    if (name === 'cline') { this.readRawGroup(); return null }
    if (name === 'underbrace' || name === 'overbrace') {
      const b = this.parseArg()
      return { t: 'acc', k: name === 'overbrace' ? 'overline' : 'underline', b: b }
    }
    if (name === 'substack') return this.parseArg()
    if (name === 'fbox') return { t: 'box', b: this.parseArg() }
    if (name === 'xrightarrow' || name === 'xleftarrow' || name === 'xrightleftharpoons' || name === 'xlongequal' || name === 'xleftrightarrow') {
      let under = null
      this.skipSpaces()
      if (this.s[this.i] === '[') {
        const e = this.s.indexOf(']', this.i + 1)
        if (e > this.i) { under = texToNode(this.s.slice(this.i + 1, e)); this.i = e + 1 }
      }
      const above = texToNode(this.readRawGroup())
      const base = name === 'xrightarrow' ? '→' : name === 'xleftarrow' ? '←' : name === 'xrightleftharpoons' ? '⇌' : name === 'xleftrightarrow' ? '↔' : '='
      return { t: 'stack', base: txt(base, 'rm'), over: above, under: under }
    }
    if (name === 'multicolumn' || name === 'multirow') {
      this.readRawGroup()
      this.readRawGroup()
      return this.parseArg()
    }
    if (SPACES[name] != null) return sp(SPACES[name])
    if (name === 'not') {
      this.skipSpaces()
      if (this.s[this.i] === '=') { this.i++; return txt('≠', 'rm') }
      if (this.s.startsWith('\\in', this.i)) { this.i += 3; return txt('∉', 'rm') }
      if (this.s.startsWith('\\subset', this.i)) { this.i += 7; return txt('⊄', 'rm') }
      if (this.s.startsWith('\\equiv', this.i)) { this.i += 6; return txt('≢', 'rm') }
      const a = this.parseAtom()
      return a ? row([a, txt('/', 'rm')]) : txt('¬', 'rm')
    }
    if (BIG_ABOVE[name]) return { t: 'op', v: BIG_ABOVE[name], wide: true, sup: null, sub: null }
    if (BIG_RIGHT[name]) return { t: 'op', v: BIG_RIGHT[name], wide: false, big: true, sup: null, sub: null }
    if (FUNCTIONS.indexOf(name) >= 0) return txt(name, 'rm')
    if (SYMBOLS[name] != null) {
      const v = SYMBOLS[name]
      const isGreek = /[α-ω]/.test(v)
      return txt(v, isGreek ? 'it' : 'rm')
    }
    if (name === 'color' || name === 'textcolor') { const r = this.readRawGroup(); if (name === 'textcolor') return this.parseArg(); return null }
    if (name === 'hspace' || name === 'vspace' || name === 'phantom' || name === 'hphantom' || name === 'vphantom' || name === 'label' || name === 'tag' || name === 'eqref' || name === 'ref' || name === 'cite') { this.readRawGroup(); return name === 'hspace' || name === 'phantom' ? sp(0.5) : null }
    if (name === 'pmod') { const a = this.parseArg(); return row([txt('(', 'rm'), a, txt(')', 'rm')]) }
    if (name === 'mod') return txt('mod', 'rm')
    if (name === 'bmod') return txt('mod', 'rm')
    if (name === 'textcircled') { const r = this.readRawGroup(); return txt('◯' + r, 'rm') }
    if (name === 'mathop' || name === 'mathrel' || name === 'mathord' || name === 'mathbin' || name === 'mathopen' || name === 'mathclose' || name === 'mathpunct' || name === 'mathinner') return this.parseArg()
    if (name === 'underline') return { t: 'acc', k: 'underline', b: this.parseArg() }
    if (name === 'colorbox') { this.readRawGroup(); return this.parseArg() }
    // 未知命令：保留可读名称而不是丢弃整段公式
    return txt(name, 'rm')
  }
  parseEnv(env, content) {
    const key = env.replace(/^\s+|\s+$/g, '')
    let body = content
    if (key === 'array') {
      const t = body.replace(/^\s+/, '')
      if (t[0] === '{') {
        let d = 0
        for (let i = 0; i < t.length; i++) {
          if (t[i] === '{') d++
          else if (t[i] === '}') { d--; if (d === 0) { body = t.slice(i + 1); break } }
        }
      }
    }
    if (key === 'alignedat' || key === 'alignat' || key === 'alignat*') {
      const t = body.replace(/^\s+/, '')
      if (t[0] === '{') { const e = t.indexOf('}'); if (e > 0) body = t.slice(e + 1) }
    }
    const rowsRaw = splitTop(body, 'row')
    const rows = []
    for (let r = 0; r < rowsRaw.length; r++) {
      const rr = rowsRaw[r]
      if (!rr || !rr.replace(/\s/g, '')) continue
      const cellsRaw = splitTop(rr, 'cell')
      const cells = []
      for (let c = 0; c < cellsRaw.length; c++) {
        cells.push(texToNode(cellsRaw[c]))
      }
      rows.push(cells)
    }
    const d = ENV_DELIMS[key] || ['', '']
    if (key === 'equation' || key === 'equation*' || (key === 'aligned' && rows.length === 1 && rows[0].length === 1)) {
      return rows.length && rows[0].length ? rows[0][0] : row([])
    }
    if (key === 'gathered' || key === 'gather' || key === 'gather*' || key === 'multline' || key === 'multline*') {
      return { t: 'mat', rows: rows, open: '', close: '' }
    }
    return { t: 'mat', rows: rows, open: d[0], close: d[1], cases: key === 'cases' }
  }
}

function growDelim(d, cmd) {
  if (d === '|') return '|'
  return d
}

function mapChar(c) {
  switch (c) {
    case '-': return '−'
    case '*': return '∗'
    case "'": return '′'
    default: return c
  }
}

// mhchem 常用化学式 → 可解析 LaTeX：下标、电荷、反应箭头与反应条件。
function ceFragment(f) {
  return String(f || '').replace(/([A-Z][a-z]?|\))(\d+)/g, function (_, el, num) {
    return el + '_{' + num + '}'
  })
}
function ceToTex(raw) {
  let s = String(raw || '')
  s = s.replace(/\^(\d*)([+-])(?![A-Za-z0-9])/g, '^{$1$2}')
  s = s.replace(/([A-Z][a-z]?|\))(\d*)([+-])(?![A-Za-z0-9])/g, function (_, el, num, sign) {
    return el + '^{' + (num || '') + sign + '}'
  })
  s = s.replace(/(<=>|<->|->|<-|=>|<=)\s*\[([^\]]*)\]/g, function (_, a, cond) {
    const cmd = a === '<=>' ? '\\xrightleftharpoons' : (a === '<-' || a === '<=') ? '\\xleftarrow' : '\\xrightarrow'
    return cmd + '{' + cond + '}'
  })
  const arrows = [['<=>', '\\rightleftharpoons'], ['<->', '\\leftrightarrow'], ['->', '\\rightarrow'], ['<-', '\\leftarrow'], ['=>', '\\Rightarrow'], ['<=', '\\Leftarrow'], ['===', '\\equiv']]
  for (let k = 0; k < arrows.length; k++) s = s.split(arrows[k][0]).join(arrows[k][1])
  const parts = s.split(/(\\(?:xrightleftharpoons|xleftarrow|xrightarrow)\{[^}]*\}|\\(?:rightleftharpoons|leftrightarrow|rightarrow|leftarrow|Rightarrow|Leftarrow|equiv)|\+=|\+|=)/g)
  let out = ''
  for (let i = 0; i < parts.length; i++) {
    const p = parts[i]
    out += (/^\\/.test(p) || p === '+' || p === '=' || p === '+=') ? p : ceFragment(p)
  }
  return out
}

// 在顶层（不进入花括号/嵌套环境）按分隔符拆分环境内容。
function splitTop(content, mode) {
  const parts = []
  let depth = 0
  let start = 0
  let envDepth = 0
  for (let i = 0; i < content.length; i++) {
    const c = content[i]
    if (c === '\\') {
      if (content.startsWith('\\begin{', i)) { envDepth++; i += 6; continue }
      if (content.startsWith('\\end{', i)) { if (envDepth > 0) envDepth--; i += 4; continue }
      if (mode === 'row' && content[i + 1] === '\\' && depth === 0 && envDepth === 0) {
        parts.push(content.slice(start, i))
        i++
        start = i + 1
        continue
      }
      i++
      continue
    }
    if (c === '{') depth++
    else if (c === '}') { if (depth > 0) depth-- }
    else if (c === '&' && mode === 'cell' && depth === 0 && envDepth === 0) {
      parts.push(content.slice(start, i))
      start = i + 1
    }
    if (mode === 'row' && c === '\n' && depth === 0 && envDepth === 0) {
      // 换行不当作行分隔，避免文本环境内换行误拆
    }
  }
  parts.push(content.slice(start))
  return parts
}

export function texToNode(src) {
  try {
    const p = new TexParser(src)
    return p.parseRow(false)
  } catch (e) {
    return txt(String(src || ''), 'rm')
  }
}

// ---------------- Markdown ----------------
// 说明：块级解析保证「每个物理行独立成行」，并先把 $$...$$ / \[...\] 抽成独立公式块；
// 行内只保留真正的行内公式与强调。文本的宽度折行在 InlineRun.vue 中按容器宽度完成，
// 这里不依赖固定字数切片（旧版 42 字切片在 150% 以上会溢出或换行错位）。

// 只剥离白名单标签；属性部分必须是 ASCII 名/值，避免把「a<b 且 c>d」这类不等式当标签删掉。
const HTML_TAG_RE = /<\/?(?:br|p|div|span|strong|em|b|i|u|s|del|sub|sup|code|pre|ul|ol|li|h[1-6]|hr|table|thead|tbody|tr|td|th|blockquote|a|img|font|small|big|center|section|article)(?:\s+[a-zA-Z_:][-a-zA-Z0-9_:.]*(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'>]+))?)*\s*\/?>/gi

function decodeEntities(s) {
  return s
    .replace(/&nbsp;/g, ' ')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&amp;/g, '&')
}

function classFor(style) {
  const cls = []
  if (style.bold) cls.push('ir-b')
  if (style.italic) cls.push('ir-i')
  if (style.code) cls.push('ir-code')
  if (style.strike) cls.push('ir-s')
  return cls.join(' ')
}

// 先剥掉白名单内的 HTML 标签，再解码实体：避免 &lt;b&gt; 这类被误当成标签删除，
// 也避免把数学里的 a<b 与后面的 > 误删成标签。真正的换行由 <br> 在块级预处理。
function pushText(out, text, style) {
  let s = String(text || '').replace(HTML_TAG_RE, '')
  s = decodeEntities(s)
  s = s.replace(/[\t\u00a0]+/g, ' ').replace(/ {2,}/g, ' ')
  if (!s) return
  out.push({ t: 'text', v: s, c: classFor(style) })
}

function pushCode(out, text) {
  let s = String(text || '').replace(/\r\n?/g, '\n')
  if (!s) return
  out.push({ t: 'text', v: s, c: 'ir-code' })
}

function findDollarEnd(s, from) {
  for (let i = from; i < s.length; i++) {
    if (s[i] === '\\') { i++; continue }
    if (s[i] === '$') {
      if (s[i + 1] === '$') return -1
      if (i === from) return -1
      return i
    }
  }
  return -1
}

function findMarker(s, marker, from) {
  let i = from
  while (i < s.length) {
    if (s[i] === '\\') { i += 2; continue }
    if (s.startsWith(marker, i)) return i
    i++
  }
  return -1
}

function isAlnum(ch) {
  if (!ch) return false
  const c = ch.charCodeAt(0)
  return (c >= 48 && c <= 57) || (c >= 65 && c <= 90) || (c >= 97 && c <= 122)
}

function isSpaceChar(ch) {
  return !ch || /\s/.test(ch)
}

function canOpenStar(s, i) {
  const prev = s[i - 1] || ''
  const next = s[i + 1] || ''
  if (isSpaceChar(next)) return false
  if (isAlnum(prev)) return false
  return true
}

function canCloseStar(s, i) {
  const prev = s[i - 1] || ''
  const next = s[i + 1] || ''
  if (isSpaceChar(prev)) return false
  if (isAlnum(next)) return false
  return true
}

export function parseInline(input, baseStyle) {
  const s = String(input || '')
  const style = {
    bold: !!(baseStyle && baseStyle.bold),
    italic: !!(baseStyle && baseStyle.italic),
    code: !!(baseStyle && baseStyle.code),
    strike: !!(baseStyle && baseStyle.strike)
  }
  const out = []
  let buf = ''
  const flush = () => {
    if (buf) { pushText(out, buf, style); buf = '' }
  }
  let i = 0
  while (i < s.length) {
    const c = s[i]
    if (c === '\n') {
      flush()
      out.push({ t: 'br' })
      i++
      continue
    }
    if (s.startsWith('$$', i)) {
      // 正常情况下块级已抽走独立公式；这里只作为兜底，仍按独立公式节点输出。
      const e = s.indexOf('$$', i + 2)
      if (e > i + 2) {
        flush()
        out.push({ t: 'math', node: texToNode(s.slice(i + 2, e)), display: true })
        i = e + 2
        continue
      }
    }
    if (c === '$') {
      const e = findDollarEnd(s, i + 1)
      if (e > i) {
        flush()
        out.push({ t: 'math', node: texToNode(s.slice(i + 1, e)), display: false })
        i = e + 1
        continue
      }
    }
    if (s.startsWith('\\(', i)) {
      const e = s.indexOf('\\)', i + 2)
      if (e > i) {
        flush()
        out.push({ t: 'math', node: texToNode(s.slice(i + 2, e)), display: false })
        i = e + 2
        continue
      }
    }
    if (s.startsWith('\\[', i)) {
      const e = s.indexOf('\\]', i + 2)
      if (e > i) {
        flush()
        out.push({ t: 'math', node: texToNode(s.slice(i + 2, e)), display: true })
        i = e + 2
        continue
      }
    }
    if (s.startsWith('**', i) || s.startsWith('__', i)) {
      const marker = s.slice(i, i + 2)
      if (style.bold) {
        flush()
        style.bold = false
        i += 2
        continue
      }
      if (marker === '__' && isAlnum(s[i - 1])) {
        buf += c
        i++
        continue
      }
      const e = findMarker(s, marker, i + 2)
      if (e > i + 2 && !isSpaceChar(s[i + 2])) {
        flush()
        style.bold = true
        i += 2
        continue
      }
      buf += marker
      i += 2
      continue
    }
    if (s.startsWith('~~', i)) {
      if (style.strike) {
        flush()
        style.strike = false
        i += 2
        continue
      }
      const e = findMarker(s, '~~', i + 2)
      if (e > i + 2 && !isSpaceChar(s[i + 2])) {
        flush()
        style.strike = true
        i += 2
        continue
      }
      buf += '~~'
      i += 2
      continue
    }
    if (c === '`') {
      const e = s.indexOf('`', i + 1)
      if (e > i) {
        flush()
        pushCode(out, s.slice(i + 1, e))
        i = e + 1
        continue
      }
    }
    if (c === '*' && s[i + 1] !== '*') {
      if (style.italic) {
        if (canCloseStar(s, i)) {
          flush()
          style.italic = false
          i++
          continue
        }
      } else if (canOpenStar(s, i)) {
        const e = findMarker(s, '*', i + 1)
        if (e > i + 1 && canCloseStar(s, e)) {
          flush()
          style.italic = true
          i++
          continue
        }
      }
      buf += c
      i++
      continue
    }
    if (c === '_' && s[i + 1] !== '_') {
      const prev = s[i - 1] || ''
      const next = s[i + 1] || ''
      if (style.italic) {
        if (!(isAlnum(prev) && isAlnum(next)) && !isSpaceChar(prev)) {
          flush()
          style.italic = false
          i++
          continue
        }
      } else if (!(isAlnum(prev) && isAlnum(next)) && !isSpaceChar(next)) {
        const e = findMarker(s, '_', i + 1)
        if (e > i + 1 && !isAlnum(s[e + 1] || '') && !isSpaceChar(s[e - 1] || '')) {
          flush()
          style.italic = true
          i++
          continue
        }
      }
    }
    if (c === '!' && s[i + 1] === '[') {
      const c1 = s.indexOf('](', i + 2)
      const c2 = c1 >= 0 ? s.indexOf(')', c1 + 2) : -1
      if (c1 > 0 && c2 > 0) {
        flush()
        pushText(out, s.slice(i + 2, c1), style)
        i = c2 + 1
        continue
      }
    }
    if (c === '[') {
      const c1 = s.indexOf('](', i + 1)
      const c2 = c1 >= 0 ? s.indexOf(')', c1 + 2) : -1
      if (c1 > 0 && c2 > 0) {
        flush()
        pushText(out, s.slice(i + 1, c1), style)
        i = c2 + 1
        continue
      }
    }
    if (c === '\\' && i + 1 < s.length && '$*_`\\~#[]()'.indexOf(s[i + 1]) >= 0) {
      buf += s[i + 1]
      i += 2
      continue
    }
    buf += c
    i++
  }
  flush()
  return out
}

function isEscapedAt(s, i) {
  let n = 0
  for (let k = i - 1; k >= 0 && s[k] === '\\'; k--) n++
  return n % 2 === 1
}

function findUnescaped(s, marker, from) {
  let pos = from
  for (;;) {
    const idx = s.indexOf(marker, pos)
    if (idx < 0) return -1
    if (!isEscapedAt(s, idx)) return idx
    pos = idx + marker.length
  }
}

// 在代码围栏之外，把所有块级公式（$$...$$ 与 \[...\]）抽成占位行。
// 单行、跨行、夹在文字中间或同一行公式后还有文字都支持；未闭合的标记保持原样文本，不吞后文。
function extractDisplayFormulas(text) {
  const formulas = []
  let out = ''
  let i = 0
  const n = text.length
  let fence = false
  while (i < n) {
    if (text.startsWith('```', i)) {
      fence = !fence
      out += '```'
      i += 3
      continue
    }
    if (fence) { out += text[i]; i++; continue }
    if (text[i] === '`') {
      const j = text.indexOf('`', i + 1)
      if (j > i) { out += text.slice(i, j + 1); i = j + 1; continue }
    }
    if (text[i] === '$' && text[i + 1] === '$' && !isEscapedAt(text, i)) {
      const end = findUnescaped(text, '$$', i + 2)
      if (end > i + 2) {
        const raw = text.slice(i + 2, end)
        if (raw.replace(/\s/g, '')) {
          formulas.push(raw)
          out += '\n\n\u0000F:' + (formulas.length - 1) + '\u0000\n\n'
          i = end + 2
          continue
        }
      }
    }
    if (text[i] === '\\' && text[i + 1] === '[' && !isEscapedAt(text, i)) {
      const end = findUnescaped(text, '\\]', i + 2)
      if (end > i + 2) {
        const raw = text.slice(i + 2, end)
        if (raw.replace(/\s/g, '')) {
          formulas.push(raw)
          out += '\n\n\u0000F:' + (formulas.length - 1) + '\u0000\n\n'
          i = end + 2
          continue
        }
      }
    }
    out += text[i]
    i++
  }
  return { text: out, formulas: formulas }
}

const UL_RE = /^\s*[-*+]\s+(.*)$/
const OL_RE = /^\s*(\d+)[.)、]\s+(.*)$/
const HEAD_RE = /^(#{1,6})\s+(.*?)\s*#*\s*$/
const QUOTE_RE = /^\s*>\s?/
const TABLE_RE = /^\s*\|.*\|\s*$/
const DIVIDER_RE = /^([-*_])(?:\s*\1){2,}$/

export function renderMarkdown(src) {
  const text = String(src || '').replace(/\r\n?/g, '\n').replace(/<br\s*\/?>/gi, '\n')
  const ex = extractDisplayFormulas(text)
  const lines = ex.text.split('\n')
  const blocks = []
  let para = []
  const flushPara = () => {
    if (!para.length) return
    const inl = parseInline(para.join('\n'))
    if (inl.length) blocks.push({ kind: 'paragraph', inl: inl })
    para = []
  }
  let i = 0
  while (i < lines.length) {
    const line = lines[i]
    const t = line.trim()
    const fm = t.match(/^\u0000F:(\d+)\u0000$/)
    if (fm) {
      flushPara()
      const raw = ex.formulas[Number(fm[1])] || ''
      blocks.push({ kind: 'formula', node: texToNode(raw), raw: raw })
      i++
      continue
    }
    if (t.startsWith('```')) {
      flushPara()
      i++
      const code = []
      while (i < lines.length && !lines[i].trim().startsWith('```')) { code.push(lines[i]); i++ }
      if (i < lines.length) i++
      blocks.push({ kind: 'code', text: code.join('\n') })
      continue
    }
    if (t === '') { flushPara(); i++; continue }
    const hm = t.match(HEAD_RE)
    if (hm) {
      flushPara()
      blocks.push({ kind: 'heading', level: Math.min(4, hm[1].length), inl: parseInline(hm[2], { bold: true }) })
      i++
      continue
    }
    if (DIVIDER_RE.test(t)) {
      flushPara()
      blocks.push({ kind: 'divider' })
      i++
      continue
    }
    const ul = line.match(UL_RE)
    const ol = line.match(OL_RE)
    if (ul || ol) {
      flushPara()
      const marker = ul ? '•' : ol[1] + '.'
      const cont = [ul ? ul[1] : ol[2]]
      let j = i + 1
      while (j < lines.length) {
        const l = lines[j]
        const lt = l.trim()
        if (!lt) break
        if (lt.startsWith('```') || /^\u0000F:/.test(lt) || HEAD_RE.test(lt) || QUOTE_RE.test(l) || TABLE_RE.test(l) || DIVIDER_RE.test(lt)) break
        if (UL_RE.test(l) || OL_RE.test(l)) break
        // 懒续行：AI 输出的列表项说明常常不缩进，这里归入同一列表项。
        cont.push(lt)
        j++
      }
      blocks.push({ kind: 'list', marker: marker, inl: parseInline(cont.join('\n')) })
      i = j
      continue
    }
    if (QUOTE_RE.test(line)) {
      flushPara()
      const q = []
      while (i < lines.length && QUOTE_RE.test(lines[i])) {
        q.push(lines[i].replace(QUOTE_RE, ''))
        i++
      }
      blocks.push({ kind: 'quote', inl: parseInline(q.join('\n')) })
      continue
    }
    if (TABLE_RE.test(line)) {
      flushPara()
      const rows = []
      while (i < lines.length && TABLE_RE.test(lines[i])) {
        const cells = lines[i].trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map(function (x) { return x.trim() })
        i++
        if (cells.length && cells.every(function (x) { return /^:?-{2,}:?$/.test(x) || x === '' })) continue
        rows.push(cells.join(' ｜ '))
      }
      if (rows.length) blocks.push({ kind: 'paragraph', inl: parseInline(rows.join('\n')) })
      continue
    }
    para.push(t)
    i++
  }
  flushPara()
  return blocks
}

export function plainTextOfMarkdown(src) {
  const blocks = renderMarkdown(src)
  const out = []
  for (let i = 0; i < blocks.length; i++) {
    const b = blocks[i]
    if (b.kind === 'formula') out.push(b.raw || '')
    else if (b.inl) {
      out.push(b.inl.map(function (s) {
        if (s.t === 'text') return s.v
        if (s.t === 'br') return '\n'
        return ''
      }).join(''))
    } else if (b.text) out.push(b.text)
  }
  return out.join('\n')
}
