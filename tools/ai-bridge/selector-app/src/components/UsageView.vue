<template>
  <div class="uv" :style="th('uvRoot')">
    <div v-if="resetConfirm" class="uv-confirm" :style="th('uvConfirm')">
      <text class="uv-confirm-title" :style="th('uvConfirmTitle')">重置用量统计？</text>
      <text class="uv-confirm-text" :style="th('uvConfirmText')">将清除本应用记录的全部 Token 用量（含实际、估算与未知记录）。答疑历史记录、提示词与模型选择不受影响，且无法恢复。</text>
      <div class="uv-confirm-row">
        <div class="uv-confirm-cancel" :style="th('uvConfirmCancel')" @click="resetConfirm = false"><text class="uv-btn-t" :style="th('uvConfirmCancelText')">取消</text></div>
        <div class="uv-confirm-ok" :style="th('uvConfirmOk')" @click="doReset"><text class="uv-btn-t" :style="th('uvConfirmOkText')">确认重置</text></div>
      </div>
    </div>

    <template v-else-if="detail">
      <div class="uv-detail-head">
        <div class="uv-detailback" :style="th('uvDetailBack')" @click="detail = null"><text class="uv-btn-t" :style="th('uvDetailBackText')">‹ 返回统计</text></div>
        <text class="uv-detail-title" :style="th('uvDetailTitle')">{{ detail.title }}</text>
        <text class="uv-detail-sub" :style="th('uvDetailSub')">{{ rangeLabel(detail.range) }} · 最近 {{ detail.items.length }} 条明细</text>
      </div>
      <scroller class="uv-scroll" scroll-direction="vertical" show-scrollbar="false">
        <text v-if="detail.note" class="uv-detail-note" :style="th('uvDetailNote')">{{ detail.note }}</text>
        <div v-if="!detail.items.length" class="uv-empty">
          <text class="uv-empty-t" :style="th('uvEmptyTitle')">此筛选下没有逐条请求明细。</text>
          <text class="uv-empty-s" :style="th('uvEmptySub')">超过 30 天的请求已按日聚合，只保留每日统计；可查看汇总数值。</text>
        </div>
        <div v-for="(r, ri) in detail.items" :key="ri" class="uv-rec" :style="th('uvRec')">
          <div class="uv-rec-line">
            <text class="uv-rec-time" :style="th('uvRecTime')">{{ fmtTime(r.time) }}</text>
            <text :class="['uv-tag', 'uv-tag-' + r.usage_status]" :style="tagStyle(r.usage_status)">{{ usageLabel(r.usage_status) }}</text>
            <text class="uv-rec-model" :style="th('uvRecModel')">{{ r.model_name || r.model_id || '-' }}</text>
            <text class="uv-rec-feat" :style="th('uvRecFeat')">{{ featureLabel(r.feature) }}</text>
            <text class="uv-rec-tokens" :style="th('uvRecTokens')">{{ recTokens(r) }}</text>
          </div>
          <text class="uv-rec-sub" :style="th('uvRecSub')">{{ r.source_name || r.source_id || '未知来源' }} · {{ recSub(r) }}</text>
        </div>
      </scroller>
    </template>

    <template v-else>
      <div class="uv-top" :style="th('uvTop')">
        <div class="uv-stat"><text class="uv-stat-num" :style="th('uvStatNum')">{{ fmtNum(all.total) }}</text><text class="uv-stat-lab" :style="th('uvStatLab')">累计实际</text></div>
        <div class="uv-stat"><text class="uv-stat-num" :style="th('uvStatNum')">{{ fmtNum(today.total) }}</text><text class="uv-stat-lab" :style="th('uvStatLab')">今日实际</text></div>
        <div class="uv-stat"><text class="uv-stat-num" :style="th('uvStatNum')">{{ fmtNum(st.total) }}</text><text class="uv-stat-lab" :style="th('uvStatLab')">输入 Token</text></div>
        <div class="uv-stat"><text class="uv-stat-num" :style="th('uvStatNum')">{{ fmtNum(st.completion) }}</text><text class="uv-stat-lab" :style="th('uvStatLab')">输出 Token</text></div>
        <div class="uv-stat"><text class="uv-stat-num" :style="th('uvStatNum')">{{ fmtNum(st.requests) }}</text><text class="uv-stat-lab" :style="th('uvStatLab')">请求次数</text></div>
      </div>
      <div class="uv-controls">
        <div class="uv-chips">
          <div v-for="r in ranges" :key="r.key" :class="['uv-chip', range === r.key ? 'uv-chip-on' : '']" :style="th(range === r.key ? 'uvChipOn' : 'uvChip')" @click="setRange(r.key)"><text class="uv-chip-t" :style="th(range === r.key ? 'uvChipOnText' : 'uvChipText')">{{ r.label }}</text></div>
        </div>
        <div class="uv-chips uv-dim-chips">
          <div v-for="d in dims" :key="d.key" :class="['uv-chip', 'uv-dim-chip', dim === d.key ? 'uv-chip-dim-on' : '']" :style="th(dim === d.key ? 'uvDimChipOn' : 'uvDimChip')" @click="setDim(d.key)"><text class="uv-chip-t" :style="th(dim === d.key ? 'uvChipOnText' : 'uvChipText')">{{ d.label }}</text></div>
        </div>
        <div class="uv-btn uv-btn-ghost" :style="th('uvGhostBtn')" @click="reload"><text class="uv-btn-t" :style="th('uvGhostBtnText')">{{ loading ? '刷新中' : '刷新' }}</text></div>
        <div class="uv-btn uv-btn-danger" :style="th('uvDangerBtn')" @click="resetConfirm = true"><text class="uv-btn-t" :style="th('uvDangerBtnText')">重置</text></div>
      </div>
      <div v-if="error" class="uv-empty"><text class="uv-empty-t" :style="th('uvEmptyTitle')">{{ error }}</text></div>
      <scroller v-else class="uv-scroll" scroll-direction="vertical" show-scrollbar="false">
        <div class="uv-note-line" :style="th('uvNoteLine')">
          <text class="uv-note" :style="th('uvNote')">{{ noteLine }}</text>
        </div>
        <div class="uv-trend" :style="th('uvTrendBox')">
          <text class="uv-trend-label" :style="th('uvTrendLabel')">趋势</text>
          <div class="uv-trend-bars">
            <div v-for="(t, ti) in trendBars" :key="ti" class="uv-trend-col">
              <div :class="['uv-trend-bar', t.est ? 'uv-trend-est' : '']" :style="trendBarStyle(t)"></div>
            </div>
            <text v-if="!trendBars.length" class="uv-muted" :style="th('uvMuted')">暂无用量数据</text>
          </div>
          <text class="uv-trend-hint" :style="th('uvTrendHint')">按日实际量（估算不混入）；点下方条目查看明细</text>
        </div>
        <div v-if="!buckets.length" class="uv-empty">
          <text class="uv-empty-t" :style="th('uvEmptyTitle')">还没有用量记录</text>
          <text class="uv-empty-s" :style="th('uvEmptySub')">在「提问」页向已配置 API Key 的模型提问，或继续用扫题解析扫描题目，真实消耗会显示在这里。</text>
        </div>
        <div v-for="(b, bi) in buckets" :key="bi" class="uv-bucket" :style="th('uvBucket')" @click="openDetail(b)">
          <div class="uv-bucket-head">
            <text class="uv-bucket-name" :style="th('uvBucketName')">{{ bucketName(b) }}</text>
            <text class="uv-bucket-total" :style="th('uvBucketTotal')">{{ bucketTotalText(b) }}</text>
          </div>
          <div class="uv-bucket-bar-bg" :style="th('uvBucketBarBg')"><div :class="['uv-bucket-bar', bucketIsEst(b) ? 'uv-bucket-bar-est' : '']" :style="bucketBarStyle(b)"></div></div>
          <div class="uv-bucket-sub">
            <text class="uv-bucket-sub-t" :style="th('uvBucketSub')">{{ bucketSub(b) }}</text>
            <text class="uv-bucket-more" :style="th('uvBucketMore')">明细 ›</text>
          </div>
        </div>
      </scroller>
    </template>
  </div>
