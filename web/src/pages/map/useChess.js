import { useState, useEffect, useMemo } from 'react'
import { getChess, subscribe } from '../../api'

// S5 连续捕捉龙棋士:29401/29402 特殊 NPC,不是野生宠,单独一个奇遇图层。
// 客户端按 npc_bonus_info.chess_drop_dice 决定模型缩放:true=大模型(必掉骰子),
// false=小模型。后端已把该布尔值解析为 big(见 internal/pipeline/chess.go)。
// 侧栏拆成「大龙棋士 / 小龙棋士」两个独立开关。异色**不在地图上标**:实体身上只有道具染过
// 外壳的那颗才带 256,自然异色战前没有任何标志,只能进战看护盾/生命倍率(见奇遇卡片)。
export const CHESS_ICON = '/home-icons/longqishi.webp'
const LS_LAYERS = 'map.chess.layers.v1'
const KINDS = ['big', 'small']

const loadLayers = () => {
  try {
    const v = JSON.parse(localStorage.getItem(LS_LAYERS))
    if (Array.isArray(v)) return new Set(v.filter((k) => KINDS.includes(k)))
  } catch {}
  return new Set(KINDS) // 默认两类都显示
}

export function useChess(account, enabled = true) {
  const [list, setList] = useState([])
  const [on, setOn] = useState(loadLayers)

  useEffect(() => {
    let alive = true
    setList([])
    getChess().then((d) => { if (alive && d) setList(d.chess || []) }).catch(() => {})
    return () => { alive = false }
  }, [account])

  // 后端每次成员/位置变化都推全量列表(棋子数量很少),直接替换。
  useEffect(() => subscribe((m) => {
    if (m.type === 'chess') setList((m.data && m.data.chess) || [])
  }), [account])

  const toggle = (kind) => setOn((prev) => {
    const next = new Set(prev)
    next.has(kind) ? next.delete(kind) : next.add(kind)
    try { localStorage.setItem(LS_LAYERS, JSON.stringify([...next])) } catch {}
    return next
  })

  const marks = useMemo(
    () => (enabled ? list.filter((c) => on.has(c.big ? 'big' : 'small')) : []),
    [list, on, enabled],
  )
  const stats = useMemo(() => {
    let big = 0, small = 0, stale = 0
    for (const c of list) {
      if (c.big) big++
      else small++
      if (c.stale) stale++
    }
    return { count: list.length, big, small, stale }
  }, [list])

  return { marks, on, toggle, ...stats }
}
