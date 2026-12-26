import { useState, useEffect, useMemo } from 'react'
import { getMeteors, subscribe } from '../../api'

// —— S4 陨星图层(白月陨星 / 紫月陨星)——
// 陨星在捕捉精灵时随机出现,是普通 NPC 实体(npc_cfg_id=294101),带世界坐标与交互按键
// 「触碰白月陨星 / 触碰紫月陨星」。后端从周边实体快照(0x014a)与 AOI 通知(0x0413/0x0414)
// 里挑出陨星推过来,并在玩家「触碰」(c2s 0x0137)后把该颗标记为 acted(图标置暗),
// 见 internal/pipeline/meteors.go。
//
// 与野生宠不同,陨星碰过之后仍在原地、实体继续下发,故只用 acted 置暗、不撤标记;
// 换场景/传送即清空。kind:1=白月陨星 2=紫月陨星(后端 scene.MeteorWhite/MeteorPurple)。
const LS_METEORS = 'map.meteors.v1'

// METEOR_LAYERS 是左侧「陨星」一段的两行:类型键、名称、图标、色值。
// 图标取自游戏大地图「月陨星」的精灵(img_xingyunliuguang,BigMap/WorldMapNpc 图集),
// 已按白月/紫月重新配色后放进 img/static(见 meteor_white/meteor_purple.webp);
// color 为标记光晕与置暗时的兜底色。
export const METEOR_LAYERS = [
  { k: 1, n: '白月陨星', color: '#cfe3ff', icon: 'static/meteor_white.webp' },
  { k: 2, n: '紫月陨星', color: '#b98cff', icon: 'static/meteor_purple.webp' },
]

// 奇遇玩法按赛季切换:侧栏用赛季下拉选择当前要显示的玩法。
// S6 是奇遇云朵(useClouds.js);S5 是龙棋士(useChess.js);S4 是陨星。
export const METEOR_SEASONS = [
  { id: 'S6', n: 'S6 赛季' },
  { id: 'S5', n: 'S5 赛季' },
  { id: 'S4', n: 'S4 赛季' },
]
export const METEOR_OFF = 'off'
export const METEOR_DEFAULT_SEASON = 'S5'

const allKinds = () => METEOR_LAYERS.map((l) => l.k)

const loadOn = () => {
  try {
    const v = JSON.parse(localStorage.getItem(LS_METEORS))
    if (Array.isArray(v)) return v.filter((k) => allKinds().includes(k))
  } catch {}
  return allKinds() // 默认两类都开
}

// useMeteors 管理陨星图层。后端每次成员/状态变化都推全量列表(实体进出 AOI 低频),直接替换。
// 开关持久化到 localStorage;两类默认都开。enabled=false 时保留数据和 SSE,但地图不画标记。
export function useMeteors(account, enabled = true) {
  const [meteors, setMeteors] = useState([])
  const [on, setOn] = useState(() => new Set(loadOn()))

  useEffect(() => {
    let alive = true
    setMeteors([])
    getMeteors().then((d) => { if (alive && d) setMeteors(d.meteors || []) }).catch(() => {})
    return () => { alive = false }
  }, [account])

  // 依赖只有 account —— 开关通过 setOn 读,变化不重连 SSE(重连间隙会丢包)。
  useEffect(() => subscribe((m) => {
    if (m.type === 'meteors') {
      setMeteors((m.data && m.data.meteors) || [])
    }
  }), [account])

  const toggle = (k) => {
    setOn((prev) => {
      const next = new Set(prev)
      next.has(k) ? next.delete(k) : next.add(k)
      try { localStorage.setItem(LS_METEORS, JSON.stringify([...next])) } catch {}
      return next
    })
  }

  // 图层关掉/赛季收起时不画(数据仍留着,开图层瞬间无需等下一次推送)。
  const marks = useMemo(() => (
    enabled ? meteors.filter((m) => on.has(m.kind)) : []
  ), [meteors, on, enabled])

  // 侧栏每行计数:该类型当前在地图上画出的标记数(与图上一致,含已离开视野的最后所见)。
  const { num, numActed } = useMemo(() => {
    const num = {}
    const numActed = {}
    for (const l of METEOR_LAYERS) {
      const list = meteors.filter((m) => m.kind === l.k)
      num[l.k] = list.length
      numActed[l.k] = list.filter((m) => m.acted).length
    }
    return { num, numActed }
  }, [meteors])

  return { meteors, marks, num, numActed, on, toggle }
}