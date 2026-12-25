<template>
  <div class="sv">
    <div v-if="confirm" class="sv-confirm" :style="th('svConfirm')">
      <text class="sv-confirm-title" :style="th('svConfirmTitle')">{{ confirmTitle }}</text>
      <text class="sv-confirm-text" :style="th('svConfirmText')">{{ confirmText }}</text>
      <div class="sv-confirm-row">
        <div class="sv-btn sv-btn-ghost" :style="th('svBtnGhost')" @click="confirm = null"><text class="sv-btn-t" :style="th('svBtnGhostText')">取消</text></div>
        <div class="sv-btn sv-btn-danger" :style="th('svBtnDanger')" @click="doConfirm"><text class="sv-btn-t" :style="th('svBtnDangerText')">确认执行</text></div>
      </div>
    </div>

    <template v-else-if="promptOpen">
      <div class="sv-head">
        <div class="sv-btn sv-btn-ghost" :style="th('svBtnGhost')" @click="promptOpen = null"><text class="sv-btn-t" :style="th('svBtnGhostText')">‹ 返回设置</text></div>
        <text class="sv-head-title" :style="th('svHeadTitle')">{{ promptOpen.title }}</text>
        <text :class="['sv-badge', promptOpen.enabled ? 'sv-badge-on' : 'sv-badge-off']" :style="th(promptOpen.enabled ? 'svBadgeOn' : 'svBadgeOff')">{{ promptOpen.enabled ? '已启用' : '已停用' }}</text>
      </div>
      <text class="sv-prompt-cat" :style="th('svPromptCat')">{{ promptOpen.category }} · {{ promptOpen.customized ? '已自定义' : '默认内容' }} · 仅在选择对应任务/学科时注入</text>
      <scroller class="sv-scroll sv-prompt-scroll" :style="th('svPromptScroll')" scroll-direction="vertical" show-scrollbar="false">
        <text v-for="(ln, li) in promptLines" :key="li" class="sv-prompt-line" :style="th('svPromptLine')">{{ ln || ' ' }}</text>
      </scroller>
      <div class="sv-actions">
        <div class="sv-btn sv-btn-main" :style="th('svBtnMain')" @click="editPrompt"><text class="sv-btn-t" :style="th('svBtnMainText')">编辑</text></div>
        <div class="sv-btn sv-btn-ghost" :style="th('svBtnGhost')" @click="togglePrompt"><text class="sv-btn-t" :style="th('svBtnGhostText')">{{ promptOpen.enabled ? '停用' : '启用' }}</text></div>
        <div class="sv-btn sv-btn-ghost" :style="th('svBtnGhost')" @click="resetPrompt"><text class="sv-btn-t" :style="th('svBtnGhostText')">恢复默认</text></div>
      </div>
    </template>

    <template v-else>
      <scroller class="sv-scroll" scroll-direction="vertical" show-scrollbar="false">
        <div v-if="error" class="sv-card" :style="th('svCard')"><text class="sv-error" :style="th('svError')">{{ error }}</text></div>
        <div class="sv-card" :style="th('svCard')">
          <div class="sv-row">
            <div class="sv-row-main">
              <text class="sv-row-title" :style="th('svTitle')">界面缩放</text>
              <text class="sv-row-sub" :style="th('svSub')">默认 150%，范围 100%–180%，调整立即生效</text>
            </div>
            <div class="sv-step" :style="th('svStep')" @click="changeZoom(-0.1)"><text class="sv-step-t" :style="th('svStepText')">−</text></div>
            <text class="sv-limit" :style="th('svLimit')">{{ zoomPct }}</text>
            <div class="sv-step" :style="th('svStep')" @click="changeZoom(0.1)"><text class="sv-step-t" :style="th('svStepText')">+</text></div>
          </div>
        </div>
        <div class="sv-card" :style="th('svCard')">
          <div class="sv-row">
            <div class="sv-row-main">
              <text class="sv-row-title" :style="th('svTitle')">界面主题</text>
              <text class="sv-row-sub" :style="th('svSub')">白配色 / 黑配色 / 墨绿配色 / 浅蓝配色，点选立即生效</text>
            </div>
          </div>
          <div class="sv-themes">
            <div v-for="t in themeList" :key="t.key" :class="['sv-theme', theme === t.key ? 'sv-theme-on' : '']" :style="th(theme === t.key ? 'svThemeOn' : 'svTheme')" @click="pickTheme(t.key)">
              <div class="sv-theme-dot" :style="{ 'background-color': t.bg, 'border-color': t.ink }"></div>
              <text class="sv-theme-t" :style="th(theme === t.key ? 'svThemeOnText' : 'svThemeText')">{{ t.label }}</text>
            </div>
          </div>
        </div>
        <div class="sv-card" :style="th('svCard')">
          <div class="sv-row">
            <div class="sv-row-main">
              <text class="sv-row-title" :style="th('svTitle')">答疑记录保留条数</text>
              <text class="sv-row-sub" :style="th('svSub')">最多保留最近 {{ limit }} 条 · 当前共 {{ historyCount }} 条（上限 {{ maxLimit }}，点数字可直接输入）</text>
            </div>
            <div class="sv-step" :style="th('svStep')" @click="adjustLimit(-1)"><text class="sv-step-t" :style="th('svStepText')">−</text></div>
            <text class="sv-limit" :style="th('svLimit')" @click="editLimit">{{ limit }}</text>
            <div class="sv-step" :style="th('svStep')" @click="adjustLimit(1)"><text class="sv-step-t" :style="th('svStepText')">+</text></div>
          </div>
        </div>
        <div class="sv-card" :style="th('svCard')">
          <div class="sv-row" @click="editRequirements">
            <div class="sv-row-main">
              <text class="sv-row-title" :style="th('svTitle')">用户长期要求</text>
              <text class="sv-row-sub" :style="th('svSub')">{{ reqPreview }}</text>
            </div>
            <text class="sv-arrow" :style="th('svArrow')">编辑 ›</text>
          </div>
          <text class="sv-hint" :style="th('svHint')">长期要求会加入每次回答的系统提示词；当前具体要求（追问、补充说明）始终优先。</text>
        </div>
        <div class="sv-section">
          <text class="sv-section-title" :style="th('svSectionTitle')">专项提示词（{{ enabledCount }}/{{ prompts.length }} 启用）</text>
          <div class="sv-btn sv-btn-ghost sv-btn-small" :style="th('svBtnGhost')" @click="confirm = { kind: 'prompts' }"><text class="sv-btn-t sv-btn-t-sm" :style="th('svBtnGhostText')">全部恢复默认</text></div>
        </div>
        <div v-for="m in prompts" :key="m.id" class="sv-prompt-row" :style="th('svPromptRow')" @click="openPrompt(m)">
          <div class="sv-prompt-main">
            <text class="sv-prompt-title" :style="th('svPromptTitle')">{{ m.title }}</text>
            <text class="sv-prompt-meta" :style="th('svPromptMeta')">{{ m.category }}{{ m.customized ? ' · 已自定义' : '' }}</text>
          </div>
          <text :class="['sv-badge', m.enabled ? 'sv-badge-on' : 'sv-badge-off']" :style="th(m.enabled ? 'svBadgeOn' : 'svBadgeOff')">{{ m.enabled ? '启用' : '停用' }}</text>
          <text class="sv-arrow" :style="th('svArrow')">›</text>
        </div>
        <div class="sv-section">
          <text class="sv-section-title" :style="th('svSectionTitle')">数据管理（互不影响）</text>
        </div>
        <div class="sv-danger-row">
          <div class="sv-btn sv-btn-danger" :style="th('svBtnDanger')" @click="confirm = { kind: 'usage' }"><text class="sv-btn-t" :style="th('svBtnDangerText')">重置用量统计</text></div>
          <div class="sv-btn sv-btn-danger" :style="th('svBtnDanger')" @click="confirm = { kind: 'history' }"><text class="sv-btn-t" :style="th('svBtnDangerText')">清空答疑记录</text></div>
        </div>
        <text class="sv-hint" :style="th('svHint')">删除或清空答疑记录不会删除累计 Token 用量；重置用量也不会删除历史记录。两处操作都会二次确认。</text>
        <text class="sv-version" :style="th('svVersion')">{{ versionLine }}</text>
      </scroller>
    </template>
  </div>
