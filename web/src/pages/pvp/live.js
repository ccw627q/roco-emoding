import { subscribe } from '../../api'

// PVP 实时状态缓存:SSE 订阅放在模块级,切到其它 tab 也不断开,
// 返回 PVP 时先用缓存立即还原,再继续接收后续回合。
const cache = new Map()
const subs = new Set()
let started = false

function ensure() {
  if (started) return
  started = true
  subscribe((m) => {
    if (m.type !== 'pvp' || !m.data) return
    const key = m.account || ''
    cache.set(key, m.data)
    for (const fn of [...subs]) {
      try { fn(key, m.data) } catch { /* 单个订阅者出错不影响其它 */ }
    }
  })
}

export function getLivePvp(account) {
  ensure()
  return cache.get(account || '') || null
}

export function subscribeLivePvp(account, fn) {
  ensure()
  const wrapped = (key, data) => {
    if (!account || key === account) fn(data)
  }
  subs.add(wrapped)
  return () => { subs.delete(wrapped) }
}

export function clearLivePvp(account) {
  cache.delete(account || '')
}
