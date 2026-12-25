<template>
  <div class="mv">
    <div v-if="error" class="mv-error" :style="th('mvErrorBox')">
      <text class="mv-error-t" :style="th('mvErrorTitle')">暂时读不到模型列表</text>
      <text class="mv-error-b" :style="th('mvErrorText')">{{ error }}</text>
    </div>
    <template v-else>
      <div class="mv-channel" :style="th('mvChannel')">
        <div class="mv-arrow" :style="th('mvArrow')" @click="prevProvider"><text class="mv-arrow-t" :style="th('mvArrowText')">‹</text></div>
        <div class="mv-channel-info">
          <div class="mv-channel-line">
            <text class="mv-channel-name" :style="th('mvChannelName')">{{ currentProvider.name }}</text>
            <text class="mv-channel-count" :style="th('mvChannelCount')">{{ providerIndex + 1 }}/{{ providers.length }}</text>
            <div :class="['mv-badge', currentProvider.available ? 'mv-badge-ok' : 'mv-badge-off']" :style="th(currentProvider.available ? 'mvBadgeOk' : 'mvBadgeOff')">
              <text class="mv-badge-t" :style="th(currentProvider.available ? 'mvBadgeTextOk' : 'mvBadgeTextOff')">{{ providerBadge() }}</text>
            </div>
          </div>
          <text class="mv-channel-sub" :style="th('mvChannelSub')">{{ tip || '点选模型，下一次答疑生效' }}</text>
        </div>
        <div class="mv-arrow" :style="th('mvArrow')" @click="nextProvider"><text class="mv-arrow-t" :style="th('mvArrowText')">›</text></div>
      </div>

      <div class="mv-pane">
        <scroller class="mv-models-scroll" scroll-direction="vertical" show-scrollbar="false">
          <div class="mv-columns">
            <div v-for="(col, ci) in modelColumns" :key="ci" class="mv-col">
              <div v-for="m in col" :key="m.id" :class="modelClass(m)" :style="modelStyle(m)" @click="pick(m)">
                <div class="mv-model-main">
                  <text :class="['mv-model-name', nameClass(m)]" :style="nameStyle(m)">{{ m.name }}</text>
                  <text v-if="m.id !== m.name" :class="['mv-model-id', idClass(m)]" :style="idStyle(m)">{{ modelIdText(m) }}</text>
                </div>
                <text :class="['mv-model-mark', markClass(m)]" :style="markStyle(m)">{{ modelMark(m) }}</text>
              </div>
            </div>
          </div>
        </scroller>
        <div v-if="supportsEffort" class="mv-effort">
          <text class="mv-effort-label" :style="th('mvEffortLabel')">思考强度</text>
          <div class="mv-effort-opts">
            <div v-for="opt in effortOptions" :key="opt.value" :class="effortClass(opt.value)" :style="effortStyle(opt.value)" @click="pickEffort(opt)">
              <text :class="effortTextClass(opt.value)" :style="effortTextStyle(opt.value)">{{ opt.label }}</text>
            </div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<script>
