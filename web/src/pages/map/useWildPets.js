import { useState, useEffect, useRef, useMemo } from 'react'
import { getWildPets, subscribe } from '../../api'

// —— 野生宠物图层 ——
// 与 POI 图层不同,这几个**不是固定点位**:野生宠会刷新、被别人抓走,只有走进 AOI 才知道它在。
// 后端从周边实体快照与 AOI 通知里挑出可丢球捕捉的野生宠推过来(见 internal/pipeline/wildpets.go),
// 前端按勾选过滤出可绘制的标记。
//
// 类别细分:
//   - WILD_LAYERS 按后端 kinds 命中(异色/炫彩 / 污染 / 全部野生),用 kind 匹配;
//   - MEDALS 按 p.voice / p.weightPct 现算(全网奖牌区分 gte/lte 与字段),奖牌加减
//     不用改后端协议;
//   - 隐藏精灵按种类名多选(LS_HIDDEN),被隐藏的种类不画、不计数、不发提醒。
//
// 存储键带版本号:图层键在这一版整体改过(glass/colorful/shiny/nightmare →
// mutation/pollution/voice),沿用旧键会让浏览器里存着旧选择的人一个图层都不开,
// 与「异色/炫彩默认勾选」相悖。
const LS_LAYERS = 'map.wildLayers.v3'
const LS_MEDALS = 'map.wildMedals.v7'
const LS_MEDAL_MODE = 'map.wildMedalMode.v1' // 'and' | 'or'
const LS_NOTIFY = 'map.wildNotify.v1'
const LS_HIDDEN = 'map.wildHidden.v1' // 按种类名隐藏,跨场景生效

const loadLayers = () => {
  try {
    const v = JSON.parse(localStorage.getItem(LS_LAYERS))
    return Array.isArray(v) ? v : null
  } catch { return null }
}
const defaultLayers = () => WILD_LAYERS.filter((l) => l.on).map((l) => l.k)

// 隐藏精灵按种类名归类:同名形态一起隐藏,侧栏里也按名字展示。
// 名字缺失(名称表未收录)时退回 cfgId,避免所有未知宠物挤成一个「全部隐藏」。
const speciesKey = (p) => p.n || (p.cfgId ? '#' + p.cfgId : '未知精灵')

const loadHidden = () => {
  try {
    const v = JSON.parse(localStorage.getItem(LS_HIDDEN))
    return new Set(Array.isArray(v) ? v.filter((s) => typeof s === 'string' && s) : [])
  } catch { return new Set() }
}

// 基本图层(后端 kinds 匹配)。按稀有度从高到低排。
// `color` 同时用作侧栏色点与地图标记描边(见 wildRing)。
export const WILD_LAYERS = [
  { k: 'all',       n: '全部野生',  kinds: ['wild'], color: '#bbb' },
  { k: 'mutation',  n: '异色/炫彩', kinds: ['shiny', 'colorful'], color: '#7ad3ff', on: true },
  { k: 'pollution', n: '污染',      kinds: ['pollution'], color: '#c792ea' },
]

// 奖牌(前端按 p.voice / p.weightPct 现算)
//   cmp 'gte'|'lte'  阈值方向
//   valKey           取 p[valKey] 比较
//   slider [min, max, step]
//   on               默认勾选状态
//   def              默认阈值(滑块初始值)
export const MEDALS = [
  { k: 'big',   n: '大块头', color: '#ff5252', cmp: 'gte', valKey: 'weightPct', slider: [0,    100, 1], on: false, def: 98  },
  { k: 'small', n: '小不点', color: '#ffb74d', cmp: 'lte', valKey: 'weightPct', slider: [0,    100, 1], on: false, def: 2   },
  { k: 'voice', n: '婉转声', color: '#66bb6a', cmp: 'gte', valKey: 'voice',     slider: [-100, 100, 1], on: false, def: 98  },
  { k: 'rough', n: '粗嗓门', color: '#5b9bd5', cmp: 'lte', valKey: 'voice',     slider: [-100, 100, 1], on: false, def: -98 },
]

// medalThreshold 工具:读/写 localStorage 持久化的奖牌阈值。
const loadMedalStates = () => {
  let raw
  try { raw = JSON.parse(localStorage.getItem(LS_MEDALS)) } catch { raw = null }
  const m = {}
  MEDALS.forEach((md) => {
    const v = raw && raw[md.k]
    const enabled = v == null ? md.on : !!v.enabled
    const threshold = v == null ? md.def : clamp(Number(v.threshold), md.slider[0], md.slider[1])
    m[md.k] = { enabled, threshold }
  })
  return m
}
const clamp = (v, lo, hi) => Number.isFinite(v) ? Math.max(lo, Math.min(hi, v)) : lo