</template>

<script>
import { get, post, errMessage } from '../utils/api.js'
import { openTextEdit } from '../utils/input.js'
import { MIN_ZOOM, MAX_ZOOM, ZOOM_STEP, THEME_LIST, palette, themeStyle } from '../utils/theme.js'

export default {
  name: 'SettingsView',
  props: { theme: { type: String, default: 'green' }, zoom: { type: Number, default: 1.5 } },
  data() {
    return {
      limit: 500, maxLimit: 500, historyCount: 0, userReq: '', prompts: [], error: '', confirm: null, promptOpen: null, saving: false, versionLine: '',
      themeList: THEME_LIST
    }
  },
  computed: {
    pal() { return palette(this.theme) },
    zoomPct() { return Math.round((Number(this.zoom) || 1.5) * 100) + '%' },
    enabledCount() { return this.prompts.filter(m => m.enabled).length },
    reqPreview() {
      const t = (this.userReq || '').trim()
      if (!t) return '未设置 · 点此填写（如：解答尽量简洁、先给结论）'
      return t.length > 64 ? t.slice(0, 64) + '…' : t
    },
    promptLines() {
      return this.promptOpen ? String(this.promptOpen.content || '').split('\n') : []
    },
    confirmTitle() {
      if (!this.confirm) return ''
      if (this.confirm.kind === 'usage') return '重置全部 Token 用量统计？'
      if (this.confirm.kind === 'history') return '清空全部答疑记录？'
      return '全部提示词恢复默认？'
    },
    confirmText() {
      if (!this.confirm) return ''
      if (this.confirm.kind === 'usage') return '将清除本应用记录的所有实际、估算与未知用量及每日聚合。答疑历史记录不受影响，且无法恢复。'
      if (this.confirm.kind === 'history') return '将删除全部答疑会话、原始扫描图片回答及多轮对话。累计 Token 用量统计不受影响，且无法恢复。'
      return '将取消所有自定义内容和启停设置，恢复内置的全局、学科、任务与作文专项提示词。'
    }
  },
  mounted() { this.load() },
  methods: {
    th(key) { return themeStyle(this.pal, key) },
    changeZoom(delta) {
      const next = Math.round(((Number(this.zoom) || 1.5) + delta) * 10) / 10
      if (next < MIN_ZOOM || next > MAX_ZOOM || next === this.zoom) return
      this.$emit('zoom-change', next)
    },
    pickTheme(key) {
      if (key === this.theme) return
      this.$emit('theme-change', key)
    },
    async load() {
      try {
        const s = await get('/api/settings')
        this.limit = s.history_limit || 500
        this.maxLimit = s.max_history_limit || 500
        this.historyCount = s.history_count || 0
        this.userReq = s.user_requirements || ''
        const p = await get('/api/prompts')
        this.prompts = p.modules || []
        this.versionLine = 'AI学习助手 2.2 · 本机桥接 v' + (s.version || '4.1') + ' · 数据仅保存在本机'
        this.error = ''
      } catch (e) { this.error = '读取设置失败：' + errMessage(e) }
    },
    async refreshPrompts() {
      const p = await get('/api/prompts')
      this.prompts = p.modules || []
      if (this.promptOpen) {
        const now = this.prompts.find(x => x.id === this.promptOpen.id)
        this.promptOpen = now || null
      }
    },
    async adjustLimit(delta) {
      const next = Math.max(1, Math.min(this.maxLimit, this.limit + delta * 10))
      await this.saveLimit(next)
    },
    editLimit() {
      openTextEdit({ text: String(this.limit), placeholder: '输入 1 到 ' + this.maxLimit + ' 之间的整数', multiLines: false, enterButtonText: '保存' }, (text, ok) => {
        if (!ok || text === null) return
        const raw = String(text).trim()
        const n = parseInt(raw, 10)
        if (!isFinite(n) || n < 1 || n > this.maxLimit || String(n) !== raw) {
          this.error = '保留条数必须是 1 到 ' + this.maxLimit + ' 之间的整数'
          return
        }
        this.saveLimit(n)
      })
    },
    async saveLimit(next) {
      if (next === this.limit || this.saving) return
      this.saving = true
      try {
        const r = await post('/api/settings', { history_limit: next })
        this.limit = r.history_limit || next
        const s = await get('/api/settings')
        this.historyCount = s.history_count || 0
        this.$emit('changed')
        this.error = ''
      } catch (e) { this.error = '保存保留条数失败：' + errMessage(e) }
      this.saving = false
    },
    editRequirements() {
      openTextEdit({ text: this.userReq || '', placeholder: '可留空；例如：解答时先给结论，再给关键步骤', multiLines: true, enterButtonText: '保存' }, async (text, ok) => {
        if (!ok || text === null) return
        try {
          const r = await post('/api/settings', { user_requirements: text })
          this.userReq = r.user_requirements || ''
          this.$emit('changed')
        } catch (e) { this.error = '保存长期要求失败：' + errMessage(e) }
      })
    },
    openPrompt(m) { this.promptOpen = m },
    togglePrompt() {
      const m = this.promptOpen
      if (!m || this.saving) return
      this.saving = true
      post('/api/prompts/update', { id: m.id, enabled: !m.enabled }).then(() => this.refreshPrompts()).catch(e => { this.error = '切换失败：' + errMessage(e) }).then(() => { this.saving = false })
    },
    editPrompt() {
      const m = this.promptOpen
      if (!m) return
      openTextEdit({ text: m.content || '', placeholder: '自定义提示词内容', multiLines: true, enterButtonText: '保存提示词' }, async (text, ok) => {
        if (!ok || text === null) return
        try {
          await post('/api/prompts/update', { id: m.id, content: text })
          await this.refreshPrompts()
          this.$emit('changed')
        } catch (e) { this.error = '保存提示词失败：' + errMessage(e) }
      })
    },
    async resetPrompt() {
      const m = this.promptOpen
      if (!m) return
      try {
        await post('/api/prompts/reset', { id: m.id })
        await this.refreshPrompts()
        this.$emit('changed')
      } catch (e) { this.error = '恢复默认失败：' + errMessage(e) }
    },
    async doConfirm() {
      const kind = this.confirm && this.confirm.kind
      this.confirm = null
      try {
        if (kind === 'usage') {
          await post('/api/usage/reset', { confirm: true })
        } else if (kind === 'history') {
          await post('/api/history/clear', { confirm: true })
        } else if (kind === 'prompts') {
          await post('/api/prompts/reset', {})
          await this.refreshPrompts()
        }
        this.$emit('changed')
        await this.load()
      } catch (e) { this.error = '操作失败：' + errMessage(e) }
    }
  }
}
</script>

