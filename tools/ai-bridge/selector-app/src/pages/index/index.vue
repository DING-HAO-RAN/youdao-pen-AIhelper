<template>
  <div class="viewport" :style="viewportStyle">
    <div class="page" :style="rootStyle">
    <div class="side" :style="th('side')">
      <div class="brand">
        <text class="brand-title" :style="th('brandTitle')">AI学习助手</text>
        <text class="brand-sub" :style="th('brandSub')">词典笔 P5 · 本地版</text>
      </div>
      <div v-for="item in tabs" :key="item.key" :class="['nav', activeNav === item.key ? 'nav-on' : '']" :style="th(activeNav === item.key ? 'navOn' : 'navPlain')" @click="goTab(item.key)">
        <div :class="['nav-ic', activeNav === item.key ? 'nav-ic-on' : '']" :style="th(activeNav === item.key ? 'navIconOn' : 'navIcon')"><text class="nav-ic-t" :style="th(activeNav === item.key ? 'navIconTextOn' : 'navIconText')">{{ item.icon }}</text></div>
        <text :class="['nav-label', activeNav === item.key ? 'nav-label-on' : '']" :style="th(activeNav === item.key ? 'navLabelOn' : 'navLabel')">{{ item.label }}</text>
        <div v-if="item.key === 'history' && hTotal > 0" class="nav-badge" :style="th('navBadge')"><text class="nav-badge-t" :style="th('navBadgeText')">{{ hTotal > 99 ? '99+' : hTotal }}</text></div>
      </div>
      <div class="side-foot"><text class="side-foot-t" :style="th('sideFoot')">数据仅保存在本机</text></div>
    </div>

    <div class="main" :style="th('main')">
      <div class="topbar" :style="th('topbar')">
        <div v-if="tab === 'chat'" class="tb-back" :style="th('tbBack')" @click="leaveChat"><text class="tb-back-t" :style="th('tbBackText')">‹ 返回</text></div>
        <text class="tb-title" :style="th('tbTitle')">{{ topTitle }}</text>
        <text class="tb-sub" :style="th('tbSub')">{{ topSub }}</text>
      </div>

      <div class="view">
        <div v-if="!booted" class="boot-error">
          <text class="boot-error-title" :style="th('bootTitle')">本机桥接服务未连接</text>
          <text class="boot-error-text" :style="th('bootText')">{{ bridgeError || '正在启动本机服务…' }}</text>
          <div class="big-btn" :style="th('bigBtn')" @click="boot"><text class="big-btn-t" :style="th('bigBtnText')">重试连接</text></div>
          <text class="boot-error-hint" :style="th('bootHint')">请确认已安装新版 qt-bridge（/userdisk/p5lab/ai-bridge）。首次提问会自动拉起服务。</text>
        </div>

        <template v-else>
          <!-- 提问页 -->
          <div v-if="tab === 'ask'" class="ask-view">
            <scroller class="ask-scroll" scroll-direction="vertical" show-scrollbar="false">
            <div class="ask-inner">
            <div class="ask-label-row"><text class="ask-label" :style="th('askLabel')">输入题目、知识点或作文要求</text><text class="ask-char" :style="th('askChar')">{{ draftText.length }} 字</text></div>
            <div :class="['ask-box', draftText ? '' : 'ask-box-empty']" :style="th(draftText ? 'askBox' : 'askBoxEmpty')" @click="editDraft">
              <text v-if="draftText" class="ask-text" :style="th('askText')">{{ draftShow }}</text>
              <text v-else class="ask-placeholder" :style="th('askPlaceholder')">点这里调出系统键盘，可输入中文、英文、符号、换行和公式。例如：求函数 f(x)=x²−3x 的单调区间。</text>
            </div>
            <div class="ask-btns">
              <div class="big-btn" :style="th('bigBtn')" @click="editDraft"><text class="big-btn-t" :style="th('bigBtnText')">输入文字</text></div>
              <div class="big-btn big-btn-ghost" :style="th('bigGhost')" @click="clearDraft"><text class="big-btn-t" :style="th('bigGhostText')">清空</text></div>
              <div class="ask-spacer"></div>
              <div :class="['big-btn', 'send-btn', (!draftText.trim() || sending) ? 'btn-disabled' : '']" :style="th('sendBtn')" @click="startChat"><text class="big-btn-t send-btn-t" :style="th('sendBtnText')">{{ sending ? '发送中…' : '发送提问 ›' }}</text></div>
            </div>
            <div class="ask-label-row"><text class="ask-label" :style="th('askLabel')">回答模式（专项提示词按任务自动选择）</text></div>
            <div class="ask-chips">
              <div v-for="m in modes" :key="m.key" :class="['chip', taskMode === m.key ? 'chip-on' : '']" :style="th(taskMode === m.key ? 'chipOn' : 'chip')" @click="taskMode = m.key"><text :class="['chip-t', taskMode === m.key ? 'chip-t-on' : '']" :style="th(taskMode === m.key ? 'chipTextOn' : 'chipText')">{{ m.label }}</text></div>
            </div>
            <text class="ask-hint" :style="th('askHint')">自动识别会按题目/作文任务加载对应提示词；也可以手动锁定。图像、题干与历史留在本机，Token 用量单独统计。</text>
            </div>
            </scroller>
          </div>

          <!-- 会话页 -->
          <div v-else-if="tab === 'chat'" class="chat-view">
            <div v-if="chatLoading && !chat" class="center-tip"><text class="center-tip-t" :style="th('centerTipText')">正在读取答疑记录…</text></div>
            <template v-else-if="chat">
              <div v-if="pendingAppend" class="chat-banner" :style="th('banner')">
                <text class="chat-banner-t" :style="th('bannerText')">已准备追加扫描：请打开系统「扫题解析」扫描下一题，完成后再回到这里；答案会追加到当前会话。</text>
                <div class="chat-banner-btn" :style="th('bannerBtn')" @click="toggleAppend"><text class="chat-banner-btn-t" :style="th('bannerBtnText')">取消</text></div>
              </div>
              <scroller ref="chatScroll" class="chat-scroll" scroll-direction="vertical" show-scrollbar="false">
                <div class="chat-inner">
                  <div v-for="msg in chat.messages" :key="msg.id" :class="msg.role === 'user' ? 'msg-user' : 'msg-ai'" :style="th(msg.role === 'user' ? 'msgUser' : 'msgAi')">
                    <template v-if="msg.role === 'user'">
                      <div class="mu-head">
                        <text class="mu-label" :style="th('muLabel')">{{ userKindLabel(msg) }}</text>
                        <text v-if="msg.image_ids && msg.image_ids.length" class="mu-link" :style="th('muLink')" @click="openImages(msg)">查看扫描原图（{{ msg.image_ids.length }}）›</text>
                      </div>
                      <text v-if="msg.text" class="mu-text" :style="th('muText')">{{ msg.text }}</text>
                      <text v-else-if="msg.ocr" class="mu-text" :style="th('muText')">{{ msg.ocr }}</text>
                      <text v-if="msg.ocr && msg.text && msg.text.indexOf(msg.ocr.slice(0, 12)) < 0" class="mu-ocr" :style="th('muOcr')">OCR：{{ ocrShort(msg.ocr) }}</text>
                      <text v-if="msg.supplemental" class="mu-sup" :style="th('muSup')">补充要求：{{ msg.supplemental }}</text>
                    </template>
                    <template v-else>
                      <div v-if="shownVersion(msg)" class="ma-head">
                        <div class="ma-left">
                          <text class="ma-tag" :style="th('maTag')">{{ assistantTag(msg, shownVersion(msg)) }}</text>
                          <text class="ma-model" :style="th('maModel')">{{ shownVersion(msg).model_name || shownVersion(msg).model_id || chat.model_name || '' }}</text>
                          <text v-if="shownVersion(msg).usage_status" class="ma-usage" :style="th('maUsage')">{{ usageShort(shownVersion(msg).usage_status) }}</text>
                        </div>
                        <div v-if="msg.versions && msg.versions.length > 1" class="ver-switch" :style="th('verSwitch')">
                          <text class="ver-btn" :style="th('verBtn')" @click="rotateVersion(msg, -1)">‹</text>
                          <text class="ver-info" :style="th('verInfo')">{{ versionIndex(msg) + 1 }}/{{ msg.versions.length }}</text>
                          <text class="ver-btn" :style="th('verBtn')" @click="rotateVersion(msg, 1)">›</text>
                        </div>
                        <div class="ma-full" :style="th('maFull')" @click="openFull(msg)"><text class="ma-full-t" :style="th('maFullText')">全屏</text></div>
                      </div>
                      <template v-if="shownVersion(msg)">
                        <div v-if="isStreamingCard(msg, shownVersion(msg))" class="ma-stream">
                          <text v-if="!streamText" class="ma-thinking" :style="th('maThinking')">{{ activeJob && activeJob.status === 'queued' ? '已进入队列，正在思考…' : '正在思考，请稍候…' }}</text>
                          <text v-for="(ln, li) in streamRows" :key="li" class="ma-stream-line" :style="th('maStreamLine')">{{ ln || ' ' }}</text>
                        </div>
                        <template v-else>
                          <text v-if="!shownVersion(msg).content && (shownVersion(msg).status === 'queued' || shownVersion(msg).status === 'generating')" class="ma-thinking" :style="th('maThinking')">回答正在生成…（可点刷新恢复进度）</text>
                          <rich-block v-for="(blk, bi) in blocksFor(msg, shownVersion(msg))" :key="shownVersion(msg).id + '-' + bi" :node="blk" :theme="theme" :width="textWidth"></rich-block>
                          <div v-if="shownVersion(msg).error" class="ma-error" :style="th('maError')"><text class="ma-error-t" :style="th('maErrorText')">{{ shownVersion(msg).error }}</text></div>
                          <text v-if="warnText(shownVersion(msg))" class="ma-warn-t" :style="th('maWarnText')">{{ warnText(shownVersion(msg)) }}</text>
                        </template>
                      </template>
                    </template>
                  </div>
                  <div ref="chatBottom" class="chat-bottom-space"></div>
                </div>
              </scroller>

              <div class="chat-quick">
                <div class="quick-row">
                  <div v-for="q in quickFollows" :key="q.label" class="quick-chip" :style="th('quickChip')" @click="quickFollow(q.text)"><text class="quick-t" :style="th('quickText')">{{ q.label }}</text></div>
                </div>
              </div>
              <div class="chat-ops">
                <div class="op-btn" :style="th('opBtn')" @click="inputFollowup"><text class="op-t" :style="th('opText')">追问</text></div>
                <div class="op-btn" :style="th('opBtn')" @click="regen()"><text class="op-t" :style="th('opText')">重新生成</text></div>
                <div class="op-btn" :style="th('opBtn')" @click="regenWithInstruction"><text class="op-t" :style="th('opText')">补充重答</text></div>
                <div class="op-btn" :style="th('opBtn')" @click="toggleAppend"><text class="op-t" :style="th('opText')">{{ pendingAppend ? '取消追加' : '追加扫描' }}</text></div>
                <div v-if="isGenerating" class="op-btn op-stop" :style="th('opStop')" @click="cancelJob"><text class="op-t" :style="th('opText')">停止生成</text></div>
                <div class="op-btn op-ghost" :style="th('opGhost')" @click="refreshChat"><text class="op-t" :style="th('opText')">刷新</text></div>
              </div>
            </template>
            <div v-else class="center-tip"><text class="center-tip-t" :style="th('centerTipText')">没有打开的会话，请返回记录或重新提问。</text></div>
          </div>

          <!-- 答疑记录 -->
          <div v-else-if="tab === 'history'" class="hist-view">
            <div class="hist-bar">
              <div class="hist-search" :style="th('histSearch')" @click="searchHistory">
                <text :class="['hist-search-t', hQuery ? '' : 'hist-search-ph']" :style="th(hQuery ? 'histSearchText' : 'histSearchPh')">{{ hQuery ? '搜索：' + hQuery : '搜索标题、题目、OCR 或答案…' }}</text>
              </div>
              <div class="hist-sort" :style="th('histSort')" @click="cycleSort"><text class="hist-sort-t" :style="th('histSortText')">{{ sortLabel() }} ⇅</text></div>
              <div class="hist-clear" :style="th('histClear')" @click="askClearHistory"><text class="hist-clear-t" :style="th('histClearText')">清空</text></div>
            </div>
            <div class="hist-meta-row">
              <text class="hist-meta" :style="th('histMeta')">共 {{ hTotal }} 条 · 最多保留 {{ hLimit }} 条（可在设置调整）</text>
              <text v-if="hQuery" class="hist-meta-link" :style="th('histMetaLink')" @click="clearSearch">清除搜索</text>
              <text v-if="hLoading" class="hist-meta-link" :style="th('histMetaLink')">加载中…</text>
            </div>
            <scroller class="hist-scroll" scroll-direction="vertical" show-scrollbar="false">
              <div v-if="!hItems.length && !hLoading" class="hist-empty">
                <text class="hist-empty-t" :style="th('histEmptyTitle')">{{ hQuery ? '没有匹配的记录' : '还没有答疑记录' }}</text>
                <text class="hist-empty-s" :style="th('histEmptySub')">在本页或系统「扫题解析」中提问后，记录会自动保存在这里；删除记录不影响 Token 用量统计。</text>
              </div>
              <div v-for="it in hItems" :key="it.id" class="hist-item" :style="th('histItem')">
                <div class="hist-open" @click="openSession(it.id)">
                  <image v-if="it.thumb_image_id" class="hist-thumb" :src="imageSrc(it.id, it.thumb_image_id)" resize="cover"></image>
                  <div class="hist-main">
                    <text class="hist-title" :style="th('histTitle')">{{ it.title || '未命名答疑' }}</text>
                    <div class="hist-meta-line">
                      <text class="hist-chip" :style="th('histChip')">{{ subjectLabel(it.subject) }}</text>
                      <text :class="['hist-st', 'hist-st-' + it.status]" :style="histStatusStyle(it.status)">{{ sessionStatusLabel(it.status) }}</text>
                      <text class="hist-time" :style="th('histTime')">{{ fmtRel(it.updated_at) }} · {{ it.answer_rounds }} 轮</text>
                    </div>
                    <text class="hist-summary" :style="th('histSummary')">{{ summaryText(it) }}</text>
                  </div>
                </div>
                <div class="hist-del" :style="th('histDel')" @click="confirmDelete(it)"><text class="hist-del-t" :style="th('histDelText')">删除</text></div>
              </div>
              <div v-if="hItems.length < hTotal" class="hist-more" :style="th('histMore')" @click="loadMoreHistory"><text class="hist-more-t" :style="th('histMoreText')">加载更多（已显示 {{ hItems.length }} / {{ hTotal }}）</text></div>
              <div class="hist-bottom-space"></div>
            </scroller>
          </div>

          <!-- 用量统计 -->
          <usage-view v-else-if="tab === 'usage'" ref="usageRef" :theme="theme"></usage-view>

          <!-- 模型 -->
          <models-view v-else-if="tab === 'models'" ref="modelsRef" :theme="theme"></models-view>

          <!-- 设置 -->
          <settings-view v-else-if="tab === 'settings'" ref="settingsRef" :theme="theme" :zoom="zoom" @changed="onSettingsChanged" @theme-change="onThemeChange" @zoom-change="onZoomChange"></settings-view>
        </template>
      </div>
    </div>

    <!-- 确认弹层 -->
    <div v-if="confirm" class="modal-mask" :style="th('modalMask')">
      <div class="modal-card" :style="th('modalCard')">
        <text class="modal-title" :style="th('modalTitle')">{{ confirmTitle }}</text>
        <text class="modal-text" :style="th('modalText')">{{ confirmText }}</text>
        <div class="modal-row">
          <div class="big-btn big-btn-ghost" :style="th('bigGhost')" @click="confirm = null"><text class="big-btn-t" :style="th('bigGhostText')">取消</text></div>
          <div class="big-btn big-btn-danger" :style="th('bigDanger')" @click="runConfirm"><text class="big-btn-t" :style="th('bigDangerText')">{{ confirmBtn }}</text></div>
        </div>
      </div>
    </div>

    <!-- 扫描原图查看 -->
    <div v-if="imageView" class="img-overlay" :style="th('imgOverlay')">
      <div class="img-head">
        <div class="big-btn big-btn-ghost" :style="th('bigGhost')" @click="imageView = null"><text class="big-btn-t" :style="th('bigGhostText')">‹ 关闭</text></div>
        <text class="img-title" :style="th('imgTitle')">{{ imageView.title }}（{{ imageView.items.length }} 张）</text>
      </div>
      <scroller class="img-scroll" scroll-direction="vertical" show-scrollbar="false">
        <div v-for="(im, ii) in imageView.items" :key="im.id" class="img-block">
          <text class="img-caption" :style="th('imgCaption')">第 {{ ii + 1 }} 张 · {{ im.origin === 'append' ? '追加扫描' : '原始扫描' }}{{ im.width && im.height ? ' · ' + im.width + '×' + im.height : '' }}</text>
          <image class="img-full" :style="th('imgFull')" :src="imageSrc(imageView.sessionId, im.id)" resize="contain"></image>
          <div class="img-gap"></div>
        </div>
        <text v-if="!imageView.items.length" class="img-empty" :style="th('imgEmpty')">这条消息没有保存扫描图片（可能是纯文字提问）。</text>
      </scroller>
    </div>

    <!-- 回答全屏查看 -->
    <div v-if="fullView" class="full-overlay" :style="th('fullOverlay')">
      <div class="full-head" :style="th('fullHead')">
        <div class="full-close" :style="th('fullClose')" @click="closeFull"><text class="full-close-t" :style="th('fullCloseText')">‹ 退出全屏</text></div>
        <text class="full-title" :style="th('fullTitle')">{{ fullTitle }}</text>
        <text class="full-meta" :style="th('fullMeta')">{{ fullMeta }}</text>
      </div>
      <scroller class="full-scroll" scroll-direction="vertical" show-scrollbar="false">
        <div class="full-inner">
          <template v-if="fullStreaming">
            <text v-for="(ln, li) in streamRows" :key="li" class="full-stream-line" :style="th('maStreamLine')">{{ ln || ' ' }}</text>
          </template>
          <template v-else>
            <rich-block v-for="(blk, bi) in fullBlocks" :key="'full-' + bi" :node="blk" :theme="theme" :width="fullTextWidth"></rich-block>
          </template>
          <div class="full-bottom-space"></div>
        </div>
      </scroller>
    </div>

    <!-- 轻提示 -->
    <div v-if="toastText" class="toast" :style="th('toast')"><text class="toast-t" :style="th('toastText')">{{ toastText }}</text></div>
  </div>
  </div>