import fs from 'fs'
import { palette, themeStyle } from '../utils/theme.js'
const DIR = '/userdisk/p5lab/ai-bridge'
const CATALOG = DIR + '/models.json'
const SELECTED = DIR + '/selected.json'
const EFFORT = DIR + '/effort.json'
const EFFORTS = [
  { value: 'auto', label: '自动' },
  { value: 'none', label: '关闭' },
  { value: 'low', label: '低' },
  { value: 'medium', label: '中' },
  { value: 'high', label: '高' },
  { value: 'xhigh', label: '超高' },
  { value: 'max', label: '极限' }
]
export default {
  name: 'ModelsView',
  props: { theme: { type: String, default: 'green' } },
  data() {
    return { providers: [], providerIndex: 0, active: '', effort: 'auto', efforts: EFFORTS, tip: '', error: '' }
  },
  computed: {
    pal() { return palette(this.theme) },
    currentProvider() {
      if (!this.providers.length) return { id: '', name: '', available: false, models: [] }
      return this.providers[this.providerIndex] || this.providers[0]
    },
    isOriginal() { return this.currentProvider.id === 'original' },
    effortModel() {
      const p = this.currentProvider
      const activePid = String(this.active || '').split('/')[0]
      const activeMid = String(this.active || '').split('/').slice(1).join('/')
      if (activePid === p.id) {
        const selected = (p.models || []).find(m => m.id === activeMid)
        if (selected) return selected
      }
      return (p.models || [])[0] || null
    },
    effortOptions() {
      const model = this.effortModel
      const allowed = model && model.efforts ? model.efforts : []
      if (!allowed.length) return []
      return this.efforts.filter(o => o.value === 'auto' || allowed.indexOf(o.value) >= 0)
    },
    supportsEffort() { return this.effortOptions.length > 1 },
    modelColumns() {
      const ms = (this.currentProvider.models || [])
      const cols = [[], []]
      ms.forEach((m, i) => cols[i % 2].push(m))
      return cols
    }
  },
  async mounted() { await this.reload() },
  methods: {
    th(key) { return themeStyle(this.pal, key) },
    modelStyle(m) {
      if (this.isActive(m)) return this.th('mvModelActive')
      if (!this.isAvailable(m)) return this.th('mvModelOff')
      return this.th('mvModel')
    },
    nameStyle(m) { return this.th(this.isActive(m) ? 'mvNameActive' : (this.isAvailable(m) ? 'mvName' : 'mvNameOff')) },
    idStyle(m) { return this.th(this.isActive(m) ? 'mvIdActive' : 'mvId') },
    markStyle(m) { return this.th(this.isActive(m) ? 'mvMarkActive' : (this.isAvailable(m) ? 'mvMark' : 'mvMarkOff')) },
    effortStyle(value) { return this.th(value === this.effort ? 'mvEffortActive' : 'mvEffortChip') },
    effortTextStyle(value) { return this.th(value === this.effort ? 'mvEffortTextActive' : 'mvEffortText') },
    async reload() {
      try {
        const catalog = JSON.parse(await fs.readFile(CATALOG))
        const providers = catalog.providers || []
        let active = catalog.active || ''
        if (await fs.exists(SELECTED)) {
          try { const saved = JSON.parse(await fs.readFile(SELECTED)); if (saved && saved.id) active = saved.id } catch (e) {}
        }
        let level = 'auto'
        if (await fs.exists(EFFORT)) {
          try { const savedEffort = JSON.parse(await fs.readFile(EFFORT)); if (savedEffort && typeof savedEffort.level === 'string') level = savedEffort.level } catch (e) {}
        }
        this.providers = providers
        this.active = active
        const pid = String(active).split('/')[0]
        const idx = providers.findIndex(p => p.id === pid)
        this.providerIndex = idx >= 0 ? idx : 0
        const allowed = (this.effortOptions || []).map(o => o.value)
        this.effort = allowed.indexOf(level) >= 0 ? level : 'auto'
        this.error = ''
        if (!this.tip) this.tip = this.tipForCurrent()
      } catch (e) {
        this.error = '请确认本机桥接服务已启动（' + (e && e.message ? e.message : e) + '）'
      }
    },
    prevProvider() {
      if (!this.providers.length) return
      this.providerIndex = (this.providerIndex + this.providers.length - 1) % this.providers.length
      this.tip = this.tipForCurrent()
    },
    nextProvider() {
      if (!this.providers.length) return
      this.providerIndex = (this.providerIndex + 1) % this.providers.length
      this.tip = this.tipForCurrent()
    },
    tipForCurrent() {
      const p = this.currentProvider
      if (p && p.id === 'original') return '原版 AI 仅支持扫题入口，文字答疑请选第三方模型'
      if (p && p.available && this.supportsEffort) return '点选模型或调节思考强度，下一次答疑生效'
      return p && p.available ? '点选模型即可立即生效，无需重启' : '请先在桥接配置中填写此渠道的 API Key'
    },
    providerBadge() {
      if (this.isOriginal) return '原版通道'
      return this.currentProvider.available ? 'Key 已配置' : 'Key 未配置'
    },
    modelIdText(m) { return this.isOriginal ? '有道云端 · 原版额度' : m.id },
    isActive(m) { return this.currentProvider.id + '/' + m.id === this.active },
    isAvailable() { return !!this.currentProvider.available },
    modelClass(m) {
      const classes = ['mv-model']
      if (this.isActive(m)) classes.push('mv-model-active')
      if (!this.isAvailable(m)) classes.push('mv-model-off')
      return classes.join(' ')
    },
    nameClass(m) { return this.isActive(m) ? 'mv-name-active' : (this.isAvailable(m) ? '' : 'mv-name-off') },
    idClass(m) { return this.isActive(m) ? 'mv-id-active' : '' },
    markClass(m) { return this.isActive(m) ? 'mv-mark-active' : (this.isAvailable(m) ? 'mv-mark' : 'mv-mark-off') },
    modelMark(m) { if (!this.isAvailable(m)) return '未配置'; return this.isActive(m) ? '✓ 当前' : '选择' },
    effortClass(value) { return value === this.effort ? 'mv-effort-chip mv-effort-active' : 'mv-effort-chip' },
    effortTextClass(value) { return value === this.effort ? 'mv-effort-text mv-effort-text-active' : 'mv-effort-text' },
    effortLabel(value) { const found = this.efforts.find(o => o.value === value); return found ? found.label : value },
    async pick(m) {
      if (!this.isAvailable()) { this.tip = '该渠道未配置 API Key，请先填写配置并重启桥接'; return }
      const id = this.currentProvider.id + '/' + m.id
      try {
        await fs.writeFile(SELECTED, JSON.stringify({ id: id }))
        this.active = id
        let resetNote = ''
        const allowed = m.efforts || []
        if (this.effort !== 'auto' && allowed.indexOf(this.effort) < 0) {
          this.effort = 'auto'
          await fs.writeFile(EFFORT, JSON.stringify({ level: 'auto' }))
          resetNote = '（新模型不支持原思考强度，已恢复自动）'
        }
        this.tip = '已切换为 ' + this.currentProvider.name + ' · ' + m.name + '，下一次答疑生效' + resetNote
      } catch (e) { this.tip = '保存失败：' + (e && e.message ? e.message : e) }
    },
    async pickEffort(opt) {
      if (!opt) return
      try {
        await fs.writeFile(EFFORT, JSON.stringify({ level: opt.value }))
        this.effort = opt.value
        this.tip = '思考强度已设为「' + this.effortLabel(opt.value) + '」，下一次答疑生效'
      } catch (e) { this.tip = '思考强度保存失败：' + (e && e.message ? e.message : e) }
    }
  }
}
</script>

