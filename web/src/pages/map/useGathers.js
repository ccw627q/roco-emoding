import { useState, useEffect } from 'react'
import { getGathers, subscribe } from '../../api'

// —— 矿物/植物采集物图层 ——
// 矿石/花不是静态 POI：它们是普通场景 NPC(向阳花 50041、黄石榴石 50900-50902、洋红珊瑚 65590…),
// 服务器在玩家靠近时通过 0x014a 快照 / 0x0413/0x0414 AOI 通知下发,离开 AOI 即删除。
// 后端按 NPC_CONF.genre 26=矿物 / 27=植物识别(见 internal/pipeline/gathers.go)。
export const GATHER_LAYERS = [
  { k: 'ore', n: '矿物', icon: 'worldmap/img_MapIcon_Ore_png.webp', color: '#d6a35c' },
  { k: 'plant', n: '植物', icon: 'worldmap/img_MapIcon_PetPlant_png.webp', color: '#7bd88f' },
]

const LS_GATHERS = 'map.gathers.v1'

const loadOn = () => {
  try {
    const v = JSON.parse(localStorage.getItem(LS_GATHERS))
    return Array.isArray(v) ? new Set(v) : new Set(GATHER_LAYERS.map((l) => l.k))
  } catch {
    return new Set(GATHER_LAYERS.map((l) => l.k))
  }
}

export function useGathers(account) {
  const [gathers, setGathers] = useState([])
  const [on, setOn] = useState(loadOn)

  useEffect(() => {
    let alive = true
    setGathers([])
    getGathers().then((d) => { if (alive && d) setGathers(d.gathers || []) }).catch(() => {})
    return () => { alive = false }
  }, [account])

  // 依赖只有 account —— 开关通过 state 读,变化不重连 SSE(重连间隙会丢包)。
  useEffect(() => subscribe((m) => {
    if (m.type === 'gathers') setGathers((m.data && m.data.gathers) || [])
  }), [account])

  const toggle = (k) => setOn((prev) => {
    const next = new Set(prev)
    next.has(k) ? next.delete(k) : next.add(k)
    try { localStorage.setItem(LS_GATHERS, JSON.stringify([...next])) } catch {}
    return next
  })

  const marks = gathers.filter((g) => on.has(g.kind))
  const num = {}
  for (const g of gathers) num[g.kind] = (num[g.kind] || 0) + 1
  return { gathers, marks, on, toggle, num }
}