</template>

<script>
import fs from 'fs'
import UsageView from '../../components/UsageView.vue'
import ModelsView from '../../components/ModelsView.vue'
import SettingsView from '../../components/SettingsView.vue'
import RichBlock from '../../components/RichBlock.vue'
import { api, get, post, errMessage, imageSrc as buildImageSrc } from '../../utils/api.js'
import { openTextEdit } from '../../utils/input.js'
import { renderMarkdown } from '../../utils/markdown.js'
import { wrapText } from '../../utils/textwrap.js'
import { DEFAULT_THEME, DEFAULT_ZOOM, MIN_ZOOM, MAX_ZOOM, THEME_LIST, palette, themeStyle } from '../../utils/theme.js'

const UI_FILE = '/userdisk/p5lab/ai-bridge/ui.json'

export default {
  name: 'AIAssistant',
  components: { UsageView, ModelsView, SettingsView, RichBlock },
  data() {
    return {
      tab: 'ask', chatOrigin: 'ask', chat: null, chatLoading: false, activeJob: null, bridgeVersion: '',
      booted: false, bridgeError: '', sending: false,
      draftText: '', taskMode: 'auto',
      hItems: [], hTotal: 0, hQuery: '', hSort: 'updated_desc', hLoading: false, hLimit: 500, hShown: 100,
      confirm: null, imageView: null, fullView: null, toastText: '', viewVer: {},
      theme: DEFAULT_THEME, zoom: DEFAULT_ZOOM,
      modes: [
        { key: 'auto', label: '自动识别' }, { key: 'general', label: '通用答疑' }, { key: 'cn_essay_write', label: '语文作文' },
        { key: 'en_application', label: '英语应用文' }, { key: 'en_continuation', label: '英语读后续写' }, { key: 'essay_review', label: '作文批改' }
      ],
      quickFollows: [
        { label: '详细解析', text: '请把这道题的解析再详细展开，逐步说明关键推理。' },
        { label: '换一种方法', text: '请换一种思路或方法重新解答，并比较两种方法的适用条件。' },
        { label: '解释这一步', text: '请单独解释上面最关键的一步，为什么可以这样做？' },
        { label: '检查答案', text: '请检查你刚才的答案，重点核对条件、边界、符号、单位与结论。' },
        { label: '总结考点', text: '请总结这道题涉及的知识点、常见易错点和解题通法。' },
        { label: '生成变式', text: '请基于本题生成一道难度相近的变式题，先不要给答案。' }
      ],
      tabs: [
        { key: 'ask', label: '提问', icon: '问' }, { key: 'history', label: '答疑记录', icon: '记' },
        { key: 'usage', label: '用量统计', icon: '量' }, { key: 'models', label: '模型', icon: '模' },
        { key: 'settings', label: '设置', icon: '设' }
      ],
      sorts: [
        { key: 'updated_desc', label: '最近更新' }, { key: 'created_desc', label: '最新创建' },
        { key: 'updated_asc', label: '最早更新' }, { key: 'created_asc', label: '最早创建' }
      ]
    }
  },
  computed: {
    pal() { return palette(this.theme) },
    viewportStyle() { return { 'background-color': this.pal.side } },
    rootStyle() {
      const z = this.zoom || DEFAULT_ZOOM
      return {
        width: (960 / z - 4) + 'px', height: (266 / z - 4) + 'px',
        transform: 'scale(' + z + ')', 'transform-origin': '0 0',
        'background-color': this.pal.side
      }
    },
    activeNav() { return this.tab === 'chat' ? this.chatOrigin : this.tab },
    topTitle() {
      const t = { ask: '提问', chat: '答疑会话', history: '答疑记录', usage: 'Token 用量统计', models: '模型与渠道', settings: '设置' }
      return t[this.tab] || 'AI学习助手'
    },
    topSub() {
      if (this.tab === 'chat' && this.chat) return this.subjectLabel(this.chat.subject) + ' · ' + this.taskLabel(this.chat.task_type) + ' · ' + this.sessionStatusLabel(this.chat.status)
      const t = { ask: '可直接输入文字、公式与作文要求', history: '仅保存在本机，可搜索、继续追问与重新生成', usage: '实际用量与字符估算分开统计；独立于答疑历史', models: '点选渠道、模型与思考强度，下一次回答生效', settings: '提示词、长期要求、历史与用量管理' }
      return t[this.tab] || ''
    },
    draftShow() {
      const s = this.draftText
      return s.length > 110 ? '…' + s.slice(s.length - 110) : s
    },
    streamText() {
      return (this.activeJob && this.activeJob.content) || ''
    },
    streamLines() {
      return String(this.streamText || '').split('\n')
    },
    streamRows() {
      const lines = this.streamLines
      const out = []
      for (let i = 0; i < lines.length; i++) {
        const parts = wrapText(lines[i] || ' ', '', '', this.textWidth)
        for (let k = 0; k < parts.length; k++) out.push(parts[k].v)
      }
      return out
    },
    isGenerating() {
      return !!(this.activeJob && ['queued', 'streaming', 'generating', 'pending'].indexOf(this.activeJob.status) >= 0)
    },
    confirmTitle() {
      if (!this.confirm) return ''
      if (this.confirm.kind === 'clearHistory') return '清空全部答疑记录？'
      return '删除这条答疑记录？'
    },
    confirmText() {
      if (!this.confirm) return ''
      if (this.confirm.kind === 'clearHistory') return '将删除本机保存的全部答疑会话、对话和扫描图片，且无法恢复。Token 用量统计不受影响。'
      return '将删除「' + (this.confirm.title || '未命名答疑') + '」的全部对话、重新生成的版本和扫描图片，且无法恢复。Token 用量统计不受影响。'
    },
    confirmBtn() { return this.confirm && this.confirm.kind === 'clearHistory' ? '确认清空' : '确认删除' },
    pageWidth() { return 960 / (this.zoom || DEFAULT_ZOOM) - 4 },
    textWidth() { return Math.max(160, this.pageWidth - 206) },
    fullTextWidth() { return Math.max(200, this.pageWidth - 56) },
    fullMsg() {
      if (!this.fullView || !this.chat) return null
      const msgs = this.chat.messages || []
      for (let i = 0; i < msgs.length; i++) if (msgs[i].id === this.fullView.msgId) return msgs[i]
      return null
    },
    fullVer() { return this.fullMsg ? this.shownVersion(this.fullMsg) : null },
    fullStreaming() { return !!(this.fullMsg && this.fullVer && this.isStreamingCard(this.fullMsg, this.fullVer)) },
    fullBlocks() {
      const v = this.fullVer
      if (!v || !v.content) return []
      return this.blocksFor(v, v)
    },
    fullTitle() {
      if (!this.fullMsg || !this.fullVer) return '全屏查看'
      return '全屏查看 · ' + this.assistantTag(this.fullMsg, this.fullVer)
    },
    fullMeta() {
      const v = this.fullVer
      if (!v) return ''
      return (v.model_name || v.model_id || '') + ' · ' + this.versionLabel(v.status)
    }
  },
  created() {
    this._blockCache = Object.create(null)
    this._pollTimer = null
    this._toastTimer = null
    this._scrollAt = 0
    this.loadUiSettings().then(() => this.boot())
  },
  onShow() {
    if (!this.booted) return
    if (this.tab === 'chat') {
      this.refreshChat()
    } else if (this.tab === 'history') {
      this.loadHistory()
    } else if (this.tab === 'usage' && this.$refs.usageRef) {
      this.$refs.usageRef.reload()
    } else if (this.tab === 'models' && this.$refs.modelsRef) {
      this.$refs.modelsRef.reload()
    } else if (this.tab === 'settings' && this.$refs.settingsRef) {
      this.$refs.settingsRef.load()
    }
  },
  onUnload() {
    this.stopPolling()
    if (this._toastTimer) clearTimeout(this._toastTimer)
  },
  methods: {
    imageSrc(sessionId, imageId) { return buildImageSrc(sessionId, imageId) },
    th(key) { return themeStyle(this.pal, key) },
    histStatusStyle(status) {
      const map = {
        done: 'histStDone', generating: 'histStGen', queued: 'histStGen',
        interrupted: 'histStWarn', cancelled: 'histStWarn', stopped: 'histStWarn',
        failed: 'histStError', error: 'histStError'
      }
      return this.th(map[status] || 'histStDone')
    },
    async loadUiSettings() {
      try {
        if (fs && typeof fs.exists === 'function' && await fs.exists(UI_FILE)) {
          const u = JSON.parse(await fs.readFile(UI_FILE))
          if (u && THEME_LIST.some(t => t.key === u.theme)) this.theme = u.theme
          if (u && typeof u.zoom === 'number' && isFinite(u.zoom)) {
            this.zoom = Math.max(MIN_ZOOM, Math.min(MAX_ZOOM, Math.round(u.zoom * 10) / 10))
          }
        }
      } catch (e) {}
    },
    async saveUiSettings() {
      try {
        if (fs && typeof fs.writeFile === 'function') {
          await fs.writeFile(UI_FILE, JSON.stringify({ theme: this.theme, zoom: this.zoom }))
        }
      } catch (e) {}
    },
    onThemeChange(key) {
      if (!THEME_LIST.some(t => t.key === key)) return
      this.theme = key
      this.saveUiSettings()
    },
    onZoomChange(value) {
      const z = Math.round(Number(value) * 10) / 10
      if (!isFinite(z)) return
      this.zoom = Math.max(MIN_ZOOM, Math.min(MAX_ZOOM, Math.round(z * 100) / 100))
      this.saveUiSettings()
    },
    async boot() {
      this.bridgeError = ''
      try {
        if (fs && typeof fs.startBridge === 'function') {
          try { fs.startBridge() } catch (e) {}
        }
        const s = await get('/api/status')
        this.bridgeVersion = (s && s.version) || ''
        this.booted = true
        try { this.loadHistory() } catch (e) {}
        if (!this.draftText) this.draftText = ''
      } catch (e) {
        this.booted = false
        this.bridgeError = errMessage(e)
      }
    },
    showToast(text) {
      this.toastText = String(text || '')
      if (this._toastTimer) clearTimeout(this._toastTimer)
      this._toastTimer = setTimeout(() => { this.toastText = ''; this._toastTimer = null }, 3200)
    },
    async goTab(key) {
      if (key === this.activeNav && this.tab !== 'chat') return
      this.stopPolling()
      this.confirm = null
      this.imageView = null
      this.fullView = null
      this.activeJob = null
      this.viewVer = {}
      if (this.tab === 'chat') this.chat = null
      this.tab = key
      if (key === 'history') await this.loadHistory()
    },
    leaveChat() { this.goTab(this.chatOrigin === 'history' ? 'history' : 'ask') },
    clearDraft() { if (this.draftText) this.draftText = '' },
    editDraft() {
      openTextEdit({ text: this.draftText, placeholder: '输入题目、知识点或作文要求，可换行', multiLines: true, enterButtonText: '确认' }, (text, ok) => {
        if (ok && text !== null) this.draftText = text.replace(/\r\n/g, '\n')
      })
    },
    async startChat() {
      const text = (this.draftText || '').trim()
      if (!text) { this.showToast('请先点「输入文字」填写题目、问题或作文要求'); return }
      if (this.sending) return
      this.sending = true
      try {
        const res = await post('/api/chat/start', { text: text, task_mode: this.taskMode })
        this.draftText = ''
        this.chatOrigin = 'ask'
        this.tab = 'chat'
        this.chat = null
        this.viewVer = {}
        this._blockCache = Object.create(null)
        await this.loadChatSession(res.session_id)
        this.startOrResume()
        this.scrollChatBottom()
      } catch (e) {
        this.showToast('发起提问失败：' + errMessage(e))
      }
      this.sending = false
    },
    async loadChatSession(id) {
      const res = await get('/api/history/get?id=' + encodeURIComponent(id))
      if (!res || !res.session) throw new Error('记录不存在')
      this.chat = res.session
      this.viewVer = {}
      const pa = res.pending_append
      this.pendingAppend = !!(pa && pa.session_id === res.session.id)
      this.chatLoading = false
      return res
    },
    async openSession(id) {
      this.stopPolling()
      this.activeJob = null
      this.chatLoading = true
      this.chatOrigin = this.tab === 'history' ? 'history' : (this.chatOrigin || 'history')
      this._blockCache = Object.create(null)
      this.tab = 'chat'
      this.confirm = null
      this.fullView = null
      try {
        await this.loadChatSession(id)
        this.startOrResume()
        this.scrollChatBottom()
      } catch (e) {
        this.chatLoading = false
        this.tab = 'history'
        this.showToast('打开记录失败：' + errMessage(e))
        this.loadHistory()
      }
    },
    userKindLabel(msg) {
      return ({ question: '文字提问', scan: '扫描题目', append_scan: '追加扫描', followup: '多轮追问' })[msg.kind] || '我的问题'
    },
    ocrShort(text) {
      const s = String(text || '')
      return s.length > 120 ? s.slice(0, 120) + '…' : s
    },
    summaryText(it) {
      let s = String((it && (it.summary || it.error)) || '')
      s = s.replace(/^#{1,4}\s*/gm, '').replace(/\*\*|__|`/g, '').replace(/\$\$?/g, '')
      s = s.replace(/\\mathbb\{([^}]*)\}/g, '$1').replace(/\\[a-zA-Z]+/g, ' ').replace(/[{}\\]/g, ' ')
      s = s.replace(/\s+/g, ' ').replace(/^[>\-*\s]+/, '').trim()
      return s ? (s.length > 72 ? s.slice(0, 72) + '…' : s) : '（暂无摘要，点开查看回答）'
    },
    taskLabel(t) {
      return ({ general: '通用答疑', cn_essay_write: '语文作文', cn_essay_review: '作文批改', en_application: '英语应用文', en_continuation: '英语读后续写', en_review: '英语作文批改' })[t] || t || '通用'
    },
    subjectLabel(s) { return s ? s + (['语文', '英语', '数学', '物理', '化学', '生物'].indexOf(s) >= 0 ? '' : '') : '通用' },
    sessionStatusLabel(s) {
      return ({ generating: '生成中', done: '已完成', incomplete: '未完整', cancelled: '已停止', error: '失败', interrupted: '已中断' })[s] || s || '已完成'
    },
    versionLabel(v) { return ({ done: '完成', incomplete: '未完整', cancelled: '已停止', error: '失败', interrupted: '已中断', generating: '生成中', queued: '排队中' })[v] || v || '' },
    usageShort(u) { return ({ actual: '实际用量', partial: '部分实际', estimated: '估算', unknown: '用量未知' })[u] || '' },
    statusLabel(v) { return this.versionLabel(v && v.status) },
    assistantTag(msg, ver) {
      if (ver && ver.feature === 'regenerate') return '重新生成'
      if (ver && ver.feature === 'followup') return '追问解答'
      return 'AI 解答'
    },
    versionIndex(msg) {
      const vs = (msg && msg.versions) || []
      let i = this.viewVer[msg.id]
      if (typeof i !== 'number' || i < 0 || i >= vs.length) i = (typeof msg.active === 'number' && msg.active >= 0 && msg.active < vs.length) ? msg.active : Math.max(0, vs.length - 1)
      return i
    },
    shownVersion(msg) {
      if (!msg || !msg.versions || !msg.versions.length) return null
      return msg.versions[this.versionIndex(msg)]
    },
    rotateVersion(msg, delta) {
      const n = (msg.versions || []).length
      if (n <= 1) return
      const next = (this.versionIndex(msg) + delta + n) % n
      const map = Object.assign({}, this.viewVer)
      map[msg.id] = next
      this.viewVer = map
    },
    blocksFor(msg, ver) {
      if (!ver || !ver.content) return []
      const key = ver.id + ':' + ver.content.length
      if (this._blockCache[key]) return this._blockCache[key]
      if (Object.keys(this._blockCache).length > 90) this._blockCache = Object.create(null)
      const blocks = renderMarkdown(ver.content)
      this._blockCache[key] = blocks
      return blocks
    },
    isStreamingCard(msg, ver) {
      return !!(this.activeJob && ver && ver.job_id && this.activeJob.job_id === ver.job_id && this.isGenerating && msg.role === 'assistant')
    },
    warnText(v) {
      if (!v) return ''
      if (v.status === 'cancelled') return '已停止生成，以上是停止前保存的部分内容；可以重新生成或继续追问。'
      if (v.status === 'incomplete') return '回答已达到长度上限或被截断，内容可能不完整；可以重新生成或要求继续。'
      if (v.status === 'interrupted') return '生成被中断（服务重启或进程退出），已保留收到的部分内容；可以重新生成。'
      return ''
    },
    // ---- 任务与轮询 ----
    startOrResume() {
      this.stopPolling()
      this.activeJob = null
      if (!this.chat) return
      const msgs = this.chat.messages || []
      for (let i = 0; i < msgs.length; i++) {
        const m = msgs[i]
        if (m.role !== 'assistant' || !m.versions) continue
        for (let j = m.versions.length - 1; j >= 0; j--) {
          const v = m.versions[j]
          if ((v.status === 'queued' || v.status === 'generating') && v.job_id) {
            this.activeJob = { job_id: v.job_id, status: 'queued', content: v.content || '' }
            this._scrollAt = 0
            this.schedulePoll(150)
            return
          }
        }
      }
    },
    stopPolling() {
      if (this._pollTimer) { clearTimeout(this._pollTimer); this._pollTimer = null }
    },
    schedulePoll(ms) {
      this.stopPolling()
      this._pollTimer = setTimeout(() => { this._pollTimer = null; this.pollOnce() }, ms)
    },
    async pollOnce() {
      const job = this.activeJob
      if (!job || !job.job_id || !this.chat) return
      let j = null
      try {
        j = await get('/api/chat/job?id=' + encodeURIComponent(job.job_id))
      } catch (e) {
        if (!this.activeJob || this.activeJob.job_id !== job.job_id) return
        if (e && e.status === 404) {
          this.activeJob = null
          try { await this.loadChatSession(this.chat.id); this.startOrResume() } catch (e2) { this.chat = null }
          this.showToast('任务已结束或服务重启，已从本机记录恢复；可继续追问或重新生成')
          this.scrollChatBottom()
          return
        }
        this.schedulePoll(1200)
        return
      }
      if (!this.activeJob || this.activeJob.job_id !== job.job_id) return
      if (j.status === 'done' || j.status === 'incomplete' || j.status === 'error' || j.status === 'cancelled') {
        this.activeJob = null
        const sid = this.chat.id
        try { await this.loadChatSession(sid); this.startOrResume() } catch (e) { this.chat = null; this.showToast('读取生成结果失败：' + errMessage(e)) }
        if (j.status === 'error') this.showToast('生成失败：' + (j.error || '未知错误'))
        else if (j.status === 'incomplete') this.showToast('回答可能未完整结束，已保存已收到的内容')
        else if (j.status === 'cancelled') this.showToast('已停止生成，已保留部分内容')
        this.scrollChatBottom()
        return
      }
      this.activeJob = j
      const now = Date.now()
      if (now - (this._scrollAt || 0) > 1100) { this._scrollAt = now; this.scrollChatBottom() }
      this.schedulePoll(280)
    },
    scrollChatBottom() {
      this.$nextTick(() => {
        const run = () => {
          try {
            const anchor = this.$refs.chatBottom
            if (anchor && this.$page && this.$page.$dom && typeof this.$page.$dom.scrollToElement === 'function') {
              this.$page.$dom.scrollToElement(anchor, { offset: 0 })
              return
            }
          } catch (e) {}
          try {
            const sc = this.$refs.chatScroll
            if (!sc) return
            if (typeof sc.scrollTo === 'function') sc.scrollTo({ x: 0, y: 999999, animated: false })
            else if (this.$refs.chatBottom && typeof sc.scrollToElement === 'function') sc.scrollToElement(this.$refs.chatBottom, { offset: 0 })
          } catch (e) {}
        }
        setTimeout(run, 80)
        setTimeout(run, 260)
      })
    },
    async inputFollowup() {
      if (!this.chat) return
      if (this.isGenerating) { this.showToast('正在生成，请等待完成或先点「停止生成」'); return }
      openTextEdit({ text: '', placeholder: '继续追问这道题，例如：第二步为什么这样做？', multiLines: true, enterButtonText: '发送追问' }, (text, ok) => {
        if (!ok || text === null) return
        this.sendFollowup(text)
      })
    },
    quickFollow(text) {
      if (!this.chat) return
      if (this.isGenerating) { this.showToast('正在生成，请等待完成或先点「停止生成」'); return }
      openTextEdit({ text: text, placeholder: '可修改快捷指令后再发送', multiLines: true, enterButtonText: '发送' }, (edited, ok) => {
        if (!ok || edited === null) return
        this.sendFollowup(edited || text)
      })
    },
    async sendFollowup(text) {
      const t = String(text || '').trim()
      if (!t) { this.showToast('追问内容不能为空'); return }
      if (!this.chat || this.isGenerating) return
      try {
        const res = await post('/api/chat/followup', { session_id: this.chat.id, text: t })
        await this.loadChatSession(this.chat.id)
        this.startOrResume()
        this.scrollChatBottom()
        if (!this.activeJob) this.showToast('已提交追问')
      } catch (e) { this.showToast('追问失败：' + errMessage(e)) }
    },
    async regen(instruction) {
      if (!this.chat) return
      if (this.isGenerating) { this.showToast('正在生成，请等待完成或先点「停止生成」'); return }
      const payload = { session_id: this.chat.id }
      if (instruction) payload.instruction = String(instruction).trim()
      try {
        await post('/api/chat/regenerate', payload)
        await this.loadChatSession(this.chat.id)
        this.startOrResume()
        this.scrollChatBottom()
      } catch (e) { this.showToast('重新生成失败：' + errMessage(e)) }
    },
    regenWithInstruction() {
      if (!this.chat) return
      if (this.isGenerating) { this.showToast('正在生成，请等待完成或先点「停止生成」'); return }
      openTextEdit({ text: '', placeholder: '补充或修改要求，例如：只做第二问、用高中方法、步骤写详细', multiLines: true, enterButtonText: '提交并重答' }, (text, ok) => {
        if (!ok || text === null) return
        if (!String(text).trim()) { this.showToast('请填写补充要求'); return }
        this.regen(text)
      })
    },
    async cancelJob() {
      if (!this.activeJob) return
      try {
        await post('/api/chat/cancel', { job_id: this.activeJob.job_id })
        this.showToast('正在停止，已生成的内容会保留…')
      } catch (e) { this.showToast('停止失败：' + errMessage(e)) }
    },
    async toggleAppend() {
      if (!this.chat) return
      try {
        if (this.pendingAppend) {
          await api('DELETE', '/api/chat/append-scan', { session_id: this.chat.id })
          this.pendingAppend = false
          this.showToast('已取消追加扫描')
        } else {
          await post('/api/chat/append-scan', { session_id: this.chat.id })
          this.pendingAppend = true
          this.showToast('已准备追加：请切到系统「扫题解析」扫描下一题，扫完返回这里查看')
        }
      } catch (e) { this.showToast('设置追加扫描失败：' + errMessage(e)) }
    },
    async refreshChat() {
      if (!this.chat) return
      if (this.isGenerating) { this.schedulePoll(50); return }
      this.stopPolling()
      this.activeJob = null
      try {
        await this.loadChatSession(this.chat.id)
        this.startOrResume()
        this.showToast(this.isGenerating ? '已恢复生成进度' : (this.pendingAppend ? '等待追加扫描' : '已刷新记录'))
        this.scrollChatBottom()
      } catch (e) {
        this.showToast('刷新失败：' + errMessage(e))
      }
    },
    openImages(msg) {
      if (!this.chat) return
      const ids = msg.image_ids || []
      const all = this.chat.images || []
      const items = all.filter(im => ids.indexOf(im.id) >= 0)
      this.imageView = { sessionId: this.chat.id, items: items, title: '扫描原图' }
    },
    openFull(msg) {
      if (!msg) return
      this.fullView = { msgId: msg.id }
    },
    closeFull() { this.fullView = null },
    // ---- 历史 ----
    async loadHistory() {
      this.hLoading = true
      try {
        const res = await get('/api/history/list?query=' + encodeURIComponent(this.hQuery || '') + '&sort=' + this.hSort + '&limit=' + this.hShown + '&offset=0')
        this.hItems = res.items || []
        this.hTotal = res.total || 0
        this.hLimit = res.history_limit || 500
      } catch (e) {
        this.hItems = []
        this.hTotal = 0
        this.showToast('读取答疑记录失败：' + errMessage(e))
      }
      this.hLoading = false
    },
    loadMoreHistory() {
      if (this.hLoading || this.hItems.length >= this.hTotal) return
      this.hShown = Math.min(500, this.hShown + 100)
      this.loadHistory()
    },
    searchHistory() {
      openTextEdit({ text: this.hQuery || '', placeholder: '输入关键词，留空表示全部', multiLines: false, enterButtonText: '搜索' }, (text, ok) => {
        if (!ok || text === null) return
        this.hQuery = String(text).trim()
        this.hShown = 100
        this.loadHistory()
      })
    },
    clearSearch() { this.hQuery = ''; this.hShown = 100; this.loadHistory() },
    cycleSort() {
      const keys = this.sorts.map(s => s.key)
      const idx = keys.indexOf(this.hSort)
      this.hSort = keys[(idx + 1) % keys.length]
      this.hShown = 100
      this.loadHistory()
    },
    sortLabel() { const s = this.sorts.find(x => x.key === this.hSort); return s ? s.label : '最近更新' },
    confirmDelete(it) { this.confirm = { kind: 'delete', id: it.id, title: it.title } },
    askClearHistory() { this.confirm = { kind: 'clearHistory' } },
    async runConfirm() {
      const c = this.confirm
      this.confirm = null
      if (!c) return
      try {
        if (c.kind === 'delete') await post('/api/history/delete', { id: c.id })
        else if (c.kind === 'clearHistory') await post('/api/history/clear', { confirm: true })
        this.showToast(c.kind === 'delete' ? '已删除该记录，用量统计不受影响' : '已清空答疑记录，用量统计不受影响')
        await this.loadHistory()
      } catch (e) { this.showToast('操作失败：' + errMessage(e)); await this.loadHistory() }
    },
    async onSettingsChanged() { await this.loadHistory() },
    fmtRel(ts) {
      if (!ts) return ''
      const t = new Date(ts).getTime()
      if (!t) return ''
      const d = Math.floor((Date.now() - t) / 1000)
      if (d < 60) return '刚刚'
      if (d < 3600) return Math.floor(d / 60) + ' 分钟前'
      if (d < 86400) return Math.floor(d / 3600) + ' 小时前'
      if (d < 86400 * 30) return Math.floor(d / 86400) + ' 天前'
      const dt = new Date(t)
      return (dt.getMonth() + 1) + '/' + dt.getDate()
    }
  }
}
</script>