</template>

<script>
import { get, post, errMessage } from '../utils/api.js'
import { palette, themeStyle } from '../utils/theme.js'

export default {
  name: 'UsageView',
  props: { theme: { type: String, default: 'green' } },
  data() {
    return {
      range: 'today', dim: 'source', loading: false, error: '',
      stats: null, all: null, today: null,
      detail: null, resetConfirm: false,
      ranges: [{ key: 'today', label: '今日' }, { key: '7d', label: '7天' }, { key: '30d', label: '30天' }, { key: 'all', label: '全部' }],
      dims: [{ key: 'source', label: '按来源' }, { key: 'model', label: '按模型' }, { key: 'feature', label: '按功能' }]
    }
  },
  computed: {
    pal() { return palette(this.theme) },
    st() {
      const zero = { requests: 0, actual_requests: 0, estimated_requests: 0, unknown_requests: 0, prompt: 0, completion: 0, total: 0, cached_read: 0, cached_write: 0, reasoning: 0, estimated_prompt: 0, estimated_completion: 0, estimated_total: 0, by_source: [], by_model: [], by_feature: [], trend: [] }
      return this.stats || zero
    },
    buckets() {
      const s = this.st
      const arr = this.dim === 'source' ? s.by_source : (this.dim === 'model' ? s.by_model : s.by_feature)
      return arr || []
    },
    maxBar() {
      let m = 1
      this.buckets.forEach(b => { const v = Math.max(b.total || 0, b.estimated_total || 0); if (v > m) m = v })
      return m
    },
    noteLine() {
      const s = this.st
      let t = '实际 ' + s.actual_requests + ' 条 · 估算 ' + s.estimated_requests + ' 条'
      if (s.estimated_requests > 0) t += '（估算共 ' + this.fmtNum(s.estimated_total) + '，仅供参考）'
      t += ' · 未知 ' + s.unknown_requests + ' 条（不计入数值）'
      return t
    },
    trendBars() {
      const arr = (this.st.trend || []).slice(-14)
      let max = 1
      arr.forEach(t => { if ((t.total || 0) > max) max = t.total })
      return arr.map(t => ({ day: t.day, est: !t.total && t.estimated_total > 0, h: Math.max(t.total ? 2 : (t.estimated_total ? 2 : 1), Math.round(((t.total || 0) / max) * 28)) }))
    }
  },
  mounted() { this.reload() },
  methods: {
    th(key) { return themeStyle(this.pal, key) },
    tagStyle(status) {
      const map = { actual: 'uvTagActual', partial: 'uvTagPartial', estimated: 'uvTagEstimated', unknown: 'uvTagUnknown', pending: 'uvTagPending' }
      return this.th(map[status] || 'uvTagUnknown')
    },
    trendBarStyle(t) {
      const o = { height: t.h + 'px' }
      const col = t.est ? 'uvTrendEst' : 'uvTrendBar'
      const c = this.th(col)
      for (const k in c) o[k] = c[k]
      return o
    },
    bucketBarStyle(b) {
      const o = { width: this.barWidth(b) }
      const col = b.total ? 'uvBucketBar' : 'uvBucketBarEst'
      const c = this.th(col)
      for (const k in c) o[k] = c[k]
      return o
    },
    fmtNum(n) {
      n = Number(n) || 0
      const s = String(Math.round(n))
      let out = ''
      for (let i = 0; i < s.length; i++) {
        if (i > 0 && (s.length - i) % 3 === 0) out += ','
        out += s[i]
      }
      return out
    },
    fmtTime(t) {
      if (!t) return ''
      const d = new Date(t)
      if (isNaN(d.getTime())) return String(t).slice(11, 16)
      const p = n => (n < 10 ? '0' : '') + n
      return p(d.getMonth() + 1) + '/' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes())
    },
    rangeLabel(k) { const r = this.ranges.find(x => x.key === k); return r ? r.label : k },
    featureLabel(f) {
      return ({ scan: '扫描搜题', text: '文字提问', followup: '多轮追问', regenerate: '重新生成', essay: '作文专项', other: '其他' })[f] || f || '其他'
    },
    usageLabel(u) {
      return ({ actual: '实际', partial: '部分实际', estimated: '估算', unknown: '未知', pending: '未完成' })[u] || u || '未知'
    },
    async reload() {
      if (this.loading) return
      this.loading = true
      try {
        const q = '/api/usage?range='
        const res = await Promise.all([get(q + this.range), get(q + 'all'), get(q + 'today')])
        this.stats = res[0]
        this.all = res[1]
        this.today = res[2]
        this.error = ''
      } catch (e) {
        this.error = '读取用量失败：' + errMessage(e)
      }
      this.loading = false
    },
    setRange(k) { if (this.range === k) return; this.range = k; this.reload() },
    setDim(k) { this.dim = k },
    bucketName(b) {
      if (this.dim === 'source') {
        let host = ''
        try { if (b.base_url) host = String(b.base_url).replace(/^https?:\/\//, '').split('/')[0] } catch (e) {}
        return (b.source_name || b.source_id || '未知来源') + (host ? ' · ' + host : '')
      }
      if (this.dim === 'model') return b.model_name || b.model_id || '未知模型'
      return this.featureLabel(b.feature)
    },
    bucketIsEst(b) { return !b.total && b.estimated_total > 0 },
    bucketTotalText(b) {
      if (b.total > 0) return this.fmtNum(b.total) + ' tokens'
      if (b.estimated_total > 0) return '估算 ' + this.fmtNum(b.estimated_total)
      return '无数值'
    },
    barWidth(b) {
      const v = Math.max(b.total || 0, b.estimated_total || 0)
      return Math.max(4, Math.round((v / this.maxBar) * 100)) + '%'
    },
    bucketSub(b) {
      let t = '请求 ' + b.requests + '（实际 ' + b.actual_requests + ' / 估算 ' + b.estimated_requests + ' / 未知 ' + b.unknown_requests + '）'
      if (b.actual_requests > 0) t += ' · 入 ' + this.fmtNum(b.prompt) + ' 出 ' + this.fmtNum(b.completion)
      if (b.cached_read || b.cached_write) t += ' · 缓存命中 ' + this.fmtNum(b.cached_read) + (b.cached_write ? ' / 写入 ' + this.fmtNum(b.cached_write) : '')
      if (b.reasoning) t += ' · 推理 ' + this.fmtNum(b.reasoning)
      return t
    },
    async openDetail(b) {
      let q = '/api/usage/records?range=' + this.range + '&limit=60'
      let title = ''
      if (this.dim === 'source') {
        q += '&source=' + encodeURIComponent(b.source_id || '') + '&base_url=' + encodeURIComponent(b.base_url || '')
        title = b.source_name || b.source_id || '来源明细'
      } else if (this.dim === 'model') {
        q += '&model=' + encodeURIComponent(b.model_id || '')
        title = b.model_name || b.model_id || '模型明细'
      } else {
        q += '&feature=' + encodeURIComponent(b.feature || '')
        title = this.featureLabel(b.feature)
      }
      try {
        const res = await get(q)
        this.detail = {
          title: title, range: this.range, items: res.items || [],
          note: this.range === 'all' ? '全部范围仅列出最近 30 天内尚未聚合的逐条明细；更早记录已并入每日统计。' : '仅展示最近范围内最新 60 条请求明细。'
        }
      } catch (e) {
        this.detail = { title: title, range: this.range, items: [], note: '读取明细失败：' + errMessage(e) }
      }
    },
    recTokens(r) {
      if (r.usage_status === 'actual' || r.usage_status === 'partial') return this.fmtNum(r.prompt) + ' → ' + this.fmtNum(r.completion) + ' = ' + this.fmtNum(r.total)
      if (r.usage_status === 'estimated') return '估算 ' + this.fmtNum(r.prompt) + ' → ' + this.fmtNum(r.completion) + ' = ' + this.fmtNum(r.total)
      return '用量未知'
    },
    recSub(r) {
      const model = r.model_name || r.model_id || '-'
      let t = model + ' · ' + this.featureLabel(r.feature) + ' · 第' + (r.attempt || 1) + '次请求'
      if (r.status && r.status !== 'ok') t += ' · 状态 ' + r.status
      if (r.images) t += ' · 含图 ' + r.images + ' 张'
      if (r.cached_read || r.reasoning) t += ' · 缓存 ' + this.fmtNum(r.cached_read) + ' 推理 ' + this.fmtNum(r.reasoning)
      if (r.estimate_method) t += ' · 估算为字符启发式，仅供参考'
      if (r.error) t += ' · ' + String(r.error).slice(0, 60)
      return t
    },
    async doReset() {
      try {
        await post('/api/usage/reset', { confirm: true })
        this.resetConfirm = false
        this.detail = null
        await this.reload()
      } catch (e) {
        this.resetConfirm = false
        this.error = '重置失败：' + errMessage(e)
      }
    }
  }
}
</script>

<style scoped>
.uv { flex: 1; flex-direction: column; padding: 3px 10px 4px 10px; }
.uv-top { height: 43px; flex-direction: row; align-items: center; background-color: #142220; border-radius: 8px; padding-left: 4px; padding-right: 4px; }
.uv-stat { flex: 1; flex-direction: column; align-items: center; justify-content: center; }
.uv-stat-num { color: #b9f4e4; font-size: 16px; font-weight: bold; line-height: 20px; }
.uv-stat-lab { color: #87a39b; font-size: 9.5px; line-height: 12px; }
.uv-controls { min-height: 28px; flex-direction: row; flex-wrap: wrap; align-items: center; margin-top: 3px; }
.uv-chips { flex-direction: row; align-items: center; margin-right: 5px; }
.uv-dim-chips { flex: 1; }
.uv-chip { padding-left: 7px; padding-right: 7px; height: 22px; border-radius: 6px; background-color: #1b2b28; margin-right: 4px; align-items: center; justify-content: center; }
.uv-chip-on { background-color: #2a7d6e; }
.uv-dim-chip { background-color: #1a2528; }
.uv-chip-dim-on { background-color: #4b6b8f; }
.uv-chip-t { color: #e1efeb; font-size: 11px; line-height: 22px; }
.uv-btn { height: 24px; padding-left: 8px; padding-right: 8px; border-radius: 6px; align-items: center; justify-content: center; margin-left: 4px; }
.uv-btn-ghost { background-color: #223532; }
.uv-btn-danger { background-color: #5b2d28; }
.uv-btn-t { color: #e6f0ed; font-size: 11px; line-height: 24px; }
.uv-note-line { height: 15px; }
.uv-note { color: #91a9a2; font-size: 10px; line-height: 15px; }
.uv-trend { height: 36px; flex-direction: row; align-items: flex-end; margin-top: 1px; border-bottom-width: 1px; border-bottom-color: #263a3c; padding-bottom: 1px; }
.uv-trend-label { color: #7f9a93; font-size: 10px; width: 26px; line-height: 36px; }
.uv-trend-bars { height: 32px; flex-direction: row; align-items: flex-end; flex: 1; }
.uv-trend-col { width: 10px; margin-right: 4px; align-items: center; justify-content: flex-end; height: 30px; }
.uv-trend-bar { width: 7px; background-color: #3c9c8a; border-top-left-radius: 2px; border-top-right-radius: 2px; }
.uv-trend-est { background-color: #9a7b48; }
.uv-trend-hint { color: #708881; font-size: 9px; line-height: 20px; }
.uv-scroll { flex: 1; margin-top: 3px; }
.uv-bucket { background-color: #152321; border-radius: 7px; padding: 4px 8px 4px 8px; margin-bottom: 4px; }
.uv-bucket-head { direction: row; flex-direction: row; align-items: center; justify-content: space-between; }
.uv-bucket-name { color: #e3f0ec; font-size: 12px; font-weight: bold; flex: 1; }
.uv-bucket-total { color: #b9f4e4; font-size: 12px; }
.uv-bucket-bar-bg { height: 4px; background-color: #223432; border-radius: 2px; margin-top: 3px; margin-bottom: 3px; }
.uv-bucket-bar { height: 4px; background-color: #3aa18d; border-radius: 2px; }
.uv-bucket-bar-est { background-color: #b98a4f; }
.uv-bucket-sub { flex-direction: row; align-items: center; justify-content: space-between; }
.uv-bucket-sub-t { color: #86a098; font-size: 9.8px; flex: 1; line-height: 13px; }
.uv-bucket-more { color: #6fb8aa; font-size: 9.8px; margin-left: 6px; }
.uv-empty { padding: 14px 10px; align-items: center; }
.uv-empty-t { color: #c8dcd6; font-size: 13px; line-height: 19px; }
.uv-empty-s { color: #819a93; font-size: 11px; line-height: 16px; margin-top: 4px; }
.uv-muted { color: #7f9891; font-size: 11px; }
.uv-confirm { flex: 1; padding: 8px 12px; background-color: #172522; border-radius: 9px; justify-content: center; }
.uv-confirm-title { color: #ffd0b0; font-size: 16px; font-weight: bold; }
.uv-confirm-text { color: #cbded8; font-size: 12.5px; line-height: 18px; margin-top: 6px; }
.uv-confirm-row { flex-direction: row; justify-content: flex-end; margin-top: 8px; }
.uv-detail-head { flex-direction: row; align-items: center; height: 30px; }
.uv-detailback { width: 86px; height: 24px; border-radius: 6px; background-color: #223532; align-items: center; justify-content: center; margin-left: 0; }
.uv-confirm-cancel { width: 92px; height: 24px; border-radius: 6px; background-color: #223532; align-items: center; justify-content: center; margin-left: 6px; }
.uv-confirm-ok { width: 92px; height: 24px; border-radius: 6px; background-color: #5b2d28; align-items: center; justify-content: center; margin-left: 6px; }
.uv-detail-title { color: #e8f5f1; font-size: 13px; font-weight: bold; margin-left: 8px; flex: 1; }
.uv-detail-sub { color: #86a198; font-size: 10px; }
.uv-detail-note { color: #8da69f; font-size: 10px; line-height: 14px; margin-bottom: 3px; }
.uv-rec { background-color: #152321; border-radius: 6px; padding: 4px 7px; margin-bottom: 4px; }
.uv-rec-line { flex-direction: row; align-items: center; }
.uv-rec-time { color: #8fa9a1; font-size: 10px; width: 66px; }
.uv-tag { font-size: 9px; padding-left: 4px; padding-right: 4px; border-radius: 3px; margin-right: 5px; height: 15px; line-height: 15px; }
.uv-tag-actual { background-color: #1f5145; color: #b9f4e4; }
.uv-tag-partial { background-color: #4b5a2a; color: #e9f3b0; }
.uv-tag-estimated { background-color: #5a4524; color: #ffdca8; }
.uv-tag-unknown { background-color: #4b2b2b; color: #ffc4b8; }
.uv-tag-pending { background-color: #3c4450; color: #ccd6e2; }
.uv-rec-model { color: #cfe3dd; font-size: 10px; flex: 1; }
.uv-rec-feat { color: #83a39b; font-size: 9.5px; margin-right: 6px; }
.uv-rec-tokens { color: #b9f4e4; font-size: 10px; }
.uv-rec-sub { color: #7f9891; font-size: 9.2px; line-height: 13px; margin-top: 1px; }
</style>
