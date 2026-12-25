// 词典笔 P5 系统自带文字输入会话（global.Global）。
// 已在真机验证：`new global.Global().startTextEdit(JSON.stringify(config))` 返回 uuid；
// 系统打开中文/英文/符号/换行键盘，确认后回调 `(uuid, json)`，json.editConfirmed=true 时采纳 json.text。
// 约束（来自 bilinext 真机文档）：回调内不要 closeTextEdit；只在 uuid 匹配且 editConfirmed 时覆盖原文本。
import globalModule from 'global'

let g = null
let listenerAttached = false
let pending = null

function ensure() {
  try {
    if (!g) g = new globalModule.Global()
  } catch (e) {
    g = null
  }
  return g
}

function attach() {
  if (listenerAttached) return
  const inst = ensure()
  if (!inst || !inst.textEditFinished || !inst.textEditFinished.on) return
  inst.textEditFinished.on(function (uuid, json) {
    try {
      if (!pending || uuid !== pending.uuid) return
      let text = ''
      let ok = false
      try {
        const r = JSON.parse(json || '{}')
        ok = r && r.editConfirmed === true
        text = r && typeof r.text === 'string' ? r.text : ''
      } catch (e) { ok = false }
      const cb = pending.onDone
      const id = pending.uuid
      pending = null
      if (typeof cb === 'function') cb(ok ? text : null, ok)
      // 不在回调栈内关闭，避免宿主重入闪退
      setTimeout(function () { try { inst.closeTextEdit && inst.closeTextEdit(id) } catch (e) {} }, 60)
    } catch (e) {}
  })
  listenerAttached = true
}

export function available() {
  try {
    const inst = ensure()
    return !!(inst && typeof inst.startTextEdit === 'function')
  } catch (e) { return false }
}

// opts: { text, placeholder, multiLines, enterButtonText, inputType }
// onDone(text|null, confirmed:boolean)
export function openTextEdit(opts, onDone) {
  const o = opts || {}
  const inst = ensure()
  if (!inst || typeof inst.startTextEdit !== 'function') {
    if (onDone) onDone(null, false)
    return false
  }
  try { attach() } catch (e) {}
  try { if (pending && pending.uuid) inst.closeTextEdit && inst.closeTextEdit(pending.uuid) } catch (e) {}
  pending = { uuid: '', onDone: onDone }
  const cfg = {
    text: typeof o.text === 'string' ? o.text : '',
    placeholder: o.placeholder || '请输入文字',
    autofocus: true,
    maxlength: typeof o.maxlength === 'number' ? o.maxlength : -1,
    inputType: o.inputType || 'ZhCNPreferred',
    enterButtonText: o.enterButtonText || '确认',
    multiLinesEditVisible: o.multiLines !== false
  }
  let uuid = ''
  try {
    uuid = inst.startTextEdit(JSON.stringify(cfg))
  } catch (e) {
    uuid = ''
  }
  if (!uuid) {
    pending = null
    if (onDone) onDone(null, false)
    return false
  }
  pending.uuid = uuid
  return true
}
