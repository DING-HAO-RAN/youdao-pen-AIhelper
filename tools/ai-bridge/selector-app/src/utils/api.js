// 本机 qt-bridge HTTP API 封装。fs.api 是 fs_plugin.c 新增的原生函数：
// 通过 127.0.0.1:8787 访问桥接，桥接未启动时自动拉起；不访问外网，也没有 Key。
import fs from 'fs'

export function api(method, path, body) {
  if (!fs || typeof fs.api !== 'function') {
    return Promise.reject(new Error('原生插件版本过旧，请安装新版 AI 学习助手并重启词典笔'))
  }
  const payload = body === undefined || body === null ? '' : JSON.stringify(body)
  return fs.api(String(method).toUpperCase(), path, payload).then(function (res) {
    let data = null
    try { data = res && res.body ? JSON.parse(res.body) : null } catch (e) { data = null }
    if (res && res.status >= 200 && res.status < 300) return data || {}
    const msg = (data && (data.error || data.message)) || ('服务返回状态 ' + (res ? res.status : '?'))
    const err = new Error(msg)
    err.status = res ? res.status : 0
    err.data = data
    throw err
  })
}

export function get(path) { return api('GET', path) }
export function post(path, body) { return api('POST', path, body || {}) }

export function errMessage(e) {
  if (!e) return '未知错误'
  if (typeof e === 'string') return e
  return e.message || String(e)
}

export function imageUrl(sessionId, imageId) {
  return '/api/history/image?session_id=' + encodeURIComponent(sessionId) + '&image_id=' + encodeURIComponent(imageId)
}

export function imageSrc(sessionId, imageId) {
  // 由原生桥接直接提供本地 HTTP 图片；MiniApp image 组件走设备网络栈读取
  return 'http://127.0.0.1:8787' + imageUrl(sessionId, imageId)
}

// 任务轮询间隔由调用方控制；此处只请求一次。
export function pollJob(jobId) {
  return get('/api/chat/job?id=' + encodeURIComponent(jobId))
}
