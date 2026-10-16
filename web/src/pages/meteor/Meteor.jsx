import React, { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { subscribe } from '../../api'

// S4 陨石识别 —— 打碎 白月/紫月 陨石后,实时识别内精灵与其「疑似异色」概率。
// 数据源:后端 SSE type:"meteor"(见 internal/pipeline/meteor.go)。
//   data = { ts, box, state, in, star, enemy, base, mut, mutName, lv,
//            height, weight, weightPct, hp, max, prob }
// 概率口径:异色陨星实测血量约 645,普通/污染约 430-460;血量越高越像异色
// (≤470→0%、≥610→100%,中间线性插值),详见 backend meteorProb。

// 陨石类型 → 配色;类型名由后端 meteorType(mut,blood) 权威给出(异色/污染/奇异/混乱·X/普通)。
function typeColor(t) {
  if (!t) return '#8b949e'
  if (t === '异色') return '#f8519a'
  if (t === '污染') return '#9d6bf5'
  if (t === '奇异') return '#58a6ff'
  if (t.indexOf('混乱') === 0) return '#f0883e'
  return '#8b949e'
}

function fmtProb(p) {
  if (p === null || p === undefined) return '—'
  return (Math.min(Math.max(p, 0), 1) * 100).toFixed(1) + '%'
}

function relTime(ts) {
  if (!ts) return ''
  const d = Math.floor(Date.now() / 1000 - ts)
  if (d < 5) return '刚刚'
  if (d < 60) return `${d} 秒前`
  const m = Math.floor(d / 60)
  return `${m} 分前`
}

// MeteorCard 是「当前陨石」状态卡,全屏页与小窗(PiP)共用;compact 控制是否紧凑。
function MeteorCard({ data, compact }) {
  const active = !!data?.in
  const star = data?.star || '未知陨石'
  const mut = { label: data?.typeName || '未知', color: typeColor(data?.typeName) }
  const prob = data?.prob
  const probStr = fmtProb(prob)
  const hp = data?.hp
  const max = data?.max
  // 内精灵实身体型/嗓音(出现即有):height 厘米、weight 克、voice 原值(-100~100)。
  const h = data?.height || 0
  const w = data?.weight || 0
  const v = data?.voice ?? 0

  return (
    <div className={'meteor-card' + (compact ? ' meteor-card-pip' : '') + (active ? ' meteor-card-on' : '')}>
      <div className="meteor-card-top">
        <span className="meteor-card-label">当前陨石</span>
        <span className="meteor-card-box">{data?.box ?? 0}</span>
      </div>

      <div className="meteor-card-prob">
        <span className="meteor-prob-label">异色概率</span>
        <span className="meteor-prob">{probStr}</span>
      </div>

      <div className="meteor-card-feat">
        <div className="meteor-feat-title">击破特征</div>
        <div className="meteor-feat-grid">
          <div className="meteor-feat"><span>陨石</span><b>{star}</b></div>
          <div className="meteor-feat"><span>类型</span><b style={{ color: mut.color }}>{mut.label}</b></div>
          <div className="meteor-feat"><span>血量</span><b>{max ? `${hp ?? '?'} / ${max}` : '—'}</b></div>
          <div className="meteor-feat"><span>身高</span><b>{h > 0 ? `${(h / 100).toFixed(2)} m` : '—'}</b></div>
          <div className="meteor-feat"><span>体重</span><b>{w > 0 ? `${(w / 1000).toFixed(3)} kg` : '—'}
            {data?.weightPct != null && <em className="meteor-weight-pct">{data.weightPct.toFixed(1)}%</em>}
          </b></div>
          <div className="meteor-feat"><span>声音</span><b>{h > 0 ? `${v}` : '—'}</b></div>
        </div>
      </div>

      <div className={'meteor-card-status' + (active ? ' on' : '')}>
        {active ? <><span className="meteor-dot" /> 打击中</> : '等待击破结果'}
      </div>
    </div>
  )
}

// useMeteorPip —— Chrome Document Picture-in-Picture 小窗(Chrome 116+)。
// 返回 { open, toggle, supported, target }:target 为小窗 document.body,
// 页面用 createPortal 把紧凑卡片渲染进去。
function useMeteorPip() {
  const [open, setOpen] = useState(false)
  const [target, setTarget] = useState(null)
  const winRef = useRef(null)

  const toggle = async () => {
    if (winRef.current) { winRef.current.close(); return }
    if (!('documentPictureInPicture' in window)) {
      alert('需要 Chrome 116+ 才能使用陨石识别小窗')
      return
    }
    const pip = await documentPictureInPicture.requestWindow({ width: 380, height: 460 })
    winRef.current = pip
    // 复制当前页样式到小窗,复用 meteor.css 的全部样式
    ;[...document.styleSheets].forEach((sheet) => {
      try {
        const css = [...sheet.cssRules].map((r) => r.cssText).join('\n')
        const s = pip.document.createElement('style')
        s.textContent = css
        pip.document.head.appendChild(s)
      } catch {
        if (sheet.href) {
          const l = pip.document.createElement('link')
          l.rel = 'stylesheet'; l.href = sheet.href
          pip.document.head.appendChild(l)
        }
      }
    })
    pip.document.documentElement.style.cssText = 'height:100%'
    pip.document.body.style.cssText =
      'margin:0;height:100%;overflow:hidden;background:#0d1117;overscroll-behavior:contain'
    setTarget(pip.document.body)
    setOpen(true)
    pip.addEventListener('pagehide', () => {
      setTarget(null); setOpen(false); winRef.current = null
    })
  }

  useEffect(() => () => { winRef.current?.close() }, [])
  const supported = typeof window !== 'undefined' && 'documentPictureInPicture' in window
  return { open, toggle, supported, target }
}

export default function Meteor() {
  const [live, setLive] = useState(null)         // 最近一条 meteor 状态
  const [history, setHistory] = useState([])     // 结算(击破)日志,最新的在前
  const [listening, setListening] = useState(true)
  const { open, toggle, supported, target } = useMeteorPip()

  useEffect(() => {
    // 实现在击破结算(done/in=false)后,把结果归档到历史
    const unsub = subscribe((m) => {
      if (m.type !== 'meteor' || !m.data) return
      setLive(m.data)
      const d = m.data
      const finished = d.state === 'done' && !d.in
      if (finished && d.box && d.box > 0) {
        setHistory((prev) => {
          // 按 box 编号去重(同一发击破只记一次),新的置顶
          const rest = prev.filter((h) => h.box !== d.box)
          return [{ box: d.box, star: d.star, enemy: d.enemy, typeName: d.typeName,
            prob: d.prob, max: d.max, ts: d.ts }, ...rest].slice(0, 50)
        })
      }
    })
    return unsub
  }, [])

  const refresh = () => {
    // 后端不落盘,刷新即清掉当前展示、回到等待态(监听持续)
    setLive(null)
  }

  const active = !!live?.in
  const box = live?.box ?? 0

  return (
    <div className="meteor-page">
      <div className="meteor-head">
        <h2>S4 陨石识别</h2>
        <div className="meteor-head-side">
          <span className="meteor-count">当前陨石 <b>{box}</b></span>
          <button className="btn btn-icon" onClick={refresh} title="清除当前展示(等待下一次击破)">↻</button>
          {supported && (
            <button className={'btn btn-icon' + (open ? ' btn-on' : '')} onClick={toggle}
              title="画中画小窗(置顶显示)">🪟</button>
          )}
          <span className={'meteor-listen' + (listening ? ' on' : '')}
            onClick={() => setListening((v) => !v)} title="实时监听开关">
            <span className="meteor-listen-dot" />实时监听
          </span>
        </div>
      </div>

      {active || live ? (
        <MeteorCard data={live} />
      ) : (
        <div className="meteor-wait">
          <div className="meteor-spinner" />
          <div className="meteor-wait-text">等待击破陨石</div>
          <div className="meteor-wait-sub muted">
            打碎 白月/紫月 陨石后,这里会实时显示内精灵与其疑似异色概率
          </div>
        </div>
      )}

      {history.length > 0 && (
        <div className="meteor-history">
          <div className="meteor-history-title">击破记录</div>
          <div className="meteor-history-list">
            {history.map((h) => (
              <div className="meteor-history-item" key={h.box}>
                <span className="meteor-history-box">#{h.box}</span>
                <span className="meteor-history-star">{h.star || '陨石'}</span>
                <span className="meteor-history-enemy">{h.enemy || '—'}</span>
                <span className="meteor-history-mut" style={{ color: typeColor(h.typeName) }}>{h.typeName || '未知'}</span>
                <span className="meteor-history-prob">{fmtProb(h.prob)}</span>
                <span className="meteor-history-time muted">{relTime(h.ts)}</span>
              </div>
            ))}
          </div>
        </div>
      )}

      {target && createPortal(<MeteorCard data={live} compact />, target)}
    </div>
  )
}