// 「稀有」:命中异色/炫彩、污染、任一勾选奖牌 => 算「稀有」,用在稀有提醒里。
// 普通野生宠(如满地图的珀尔鼬)不被提醒打扰。
export function isRarePet(p, medalStates) {
  const k = p.kinds || []
  if (k.includes('shiny') || k.includes('colorful') || k.includes('pollution')) return true
  for (const md of MEDALS) {
    if (!medalStates[md.k].enabled) continue
    const v = p[md.valKey]
    if (v == null) continue
    if (md.cmp === 'gte' ? v >= medalStates[md.k].threshold : v <= medalStates[md.k].threshold) return true
  }
  return false
}

// wildTags 把一只宠物命中的类别 + 达阈奖牌翻成悬浮提示上的标签。
// 奖牌显示按当前阈值计算,不受「是否勾选奖牌筛选」影响——关掉筛选只是不高亮过滤,
// 鼠标悬停时该达到阈值的奖牌照样显示出来。
export function wildTags(p, medalStates) {
  const k = p.kinds || []
  const out = []
  if (k.includes('shiny') && k.includes('colorful')) out.push('异色炫彩')
  else if (k.includes('shiny')) out.push('异色')
  else if (k.includes('colorful')) out.push('炫彩')
  if (k.includes('pollution')) out.push('污染')
  MEDALS.forEach((md) => {
    const v = p[md.valKey]
    if (v == null) return
    if (md.cmp === 'gte' ? v >= medalStates[md.k].threshold : v <= medalStates[md.k].threshold) {
      out.push(md.n)
    }
  })
  return out
}

// wildRing 把一只宠物命中的类别 / 实际达阈奖牌翻成描边样式:最显著的那层上主描边,
// 次一层再加一圈外环。按「后端 high kind 优先 + 真达阈奖牌」的优先级选色。
// (一只可以同时是炫彩 + 婉转声,按数据算避免 CSS 组合爆炸。)
// wildTitle 组一条野生宠物标记的悬停说明,格式:
//   {种类} Lv.44 异色炫彩 W 19% V 55 婉转声
export function wildTitle(p, medalStates) {
  const head = [p.n || '野生宠物']
  if (p.lv) head.push('Lv.' + p.lv)
  head.push(...wildTags(p, medalStates))
  const w = p.weightPct != null ? `${Math.round(p.weightPct)}%` : '-'
  const v = p.voice != null ? p.voice : '-'
  let s = `${head.join(' ')} W ${w} V ${v}`
  if (p.stale) s += ' (已离开视野)'
  return s
}

export function wildRing(p, medalStates) {
  const colors = []
  const k = (p && p.kinds) || []
  // 优先级:异色 > 炫彩 > 污染 > 勾选且真达阈的奖牌
  if (k.includes('shiny')) colors.push({ p: 0, c: '#7ad3ff' })
  else if (k.includes('colorful')) colors.push({ p: 0, c: '#7ad3ff' })
  if (k.includes('pollution')) colors.push({ p: 1, c: '#c792ea' })
  MEDALS.forEach((md, i) => {
    if (!medalStates[md.k].enabled) return
    const v = p ? p[md.valKey] : null
    if (v == null) return
    const hit = md.cmp === 'gte' ? v >= medalStates[md.k].threshold : v <= medalStates[md.k].threshold
    if (!hit) return
    colors.push({ p: 2 + i, c: md.color })
  })
  if (colors.length === 0) return {}
  colors.sort((a, b) => a.p - b.p)
  const style = { borderColor: colors[0].c }
  if (colors[1]) style.boxShadow = `0 0 0 2px ${colors[1].c}`
  return style
}

