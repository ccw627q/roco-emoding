import React, { Suspense, useContext, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { getMedals, getMeteorLive, subscribe } from '../../api'
import { InlineIcon, StatIcon, imgURL } from '../../components/icons'
import { IconsContext } from '../../context'
import { voiceRange, sizeRange, voicePct, pctHot, voiceHot } from '../../utils/format'

// S5 龙棋士 —— 进入龙棋士战斗后,实时识别内精灵、性格与其「疑似异色」概率。
// 数据源:后端 SSE type:"meteor"(见 internal/pipeline/meteor.go)。
//   data = { ts, box, state, in, star, enemy, base, mut, mutName, lv,
//            height, weight, weightPct, voice, hp, max, prob, img, bloodName, bloodIcon }
// 体重/嗓音百分位到达两端 2% 时显示奖牌提示(大块头/小不点、粗嗓门/婉转声),
// 与宠物列表、精灵蛋共用 utils/format 的口径。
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

// 六维编号(与后端 naturePos/natureNeg 一致)→ 图标键/中文名。
const STAT_KEYS = { 1: 'hp', 2: 'attack', 3: 'spAttack', 4: 'defense', 5: 'spDefense', 6: 'speed' }
const STAT_NAMES = { 1: '生命', 2: '物攻', 3: '魔攻', 4: '物防', 5: '魔防', 6: '速度' }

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

// NatStat 显示性格增益/减益对应的六维图标 + 升降箭头(图标取自游戏 pak 的六维小图)。
function NatStat({ id, up }) {
  const key = STAT_KEYS[id]
  if (!key) return null
  return (
    <span className={'meteor-nat ' + (up ? 'up' : 'down')} title={`${STAT_NAMES[id]} ${up ? '+10%' : '-10%'}`}>
      <StatIcon statKey={key} className="meteor-nat-ic" />
      <i className="meteor-nat-arrow">{up ? '↑' : '↓'}</i>
    </span>
  )
}

// MeteorCard 是「当前战斗」状态卡,全屏页与小窗(PiP)共用;compact 控制是否紧凑。
// meteor=true 时展示龙棋士专属字段(异色概率/盒子号),普通野生战只展示身高体重声音等。
function MeteorCard({ data, compact, medalIcons }) {
  const icons = useContext(IconsContext)
  const active = !!data?.in
  const meteor = data?.meteor !== false
  const mut = { label: data?.typeName || '未知', color: typeColor(data?.typeName) }
  const typeIcon = mut.label === '异色' ? (icons.shiny || data?.bloodIcon) : data?.bloodIcon
  const prob = data?.prob
  const probStr = fmtProb(prob)
  const shinyRatio = data?.shinyRatio || 0
  const shinyState = data?.shinyState || ''
  // shinyExact:进战包直接带了 battle_attr[96] 护盾上限 / [1] 内精灵生命上限,
  // 倍率 3=异色、2=普通,是实锤而非估算;否则才是按生命表倍率的疑似推断。
  const shinyExact = !!data?.shinyExact
  const shinyNote = shinyExact
    ? (shinyState === 'shiny' ? '护盾 3 倍 · 异色实锤' : '护盾 2 倍 · 非异色')
    : shinyState === 'shiny'
      ? '疑似异色'
      : shinyState === 'suspect'
        ? '存疑'
        : shinyState === 'abnormal'
          ? '异常待复核'
          : shinyState === 'impossible'
            ? '基准偏高·待复核'
            : '正常范围'
  const hp = data?.hp
  const max = data?.max
  // 内精灵实身体型/嗓音(出现即有):height 厘米、weight 克、voice 原值(-100~100)。
  const h = data?.height || 0
  const w = data?.weight || 0
  const v = data?.voice ?? 0
  const vKnown = h > 0
  const wPct = data?.weightPct
  const wTag = sizeRange(wPct)
  const vTag = vKnown ? voiceRange(v) : null
  const wTagIcon = wTag === '大块头' ? medalIcons?.[1001] : wTag === '小不点' ? medalIcons?.[1002] : ''
  const vTagIcon = vTag === '婉转声' ? medalIcons?.[1026] : vTag === '粗嗓门' ? medalIcons?.[1025] : ''
  const vPct = vKnown ? voicePct(v) : null
  const natPos = data?.naturePos || 0
  const natNeg = data?.natureNeg || 0
  const rawName = data?.enemy || data?.star || ''
  const candidates = data?.candidates || []
  const sole = candidates.length === 1 ? candidates[0] : null
  // shellPet:进战包 init_info.battle_cfg_id 锁定的内精灵身份(破壳前即确定),
  // 优先于按体型筛出的候选;有它就不再显示"疑似内精灵"。
  const shellPet = data?.shellPet || null
  const petName = shellPet?.name || (rawName === '龙棋士' ? (sole?.name || '') : (rawName || sole?.name || ''))
  const petImg = shellPet?.img || data?.img || sole?.img || ''
  const displayName = meteor ? (petName || '目标') : (data?.enemy || '目标')
  const badgeLabel = !data ? '待机' : (!meteor ? '野生' : (data.star || '奇遇'))
  const isShiny = mut.label === '异色' || shinyState === 'shiny'
  const hasMedal = !!(wTag || vTag)
  const hpPct = max > 0 && hp != null ? Math.max(0, Math.min(100, (hp / max) * 100)) : 0

  return (
    <div className={
      'meteor-card'
      + (compact ? ' meteor-card-pip' : '')
      + (active ? ' meteor-card-on' : '')
      + (isShiny ? ' meteor-card-shiny' : hasMedal ? ' meteor-card-medal' : '')
    }>
      <div className="meteor-card-top">
        <div className="meteor-card-pet">
          {petImg
            ? <img className="meteor-card-avatar" src={imgURL(petImg)} alt={displayName} />
            : <span className="meteor-card-avatar meteor-card-avatar-empty" aria-hidden="true">❖</span>}
          <div className="meteor-card-title">
            <span className="meteor-card-pet-name">{displayName}</span>
            {data?.lv > 0 && <span className="meteor-card-lv">Lv.{data.lv}</span>}
          </div>
        </div>
        <span className={'meteor-card-badge' + (active ? ' on' : '')}>
          {active && <i className="meteor-badge-dot" />}
          {badgeLabel}
        </span>
      </div>

      {meteor && !shellPet && candidates.length > 1 && (
        <div className="meteor-candidates">
          <div className="meteor-candidates-title">疑似内精灵 <span>按体型筛选</span></div>
          <div className="meteor-candidate-list">
            {candidates.map((c) => (
              <span className="meteor-candidate" key={c.id} title={c.name}>
                {c.img
                  ? <img src={imgURL(c.img)} alt={c.name} loading="lazy" />
                  : <span className="meteor-candidate-fallback">?</span>}
                <span>{c.name}</span>
              </span>
            ))}
          </div>
        </div>
      )}

      {/* 结论确定时不显示概率:破壳前是 battle_attr 两个上限的倍率,
          破壳后服务器直接下发 mutation_type(base 已非 0,身份实锤)。
          prob 为空是还没收到数据(小窗首次打开),同样不显示,免得留一行「—」。 */}
      {meteor && !shinyExact && !data?.base && prob != null && (
        <div className="meteor-card-prob">
          <span className="meteor-prob-label">异色概率</span>
          <span className="meteor-prob-wrap">
            <span className="meteor-prob">{probStr}</span>
            {shinyRatio > 0 && (
              <span
                className="meteor-prob-sub"
                title={shinyExact
                  ? `外壳护盾 ${data?.shellShield || 0} / 内精灵生命上限 ${data?.shellInner || 0} = ${shinyRatio.toFixed(2)}×`
                  : `外壳血量 ${data?.max || 0} / 正常基准 ${data?.shinyNormal || 0} = ${shinyRatio.toFixed(2)}×${data?.shinySpecies ? ` · ${data.shinySpecies}` : ''}`}
              >
                {shinyExact
                  ? `外壳 ${shinyRatio.toFixed(2)}× 内精灵生命 · ${shinyNote}`
                  : `外壳 ${shinyRatio.toFixed(2)}× 正常血量 · ${shinyNote}`}
              </span>
            )}
          </span>
        </div>
      )}

      <div className="meteor-card-feat">
        <div className="meteor-feat-grid">
          <div className="meteor-feat"><span>性格</span>
            <b className="meteor-nature">
              {data?.natureName || '—'}
              {natPos > 0 && <NatStat id={natPos} up />}
              {natNeg > 0 && <NatStat id={natNeg} />}
            </b>
          </div>
          <div className={'meteor-feat' + (isShiny ? ' hot-shiny' : '')}><span>类型</span>
            <b
              className="meteor-type"
              style={{ color: mut.color }}
              title={shinyExact
                ? `护盾 ${data?.shellShield || 0} / 内精灵生命上限 ${data?.shellInner || 0} = ${shinyRatio.toFixed(2)}× · ${shinyNote}`
                : mut.label === '异色' ? '异色' : data?.bloodName ? `血脉 ${data.bloodName}` : undefined}
            >
              <InlineIcon src={typeIcon} className="meteor-blood-ic" alt={mut.label === '异色' ? '异色' : data?.bloodName || ''} />
              {mut.label}
              {data?.bloodName && !mut.label.includes(data.bloodName) &&
                <em className="meteor-blood-name">{data.bloodName}</em>}
            </b>
          </div>
          <div className="meteor-feat meteor-feat-hp"><span>血量</span>
            <b>{max ? `${hp ?? '?'} / ${max}` : '—'}</b>
            {max > 0 && (
              <div className="meteor-hp-bar"><i style={{ width: `${hpPct}%` }} /></div>
            )}
          </div>
          <div className="meteor-feat"><span>身高</span><b>{h > 0 ? `${(h / 100).toFixed(2)} m` : '—'}</b></div>
          <div className={'meteor-feat' + (wTag ? ' hot-medal' : '')}><span>体重</span><b className={pctHot(wPct)}>
            {w > 0 ? `${(w / 1000).toFixed(3)} kg` : '—'}
            {wTag && (wTagIcon
              ? <InlineIcon src={wTagIcon} className="meteor-medal-ic" alt={wTag} />
              : <em className={'meteor-feat-tag ' + (pctHot(wPct) || '')}>{wTag}</em>)}
            {wPct != null && <em className="meteor-feat-pct">{wPct.toFixed(1)}%</em>}
          </b></div>
          <div className={'meteor-feat' + (vTag ? ' hot-medal' : '')}><span>声音</span><b className={vKnown ? voiceHot(v) : undefined}>
            {vKnown ? `${v}` : '—'}
            {vTag && (vTagIcon
              ? <InlineIcon src={vTagIcon} className="meteor-medal-ic" alt={vTag} />
              : <em className={'meteor-feat-tag ' + (vTag === '婉转声' ? 'val-hot-hi' : 'val-hot-lo')}>{vTag}</em>)}
            {vKnown && vPct != null && <em className="meteor-feat-pct">{vPct.toFixed(1)}%</em>}
          </b></div>
        </div>
      </div>

    </div>
  )
}

// useMeteorPip —— 小窗(置顶显示)。
// Android 壳里用系统悬浮窗(EmoNative.toggleOverlay),可盖在游戏上并调透明度;
// 悬浮窗页面由 Activity 在加载完成后派发 emoding:pip,这里只渲染紧凑卡片。
// 浏览器(Chrome 116+)仍走 Document Picture-in-Picture,把卡片 portal 进小窗。
function useMeteorPip() {
  // 悬浮窗页面(?overlay=1)一进来就只渲染紧凑卡片,不等原生的 pip 事件。
  const overlayMode = typeof window !== 'undefined' && new URLSearchParams(window.location.search).has('overlay')
  const [open, setOpen] = useState(false)
  const [target, setTarget] = useState(null)
  const [nativePip, setNativePip] = useState(overlayMode)
  const [nativeOverlay, setNativeOverlay] = useState(false)
  const winRef = useRef(null)
  const [cPipOn, setCPipOn] = useState(false)   // 手机浏览器:canvas 画中画是否在跑
  const cPipRef = useRef(null)
  const native = typeof window !== 'undefined' ? window.EmoNative : null

  useEffect(() => {
    const onIn = () => { setNativePip(true); setOpen(true) }
    const onOut = () => { setNativePip(false); setOpen(false) }
    window.addEventListener('emoding:pip', onIn)
    window.addEventListener('emoding:pip-exit', onOut)
    return () => {
      window.removeEventListener('emoding:pip', onIn)
      window.removeEventListener('emoding:pip-exit', onOut)
    }
  }, [])

  // 原生悬浮窗开在 Activity 里,页面这边轮询一下状态,好让按钮显示开关态。
  useEffect(() => {
    if (!native) return
    const tick = () => { try { setNativeOverlay(!!native.overlayOn()) } catch { /* 原生未就绪 */ } }
    tick()
    const id = setInterval(tick, 1500)
    return () => clearInterval(id)
  }, [native])

  // 手机浏览器(iOS Safari 等)没有 Document PiP,退而求其次:
  // 每秒把卡片截成画面画进 canvas,再用 canvas.captureStream() 喂给静音 <video> 进系统画中画。
  // 小窗里是视频画面,只能看不能点;切到游戏后仍浮在最上层。
  const canvasPipOk = (() => {
    if (typeof document === 'undefined') return false
    const c = document.createElement('canvas')
    if (!c.captureStream) return false
    const v = document.createElement('video')
    return typeof v.webkitSetPresentationMode === 'function' || !!document.pictureInPictureEnabled
  })()

  const stopCanvasPip = () => {
    const o = cPipRef.current
    if (!o) return
    cPipRef.current = null
    setCPipOn(false)
    o.stop()
  }

  // 注意:这里必须全程同步。iOS 只在用户手势里允许进画中画,任何 await 都会让手势失效——
  // 表现就是「页面里能看到小视频,切到别的 App 就没了」。截图库改为进画中画之后再加载。
  const startCanvasPip = () => {
    // 优先截离屏的紧凑卡(.meteor-pip-src),没有再退到页面上的大卡/等待块。
    const pickSource = () => document.querySelector('.meteor-pip-src .meteor-card')
      || document.querySelector('.meteor-pip-src .meteor-wait')
      || document.querySelector('.meteor-card') || document.querySelector('.meteor-wait')
    if (!pickSource()) { alert('页面还没准备好，稍后再试'); return }

    // 画布宽高按卡片自身比例来:固定竖版画布塞一张矮卡片,画中画上下就会留大片黑边。
    const r0 = pickSource().getBoundingClientRect()
    const canvas = document.createElement('canvas')
    canvas.width = 720
    canvas.height = Math.max(120, Math.round(720 * (r0.height || 1) / (r0.width || 1)))
    const ctx = canvas.getContext('2d')
    ctx.fillStyle = '#12161c'
    ctx.fillRect(0, 0, canvas.width, canvas.height)

    const video = document.createElement('video')
    video.muted = true
    video.autoplay = true
    video.playsInline = true
    video.setAttribute('playsinline', '')
    video.setAttribute('webkit-playsinline', '')
    video.disablePictureInPicture = false
    video.style.cssText = 'position:fixed;left:0;top:0;width:1px;height:1px;opacity:0;pointer-events:none'
    document.body.appendChild(video)

    // 掺一条静音音轨:iOS 对「只有画面」的媒体常常不给画中画,带音轨更稳;
    // 同时 Safari 会认为页面在播放媒体,切后台也更容易保住不被挂起。
    let ac = null
    let stream = canvas.captureStream(1)
    try {
      const AC = window.AudioContext || window.webkitAudioContext
      ac = new AC()
      const osc = ac.createOscillator()
      const gain = ac.createGain()
      gain.gain.value = 0
      const dest = ac.createMediaStreamDestination()
      osc.connect(gain)
      gain.connect(dest)
      osc.start()
      stream = new MediaStream([...stream.getVideoTracks(), ...dest.stream.getAudioTracks()])
      ac.resume?.()
    } catch { ac = null }

    video.srcObject = stream
    const playing = video.play()
    try {
      if (video.webkitSetPresentationMode) video.webkitSetPresentationMode('picture-in-picture')
      else if (video.requestPictureInPicture) video.requestPictureInPicture()
    } catch { /* 交给下面的兜底提示 */ }

    let stopped = false
    let timer = 0
    cPipRef.current = {
      stop: () => {
        stopped = true
        clearInterval(timer)
        try { video.pause() } catch { /* 忽略 */ }
        try { video.srcObject = null } catch { /* 忽略 */ }
        video.remove()
        try { ac?.close() } catch { /* 忽略 */ }
      },
    }
    setCPipOn(true)
    playing.catch(() => {})

    // 开始播放后再补一次:有些 iOS 版本要等媒体真正 playing 才肯切画中画。
    video.addEventListener('playing', () => {
      if (!cPipRef.current) return
      try {
        if (video.webkitPresentationMode === 'inline') video.webkitSetPresentationMode?.('picture-in-picture')
      } catch { /* 忽略 */ }
    }, { once: true })

    // 截图库异步加载放最后,不影响上面的手势链。
    import('html-to-image').then(({ toCanvas }) => {
      const paint = async () => {
        if (stopped) return
        const el = pickSource()
        if (!el) return
        try {
          // 卡片高度会变(等待 → 战斗),比例差得多时跟着改画布,避免重新出现黑边
          const rect = el.getBoundingClientRect()
          if (rect.width > 0) {
            const want = Math.max(120, Math.min(1600, Math.round(720 * rect.height / rect.width)))
            if (Math.abs(want - canvas.height) > canvas.height * 0.12) canvas.height = want
          }
          const snap = await toCanvas(el, { pixelRatio: 2, backgroundColor: '#12161c' })
          ctx.fillStyle = '#12161c'
          ctx.fillRect(0, 0, canvas.width, canvas.height)
          ctx.drawImage(snap, 0, 0, canvas.width, canvas.height)
        } catch { /* 单帧失败忽略,下一帧再试 */ }
      }
      paint()
      timer = setInterval(paint, 1000)
    }).catch(() => {})

    // 1.5 秒后确认是否真的进了画中画;没进就把视频露出来,让用户手动点画中画按钮
    setTimeout(() => {
      if (!cPipRef.current) return
      const mode = video.webkitPresentationMode
      const inPip = mode ? mode === 'picture-in-picture' : document.pictureInPictureElement === video
      if (!inPip) {
        video.controls = true
        video.style.cssText =
          'position:fixed;right:8px;bottom:72px;width:132px;opacity:1;pointer-events:auto;z-index:9999'
        alert('没能自动进入画中画：点右下角小视频上的画中画按钮')
      }
    }, 1500)

    video.addEventListener('webkitpresentationmodechanged', () => {
      if (video.webkitPresentationMode === 'inline') stopCanvasPip()
    })
  }

  const toggle = async () => {
    if (native) { try { native.toggleOverlay() } catch { /* 忽略 */ } return }
    if (cPipRef.current) { stopCanvasPip(); return }
    if (winRef.current) { winRef.current.close(); return }
    if (!('documentPictureInPicture' in window)) {
      if (!canvasPipOk) { alert('这个浏览器不支持画中画'); return }
      try { startCanvasPip() } catch (e) { alert('画中画启动失败: ' + (e?.message || e)) }
      return
    }
    const pip = await documentPictureInPicture.requestWindow({ width: 370, height: 540 })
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

  useEffect(() => () => {
    winRef.current?.close()
    cPipRef.current?.stop()
    cPipRef.current = null
  }, [])
  const supported = !!native
    || (typeof window !== 'undefined' && 'documentPictureInPicture' in window)
    || canvasPipOk
  // canvas PiP 场景(iOS 等):页面渲染一张离屏紧凑卡作为小窗画面源。
  const canvasPip = canvasPipOk && !native && !('documentPictureInPicture' in window)
  return { open: native ? nativeOverlay : (open || cPipOn), toggle, supported, target, nativePip, canvasPip }
}

// 画中画小窗里的地图:直接用地图页本体(embedded),这样控制面板勾了什么图层,
// 小窗就画什么图层。OpenSeadragon 较重,只在打开桌面画中画时加载。
const MapPage = React.lazy(() => import('../map/MapPage'))

export default function Meteor() {
  const [live, setLive] = useState(null)         // 最近一条 meteor 状态
  const [history, setHistory] = useState([])     // 结算(击破)日志,最新的在前
  const [listening, setListening] = useState(true)
  const [medalIcons, setMedalIcons] = useState({})
  const { open, toggle, supported, target, nativePip, canvasPip } = useMeteorPip()

  useEffect(() => {
    getMedals().then((list) => {
      const m = {}
      for (const medal of list || []) m[medal.id] = medal.icon
      setMedalIcons(m)
    }).catch(() => {})
  }, [])

  useEffect(() => {
    // 服务端快照兜底:进页面/SSE 重连时即时回显当前战斗卡,不必等下一条广播
    // (WKWebView 切后台后 EventSource 可能僵尸,错过广播就一直等待战斗)。
    const pull = () => getMeteorLive().then((d) => {
      if (!d) return
      setLive(d.meteor === false && d.state === 'done' && !d.in ? null : d)
    }).catch(() => {})
    pull()
    // 实现在击破结算(done/in=false)后,把结果归档到历史
    const unsub = subscribe((m) => {
      if (m.type === 'open') { pull(); return }
      if (m.type !== 'meteor' || !m.data) return
      const d = m.data
      if (d.meteor === false) {
        // 普通野生/PVE 战只在战斗期间占卡,结束后清掉;不记入龙棋士战斗记录。
        setLive(d.state === 'done' && !d.in ? null : d)
        return
      }
      setLive(d)
      const finished = d.state === 'done' && !d.in
      if (finished && d.box && d.box > 0) {
        setHistory((prev) => {
          // 按 box 编号去重(同一发击破只记一次),新的置顶
          const rest = prev.filter((h) => h.box !== d.box)
          return [{ box: d.box, star: d.star, enemy: d.enemy, typeName: d.typeName,
            nature: d.nature, natureName: d.natureName, prob: d.prob, max: d.max, ts: d.ts }, ...rest].slice(0, 50)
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

  // Android 壳会把 B 设备(局域网转发)要填的 SOCKS5 地址带出来。
  const socksAddr = (() => {
    try {
      const n = typeof window !== 'undefined' ? window.EmoNative : null
      return n && n.socksAddr ? String(n.socksAddr() || '') : ''
    } catch {
      return ''
    }
  })()

  // Android 画中画:小窗里只留紧凑卡片,铺满窗口,避免整页缩放看不清。
  if (nativePip) {
    return (
      <div className="meteor-page meteor-pip-only">
        <MeteorCard data={live} compact medalIcons={medalIcons} />
      </div>
    )
  }

  return (
    <div className="meteor-page">
      <div className="meteor-head">
        <h2>S5 龙棋士</h2>
        <div className="meteor-head-side">
          {(!live || live.meteor !== false) && (
            <span className="meteor-count" title={live?.enemy || '等待龙棋士'}>
              当前龙棋士
              {(live?.img || (live?.candidates?.length === 1 ? live.candidates[0].img : '')) && (
                <img className="meteor-count-avatar"
                  src={imgURL(live?.img || live.candidates[0].img)} alt={live?.enemy || ''} />
              )}
            </span>
          )}
          <button className="btn btn-icon" onClick={refresh} title="清除当前展示(等待下一次击破)">↻</button>
          {supported && (
            <button className={'btn btn-icon' + (open ? ' btn-on' : '')} onClick={toggle}
              title="画中画:置顶显示,可盖在游戏上(手机浏览器里只能看不能点)">🪟</button>
          )}
          <span className={'meteor-listen' + (listening ? ' on' : '')}
            onClick={() => setListening((v) => !v)} title="实时监听开关">
            <span className="meteor-listen-dot" />实时监听
          </span>
        </div>
      </div>

      {socksAddr && (
        <div className="meteor-socks muted" title="B 设备(如 iPhone 的 Quantumult X)填这个 SOCKS5 服务器,把游戏流量转过来解析">
          B 端接入(socks5):{socksAddr}
        </div>
      )}

      {active || live ? (
        <MeteorCard data={live} medalIcons={medalIcons} />
      ) : (
        <div className="meteor-wait">
          <div className="meteor-spinner" />
          <div className="meteor-wait-text">等待战斗</div>
          <div className="meteor-wait-sub muted">
            进入野生或 S5 龙棋士战斗后,这里会实时显示敌方身高、体重、声音与性格
          </div>
        </div>
      )}

      {history.length > 0 && (
        <div className="meteor-history">
          <div className="meteor-history-title">战斗记录</div>
          <div className="meteor-history-list">
            {history.map((h) => (
              <div className="meteor-history-item" key={h.box}>
                <span className="meteor-history-box">#{h.box}</span>
                <span className="meteor-history-star">{h.star || '龙棋士'}</span>
                <span className="meteor-history-enemy">{h.enemy || '—'}</span>
                <span className="meteor-history-nature">{h.natureName || '—'}</span>
                <span className="meteor-history-mut" style={{ color: typeColor(h.typeName) }}>{h.typeName || '未知'}</span>
                <span className="meteor-history-prob">{fmtProb(h.prob)}</span>
                <span className="meteor-history-time muted">{relTime(h.ts)}</span>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* iOS 画中画:离屏渲染一张紧凑卡,小窗截的是它而不是页面上的大卡,画面更紧凑。 */}
      {canvasPip && (
        <div className="meteor-pip-src" aria-hidden="true">
          {live ? (
            <MeteorCard data={live} compact medalIcons={medalIcons} />
          ) : (
            <div className="meteor-wait">
              <div className="meteor-spinner" />
              <div className="meteor-wait-text">等待战斗</div>
            </div>
          )}
        </div>
      )}

      {/* 桌面文档画中画:上半部小地图、下半部棋子信息,边看地图边看特征。 */}
      {target && createPortal(
        <div className="meteor-docpip">
          <div className="meteor-docpip-map">
            <Suspense fallback={<div className="meteor-docpip-loading muted">加载地图…</div>}>
              <MapPage embedded />
            </Suspense>
          </div>
          <div className="meteor-docpip-card">
            <MeteorCard data={live} medalIcons={medalIcons} />
          </div>
        </div>,
        target,
      )}
    </div>
  )
}