import { useState, useEffect, useMemo } from 'react'
import { getClouds, subscribe } from '../../api'

// S6 赛季奇遇云朵(1.120 NPC_CONF 296001~296008):按 npc_cfg_id 直接区分各色冰淇淋云与大奇遇门。
// 后端把它们归为 8 个 kind 经 /api/clouds 与 SSE clouds 下发,侧栏可按颜色/类型独立开关。
export const CLOUD_LAYERS = [
  { k: 'rainbow',   n: '彩虹云',       short: '彩', color: '#f472b6', icon: 'static/cloud_rainbow.webp' },
  { k: 'door',      n: '大奇遇门',     short: '门', color: '#fde047', icon: 'static/cloud_door.webp' },
  { k: 'big_shiny', n: '大奇遇异色云', short: '异', color: '#fbbf24', icon: 'static/cloud_big_shiny.webp' },
  { k: 'newyear',   n: '新年云',       short: '年', color: '#f87171', icon: 'static/cloud_newyear.webp' },
  { k: 'berry',     n: '莓果云',       short: '莓', color: '#c084fc', icon: 'static/cloud_berry.webp' },
  { k: 'dual',      n: '双色云',       short: '双', color: '#60a5fa', icon: 'static/cloud_dual.webp' },
  { k: 'white',     n: '白云',         short: '白', color: '#e2e8f0', icon: 'static/cloud_white.webp' },
  { k: 'big_white', n: '大奇遇白云',   short: '奇', color: '#bae6fd', icon: 'static/cloud_big_white.webp' },
]

export const CLOUD_BY_KIND = Object.fromEntries(CLOUD_LAYERS.map((l) => [l.k, l]))

const LS_CLOUDS = 'map.clouds.layers.v1'
const ALL_KINDS = CLOUD_LAYERS.map((l) => l.k)

const loadLayers = () => {
  try {
    const v = JSON.parse(localStorage.getItem(LS_CLOUDS))
    if (Array.isArray(v)) return new Set(v.filter((k) => ALL_KINDS.includes(k)))
  } catch {}
  return new Set(ALL_KINDS)
}

export function useClouds(account, enabled = true) {
  const [list, setList] = useState([])
  const [on, setOn] = useState(loadLayers)

  useEffect(() => {
    let alive = true
    setList([])
    getClouds().then((d) => { if (alive && d) setList(d.clouds || []) }).catch(() => {})
    return () => { alive = false }
  }, [account])

  useEffect(() => subscribe((m) => {
    if (m.type === 'clouds') setList((m.data && m.data.clouds) || [])
  }), [account])

  const toggle = (kind) => setOn((prev) => {
    const next = new Set(prev)
    next.has(kind) ? next.delete(kind) : next.add(kind)
    try { localStorage.setItem(LS_CLOUDS, JSON.stringify([...next])) } catch {}
    return next
  })

  const marks = useMemo(
    () => (enabled ? list.filter((c) => on.has(c.kind)) : []),
    [list, on, enabled],
  )

  const num = useMemo(() => {
    const counts = {}
    for (const c of list) counts[c.kind] = (counts[c.kind] || 0) + 1
    return counts
  }, [list])

  return { marks, on, toggle, num, count: list.length }
}