<style scoped>
.mv { flex: 1; flex-direction: column; padding: 3px 10px 3px 10px; }
.mv-error { flex: 1; padding: 12px; border-radius: 10px; background-color: #1a2722; }
.mv-error-t { color: #ffb38a; font-size: 15px; font-weight: bold; }
.mv-error-b { color: #c4d2ca; font-size: 12px; margin-top: 4px; }
.mv-channel { height: 36px; flex-direction: row; align-items: center; background-color: #172522; border-radius: 9px; padding-left: 4px; padding-right: 4px; }
.mv-arrow { width: 34px; height: 34px; align-items: center; justify-content: center; border-radius: 7px; background-color: #24332c; }
.mv-arrow-t { color: #e7f2ee; font-size: 22px; line-height: 24px; }
.mv-channel-info { flex: 1; flex-direction: column; margin-left: 8px; margin-right: 8px; }
.mv-channel-line { flex-direction: row; align-items: center; }
.mv-channel-name { color: #f2faf7; font-size: 14px; font-weight: bold; }
.mv-channel-count { color: #8ca49c; font-size: 11px; margin-left: 8px; }
.mv-badge { margin-left: 8px; padding-left: 6px; padding-right: 6px; border-radius: 4px; height: 16px; align-items: center; justify-content: center; }
.mv-badge-ok { background-color: #1f4d43; }
.mv-badge-off { background-color: #5a2a24; }
.mv-badge-t { color: #cfeee6; font-size: 10px; line-height: 13px; }
.mv-channel-sub { color: #9cb6ad; font-size: 10.5px; line-height: 14px; margin-top: 1px; }
.mv-pane { flex: 1; flex-direction: column; margin-top: 4px; }
.mv-models-scroll { flex: 1; }
.mv-columns { flex-direction: row; align-items: flex-start; }
.mv-col { flex: 1; flex-direction: column; margin-right: 6px; }
.mv-col:last-child { margin-right: 0; }
.mv-model { height: 33px; flex-direction: row; align-items: center; justify-content: space-between; background-color: #15211e; border-radius: 8px; padding-left: 9px; padding-right: 8px; margin-bottom: 5px; border-width: 1px; border-color: #15211e; }
.mv-model-active { background-color: #1c3a33; border-color: #3b9a88; }
.mv-model-off { opacity: 0.45; }
.mv-model-main { flex: 1; flex-direction: column; justify-content: center; }
.mv-model-name { color: #dcebe5; font-size: 12.5px; line-height: 16px; }
.mv-name-active { color: #b9f4e4; font-weight: bold; }
.mv-name-off { color: #93a39d; }
.mv-model-id { color: #6f8a81; font-size: 9px; line-height: 11px; }
.mv-id-active { color: #7fc5b5; }
.mv-model-mark { color: #93b3a9; font-size: 10.5px; margin-left: 4px; }
.mv-mark-active { color: #72e0c5; font-weight: bold; }
.mv-mark-off { color: #d08b77; }
.mv-effort { height: 28px; flex-direction: row; align-items: center; margin-top: 2px; }
.mv-effort-label { color: #94aea6; font-size: 11px; margin-right: 6px; }
.mv-effort-opts { flex: 1; flex-direction: row; align-items: center; flex-wrap: wrap; }
.mv-effort-chip { padding-left: 8px; padding-right: 8px; height: 23px; border-radius: 6px; background-color: #1d2b28; margin-right: 4px; align-items: center; justify-content: center; }
.mv-effort-active { background-color: #d79a45; }
.mv-effort-text { color: #bcd0ca; font-size: 11px; line-height: 23px; }
.mv-effort-text-active { color: #1c1307; font-weight: bold; }
</style>
