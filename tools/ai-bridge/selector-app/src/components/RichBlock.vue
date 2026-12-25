<template>
  <div v-if="node.kind === 'heading'" :class="['rb-heading', 'rb-h' + node.level]">
    <div v-for="(ln, li) in lines" :key="li" class="rb-line">
      <inline-run :inl="ln" :extra-class="'ir-h' + node.level" :theme="theme" :width="width"></inline-run>
    </div>
  </div>
  <div v-else-if="node.kind === 'formula'" class="rb-formula-wrap" :style="th('rbFormulaWrap')">
    <scroller class="rb-formula-scroll" scroll-direction="horizontal" show-scrollbar="false">
      <div class="rb-formula"><math-node :node="node.node" :light="light"></math-node></div>
    </scroller>
  </div>
  <div v-else-if="node.kind === 'list'" class="rb-list">
    <text class="rb-marker" :style="th('rbMarker')">{{ node.marker }}</text>
    <div class="rb-list-body">
      <div v-for="(ln, li) in lines" :key="li" class="rb-line">
        <inline-run :inl="ln" :theme="theme" :width="bodyWidth"></inline-run>
      </div>
    </div>
  </div>
  <div v-else-if="node.kind === 'quote'" class="rb-quote" :style="th('rbQuote')">
    <div v-for="(ln, li) in lines" :key="li" class="rb-line">
      <inline-run :inl="ln" :theme="theme" :width="bodyWidth"></inline-run>
    </div>
  </div>
  <div v-else-if="node.kind === 'code'" class="rb-codeblock" :style="th('rbCodeBlock')">
    <text v-for="(line, li) in codeLines" :key="li" class="rb-codeline" :style="th('rbCodeLine')">{{ line }}</text>
  </div>
  <div v-else-if="node.kind === 'divider'" class="rb-divider" :style="th('rbDivider')"></div>
  <div v-else class="rb-para">
    <div v-for="(ln, li) in lines" :key="li" class="rb-line">
      <inline-run :inl="ln" :theme="theme" :width="width"></inline-run>
    </div>
  </div>
</template>

<script>
import InlineRun from './InlineRun.vue'
import MathNode from './MathNode.vue'
import { palette, lightTheme, themeStyle } from '../utils/theme.js'
export default {
  name: 'RichBlock',
  components: { InlineRun, MathNode },
  props: {
    node: { type: Object, required: true },
    theme: { type: String, default: 'green' },
    width: { type: Number, default: 0 }
  },
  computed: {
    light() { return lightTheme(this.theme) },
    codeLines() {
      return String(this.node.text || '').split('\n')
    },
    lines() {
      const inl = (this.node && this.node.inl) || []
      const rows = [[]]
      for (let i = 0; i < inl.length; i++) {
        const seg = inl[i]
        if (!seg) continue
        if (seg.t === 'br') { rows.push([]); continue }
        rows[rows.length - 1].push(seg)
      }
      const out = []
      for (let r = 0; r < rows.length; r++) {
        if (rows[r].length) out.push(rows[r])
      }
      return out
    },
    bodyWidth() {
      const w = this.width || 0
      if (!w) return 0
      if (this.node.kind === 'list') return Math.max(80, w - 24)
      if (this.node.kind === 'quote') return Math.max(80, w - 12)
      return w
    }
  },
  methods: {
    th(key) { return themeStyle(palette(this.theme), key) }
  }
}
</script>

<style>
.rb-heading { flex-direction: column; margin-top: 5px; margin-bottom: 1px; }
.rb-para { flex-direction: column; margin-bottom: 3px; }
.rb-line { width: 100%; flex-direction: row; flex-wrap: wrap; align-items: center; }
.rb-list { flex-direction: row; align-items: flex-start; margin-bottom: 2px; padding-left: 1px; }
.rb-marker { width: 20px; color: #7fd1c8; font-size: 13.5px; line-height: 18px; }
.rb-list-body { flex: 1; flex-direction: column; }
.rb-quote { flex-direction: column; border-left-width: 2px; border-left-color: #4d8f8a; padding-left: 7px; margin-top: 2px; margin-bottom: 3px; background-color: #172426; border-top-right-radius: 3px; border-bottom-right-radius: 3px; }
.rb-formula-wrap { margin-top: 4px; margin-bottom: 5px; background-color: #142124; border-radius: 5px; padding-top: 4px; padding-bottom: 4px; }
.rb-formula-scroll { width: 100%; }
.rb-formula { flex-direction: row; align-items: center; padding-left: 6px; padding-right: 6px; }
.rb-codeblock { margin-top: 3px; margin-bottom: 4px; padding: 5px 8px; background-color: #142023; border-radius: 5px; border-width: 1px; border-color: #26383c; }
.rb-codeline { color: #d6e3e6; font-size: 12.5px; line-height: 18px; }
.rb-divider { height: 1px; background-color: #2b3e42; margin-top: 5px; margin-bottom: 5px; }
</style>
