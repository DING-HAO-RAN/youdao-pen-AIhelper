<template>
  <div v-if="node.t === 'row'" class="mn-row">
    <math-node v-for="(it, idx) in node.a" :key="idx" :node="it || emptyNode" :small="small" :light="light"></math-node>
  </div>
  <text v-else-if="node.t === 'txt'" :class="['mn-txt', 'mn-' + node.s, small ? 'mn-txt-sm' : '']" :style="txtStyle">{{ node.v }}</text>
  <div v-else-if="node.t === 'sp'" class="mn-sp" :style="{ width: (node.w * 0.5) + 'em' }"></div>
  <div v-else-if="node.t === 'frac'" class="mn-frac">
    <div class="mn-frac-part"><math-node :node="node.n" :small="small" :light="light"></math-node></div>
    <div class="mn-frac-line" :style="{ 'background-color': lineColor }"></div>
    <div class="mn-frac-part"><math-node :node="node.d" :small="small" :light="light"></math-node></div>
  </div>
  <div v-else-if="node.t === 'sqrt'" class="mn-sqrt">
    <div v-if="node.i" class="mn-sqrt-index"><math-node :node="node.i" :small="true" :light="light"></math-node></div>
    <text :class="['mn-rad', small ? 'mn-rad-sm' : '']" :style="txtStyle">√</text>
    <div class="mn-rad-body" :style="{ 'border-top-color': lineColor }"><math-node :node="node.b" :small="small" :light="light"></math-node></div>
  </div>
  <div v-else-if="node.t === 'scr'" class="mn-scr">
    <math-node :node="node.b" :small="small" :light="light"></math-node>
    <div class="mn-scr-col">
      <div v-if="node.sup" class="mn-sup"><math-node :node="node.sup" :small="true" :light="light"></math-node></div>
      <div v-if="node.sub" class="mn-sub"><math-node :node="node.sub" :small="true" :light="light"></math-node></div>
    </div>
  </div>
  <div v-else-if="node.t === 'op'" class="mn-opwrap">
    <div v-if="node.wide && (node.sup || node.sub)" class="mn-op-col">
      <div class="mn-op-lim"><math-node v-if="node.sup" :node="node.sup" :small="true" :light="light"></math-node></div>
      <text :class="['mn-op-sym', small ? 'mn-sym-sm' : 'mn-op-large']" :style="txtStyle">{{ node.v }}</text>
      <div class="mn-op-lim"><math-node v-if="node.sub" :node="node.sub" :small="true" :light="light"></math-node></div>
    </div>
    <div v-else class="mn-op-row">
      <text :class="['mn-op-sym', small ? 'mn-sym-sm' : (node.big ? 'mn-op-big' : (node.wide ? 'mn-op-large' : ''))]" :style="txtStyle">{{ node.v }}</text>
      <div v-if="node.sup || node.sub" class="mn-scr-col">
        <div v-if="node.sup" class="mn-sup"><math-node :node="node.sup" :small="true" :light="light"></math-node></div>
        <div v-if="node.sub" class="mn-sub"><math-node :node="node.sub" :small="true" :light="light"></math-node></div>
      </div>
    </div>
  </div>
  <div v-else-if="node.t === 'acc'" class="mn-acc">
    <text v-if="accMark(node.k)" :class="['mn-acc-mark', small ? 'mn-txt-sm' : '']" :style="txtStyle">{{ accMark(node.k) }}</text>
    <div :class="['mn-acc-body', accBodyClass(node.k)]" :style="accLineStyle(node.k)"><math-node :node="node.b" :small="small" :light="light"></math-node></div>
  </div>
  <div v-else-if="node.t === 'box'" class="mn-box" :style="{ 'border-color': lineColor }"><math-node :node="node.b" :small="small" :light="light"></math-node></div>
  <div v-else-if="node.t === 'mat'" class="mn-mat">
    <text v-if="node.open" :class="['mn-delim', small ? 'mn-delim-sm' : '']" :style="txtStyle">{{ node.open }}</text>
    <div class="mn-mat-body">
      <div v-for="(row, ri) in node.rows" :key="ri" class="mn-mat-row">
        <div v-for="(cell, ci) in row" :key="ci" class="mn-mat-cell"><math-node :node="cell" :small="small" :light="light"></math-node></div>
      </div>
    </div>
    <text v-if="node.close" :class="['mn-delim', small ? 'mn-delim-sm' : '']" :style="txtStyle">{{ node.close }}</text>
  </div>
  <div v-else-if="node.t === 'binom'" class="mn-mat">
    <text :class="['mn-delim', small ? 'mn-delim-sm' : '']" :style="txtStyle">(</text>
    <div class="mn-mat-body">
      <div class="mn-mat-row"><div class="mn-mat-cell"><math-node :node="node.n" :small="small" :light="light"></math-node></div></div>
      <div class="mn-mat-row"><div class="mn-mat-cell"><math-node :node="node.d" :small="small" :light="light"></math-node></div></div>
    </div>
    <text :class="['mn-delim', small ? 'mn-delim-sm' : '']" :style="txtStyle">)</text>
  </div>
  <div v-else-if="node.t === 'stack'" class="mn-stack">
    <div v-if="node.over" class="mn-stack-side"><math-node :node="node.over" :small="true" :light="light"></math-node></div>
    <math-node :node="node.base" :small="small" :light="light"></math-node>
    <div v-if="node.under" class="mn-stack-side"><math-node :node="node.under" :small="true" :light="light"></math-node></div>
  </div>
  <text v-else :class="['mn-txt', 'mn-rm', small ? 'mn-txt-sm' : '']" :style="txtStyle">{{ node.v || '' }}</text>
