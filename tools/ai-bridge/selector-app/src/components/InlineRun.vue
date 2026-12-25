<template>
  <div class="ir-wrap">
    <template v-for="(seg, i) in runs">
      <text v-if="seg.t === 'text'" :key="'t' + i" :class="['ir-t', seg.c, extraClass]" :style="textStyle(seg)">{{ seg.v }}</text>
      <div v-else :key="'m' + i" :class="['ir-math', seg.display ? 'ir-math-d' : '']">
        <math-node :node="seg.node" :light="light"></math-node>
      </div>
    </template>
  </div>
</template>

<script>
import MathNode from './MathNode.vue'
import { palette, themeStyle, lightTheme } from '../utils/theme.js'
import { wrapText } from '../utils/textwrap.js'

// 与原生「扫题解析」答案页一致：正文使用系统 OPPOSans，行距紧凑。
const FONT_FAMILY = 'OPPOSans'

export default {
  name: 'InlineRun',
  components: { MathNode },
  props: {
    inl: { type: Array, default: function () { return [] } },
    extraClass: { type: String, default: '' },
    theme: { type: String, default: 'green' },
    width: { type: Number, default: 0 }
  },
  computed: {
    light() { return lightTheme(this.theme) },
    runs() {
      const src = this.inl || []
      const width = this.width || 0
      const out = []
      for (let i = 0; i < src.length; i++) {
        const seg = src[i]
        if (!seg) continue
        if (seg.t === 'text') {
          const parts = wrapText(seg.v, seg.c || '', this.extraClass || '', width)
          for (let k = 0; k < parts.length; k++) out.push(parts[k])
        } else {
          out.push(seg)
        }
      }
      return out
    }
  },
  methods: {
    textStyle(seg) {
      const p = palette(this.theme)
      const c = seg.c || ''
      const full = c + ' ' + (this.extraClass || '')
      let key = 'irText'
      if (c.indexOf('ir-code') >= 0) key = 'irCode'
      else if (full.indexOf('ir-h') >= 0) key = 'irHeading'
      else if (c.indexOf('ir-b') >= 0) key = 'irBold'
      else if (c.indexOf('ir-i') >= 0) key = 'irItalic'
      const st = themeStyle(p, key)
      st['font-family'] = FONT_FAMILY
      if (c.indexOf('ir-s') >= 0) st['text-decoration'] = 'line-through'
      return st
    }
  }
}
</script>

<style>
.ir-wrap { width: 100%; flex-direction: row; flex-wrap: wrap; align-items: center; }
.ir-t { color: #e9f1f2; font-size: 13.5px; line-height: 18px; }
.ir-b { font-weight: bold; color: #f6fbfb; padding-right: 2px; }
.ir-i { font-style: italic; }
.ir-s { text-decoration: line-through; }
.ir-code { color: #ffd79a; background-color: #263238; padding-left: 3px; padding-right: 3px; border-radius: 3px; font-size: 12.5px; line-height: 17px; }
.ir-h1 { font-weight: bold; color: #f7fcfc; font-size: 15.5px; line-height: 20px; padding-right: 2px; }
.ir-h2 { font-weight: bold; color: #f7fcfc; font-size: 14.5px; line-height: 19px; padding-right: 2px; }
.ir-h3 { font-weight: bold; color: #f7fcfc; font-size: 14px; line-height: 18.5px; padding-right: 2px; }
.ir-h4 { font-weight: bold; color: #f7fcfc; font-size: 13.5px; line-height: 18px; padding-right: 2px; }
.ir-math { flex-direction: row; align-items: center; margin-left: 1px; margin-right: 1px; }
.ir-math-d { margin-top: 2px; margin-bottom: 2px; }
</style>