// useWildPets 管理野生宠物图层、奖牌筛选与稀有提醒。
export function useWildPets(account) {
  const [pets, setPets] = useState([])
  const [on, setOn] = useState(() => new Set(loadLayers() || defaultLayers()))
  const [medalStates, setMedalStates] = useState(loadMedalStates)
  const [medalMode, setMedalMode] = useState(() => localStorage.getItem(LS_MEDAL_MODE) || 'and')
  const [notify, setNotify] = useState(() => localStorage.getItem(LS_NOTIFY) === '1')
  const [hidden, setHidden] = useState(loadHidden)
  // 动态过渡时长:跟踪 NPC 位置包的实际间隔(EMA),过渡时长 = 间隔 × 0.6(匀速滑动,
  // 刚好到点时下一包来了 → 视觉上连续移动)。初始 0.3s,范围 [0.1, 1.0]。
  const [transitionDur, setTransitionDur] = useState(0.3)
  const lastMovedRef = useRef(0)
  const intervalEMARef = useRef(0.4)

  // 记录「上次推过来的宠物 id 集合」用于「新出现」通知。
  const seen = useRef(new Set())
  // 静默第一批(组件挂载时的全量):人刚打开地图别被一串通知轰炸。
  const firstBatch = useRef(true)

  // 用 ref 透传给 SSE 回调,免得 medalStates / notify 变化触发 subscribe 重连(SSE 重连间隙会丢包)。
  const notifyRef = useRef(notify)
  const medalStatesRef = useRef(medalStates)
  const hiddenRef = useRef(hidden)
  useEffect(() => { notifyRef.current = notify }, [notify])
  useEffect(() => { medalStatesRef.current = medalStates }, [medalStates])
  useEffect(() => { hiddenRef.current = hidden }, [hidden])

  useEffect(() => {
    let alive = true
    setPets([])
    getWildPets().then((d) => {
      if (alive && d) {
        setPets(d.pets || [])
        // 把首批 id 塞 seen,后面新增就当「新出现」
        seen.current = new Set((d.pets || []).map((p) => p.id))
      }
    }).catch(() => {})
    return () => { alive = false }
  }, [account])

  // 后端每次成员/状态变化都推全量列表(实体进出 AOI 是低频事件),直接替换即可。
  // 依赖只有 account —— medalStates/notify 通过 ref 读,变了不重连。
  // moved 事件(NPC 位置更新)用 RAF 批处理:同一帧内多个位置包合并为一次 setState,
  // 避免每包触发一次重渲染。
  const movedBufRef = useRef(new Map())
  const rafRef = useRef(0)
  useEffect(() => () => cancelAnimationFrame(rafRef.current), [])

  useEffect(() => subscribe((m) => {
    if (m.type === 'wildpets') {
      if (m.data.moved) {
        for (const p of m.data.moved) movedBufRef.current.set(p.id, p)
        if (!rafRef.current) {
          rafRef.current = requestAnimationFrame(() => {
            rafRef.current = 0
            const buf = movedBufRef.current
            if (!buf.size) return
            movedBufRef.current = new Map()
            setPets((prev) => {
              let changed = false
              const next = prev.map((p) => {
                const mv = buf.get(p.id)
                if (mv) { changed = true; return { ...p, u: mv.u, v: mv.v } }
                return p
              })
              return changed ? next : prev
            })
            // 动态过渡时长:EMA 跟踪更新间隔,过渡 = 间隔 × 0.6(匀速),范围 [0.1, 1.0]
            const now = performance.now()
            if (lastMovedRef.current > 0) {
              const dt = (now - lastMovedRef.current) / 1000
              if (dt > 0.05 && dt < 10) {
                intervalEMARef.current = intervalEMARef.current * 0.7 + dt * 0.3
                const dur = Math.round(Math.max(0.1, Math.min(1.0, intervalEMARef.current * 0.6)) * 10) / 10
                setTransitionDur(dur)
              }
            }
            lastMovedRef.current = now
          })
        }
        return
      }
      const list = m.data.pets || []
      setPets(list)
      // 新出现通知:diff seen,稀有的才通知,且每批最多 5 条(免得同一时间刷出一堆把通知栏糊掉)。
      if (notifyRef.current && 'Notification' in window && Notification.permission === 'granted') {
        if (firstBatch.current) {
          firstBatch.current = false
          seen.current = new Set(list.map((p) => p.id))
        } else {
          const fresh = list.filter((p) => !seen.current.has(p.id) && !hiddenRef.current.has(speciesKey(p)) && isRarePet(p, medalStatesRef.current))
          seen.current = new Set(list.map((p) => p.id))
          for (const p of fresh.slice(0, 5)) {
            const tag = `${p.id}-${Date.now()}`
            const nm = p.n || '野生宠物'
            const body = (() => {
              const tags = wildTags(p, medalStatesRef.current)
              return tags.length ? tags.join(' ') : '附近出现野生宠物'
            })()
            try { new Notification(nm, { body, tag, silent: true }) } catch {}
          }
        }
      } else {
        // 不通知时也推进 seen 集合,免后面开了通知后把一堆旧 id 当成新的
        seen.current = new Set(list.map((p) => p.id))
        firstBatch.current = false
      }
    }
  }), [account])

  const toggle = (k) => {
    setOn((prev) => {
      const next = new Set(prev)
      next.has(k) ? next.delete(k) : next.add(k)
      localStorage.setItem(LS_LAYERS, JSON.stringify([...next]))
      return next
    })
  }

  const toggleHidden = (k) => {
    setHidden((prev) => {
      const next = new Set(prev)
      next.has(k) ? next.delete(k) : next.add(k)
      localStorage.setItem(LS_HIDDEN, JSON.stringify([...next]))
      return next
    })
  }
  const clearHidden = () => {
    setHidden(new Set())
    localStorage.removeItem(LS_HIDDEN)
  }

  const toggleMedal = (k) => {
    setMedalStates((prev) => {
      const cur = prev[k]
      const next = { ...prev, [k]: { ...cur, enabled: !cur.enabled } }
      localStorage.setItem(LS_MEDALS, JSON.stringify(next))
      return next
    })
  }
  const setMedalThreshold = (k, v) => {
    setMedalStates((prev) => {
      const cur = prev[k]
      const next = { ...prev, [k]: { ...cur, threshold: clamp(v, medalOf(k).slider[0], medalOf(k).slider[1]) } }
      localStorage.setItem(LS_MEDALS, JSON.stringify(next))
      return next
    })
  }
  const toggleMedalMode = () => {
    setMedalMode((prev) => {
      const next = prev === 'and' ? 'or' : 'and'
      localStorage.setItem(LS_MEDAL_MODE, next)
      return next
    })
  }
  const medalOf = (k) => MEDALS.find((md) => md.k === k)

  const setNotifyEnabled = async (on) => {
    if (on && 'Notification' in window && Notification.permission !== 'granted') {
      try { await Notification.requestPermission() } catch {}
    }
    const granted = !('Notification' in window) || Notification.permission === 'granted'
    const finalOn = on && granted
    setNotify(finalOn)
    localStorage.setItem(LS_NOTIFY, finalOn ? '1' : '0')
  }

  // 过滤逻辑:
  //   - 未勾选任何奖牌时:命中任一 WILD_LAYER 即画(按后端 kinds 匹配)
  //   - 勾选了奖牌时:
  //       - 稀有种类(异色/炫彩/污染):仍由对应图层开关控制,不受奖牌筛选约束
  //       - 普通野生宠:满足奖牌筛选即显示,不依赖「全部野生」图层开关
  //         (勾选奖牌本身就表示想看符合条件的个体,图层开关不再是前置条件)
  //     medalMode='and': 按 valKey 分组,组内 OR,组间 AND(体重 AND 嗓音)
  //     medalMode='or':  只要命中任意一个勾选的奖牌就算
  const inAnyLayer = (p) => {
    const ks = p.kinds || []
    for (const l of WILD_LAYERS) {
      if (!on.has(l.k)) continue
      if (ks.some((k) => l.kinds.includes(k))) return true
    }
    return false
  }
  const matchMedals = (p) => {
    const enabled = MEDALS.filter((md) => medalStates[md.k].enabled)
    if (enabled.length === 0) return true
    if (medalMode === 'or') {
      // OR 模式:命中任意一个勾选的奖牌就算
      return enabled.some((md) => {
        const v = p[md.valKey]
        if (v == null) return false
        return md.cmp === 'gte' ? v >= medalStates[md.k].threshold : v <= medalStates[md.k].threshold
      })
    }
    // AND 模式:按 valKey 分组,组内 OR,组间 AND
    const groups = {}
    for (const md of enabled) {
      if (!groups[md.valKey]) groups[md.valKey] = []
      groups[md.valKey].push(md)
    }
    for (const key of Object.keys(groups)) {
      const hit = groups[key].some((md) => {
        const v = p[md.valKey]
        if (v == null) return false
        return md.cmp === 'gte' ? v >= medalStates[md.k].threshold : v <= medalStates[md.k].threshold
      })
      if (!hit) return false
    }
    return true
  }
  const anyMedalEnabled = MEDALS.some((md) => medalStates[md.k].enabled)
  // 手动隐藏的种类直接从底图上剔除;计数与提醒也按剔除后的列表算,
  // 否则侧栏显示的数量和图上标记对不上。
  const visiblePets = useMemo(
    () => hidden.size ? pets.filter((p) => !hidden.has(speciesKey(p))) : pets,
    [pets, hidden],
  )
  // 侧栏候选 = 当前视野内的种类 + 已隐藏但暂时不在视野内的种类(否则没法取消勾选)。
  const species = useMemo(() => {
    const m = new Map()
    for (const p of pets) {
      const k = speciesKey(p)
      let it = m.get(k)
      if (!it) {
        it = { k, n: k, img: p.img || '', num: 0 }
        m.set(k, it)
      }
      it.num++
      if (!it.img && p.img) it.img = p.img
    }
    for (const k of hidden) {
      if (!m.has(k)) m.set(k, { k, n: k, img: '', num: 0 })
    }
    return [...m.values()].sort((a, b) => b.num - a.num || a.n.localeCompare(b.n, 'zh'))
  }, [pets, hidden])
  // 异色/炫彩/污染走「图层开着就显示」,不受奖牌筛选约束——它们够稀有,
  // 奖牌筛的是普通野生的体重/嗓音极值,不该把异色炫彩也滤掉。
  // marks 缓存:位置更新时只重建移动了的宠物 mark 对象,未移动的复用旧引用,
  // 配合 React.memo 标记组件可跳过未移动标记的重渲染。medalSig 变化时全量重建。
  const medalSig = useMemo(() => JSON.stringify(medalStates), [medalStates])
  const marksCacheRef = useRef([])
  const marks = useMemo(() => {
    const isRareKind = (p) => {
      const ks = p.kinds || []
      return ks.includes('shiny') || ks.includes('colorful') || ks.includes('pollution')
    }
    const filtered = anyMedalEnabled
      ? visiblePets.filter((p) => isRareKind(p) ? inAnyLayer(p) : matchMedals(p))
      : visiblePets.filter((p) => inAnyLayer(p))
    const prev = new Map(marksCacheRef.current.map((m) => [m.id, m]))
    const next = filtered.map((p) => {
      const pm = prev.get(p.id)
      // 非位置属性 + 奖牌设置都没变 → 复用旧 mark(只可能在位置上不同)
      if (pm && pm._sig === medalSig &&
          pm.n === p.n && pm.lv === p.lv && pm.img === p.img &&
          pm.stale === p.stale && pm.voice === p.voice && pm.weightPct === p.weightPct &&
          (pm.kinds || []).join(',') === (p.kinds || []).join(',')) {
        if (pm.u === p.u && pm.v === p.v) return pm // 完全没变,同一引用
        return { ...pm, u: p.u, v: p.v } // 仅位置变了
      }
      // 新宠物或属性变了:重新算 title/ring
      return { ...p, _sig: medalSig, _title: wildTitle(p, medalStates), _ring: wildRing(p, medalStates) }
    })
    marksCacheRef.current = next
    return next
  }, [visiblePets, on, anyMedalEnabled, medalStates, medalMode, medalSig])

  // 图层行上的计数与地图上画出的标记一一对应:灰点(已离开视野的最后所见)也画在图上,
  // 故也计入——否则侧栏显示 0 而图上还挂着几个,只会让人以为标记出错了。
  // 另单算其中的灰点数,供侧栏悬浮说明拆开「视野内 / 已离开」。
  const { num, numStale, medalNum, medalNumStale } = useMemo(() => {
    const count = (l, pick) => visiblePets.filter((p) => {
      if (!pick(p)) return false
      if (l.kinds && l.kinds.some((k) => (p.kinds || []).includes(k))) return true
      return false
    }).length
    const num = Object.fromEntries(WILD_LAYERS.map((l) => [l.k, count(l, () => true)]))
    const numStale = Object.fromEntries(WILD_LAYERS.map((l) => [l.k, count(l, (p) => p.stale)]))
    const medalCount = (k, pick) => visiblePets.filter((p) => {
      if (!pick(p)) return false
      const md = medalOf(k)
      if (!md) return false
      const v = p[md.valKey]
      if (v == null) return false
      return md.cmp === 'gte' ? v >= medalStates[k].threshold : v <= medalStates[k].threshold
    }).length
    const medalNum = Object.fromEntries(MEDALS.map((md) => [md.k, medalCount(md.k, () => true)]))
    const medalNumStale = Object.fromEntries(MEDALS.map((md) => [md.k, medalCount(md.k, (p) => p.stale)]))
    return { num, numStale, medalNum, medalNumStale }
  }, [visiblePets, medalStates])

  return {
    marks, num, numStale, on, toggle,
    medalStates, toggleMedal, setMedalThreshold,
    medalMode, toggleMedalMode,
    medalNum, medalNumStale,
    species, hidden, toggleHidden, clearHidden,
    notify, setNotifyEnabled,
    transitionDur,
    notifySupported: typeof window !== 'undefined' && 'Notification' in window,
    notifyBlocked: typeof window !== 'undefined' && 'Notification' in window && Notification.permission === 'denied',
  }
}