<style scoped>
.sv { flex: 1; flex-direction: column; padding: 3px 10px 3px 10px; }
.sv-scroll { flex: 1; }
.sv-card { background-color: #152321; border-radius: 7px; padding: 5px 9px; margin-bottom: 4px; }
.sv-row { flex-direction: row; align-items: center; }
.sv-row-main { flex: 1; flex-direction: column; }
.sv-row-title { color: #e3f0ec; font-size: 12.5px; font-weight: bold; line-height: 17px; }
.sv-row-sub { color: #8ba79f; font-size: 10px; line-height: 14px; margin-top: 1px; }
.sv-hint { color: #758f88; font-size: 9.5px; line-height: 13px; margin-top: 3px; }
.sv-step { width: 24px; height: 24px; border-radius: 6px; background-color: #273d38; align-items: center; justify-content: center; }
.sv-step-t { color: #e8f6f2; font-size: 17px; line-height: 22px; font-weight: bold; }
.sv-limit { color: #ffe2b0; font-size: 15px; font-weight: bold; width: 46px; text-align: center; }
.sv-arrow { color: #6fb8aa; font-size: 11px; margin-left: 6px; }
.sv-section { flex-direction: row; align-items: center; justify-content: space-between; margin-top: 3px; margin-bottom: 3px; }
.sv-section-title { color: #9cbdb4; font-size: 10.5px; font-weight: bold; }
.sv-prompt-row { flex-direction: row; align-items: center; height: 29px; padding-left: 8px; padding-right: 8px; background-color: #172724; border-radius: 6px; margin-bottom: 3px; }
.sv-prompt-main { flex: 1; flex-direction: column; }
.sv-prompt-title { color: #dcece7; font-size: 12px; line-height: 15px; }
.sv-prompt-meta { color: #78938b; font-size: 9px; line-height: 11px; }
.sv-badge { padding-left: 6px; padding-right: 6px; height: 16px; border-radius: 4px; font-size: 9.5px; line-height: 16px; margin-left: 5px; }
.sv-badge-on { background-color: #1e4b40; color: #a9eedc; }
.sv-badge-off { background-color: #4b2a26; color: #ffc3b5; }
.sv-danger-row { flex-direction: row; margin-bottom: 3px; }
.sv-btn { height: 25px; padding-left: 10px; padding-right: 10px; border-radius: 6px; align-items: center; justify-content: center; margin-right: 6px; }
.sv-btn-small { height: 21px; padding-left: 7px; padding-right: 7px; }
.sv-btn-t-sm { font-size: 10px; line-height: 21px; }
.sv-btn-main { background-color: #2b7e6f; }
.sv-btn-ghost { background-color: #233833; }
.sv-btn-danger { background-color: #5b2d28; }
.sv-btn-t { color: #e6f2ee; font-size: 11.5px; line-height: 25px; }
.sv-version { color: #627c75; font-size: 9px; line-height: 15px; margin-top: 3px; margin-bottom: 2px; }
.sv-head { height: 28px; flex-direction: row; align-items: center; margin-bottom: 2px; }
.sv-head-title { color: #eaf7f3; font-size: 13px; font-weight: bold; flex: 1; margin-left: 7px; }
.sv-prompt-cat { color: #7f9b93; font-size: 9.5px; line-height: 13px; margin-bottom: 3px; }
.sv-prompt-scroll { flex: 1; background-color: #13201e; border-radius: 6px; padding: 5px 7px; margin-bottom: 4px; }
.sv-prompt-line { color: #d4e4df; font-size: 11px; line-height: 16px; }
.sv-actions { height: 28px; flex-direction: row; align-items: center; }
.sv-error { color: #ffb7a5; font-size: 11px; line-height: 16px; }
.sv-confirm { flex: 1; padding: 8px 12px; background-color: #172522; border-radius: 9px; justify-content: center; }
.sv-confirm-title { color: #ffd0b0; font-size: 16px; font-weight: bold; }
.sv-confirm-text { color: #cbded8; font-size: 12.5px; line-height: 18px; margin-top: 6px; }
.sv-confirm-row { flex-direction: row; justify-content: flex-end; margin-top: 8px; }
.sv-themes { flex-direction: row; flex-wrap: wrap; margin-top: 5px; }
.sv-theme { height: 28px; padding-left: 6px; padding-right: 9px; border-radius: 7px; border-width: 1px; border-color: #2b4a44; margin-right: 6px; margin-bottom: 2px; flex-direction: row; align-items: center; background-color: #172724; }
.sv-theme-on { border-color: #2c8a78; }
.sv-theme-dot { width: 14px; height: 14px; border-radius: 7px; border-width: 1px; border-color: #e6f4f0; margin-right: 5px; }
.sv-theme-t { color: #e3f0ec; font-size: 11px; line-height: 16px; }
</style>