<style>
.viewport { width: 100vw; height: 100vh; background-color: #08110f; }
.page { background-color: #0f1d1a; flex-direction: row; padding: 2px; position: relative; }
.side { width: 134px; height: 100%; background-color: #0f1d1a; border-radius: 10px; padding: 3px 6px 3px 6px; flex-direction: column; }
.brand { height: 29px; flex-direction: column; justify-content: center; padding-left: 4px; }
.brand-title { color: #eaf7f3; font-size: 14px; font-weight: bold; line-height: 17px; }
.brand-sub { color: #6e968c; font-size: 8.5px; line-height: 11px; }
.nav { flex: 1; flex-direction: row; align-items: center; padding-left: 4px; padding-right: 4px; border-radius: 7px; margin-bottom: 2px; }
.nav-on { background-color: #1c3933; }
.nav-ic { width: 21px; height: 21px; border-radius: 6px; background-color: #182b28; align-items: center; justify-content: center; }
.nav-ic-on { background-color: #2b8a79; }
.nav-ic-t { color: #d6ebe5; font-size: 12px; font-weight: bold; line-height: 21px; }
.nav-label { color: #9bb7af; font-size: 12px; margin-left: 6px; flex: 1; line-height: 18px; }
.nav-label-on { color: #d9fff5; font-weight: bold; }
.nav-badge { height: 15px; min-width: 17px; padding-left: 4px; padding-right: 4px; border-radius: 8px; background-color: #3b6e66; align-items: center; justify-content: center; }
.nav-badge-t { color: #dff9f2; font-size: 8.5px; line-height: 15px; }
.side-foot { height: 15px; justify-content: flex-end; padding-left: 4px; padding-bottom: 1px; }
.side-foot-t { color: #4f746b; font-size: 8.5px; line-height: 11px; }
.main { flex: 1; height: 100%; margin-left: 4px; background-color: #101e1c; border-radius: 10px; flex-direction: column; }
.topbar { height: 29px; flex-direction: row; align-items: center; padding-left: 9px; padding-right: 9px; border-bottom-width: 1px; border-bottom-color: #1d3330; }
.tb-back { height: 21px; padding-left: 6px; padding-right: 6px; border-radius: 5px; background-color: #1e3531; margin-right: 7px; justify-content: center; }
.tb-back-t { color: #c8eee4; font-size: 10px; line-height: 21px; }
.tb-title { color: #effaf7; font-size: 13px; font-weight: bold; }
.tb-sub { color: #729188; font-size: 9.5px; margin-left: 9px; flex: 1; }
.tb-version { color: #4e7269; font-size: 8.5px; }
.view { flex: 1; flex-direction: column; }
.boot-error { flex: 1; padding: 18px; align-items: flex-start; justify-content: center; }
.boot-error-title { color: #ffd0b0; font-size: 15px; font-weight: bold; }
.boot-error-text { color: #f0b9a8; font-size: 12px; line-height: 18px; margin-top: 5px; }
.boot-error-hint { color: #7c9d94; font-size: 10px; line-height: 15px; margin-top: 7px; }
.big-btn { height: 27px; padding-left: 11px; padding-right: 11px; border-radius: 7px; background-color: #2c8a78; align-items: center; justify-content: center; margin-right: 6px; margin-top: 2px; }
.big-btn-ghost { background-color: #203733; }
.big-btn-danger { background-color: #6b352c; }
.big-btn-t { color: #ecf9f5; font-size: 11.5px; line-height: 27px; }
.btn-disabled { opacity: 0.45; }
.send-btn { background-color: #d79a45; }
.send-btn-t { color: #1c1307; font-weight: bold; }

/* 提问 */
.ask-view { flex: 1; flex-direction: column; padding: 0; }
.ask-scroll { flex: 1; }
.ask-inner { flex-direction: column; padding: 4px 10px 12px 10px; }
.ask-label-row { height: 17px; flex-direction: row; align-items: center; justify-content: space-between; }
.ask-label { color: #7ea79c; font-size: 10px; }
.ask-char { color: #5f857b; font-size: 9px; }
.ask-box { height: 68px; background-color: #142725; border-radius: 9px; padding: 6px 10px; border-width: 1px; border-color: #2a4a44; margin-bottom: 4px; }
.ask-box-empty { border-color: #223f3a; }
.ask-text { color: #e8f5f1; font-size: 14.5px; line-height: 21px; }
.ask-placeholder { color: #61877c; font-size: 12.5px; line-height: 19px; }
.ask-btns { height: 31px; flex-direction: row; align-items: center; margin-bottom: 3px; }
.ask-spacer { flex: 1; }
.ask-chips { flex-direction: row; flex-wrap: wrap; align-items: center; margin-top: 2px; }
.chip { height: 24px; padding-left: 9px; padding-right: 9px; border-radius: 12px; background-color: #1b2f2c; margin-right: 5px; margin-bottom: 4px; border-width: 1px; border-color: #1b2f2c; }
.chip-on { background-color: #216354; border-color: #48b39f; }
.chip-t { color: #d6eee7; font-size: 11px; line-height: 23px; }
.chip-t-on { color: #f0fffb; font-weight: bold; }
.ask-hint { color: #6d8f86; font-size: 9.5px; line-height: 14px; margin-top: 1px; }
.center-tip { flex: 1; align-items: center; justify-content: center; padding: 16px; }
.center-tip-t { color: #8baba1; font-size: 12px; line-height: 18px; }

/* 会话 */
.chat-view { flex: 1; flex-direction: column; padding: 0 8px 2px 8px; }
.chat-banner { height: 22px; flex-direction: row; align-items: center; background-color: #3b2f19; border-radius: 5px; padding-left: 7px; padding-right: 5px; margin-top: 2px; }
.chat-banner-t { flex: 1; color: #f4d9a6; font-size: 9.5px; line-height: 22px; }
.chat-banner-btn { height: 17px; padding-left: 6px; padding-right: 6px; border-radius: 4px; background-color: #5b4524; margin-left: 5px; justify-content: center; }
.chat-banner-btn-t { color: #ffe6b8; font-size: 9px; line-height: 17px; }
.chat-scroll { flex: 1; margin-top: 1px; }
.chat-inner { flex-direction: column; padding: 0 3px 0 3px; }
.chat-bottom-space { height: 5px; }
.msg-user { background-color: #16312d; border-radius: 8px; padding: 4px 9px 5px 9px; margin-top: 3px; margin-bottom: 2px; border-width: 1px; border-color: #20453f; }
.mu-head { flex-direction: row; align-items: center; justify-content: space-between; margin-bottom: 1px; }
.mu-label { color: #7fb8aa; font-size: 9px; font-weight: bold; line-height: 14px; }
.mu-link { color: #ffd28a; font-size: 9.5px; line-height: 15px; }
.mu-text { color: #e5f6f1; font-size: 12.5px; line-height: 19px; }
.mu-ocr { color: #88a69d; font-size: 10px; line-height: 15px; margin-top: 2px; }
.mu-sup { color: #e6bf82; font-size: 10.5px; line-height: 16px; margin-top: 2px; }
.msg-ai { background-color: #0f1d1b; border-radius: 8px; padding: 5px 10px 6px 10px; margin-bottom: 4px; border-left-width: 2px; border-left-color: #2f7568; }
.ma-head { flex-direction: row; align-items: center; margin-bottom: 2px; }
.ma-left { flex: 1; flex-direction: row; align-items: center; }
.ma-tag { color: #9be4d5; font-size: 10px; font-weight: bold; margin-right: 7px; }
.ma-model { color: #658880; font-size: 9px; flex: 1; }
.ma-usage { color: #688a82; font-size: 8.5px; margin-right: 5px; }
.ver-switch { flex-direction: row; align-items: center; background-color: #1a302d; border-radius: 4px; padding-left: 2px; padding-right: 2px; height: 18px; }
.ver-btn { color: #d2f1e9; font-size: 13px; width: 18px; text-align: center; line-height: 18px; }
.ver-info { color: #a9cec4; font-size: 9px; line-height: 18px; }
.ma-full { height: 20px; padding-left: 7px; padding-right: 7px; margin-left: 5px; border-radius: 5px; background-color: #1a302d; justify-content: center; }
.ma-full-t { color: #d2f1e9; font-size: 10px; line-height: 20px; font-weight: bold; }
.ma-thinking { color: #8eb2a7; font-size: 12px; line-height: 20px; padding-top: 2px; padding-bottom: 2px; }
.ma-stream-line { color: #e9f2f1; font-size: 13.5px; line-height: 19px; }
.ma-error { background-color: #3a211f; border-radius: 6px; padding: 4px 7px; margin-top: 3px; margin-bottom: 2px; }
.ma-error-t { color: #ffc4b5; font-size: 11.5px; line-height: 17px; }
.ma-warn-t { color: #ddb985; font-size: 10px; line-height: 15px; margin-top: 3px; }
.chat-quick { height: 27px; margin-top: 1px; }
.quick-row { flex-direction: row; align-items: center; padding-right: 10px; }
.quick-chip { height: 23px; padding-left: 9px; padding-right: 9px; border-radius: 12px; background-color: #1c3230; margin-right: 5px; border-width: 1px; border-color: #2b4e48; }
.quick-t { color: #b6e8dd; font-size: 10.5px; line-height: 22px; }
.chat-ops { height: 28px; flex-direction: row; align-items: center; margin-top: 1px; }
.op-btn { flex: 1; height: 26px; margin-right: 5px; border-radius: 7px; background-color: #213b36; align-items: center; justify-content: center; }
.op-stop { background-color: #6b3b2b; }
.op-ghost { background-color: #192d2a; }
.op-t { color: #e6f4f0; font-size: 11px; line-height: 26px; }

/* 答疑记录 */
.hist-view { flex: 1; flex-direction: column; padding: 3px 9px 2px 9px; }
.hist-bar { height: 28px; flex-direction: row; align-items: center; }
.hist-search { flex: 1; height: 24px; background-color: #172a27; border-radius: 6px; padding-left: 9px; padding-right: 7px; justify-content: center; border-width: 1px; border-color: #26423d; }
.hist-search-t { color: #d5ebe5; font-size: 11px; line-height: 24px; }
.hist-search-ph { color: #64867d; }
.hist-sort { height: 24px; padding-left: 8px; padding-right: 8px; margin-left: 5px; border-radius: 6px; background-color: #223b36; justify-content: center; }
.hist-sort-t { color: #cde9e2; font-size: 10px; line-height: 24px; }
.hist-clear { height: 24px; padding-left: 8px; padding-right: 8px; margin-left: 5px; border-radius: 6px; background-color: #462622; justify-content: center; }
.hist-clear-t { color: #ffc6b8; font-size: 10px; line-height: 24px; }
.hist-meta-row { height: 17px; flex-direction: row; align-items: center; }
.hist-meta { color: #76978e; font-size: 9.5px; line-height: 15px; flex: 1; }
.hist-meta-link { color: #78c5b4; font-size: 9.5px; line-height: 15px; margin-left: 8px; }
.hist-scroll { flex: 1; }
.hist-item { flex-direction: row; align-items: center; background-color: #152623; border-radius: 8px; padding: 4px 6px 4px 6px; margin-top: 4px; border-width: 1px; border-color: #1d3430; }
.hist-open { flex: 1; flex-direction: row; align-items: center; }
.hist-thumb { width: 46px; height: 34px; border-radius: 5px; margin-right: 7px; background-color: #0c1816; }
.hist-main { flex: 1; flex-direction: column; }
.hist-title { color: #e7f4f0; font-size: 12px; font-weight: bold; line-height: 16px; }
.hist-meta-line { flex-direction: row; align-items: center; margin-top: 1px; }
.hist-chip { color: #a5d9cb; background-color: #1e423b; border-radius: 3px; padding-left: 4px; padding-right: 4px; font-size: 8.5px; line-height: 13px; margin-right: 4px; }
.hist-st { font-size: 8.5px; line-height: 13px; border-radius: 3px; padding-left: 4px; padding-right: 4px; margin-right: 5px; }
.hist-st-done { color: #aee9da; background-color: #1c4a40; }
.hist-st-generating { color: #ffe1b0; background-color: #53401f; }
.hist-st-incomplete, .hist-st-cancelled, .hist-st-interrupted { color: #f0cf9b; background-color: #4a3a22; }
.hist-st-error { color: #ffc1b2; background-color: #4d2824; }
.hist-time { color: #6d9087; font-size: 9px; }
.hist-summary { color: #82a59b; font-size: 10px; line-height: 14px; margin-top: 1px; }
.hist-del { width: 54px; height: 34px; border-radius: 8px; background-color: #3d2421; align-items: center; justify-content: center; margin-left: 6px; }
.hist-del-t { color: #ffc7ba; font-size: 12px; line-height: 34px; font-weight: bold; }
.hist-more { height: 30px; margin-top: 6px; border-radius: 8px; background-color: #1b3531; align-items: center; justify-content: center; }
.hist-more-t { color: #b6e8dd; font-size: 11px; line-height: 30px; }
.hist-empty { align-items: center; padding: 18px 14px; }
.hist-empty-t { color: #c4ddd5; font-size: 13px; font-weight: bold; }
.hist-empty-s { color: #76978d; font-size: 11px; line-height: 17px; margin-top: 5px; text-align: center; }
.hist-bottom-space { height: 8px; }

/* 弹层与查看器 */
.modal-mask { position: absolute; top: 0; left: 0; right: 0; bottom: 0; background-color: rgba(3, 8, 7, 0.82); z-index: 80; align-items: center; justify-content: center; padding-left: 10px; padding-right: 10px; }
.modal-card { width: 78%; background-color: #152924; border-radius: 10px; padding: 11px 14px 10px 14px; border-width: 1px; border-color: #31574f; }
.modal-title { color: #ffd6b6; font-size: 14px; font-weight: bold; line-height: 20px; }
.modal-text { color: #c9ddd7; font-size: 11.5px; line-height: 18px; margin-top: 5px; }
.modal-row { flex-direction: row; justify-content: flex-end; margin-top: 9px; }
.img-overlay { position: absolute; top: 0; left: 0; right: 0; bottom: 0; background-color: #060d0c; z-index: 70; flex-direction: column; padding: 6px 12px 6px 12px; }
.img-head { height: 29px; flex-direction: row; align-items: center; }
.img-title { color: #e3f5f0; font-size: 12px; font-weight: bold; margin-left: 8px; }
.img-scroll { flex: 1; margin-top: 3px; }
.img-block { flex-direction: column; align-items: center; }
.img-caption { color: #84a79d; font-size: 10px; line-height: 16px; margin-bottom: 3px; }
.img-full { width: 100%; height: 150px; background-color: #0e1b19; border-radius: 8px; }
.img-gap { height: 8px; }
.img-empty { color: #8eada4; font-size: 12px; padding: 20px; text-align: center; }
.full-overlay { position: absolute; top: 0; left: 0; right: 0; bottom: 0; background-color: #0f1d1b; z-index: 75; flex-direction: column; padding: 3px 10px 3px 10px; }
.full-head { height: 27px; flex-direction: row; align-items: center; border-bottom-width: 1px; border-bottom-color: #1d3330; }
.full-close { height: 22px; padding-left: 7px; padding-right: 7px; border-radius: 5px; background-color: #203733; margin-right: 8px; justify-content: center; }
.full-close-t { color: #dff2ee; font-size: 10.5px; line-height: 22px; font-weight: bold; }
.full-title { color: #f6fbfa; font-size: 12px; font-weight: bold; }
.full-meta { color: #86a69c; font-size: 9px; margin-left: 8px; flex: 1; }
.full-scroll { flex: 1; margin-top: 3px; }
.full-inner { flex-direction: column; padding: 0 6px 4px 6px; }
.full-stream-line { color: #e9f2f1; font-size: 13.5px; line-height: 19px; }
.full-bottom-space { height: 10px; }
.toast { position: absolute; left: 170px; right: 24px; bottom: 20px; z-index: 90; align-items: center; }
.toast-t { background-color: #2a423d; color: #f0fbf8; font-size: 11.5px; line-height: 20px; padding: 5px 12px; border-radius: 14px; border-width: 1px; border-color: #3c665d; }
</style>
