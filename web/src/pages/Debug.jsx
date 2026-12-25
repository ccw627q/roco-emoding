import React, { useState, useEffect, useRef, useContext, useMemo } from 'react'
import { subscribe } from '../api'
import { AccountContext } from '../context'
import { useStoredJSON } from '../hooks/useStoredState'
import { fmtClock } from '../utils/format'

// 默认忽略高频且无分析价值的场景 NPC 位置同步(每秒多条,会淹没事件流)。
// localStorage 无该键时用默认值;用户清空后存 [] 且不再回落默认。
const DEFAULT_IGNORED = ['ZONE_SCENE_SET_NPC_POS_REQ', 'ZONE_SCENE_SET_NPC_POS_RSP', 'ZONE_SCENE_PLAY_ACTS_NOTIFY']

const fmtOp = (op) => '0x' + op.toString(16).padStart(4, '0')
const fmtHex = (hex) => { if (!hex) return ''; const pairs = hex.match(/.{1,2}/g) || []; return pairs.slice(0, 16).join(' ') + (pairs.length > 16 ? '…' : '') }

export default function Debug() {
  const account = useContext(AccountContext)
  const [rows, setRows] = useState([])
  const [scanStats, setScanStats] = useState(null)
  const [statsOpen, setStatsOpen] = useState(false)
  const [paused, setPaused] = useState(false)
  const [filter, setFilter] = useState('')
  const [scanSort, setScanSort] = useState('unhandled')
  const [ignored, setIgnored] = useStoredJSON(localStorage, 'debugIgnore', DEFAULT_IGNORED)
  // 忽略集合放进 ref,避免每次增删都重新订阅;订阅回调里以名称精确匹配丢弃。
  const ignoredRef = useRef(ignored)
  ignoredRef.current = ignored

  // 仅本页(且未暂停)才订阅高频 debug 流;暂停 = 关闭连接,服务端随之停止推送,而非前端丢弃。
  // account 变化时重订阅(切换账号后只看新账号的流量)。
  // 同一条 SSE 连接既收 debug(逐条事件流)也收 scan(聚合统计),在回调里按 type 分流。
  useEffect(() => {
    if (paused) return
    return subscribe((m) => {
      if (m.type === 'scan') {
        setScanStats(m.data)
        return
      }
      if (m.type !== 'debug') return
      if (ignoredRef.current.includes(m.data.name)) return // 忽略的 opcode 直接不入缓冲,避免挤掉有用事件
      setRows((r) => [m.data, ...r].slice(0, 800))
    }, { debug: true })
  }, [paused, account])

  const addIgnore = (name) => { if (name) setIgnored((s) => (s.includes(name) ? s : [...s, name])) }
  const removeIgnore = (name) => setIgnored((s) => s.filter((n) => n !== name))

  const q = filter.trim().toLowerCase()
  const shown = q
    ? rows.filter((r) => (r.name || '').toLowerCase().includes(q) || (r.opcode || '').toLowerCase().includes(q))
    : rows

  const handledMap = useMemo(() => {
    const map = new Map()
    if (scanStats?.stats) {
      for (const s of scanStats.stats) {
        map.set(fmtOp(s.opcode).toLowerCase(), !!s.handled)
      }
    }
    return map
  }, [scanStats])

  const sortedStats = useMemo(() => {
    if (!scanStats?.stats) return []
    let list = [...scanStats.stats]
    if (q) {
      list = list.filter((s) => s.name.toLowerCase().includes(q) || fmtOp(s.opcode).includes(q))
    }
    if (scanSort === 'unhandled') {
      list.sort((a, b) => {
        if (a.handled !== b.handled) return a.handled ? 1 : -1
        return (b.s2c + b.c2s) - (a.s2c + a.c2s)
      })
    } else if (scanSort === 'count') {
      list.sort((a, b) => (b.s2c + b.c2s) - (a.s2c + a.c2s))
    } else if (scanSort === 'opcode') {
      list.sort((a, b) => a.opcode - b.opcode)
    }
    return list
  }, [scanStats, q, scanSort])

  const handledCount = scanStats?.stats?.filter((s) => s.handled).length || 0

  return (
    <div>
      <div className="toolbar">
        <span className="muted toolbar-hint">实时事件流</span>
        <div className="spacer" />
        <input className="input" style={{ maxWidth: 240 }} placeholder="过滤名称 / opcode" value={filter} onChange={(e) => setFilter(e.target.value)} />
        <button className="btn" onClick={() => setPaused((p) => !p)}>{paused ? '继续' : '暂停'}</button>
        <button className="btn" onClick={() => setRows([])}>清空</button>
      </div>

      <div className="scan-panel">
        <div className="scan-summary">
          <span className="scan-label">扫描统计</span>
          <span>总消息 <strong>{scanStats?.total ?? 0}</strong></span>
          <span>已处理 <strong className="scan-ok">{handledCount}</strong></span>
          <span>未处理 <strong className="scan-warn">{scanStats?.unhandled ?? 0}</strong></span>
          <div className="spacer" />
          {statsOpen && (
            <select className="input scan-sort" value={scanSort} onChange={(e) => setScanSort(e.target.value)}>
              <option value="unhandled">未处理优先</option>
              <option value="count">按数量降序</option>
              <option value="opcode">按 opcode 升序</option>
            </select>
          )}
          <button type="button" className="btn scan-toggle" onClick={() => setStatsOpen((o) => !o)}>
            {statsOpen ? '收起明细 ▴' : '展开明细 ▾'}
          </button>
        </div>

        {statsOpen && (
          <div className="table-wrap scan-detail" style={{ display: 'block' }}>
            <table className="debug-table scan-table">
              <thead>
                <tr>
                  <th>Opcode</th>
                  <th>名称</th>
                  <th>S2C</th>
                  <th>C2S</th>
                  <th>大小</th>
                  <th>Payload (前 16 字节)</th>
                  <th>状态</th>
                </tr>
              </thead>
              <tbody>
                {sortedStats.map((s) => (
                  <tr key={s.opcode} className={s.handled ? 'scan-handled' : 'scan-unhandled'}>
                    <td className="dbg-op">{fmtOp(s.opcode)}</td>
                    <td className="dbg-name">{s.name}</td>
                    <td className="dir-s2c">{s.s2c || ''}</td>
                    <td className="dir-c2s">{s.c2s || ''}</td>
                    <td className="muted">{s.sampleLen}</td>
                    <td className="dbg-hex" title={s.sampleHex ? s.sampleHex.match(/.{1,2}/g).join(' ') : ''}>{fmtHex(s.sampleHex)}</td>
                    <td>{s.handled ? <span className="scan-ok">✓ 已处理</span> : <span className="scan-warn">✗ 未处理</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {sortedStats.length === 0 && <div className="empty">等待数据…(需要后端正在抓包/回放,统计每 3 秒更新一次)</div>}
          </div>
        )}
      </div>

      {ignored.length > 0 && (
        <div className="ignore-bar">
          <span className="muted">已忽略:</span>
          {ignored.map((n) => (
            <span key={n} className="chip on" title="点击取消忽略" onClick={() => removeIgnore(n)}>{n} ✕</span>
          ))}
        </div>
      )}

      <div className="table-wrap" style={{ display: 'block' }}>
        <table className="debug-table">
          <tbody>
            {shown.map((r, i) => {
              const opKey = (r.opcode || '').toLowerCase()
              const hasState = handledMap.has(opKey)
              const handled = handledMap.get(opKey)
              return (
                <tr key={i}>
                  <td className="muted dbg-time">{fmtClock(r.time)}</td>
                  <td className={r.dir === 'c2s' ? 'dir-c2s' : 'dir-s2c'}>{r.dir}</td>
                  <td className="muted dbg-acct">{(r.account || '').replace(/^ip:/, '')}</td>
                  <td className="dbg-op">{r.opcode}</td>
                  <td className="dbg-name">{r.name}</td>
                  <td className="dbg-state">
                    {hasState && (handled
                      ? <span className="scan-ok" title="已处理">✓</span>
                      : <span className="scan-warn" title="未处理">✗</span>)}
                  </td>
                  <td><button className="btn-ignore" title="忽略该事件" onClick={() => addIgnore(r.name)}>🚫</button></td>
                </tr>
              )
            })}
          </tbody>
        </table>
        {shown.length === 0 && <div className="empty">等待事件…(需要后端正在抓包/回放)</div>}
      </div>
    </div>
  )
}
