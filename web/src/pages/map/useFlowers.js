import { useState, useEffect } from 'react'
import { getFlowers, subscribe } from '../../api'

// —— 花种稀兽植物图层 ——
// 花种(稀兽植物)不是「可丢球捕捉」的普通野生宠——它走到触发点就进战斗,不能对之丢球,
// 故不在 NpcPetBase 清单里;但它同样以带身高体重的 ActorInfo 下发,个体属性挂在 npc_base 上:
// 炫彩(glass_info)。花种稀兽只有「正常 / 炫彩」两种状态,没有异色——点地图上的花种即可查它是否炫彩
// (见 MapPage 的 FlowerDetail)。
//
// 后端识别见 internal/pipeline/wildpets.go isFlower:带身高体重、非家园、非星星、非首领、
// 且不可丢球。识别若误标,改用花种 cfg_id 白名单。
const LS_FLOWER = 'map.flowers.v1'

const loadOn = () => {
  try {
    return localStorage.getItem(LS_FLOWER) !== '0' // 默认开启
  } catch { return true }
}

// flowerTitle 组一条花种标记的悬浮说明:
//   花种稀兽(或形态名) Lv.30 炫彩 暗夜拾光
export function flowerTitle(f) {
  const head = [f.n || '花种稀兽']
  if (f.lv) head.push('Lv.' + f.lv)
  const tags = []
  if (f.glass) tags.push('炫彩' + (f.glass === '炫彩' ? '' : ' ' + f.glass))
  if (tags.length) head.push(tags.join(' '))
  return head.join(' ')
}

// useFlowers 管理花种稀兽植物图层。后端每次成员变化都推全量列表(实体进出 AOI 低频),直接替换。
// 图层开关持久化到 localStorage;花种图层默认开启。
export function useFlowers(account) {
  const [flowers, setFlowers] = useState([])
  const [on, setOn] = useState(loadOn)

  useEffect(() => {
    let alive = true
    setFlowers([])
    getFlowers().then((d) => { if (alive && d) setFlowers(d.flowers || []) }).catch(() => {})
    return () => { alive = false }
  }, [account])

  // 依赖只有 account —— 开关通过 ref 读,变化不重连 SSE(重连间隙会丢包)。
  useEffect(() => subscribe((m) => {
    if (m.type === 'flowers') {
      setFlowers((m.data && m.data.flowers) || [])
    }
  }), [account])

  const toggle = () => setOn((v) => {
    const next = !v
    try { localStorage.setItem(LS_FLOWER, next ? '1' : '0') } catch {}
    return next
  })

  // 图层关掉时不画(但数据仍留着,开图层瞬间无需等下一次推送)。
  const marks = on ? flowers : []

  return { flowers, marks, on, toggle }
}
