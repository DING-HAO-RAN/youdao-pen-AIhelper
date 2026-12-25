// 主题与缩放的共享配置。Falcon 不支持 CSS 变量，颜色通过响应式内联样式切换；
// 布局与字号仍由各组件的 CSS 负责，缩放由根容器的 transform 统一完成。

export const DEFAULT_THEME = 'green'
export const DEFAULT_ZOOM = 1.5
export const MIN_ZOOM = 1.0
export const MAX_ZOOM = 1.8
export const ZOOM_STEP = 0.1

export const THEME_LIST = [
  { key: 'white', label: '白配色', bg: '#f7fafc', ink: '#1f2f3a', accent: '#1f8f7f' },
  { key: 'black', label: '黑配色', bg: '#0c0c0c', ink: '#f2f2f2', accent: '#1aa895' },
  { key: 'green', label: '墨绿配色', bg: '#101e1c', ink: '#e6f4f0', accent: '#2c8a78' },
  { key: 'blue', label: '浅蓝配色', bg: '#dcecf8', ink: '#17324a', accent: '#2a7fb5' }
]

const THEMES = {
  green: {
    side: '#0f1d1a', main: '#101e1c', topbar: '#101e1c', panel: '#152321', panel2: '#172724', input: '#13211f',
    chip: '#1b2f2c', chipOn: '#216354', navOn: '#1c3933', navIcon: '#182b28', navIconOn: '#2b8a79', navIconText: '#d6ebe5',
    text: '#e7f4f0', strong: '#f6fbfa', muted: '#86a69c', faint: '#5f8178', warm: '#ffd28a', good: '#8de3cf', bad: '#ffc4b5', warn: '#f4d9a6',
    accent: '#d79a45', accentInk: '#1c1307', primary: '#2c8a78', primaryInk: '#ffffff',
    ghostBg: '#223b36', ghostText: '#dff2ee', dangerBg: '#6b352c', dangerInk: '#fff1ed',
    border: '#1d3330', borderStrong: '#2a4a44', divider: '#2b3e42',
    userBg: '#16312d', userBorder: '#20453f', userLabel: '#7fb8aa', userLink: '#ffd28a', userText: '#e5f6f1', userOcr: '#88a69d', userSup: '#e6bf82',
    aiBg: '#0f1d1b', aiBorder: '#2f7568', aiTag: '#9be4d5', aiModel: '#658880', aiUsage: '#688a82', aiThink: '#8eb2a7', aiStream: '#e9f2f1',
    errBg: '#3a211f', errText: '#ffc4b5', warnText: '#ddb985', verBg: '#1a302d', verText: '#a9cec4',
    quickBg: '#1c3230', quickBorder: '#2b4e48', quickText: '#b6e8dd',
    opBg: '#213b36', opGhost: '#192d2a', opStop: '#6b3b2b', opText: '#e6f4f0',
    bannerBg: '#3b2f19', bannerText: '#f4d9a6', bannerBtn: '#5b4524', bannerBtnText: '#ffe6b8',
    histItemBg: '#152623', histItemBorder: '#1d3430', histChipBg: '#1e423b', histChipText: '#a5d9cb', histDelBg: '#3d2421', histDelText: '#ffc7ba',
    okBg: '#1c4a40', okText: '#aee9da', genBg: '#53401f', genText: '#ffe1b0', warnBg: '#4a3a22', warnSoftText: '#f0cf9b', errSoftBg: '#4d2824', errSoftText: '#ffc1b2',
    modalMask: 'rgba(3, 8, 7, 0.82)', modalCard: '#152924', modalBorder: '#31574f', modalTitle: '#ffd6b6', modalText: '#c9ddd7',
    toastBg: '#2a423d', toastText: '#f0fbf8', toastBorder: '#3c665d', overlayBg: '#060d0c', imgWrap: '#0e1b19',
    quoteBg: '#172426', quoteBorder: '#4d8f8a', codeBg: '#142023', codeText: '#d6e3e6', formulaBg: '#142124',
    mathInk: '#e9f1f2', mathLine: '#dce8ea',
    barBg: '#223432', bar: '#3a9c88', estBar: '#b98a4f', tagActualBg: '#1f5145', tagActualText: '#b9f4e4', tagPartialBg: '#4b5a2a', tagPartialText: '#e9f3b0', tagEstBg: '#5a4524', tagEstText: '#ffdca8', tagUnknownBg: '#4b2b2b', tagUnknownText: '#ffc4b8', tagPendingBg: '#3c4450', tagPendingText: '#ccd6e2'
  },
  white: {
    side: '#ffffff', main: '#f7fafc', topbar: '#eef4f8', panel: '#ffffff', panel2: '#eef3f7', input: '#f2f7fa',
    chip: '#e3edf3', chipOn: '#1f8f7f', navOn: '#d7ebe7', navIcon: '#e1ebf1', navIconOn: '#1f8f7f', navIconText: '#3f5a69',
    text: '#1f303b', strong: '#0e1c26', muted: '#536c7c', faint: '#7e96a4', warm: '#a25f10', good: '#147563', bad: '#b2352b', warn: '#8f5e17',
    accent: '#e29a39', accentInk: '#2a1903', primary: '#1f8f7f', primaryInk: '#ffffff',
    ghostBg: '#e2edf3', ghostText: '#1e3b4b', dangerBg: '#bf4638', dangerInk: '#ffffff',
    border: '#d5e1e9', borderStrong: '#b5c9d7', divider: '#d7e2ea',
    userBg: '#dceef1', userBorder: '#b4d5da', userLabel: '#1d7f72', userLink: '#a25f10', userText: '#14313a', userOcr: '#4f6d7b', userSup: '#8f5310',
    aiBg: '#ffffff', aiBorder: '#3f9b8e', aiTag: '#147f72', aiModel: '#5c7686', aiUsage: '#607b89', aiThink: '#54707e', aiStream: '#152832',
    errBg: '#fde7e3', errText: '#a92e25', warnText: '#8a5713', verBg: '#e1edf4', verText: '#35556a',
    quickBg: '#e1eef3', quickBorder: '#b8d1de', quickText: '#1c5a66',
    opBg: '#dfeaf1', opGhost: '#eef4f8', opStop: '#f6dfd9', opText: '#173142',
    bannerBg: '#fff0d5', bannerText: '#84510d', bannerBtn: '#f1d29f', bannerBtnText: '#5e3707',
    histItemBg: '#ffffff', histItemBorder: '#d4e1e9', histChipBg: '#d9edf1', histChipText: '#1a7068', histDelBg: '#f7dfdb', histDelText: '#a33026',
    okBg: '#d9f0e9', okText: '#146b5c', genBg: '#fbe7c4', genText: '#84530f', warnBg: '#f7e7cb', warnSoftText: '#855511', errSoftBg: '#f8dbd6', errSoftText: '#a23229',
    modalMask: 'rgba(13, 30, 42, 0.52)', modalCard: '#ffffff', modalBorder: '#b9cfdd', modalTitle: '#8d4d09', modalText: '#2c485a',
    toastBg: '#173b42', toastText: '#f1fbf9', toastBorder: '#2b6970', overlayBg: '#dce8ef', imgWrap: '#c9dce8',
    quoteBg: '#eef6fa', quoteBorder: '#6fa4bd', codeBg: '#eaf2f7', codeText: '#244b5e', formulaBg: '#edf5f9',
    mathInk: '#172e3c', mathLine: '#3e596b',
    barBg: '#dce8ef', bar: '#1f8f7f', estBar: '#b07b35', tagActualBg: '#d5efe8', tagActualText: '#0f6657', tagPartialBg: '#f1efc5', tagPartialText: '#5d5a12', tagEstBg: '#f8e4bf', tagEstText: '#784b0c', tagUnknownBg: '#f7dcd7', tagUnknownText: '#992e25', tagPendingBg: '#e4eaf0', tagPendingText: '#40566a'
  },
  black: {
    side: '#080808', main: '#0c0c0c', topbar: '#0c0c0c', panel: '#151515', panel2: '#1a1a1a', input: '#151515',
    chip: '#1b1b1b', chipOn: '#116d5f', navOn: '#1b2d29', navIcon: '#181818', navIconOn: '#19a592', navIconText: '#e0e0e0',
    text: '#ececec', strong: '#ffffff', muted: '#a5a5a5', faint: '#737373', warm: '#ffd08a', good: '#82e6d2', bad: '#ffb8ad', warn: '#f1d29e',
    accent: '#ffb24a', accentInk: '#1a1000', primary: '#1aa895', primaryInk: '#04110f',
    ghostBg: '#242424', ghostText: '#f0f0f0', dangerBg: '#b53a2e', dangerInk: '#ffffff',
    border: '#252525', borderStrong: '#424242', divider: '#222222',
    userBg: '#16262a', userBorder: '#2c454b', userLabel: '#8dd4c8', userLink: '#ffd08a', userText: '#f0f7f6', userOcr: '#9bb5bd', userSup: '#e9c08a',
    aiBg: '#101010', aiBorder: '#2f7468', aiTag: '#8fe6d5', aiModel: '#8f9c99', aiUsage: '#8f9c99', aiThink: '#99b2a9', aiStream: '#f3f7f6',
    errBg: '#3a1f1c', errText: '#ffc0b5', warnText: '#e6c691', verBg: '#202e2c', verText: '#bcd4cf',
    quickBg: '#1d1d1d', quickBorder: '#343434', quickText: '#b9e8df',
    opBg: '#1f1f1f', opGhost: '#171717', opStop: '#4a2a25', opText: '#f0f0f0',
    bannerBg: '#342811', bannerText: '#f4d39b', bannerBtn: '#4d3b1b', bannerBtnText: '#ffe5b5',
    histItemBg: '#141414', histItemBorder: '#2a2a2a', histChipBg: '#21312e', histChipText: '#b1e6dc', histDelBg: '#3b211e', histDelText: '#ffc3b8',
    okBg: '#173d35', okText: '#98ead9', genBg: '#4b381a', genText: '#ffe0a8', warnBg: '#3e301a', warnSoftText: '#ebcc96', errSoftBg: '#43211d', errSoftText: '#ffbdb1',
    modalMask: 'rgba(0, 0, 0, 0.82)', modalCard: '#121212', modalBorder: '#3c3c3c', modalTitle: '#ffd3ab', modalText: '#d6d6d6',
    toastBg: '#1c3a37', toastText: '#f2fbf9', toastBorder: '#3e7068', overlayBg: '#000000', imgWrap: '#111111',
    quoteBg: '#181818', quoteBorder: '#4b9a8d', codeBg: '#161616', codeText: '#e2e2e2', formulaBg: '#171717',
    mathInk: '#f1f1f1', mathLine: '#d9d9d9',
    barBg: '#252525', bar: '#1aa895', estBar: '#c49152', tagActualBg: '#184b40', tagActualText: '#aaf0df', tagPartialBg: '#4e4a21', tagPartialText: '#f1ecb0', tagEstBg: '#56401f', tagEstText: '#ffdcab', tagUnknownBg: '#4b2723', tagUnknownText: '#ffc3b8', tagPendingBg: '#333b44', tagPendingText: '#d3dde6'
  },
  blue: {
    side: '#e8f4fc', main: '#f1f8fe', topbar: '#e2f0fa', panel: '#ffffff', panel2: '#e3f1fb', input: '#eaf4fb',
    chip: '#d6e9f6', chipOn: '#2a7fb5', navOn: '#cbe5f5', navIcon: '#d6e8f5', navIconOn: '#2a7fb5', navIconText: '#325a76',
    text: '#17324a', strong: '#0b2237', muted: '#486f88', faint: '#7b9cb3', warm: '#9e5d0f', good: '#126e5d', bad: '#ae3028', warn: '#8a5a15',
    accent: '#f0a33a', accentInk: '#241702', primary: '#2a7fb5', primaryInk: '#ffffff',
    ghostBg: '#d9eaf7', ghostText: '#1a405b', dangerBg: '#bf463a', dangerInk: '#ffffff',
    border: '#bfd9ec', borderStrong: '#98bedb', divider: '#c7dcec',
    userBg: '#d9ebf8', userBorder: '#a8cfe9', userLabel: '#236f9f', userLink: '#9e5d0f', userText: '#102c42', userOcr: '#4c708a', userSup: '#89510b',
    aiBg: '#ffffff', aiBorder: '#5c9bc7', aiTag: '#1c6e9e', aiModel: '#53768f', aiUsage: '#5a7d95', aiThink: '#4e728c', aiStream: '#112b40',
    errBg: '#fbe3df', errText: '#a42c24', warnText: '#855511', verBg: '#e1effa', verText: '#39607c',
    quickBg: '#dcebf8', quickBorder: '#a9cbe4', quickText: '#1d5d86',
    opBg: '#d8e9f6', opGhost: '#e9f3fb', opStop: '#f6ddd8', opText: '#15364f',
    bannerBg: '#fff0d4', bannerText: '#80500d', bannerBtn: '#eed09a', bannerBtnText: '#5a3607',
    histItemBg: '#ffffff', histItemBorder: '#bdd7ea', histChipBg: '#d8ebf8', histChipText: '#1d648f', histDelBg: '#f6ddd8', histDelText: '#a02d25',
    okBg: '#d5efe8', okText: '#116456', genBg: '#f9e6c3', genText: '#80510e', warnBg: '#f6e6ca', warnSoftText: '#805210', errSoftBg: '#f7d9d4', errSoftText: '#9c2d25',
    modalMask: 'rgba(11, 36, 56, 0.48)', modalCard: '#ffffff', modalBorder: '#a8c9e0', modalTitle: '#8a4c0a', modalText: '#2a4d66',
    toastBg: '#17475f', toastText: '#f1fbfe', toastBorder: '#2d718f', overlayBg: '#d5e7f4', imgWrap: '#c1d9ea',
    quoteBg: '#e8f3fb', quoteBorder: '#6d9fc2', codeBg: '#e6f1fa', codeText: '#1d4763', formulaBg: '#e9f4fc',
    mathInk: '#102c44', mathLine: '#3c5e77',
    barBg: '#d4e4f1', bar: '#2a7fb5', estBar: '#b07b35', tagActualBg: '#d4ecf2', tagActualText: '#17637d', tagPartialBg: '#f0eec3', tagPartialText: '#5b5712', tagEstBg: '#f7e3be', tagEstText: '#74490b', tagUnknownBg: '#f6dcd8', tagUnknownText: '#972c24', tagPendingBg: '#e4ebf2', tagPendingText: '#40566a'
  }
}