</template>

<script>
export default {
  name: 'MathNode',
  props: {
    node: { type: Object, default: function () { return { t: 'row', a: [] } } },
    small: { type: Boolean, default: false },
    light: { type: Boolean, default: false }
  },
  data() {
    return { emptyNode: { t: 'row', a: [] } }
  },
  computed: {
    txtStyle() { return { color: this.inkColor, 'font-family': 'OPPOSans' } },
    inkColor() { return this.light ? '#172e3c' : '#e9f1f2' },
    lineColor() { return this.light ? '#3e596b' : '#dce8ea' }
  },
  methods: {
    accLineStyle(k) {
      if (k === 'overline' || k === 'bar') return { 'border-top-color': this.lineColor }
      if (k === 'underline') return { 'border-bottom-color': this.lineColor }
      return {}
    },
    accMark(k) {
      if (k === 'vec') return '→'
      if (k === 'hat') return '^'
      if (k === 'tilde') return '~'
      if (k === 'dot') return '·'
      if (k === 'ddot') return '··'
      if (k === 'ring') return '°'
      return ''
    },
    accBodyClass(k) {
      if (k === 'overline' || k === 'bar') return 'mn-acc-overline'
      if (k === 'underline') return 'mn-acc-underline'
      return ''
    }
  }
}
</script>

<style>
.mn-row { flex-direction: row; align-items: center; }
.mn-txt { color: #e9f1f2; font-size: 13.5px; line-height: 18px; }
.mn-txt-sm { font-size: 9.5px; line-height: 12px; }
.mn-it { font-style: italic; }
.mn-rm { font-style: normal; }
.mn-bf { font-weight: bold; }
.mn-sp { flex-shrink: 0; }
.mn-frac { flex-direction: column; align-items: center; margin-left: 2px; margin-right: 2px; }
.mn-frac-part { align-items: center; justify-content: center; padding-left: 2px; padding-right: 2px; }
.mn-frac-line { align-self: stretch; height: 1.5px; background-color: #dce8ea; margin-top: 1px; margin-bottom: 1px; }
.mn-sqrt { flex-direction: row; align-items: center; }
.mn-sqrt-index { margin-right: -4px; margin-top: -8px; }
.mn-rad { color: #e9f1f2; font-size: 16px; line-height: 18px; margin-right: -1px; }
.mn-rad-sm { font-size: 11px; line-height: 13px; margin-right: 0; }
.mn-rad-body { border-top-width: 1.5px; border-top-color: #dce8ea; padding-top: 1px; padding-left: 1px; padding-right: 1px; align-items: center; }
.mn-scr { flex-direction: row; align-items: center; }
.mn-scr-col { flex-direction: column; align-items: flex-start; margin-left: 1px; }
.mn-sup { margin-top: -5px; line-height: 11px; }
.mn-sub { margin-bottom: -3px; line-height: 11px; }
.mn-opwrap { flex-direction: row; align-items: center; margin-left: 1px; margin-right: 1px; }
.mn-op-col { flex-direction: column; align-items: center; }
.mn-op-row { flex-direction: row; align-items: center; }
.mn-op-sym { color: #e9f1f2; font-size: 13.5px; }
.mn-op-large { font-size: 21px; line-height: 23px; }
.mn-op-big { font-size: 25px; line-height: 27px; }
.mn-sym-sm { font-size: 10px; line-height: 13px; }
.mn-op-lim { align-items: center; }
.mn-acc { flex-direction: column; align-items: center; }
.mn-acc-mark { color: #dce8ea; font-size: 11px; line-height: 11px; margin-bottom: -3px; }
.mn-acc-overline { border-top-width: 1.5px; border-top-color: #dce8ea; padding-top: 1px; }
.mn-acc-underline { border-bottom-width: 1.5px; border-bottom-color: #dce8ea; padding-bottom: 1px; }
.mn-acc-body { align-items: center; }
.mn-box { border-width: 1px; border-color: #8fb3b8; padding: 1px 3px; border-radius: 3px; }
.mn-mat { flex-direction: row; align-items: center; margin-left: 1px; margin-right: 1px; }
.mn-mat-body { flex-direction: column; }
.mn-mat-row { flex-direction: row; align-items: center; }
.mn-mat-cell { padding-left: 3px; padding-right: 3px; padding-top: 1px; padding-bottom: 1px; align-items: center; }
.mn-delim { color: #dce8ea; font-size: 26px; line-height: 28px; margin-left: 1px; margin-right: 1px; }
.mn-delim-sm { font-size: 13px; line-height: 14px; }
.mn-stack { flex-direction: column; align-items: center; }
.mn-stack-side { line-height: 11px; }
</style>