export function palette(theme) {
  return THEMES[theme] || THEMES.green
}

export function lightTheme(theme) {
  return theme === 'white' || theme === 'blue'
}

// key 与各组件模板中 :style="th('key')" 对应。
export function themeStyle(p, key) {
  switch (key) {
    // 整体框架（index.vue）
    case 'side': return { 'background-color': p.side }
    case 'main': return { 'background-color': p.main }
    case 'topbar': return { 'background-color': p.topbar, 'border-bottom-color': p.border }
    case 'brandTitle': return { color: p.strong }
    case 'brandSub': return { color: p.muted }
    case 'navPlain': return {}
    case 'navOn': return { 'background-color': p.navOn }
    case 'navIcon': return { 'background-color': p.navIcon }
    case 'navIconOn': return { 'background-color': p.navIconOn }
    case 'navIconText': return { color: p.navIconText }
    case 'navIconTextOn': return { color: p.primaryInk }
    case 'navLabel': return { color: p.muted }
    case 'navLabelOn': return { color: p.strong, 'font-weight': 'bold' }
    case 'navBadge': return { 'background-color': p.navBadgeBg || p.primary }
    case 'navBadgeText': return { color: p.primaryInk }
    case 'sideFoot': return { color: p.faint }
    case 'tbBack': return { 'background-color': p.ghostBg }
    case 'tbBackText': return { color: p.ghostText }
    case 'tbTitle': return { color: p.strong }
    case 'tbSub': return { color: p.muted }
    case 'bootTitle': return { color: p.bad }
    case 'bootText': return { color: p.bad }
    case 'bootHint': return { color: p.muted }
    case 'bigBtn': return { 'background-color': p.primary }
    case 'bigGhost': return { 'background-color': p.ghostBg }
    case 'bigDanger': return { 'background-color': p.dangerBg }
    case 'bigBtnText': return { color: p.primaryInk }
    case 'bigGhostText': return { color: p.ghostText }
    case 'bigDangerText': return { color: p.dangerInk }
    case 'sendBtn': return { 'background-color': p.accent }
    case 'sendBtnText': return { color: p.accentInk, 'font-weight': 'bold' }
    case 'askLabel': return { color: p.muted }
    case 'askChar': return { color: p.faint }
    case 'askBox': return { 'background-color': p.input, 'border-color': p.borderStrong }
    case 'askBoxEmpty': return { 'background-color': p.input, 'border-color': p.border }
    case 'askText': return { color: p.text }
    case 'askPlaceholder': return { color: p.placeholder || p.faint }
    case 'chip': return { 'background-color': p.chip, 'border-color': p.chip }
    case 'chipOn': return { 'background-color': p.chipOn, 'border-color': p.chipOn }
    case 'chipText': return { color: p.text }
    case 'chipTextOn': return { color: p.primaryInk, 'font-weight': 'bold' }
    case 'askHint': return { color: p.faint }
    case 'banner': return { 'background-color': p.bannerBg }
    case 'bannerText': return { color: p.bannerText }
    case 'bannerBtn': return { 'background-color': p.bannerBtn }
    case 'bannerBtnText': return { color: p.bannerBtnText }
    case 'msgUser': return { 'background-color': p.userBg, 'border-color': p.userBorder }
    case 'msgAi': return { 'background-color': p.aiBg, 'border-left-color': p.aiBorder }
    case 'muLabel': return { color: p.userLabel }
    case 'muLink': return { color: p.userLink }
    case 'muText': return { color: p.userText }
    case 'muOcr': return { color: p.userOcr }
    case 'muSup': return { color: p.userSup }
    case 'maTag': return { color: p.aiTag }
    case 'maModel': return { color: p.aiModel }
    case 'maUsage': return { color: p.aiUsage }
    case 'verSwitch': return { 'background-color': p.verBg }
    case 'verBtn': return { color: p.verText }
    case 'verInfo': return { color: p.verText }
    case 'maThinking': return { color: p.aiThink }
    case 'maStreamLine': return { color: p.aiStream }
    case 'maError': return { 'background-color': p.errBg }
    case 'maErrorText': return { color: p.errText }
    case 'maWarnText': return { color: p.warnText }
    case 'quickChip': return { 'background-color': p.quickBg, 'border-color': p.quickBorder }
    case 'quickText': return { color: p.quickText }
    case 'opBtn': return { 'background-color': p.opBg }
    case 'opGhost': return { 'background-color': p.opGhost }
    case 'opStop': return { 'background-color': p.opStop }
    case 'opText': return { color: p.opText }
    case 'centerTipText': return { color: p.muted }
    case 'histSearch': return { 'background-color': p.input, 'border-color': p.borderStrong }
    case 'histSearchText': return { color: p.text }
    case 'histSearchPh': return { color: p.faint }
    case 'histSort': return { 'background-color': p.ghostBg }
    case 'histSortText': return { color: p.ghostText }
    case 'histClear': return { 'background-color': p.dangerBg }
    case 'histClearText': return { color: p.dangerInk }
    case 'histMeta': return { color: p.muted }
    case 'histMetaLink': return { color: p.good }
    case 'histEmptyTitle': return { color: p.text }
    case 'histEmptySub': return { color: p.muted }
    case 'histItem': return { 'background-color': p.histItemBg, 'border-color': p.histItemBorder }
    case 'histTitle': return { color: p.strong }
    case 'histChip': return { 'background-color': p.histChipBg, color: p.histChipText }
    case 'histTime': return { color: p.muted }
    case 'histSummary': return { color: p.muted }
    case 'histDel': return { 'background-color': p.histDelBg }
    case 'histDelText': return { color: p.histDelText }
    case 'histStDone': return { 'background-color': p.okBg, color: p.okText }
    case 'histStGen': return { 'background-color': p.genBg, color: p.genText }
    case 'histStWarn': return { 'background-color': p.warnBg, color: p.warnSoftText }
    case 'histStError': return { 'background-color': p.errSoftBg, color: p.errSoftText }
    case 'modalMask': return { 'background-color': p.modalMask }
    case 'modalCard': return { 'background-color': p.modalCard, 'border-color': p.modalBorder }
    case 'modalTitle': return { color: p.modalTitle }
    case 'modalText': return { color: p.modalText }
    case 'imgOverlay': return { 'background-color': p.overlayBg }
    case 'imgTitle': return { color: p.text, 'font-weight': 'bold' }
    case 'imgCaption': return { color: p.muted }
    case 'imgFull': return { 'background-color': p.imgWrap }
    case 'imgEmpty': return { color: p.muted }
    case 'toast': return { 'background-color': p.toastBg, 'border-color': p.toastBorder }
    case 'toastText': return { color: p.toastText }

    // 用量统计（UsageView.vue）
    case 'uvTop': return { 'background-color': p.panel }
    case 'uvStatNum': return { color: p.primary }
    case 'uvStatLab': return { color: p.muted }
    case 'uvChip': return { 'background-color': p.chip }
    case 'uvChipOn': return { 'background-color': p.primary }
    case 'uvDimChip': return { 'background-color': p.panel2 }
    case 'uvDimChipOn': return { 'background-color': p.primary }
    case 'uvChipText': return { color: p.text }
    case 'uvChipOnText': return { color: p.primaryInk }
    case 'uvGhostBtn': return { 'background-color': p.ghostBg }
    case 'uvGhostBtnText': return { color: p.ghostText }
    case 'uvDangerBtn': return { 'background-color': p.dangerBg }
    case 'uvDangerBtnText': return { color: p.dangerInk }
    case 'uvNote': return { color: p.faint }
    case 'uvTrendBox': return { 'border-bottom-color': p.divider }
    case 'uvTrendLabel': return { color: p.muted }
    case 'uvTrendBar': return { 'background-color': p.bar }
    case 'uvTrendEst': return { 'background-color': p.estBar }
    case 'uvTrendHint': return { color: p.faint }
    case 'uvMuted': return { color: p.faint }
    case 'uvBucket': return { 'background-color': p.panel }
    case 'uvBucketName': return { color: p.strong }
    case 'uvBucketTotal': return { color: p.primary }
    case 'uvBucketBarBg': return { 'background-color': p.barBg }
    case 'uvBucketBar': return { 'background-color': p.bar }
    case 'uvBucketBarEst': return { 'background-color': p.estBar }
    case 'uvBucketSub': return { color: p.muted }
    case 'uvBucketMore': return { color: p.good }
    case 'uvEmptyTitle': return { color: p.text }
    case 'uvEmptySub': return { color: p.muted }
    case 'uvConfirm': return { 'background-color': p.overlayPanel || p.panel }
    case 'uvConfirmTitle': return { color: p.bad }
    case 'uvConfirmText': return { color: p.text }
    case 'uvConfirmCancel': return { 'background-color': p.ghostBg }
    case 'uvConfirmOk': return { 'background-color': p.dangerBg }
    case 'uvConfirmCancelText': return { color: p.ghostText }
    case 'uvConfirmOkText': return { color: p.dangerInk }
    case 'uvDetailBack': return { 'background-color': p.ghostBg }
    case 'uvDetailBackText': return { color: p.ghostText }
    case 'uvDetailTitle': return { color: p.strong }
    case 'uvDetailSub': return { color: p.muted }
    case 'uvDetailNote': return { color: p.muted }
    case 'uvRec': return { 'background-color': p.panel }
    case 'uvRecTime': return { color: p.muted }
    case 'uvTagActual': return { 'background-color': p.tagActualBg, color: p.tagActualText }
    case 'uvTagPartial': return { 'background-color': p.tagPartialBg, color: p.tagPartialText }
    case 'uvTagEstimated': return { 'background-color': p.tagEstBg, color: p.tagEstText }
    case 'uvTagUnknown': return { 'background-color': p.tagUnknownBg, color: p.tagUnknownText }
    case 'uvTagPending': return { 'background-color': p.tagPendingBg, color: p.tagPendingText }
    case 'uvRecModel': return { color: p.text }
    case 'uvRecFeat': return { color: p.muted }
    case 'uvRecTokens': return { color: p.primary }
    case 'uvRecSub': return { color: p.faint }

    // 设置（SettingsView.vue）
    case 'svCard': return { 'background-color': p.panel }
    case 'svTitle': return { color: p.strong }
    case 'svSub': return { color: p.muted }
    case 'svHint': return { color: p.faint }
    case 'svStep': return { 'background-color': p.ghostBg }
    case 'svStepText': return { color: p.ghostText }
    case 'svLimit': return { color: p.warm }
    case 'svArrow': return { color: p.good }
    case 'svSectionTitle': return { color: p.muted }
    case 'svBtnMain': return { 'background-color': p.primary }
    case 'svBtnGhost': return { 'background-color': p.ghostBg }
    case 'svBtnDanger': return { 'background-color': p.dangerBg }
    case 'svBtnMainText': return { color: p.primaryInk }
    case 'svBtnGhostText': return { color: p.ghostText }
    case 'svBtnDangerText': return { color: p.dangerInk }
    case 'svPromptRow': return { 'background-color': p.panel2 }
    case 'svPromptTitle': return { color: p.text }
    case 'svPromptMeta': return { color: p.muted }
    case 'svBadgeOn': return { 'background-color': p.okBg, color: p.okText }
    case 'svBadgeOff': return { 'background-color': p.errSoftBg, color: p.errSoftText }
    case 'svVersion': return { color: p.faint }
    case 'svHeadTitle': return { color: p.strong }
    case 'svPromptCat': return { color: p.muted }
    case 'svPromptScroll': return { 'background-color': p.input }
    case 'svPromptLine': return { color: p.text }
    case 'svError': return { color: p.bad }
    case 'svConfirm': return { 'background-color': p.overlayPanel || p.panel }
    case 'svConfirmTitle': return { color: p.bad }
    case 'svConfirmText': return { color: p.text }
    case 'svTheme': return { 'background-color': p.chip, 'border-color': p.border }
    case 'svThemeOn': return { 'background-color': p.primary, 'border-color': p.primary }
    case 'svThemeText': return { color: p.text }
    case 'svThemeOnText': return { color: p.primaryInk, 'font-weight': 'bold' }

    // 模型（ModelsView.vue）
    case 'mvErrorBox': return { 'background-color': p.panel }
    case 'mvErrorTitle': return { color: p.bad }
    case 'mvErrorText': return { color: p.muted }
    case 'mvChannel': return { 'background-color': p.panel2 }
    case 'mvArrow': return { 'background-color': p.ghostBg }
    case 'mvArrowText': return { color: p.ghostText }
    case 'mvChannelName': return { color: p.strong }
    case 'mvChannelCount': return { color: p.muted }
    case 'mvBadgeOk': return { 'background-color': p.okBg }
    case 'mvBadgeOff': return { 'background-color': p.errSoftBg }
    case 'mvBadgeTextOk': return { color: p.okText }
    case 'mvBadgeTextOff': return { color: p.errSoftText }
    case 'mvChannelSub': return { color: p.muted }
    case 'mvModel': return { 'background-color': p.panel, 'border-color': p.panel }
    case 'mvModelActive': return { 'background-color': p.chipOn, 'border-color': p.primary }
    case 'mvModelOff': return { opacity: 0.45 }
    case 'mvName': return { color: p.text }
    case 'mvNameActive': return { color: p.primaryInk, 'font-weight': 'bold' }
    case 'mvNameOff': return { color: p.muted }
    case 'mvId': return { color: p.faint }
    case 'mvIdActive': return { color: p.primaryInk }
    case 'mvMark': return { color: p.muted }
    case 'mvMarkActive': return { color: p.primaryInk }
    case 'mvMarkOff': return { color: p.bad }
    case 'mvEffortLabel': return { color: p.muted }
    case 'mvEffortChip': return { 'background-color': p.chip }
    case 'mvEffortActive': return { 'background-color': p.accent }
    case 'mvEffortText': return { color: p.text }
    case 'mvEffortTextActive': return { color: p.accentInk, 'font-weight': 'bold' }
    case 'svBtnCard': return {}

    // 公式与 Markdown
    case 'rbQuote': return { 'border-left-color': p.quoteBorder, 'background-color': p.quoteBg }
    case 'rbFormulaWrap': return { 'background-color': p.formulaBg }
    case 'rbCodeBlock': return { 'background-color': p.codeBg, 'border-color': p.border }
    case 'rbCodeLine': return { color: p.codeText }
    case 'rbDivider': return { 'background-color': p.divider }
    case 'rbMarker': return { color: p.good }
    case 'irText': return { color: p.text }
    case 'irBold': return { color: p.strong, 'font-weight': 'bold' }
    case 'irHeading': return { color: p.strong, 'font-weight': 'bold' }
    case 'irCode': return { color: p.codeText, 'background-color': p.codeBg }
    case 'irItalic': return { color: p.text, 'font-style': 'italic' }
    // 全屏查看与记录加载更多
    case 'maFull': return { 'background-color': p.verBg }
    case 'maFullText': return { color: p.verText }
    case 'histMore': return { 'background-color': p.ghostBg }
    case 'histMoreText': return { color: p.ghostText }
    case 'fullOverlay': return { 'background-color': p.aiBg }
    case 'fullHead': return { 'border-bottom-color': p.border }
    case 'fullClose': return { 'background-color': p.ghostBg }
    case 'fullCloseText': return { color: p.ghostText }
    case 'fullTitle': return { color: p.strong }
    case 'fullMeta': return { color: p.muted }
    default: return {}
  }
}
