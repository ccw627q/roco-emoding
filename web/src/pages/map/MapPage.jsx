import React, { useState, useEffect, useRef, useContext, useCallback, useLayoutEffect } from 'react'
import OpenSeadragon from 'openseadragon'
import { subscribe, getPosition } from '../../api'
import { AccountContext } from '../../context'
import { imgURL } from '../../components/icons'
import { ZOOM_FALLBACK, defaultZoom, SMOOTH_TAU, snap, posAt, makeAnchor } from './motion'
import { useOSD } from './useOSD'
import { usePois } from './usePois'
import { useGathers, GATHER_LAYERS } from './useGathers'
import { useWildPets } from './useWildPets'

import { useMeteors, METEOR_LAYERS, METEOR_SEASONS, METEOR_OFF, METEOR_DEFAULT_SEASON } from './useMeteors'
import { useChess, CHESS_ICON } from './useChess'
import { useHomeNests, nestTitle } from './useHomeNests'
import { usePaint } from './usePaint'
import { usePiP } from './usePiP'
import { PetDetailModal } from '../../components/PetDetailModal'
import LayerPanel from './LayerPanel'
import { useStoredFlag, useStoredState } from '../../hooks/useStoredState'
import routeRaw from './route11.txt?raw'

// 跑图航线(PAOTU/PT.exe 内嵌的 route11.txt):每行「u,v,圈号」,u/v 是底图的百分比坐标。
// 该文件的换算基准 (x-510000)/408000*100+50 与本地图 10003 的投影完全一致
// (OX=306000, OY=408000, Side=408000),故 u/100、v/100 就是底图归一化坐标,无需再标定。
const ROUTE_RES = 10003 // 卡洛西亚大陆(唯一一张 408000 见方的大世界底图)
const ROUTE = (() => {
  const pts = []
  for (const line of routeRaw.split('\n')) {
    const s = line.trim()
    if (!s || s[0] === '#') continue
    const [a, b, c] = s.split(',')
    const u = Number(a)
    const v = Number(b)
    if (!Number.isFinite(u) || !Number.isFinite(v)) continue
    pts.push({ u: u / 100, v: v / 100, c: Number(c) || 11 })
  }
  return pts
})()

// 按圈分组成 11 条折线:外圈(11)偏红、内圈(1)偏紫,一眼能看出由外到内的顺序。
const ROUTE_CIRCLES = (() => {
  const byCircle = new Map()
  for (const p of ROUTE) {
    if (!byCircle.has(p.c)) byCircle.set(p.c, [])
    byCircle.get(p.c).push(p)
  }
  return [...byCircle.entries()]
    .sort((a, b) => b[0] - a[0])
    .map(([c, ps]) => ({
      c,
      color: `hsl(${(11 - c) * 28} 85% 62%)`,
      d: ps.map((p, i) => `${i ? 'L' : 'M'}${(p.u * 1000).toFixed(2)} ${(p.v * 1000).toFixed(2)}`).join(''),
    }))
})()

// 实时地图页(OpenSeadragon 版):
// 底图用 OpenSeadragon 的 simpleImage 模式渲染(原生缩放/平移/捏合)。
// 标记(野生精灵/POI/家园小窝/花种)用 OpenSeadragon overlay 系统:
// React 管数据 → useEffect 命令式创建/更新/删除 DOM 元素 + addOverlay/updateOverlay。
// 玩家箭头:RAF 外推 + updateOverlay;跟随:每帧 panTo 玩家位置。
// 涂色/洞穴层:Rect overlay 覆盖对应区域。

// Overlay 元素池:按 marker id 管理 DOM 元素,增删改在 useEffect 里 diff。
function useOverlaySync(viewerRef, marks, buildEl, updateEl, key = 'id', visible = true) {
  const elsRef = useRef(new Map())
  useEffect(() => {
    const viewer = viewerRef.current
    if (!viewer) return
    const currentIds = new Set()
    marks.forEach((p) => {
      const id = p[key]
      currentIds.add(id)
      let el = elsRef.current.get(id)
      if (!el) {
        el = buildEl(p)
        elsRef.current.set(id, el)
        viewer.addOverlay(el, new OpenSeadragon.Point(p.u, p.v), OpenSeadragon.Placement.CENTER)
      } else if (!el.isConnected) {
        // 换图后 overlay 被 viewer.open() 清掉了,重新添加
        viewer.addOverlay(el, new OpenSeadragon.Point(p.u, p.v), OpenSeadragon.Placement.CENTER)
      } else {
        viewer.updateOverlay(el, new OpenSeadragon.Point(p.u, p.v), OpenSeadragon.Placement.CENTER)
      }
      el.style.display = visible ? '' : 'none'
      updateEl(el, p)
    })
    elsRef.current.forEach((el, id) => {
      if (!currentIds.has(id)) {
        viewer.removeOverlay(el)
        elsRef.current.delete(id)
      }
    })
  }, [marks, buildEl, updateEl, key, visible, viewerRef])
  return elsRef
}

// embedded:嵌到别处(龙棋士画中画小窗)时用——不画图层侧栏与它的小窗按钮,
// 但图层开关仍读同一份 localStorage,所以显示内容与地图页控制面板一致。
export default function MapPage({ embedded = false }) {
  const account = useContext(AccountContext)
  const [pos, setPos] = useState(null)
  const [imgError, setImgError] = useState(false)
  const [layerError, setLayerError] = useState(false)
  const [collapsed, setCollapsed] = useStoredFlag(localStorage, 'mapCollapsed', false)
  const [routeOn, setRouteOn] = useStoredFlag(localStorage, 'map.route.v1', true)
  const [meteorSeason, setMeteorSeason] = useStoredState(
    localStorage, 'map.meteor.season.v2',
    (s) => (s === METEOR_OFF || METEOR_SEASONS.some((x) => x.id === s) ? s : METEOR_DEFAULT_SEASON),
    (v) => v,
  )
  const sceneRef = useRef(null)
  const layerRef = useRef(null)

  const [detailGid, setDetailGid] = useState(null)
  const onTap = useCallback((target) => {
    const gid = target.closest?.('.map-nest')?.dataset.gid
    if (gid) { setDetailGid(Number(gid)); return }
  }, [])

  const hasMap = !!(pos && pos.u != null && pos.img && !imgError)
  const view = useOSD(!!pos, onTap)
  const { focusRef, stRef, viewerRef, programmaticPanRef, goToPlayer } = view
  const openedSceneRef = useRef(null)
  const userZoomedRef = useRef(false) // 用户是否手动调整过缩放
  const pois = usePois(account, pos && pos.sceneResId)
  const gathers = useGathers(account)
  const wilds = useWildPets(account)
  const meteors = useMeteors(account, meteorSeason === 'S4')
  const chess = useChess(account, meteorSeason === 'S5')
  const home = useHomeNests(account)
  const paint = usePaint(account, pos && pos.sceneResId, pos && pos.layer && pos.layer.id, pos && pos.paintable)

  const pip = usePiP({
    vpRef: view.containerRef,
    viewerRef: view.viewerRef,
    setFollow: view.setFollow,
    setZoomKeepFollow: view.setZoomKeepFollow,
    remeasure: view.remeasure,
  })

  useEffect(() => {
    view.setZoomKeepFollow(pip.pipOpen)
  }, [pip.pipOpen, view.setZoomKeepFollow])

  const anchorRef = useRef(null)
  const dispRef = useRef(null)
  const arrowElRef = useRef(null) // 箭头 DOM 元素(由 effect 创建)

  // RAF 外推:每帧算玩家位置 → panTo(跟随) + updateOverlay(箭头)
  const applyFrame = useCallback(() => {
    const a = anchorRef.current
    const viewer = viewerRef.current
    if (!a || !viewer) return
    const dt = (performance.now() - a.t0) / 1000
    const decay = Math.exp(-dt / SMOOTH_TAU)
    const p = posAt(a, dt)
    const u = p.u + a.cu * decay
    const w = p.v + a.cv * decay
    const heading = a.heading + a.dh * decay
    dispRef.current = { u, v: w, heading }
    if (stRef.current.follow) {
      focusRef.current = { u, v: w }
      programmaticPanRef.current = true
      viewer.viewport.panTo(new OpenSeadragon.Point(u, w), true)
      programmaticPanRef.current = false
    }
    if (arrowElRef.current) {
      // 无地图时隐藏箭头
      arrowElRef.current.style.display = hasMap ? '' : 'none'
      if (hasMap) {
        // 换图后 overlay 可能被 viewer.open() 清掉,重新添加
        if (!arrowElRef.current.isConnected) {
          viewer.addOverlay(arrowElRef.current, new OpenSeadragon.Point(u, w), OpenSeadragon.Placement.CENTER)
        } else {
          viewer.updateOverlay(arrowElRef.current, new OpenSeadragon.Point(u, w), OpenSeadragon.Placement.CENTER)
        }
        // 内层做旋转,外层由 OpenSeadragon 定位(不覆盖外层 transform)
        const inner = arrowElRef.current.firstElementChild
        if (inner) inner.style.transform = `rotate(${heading + 90}deg)`
        // 确保箭头在所有 overlay 最上层,不被野生精灵等遮挡
        if (arrowElRef.current.parentNode &&
            arrowElRef.current.parentNode.lastChild !== arrowElRef.current) {
          arrowElRef.current.parentNode.appendChild(arrowElRef.current)
        }
      }
    }
  }, [viewerRef, stRef, focusRef, hasMap])

  useEffect(() => {
    let raf = 0
    const tick = () => { applyFrame(); raf = requestAnimationFrame(tick) }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [applyFrame])

  // 底图打开:场景变化时 open 新的 tileSource
  useEffect(() => {
    if (!hasMap || !pos?.img) return
    const viewer = viewerRef.current
    if (!viewer) return
    const url = imgURL(`bigmap/${pos.img}.webp`)
    if (openedSceneRef.current === pos.img) return
    openedSceneRef.current = pos.img
    view.openScene(url, defaultZoom(pos))
    view.setFollow(true)
  }, [pos?.img, hasMap, viewerRef]) // eslint-disable-line react-hooks/exhaustive-deps

  // 离开地图区域时重置已打开场景标记,避免回来时因 ID 相同跳过 openScene 导致黑屏
  useEffect(() => {
    if (!hasMap) {
      openedSceneRef.current = null
    }
  }, [hasMap])

  // 箭头 overlay 创建/销毁(viewer 就绪后创建;无地图时靠 display 隐藏)
  // 用 view.vp.w 作为 viewer 就绪信号:viewer 创建后 ResizeObserver 会设上非零值
  const viewerReady = view.vp.w > 0
  useEffect(() => {
    const viewer = viewerRef.current
    if (!viewer || !viewerReady) return
    const el = document.createElement('div')
    el.className = 'map-arrow'
    el.innerHTML = `
      <div class="map-arrow-inner">
        <svg viewBox="0 0 36 36" width="36" height="36">
          <path d="M18 3 L29 27 L18 21 L7 27 Z" fill="#f85149" stroke="#fff" stroke-width="2.5" stroke-linejoin="round" />
        </svg>
      </div>`
    el.style.pointerEvents = 'none'
    el.style.filter = 'drop-shadow(0 2px 4px rgba(0,0,0,.5))'
    arrowElRef.current = el
    viewer.addOverlay(el, new OpenSeadragon.Point(0.5, 0.5), OpenSeadragon.Placement.CENTER)
    return () => {
      try { viewer.removeOverlay(el) } catch (e) {}
      arrowElRef.current = null
    }
  }, [viewerReady, viewerRef])

  // 标记缩放:随地图缩放级别等比变化——放大地图时精灵也变大,缩小时也变小,跟角色指针一致。
  // 以当前场景的默认缩放为基准(基准时 scale=0.7),上下限 0.45~1.2 防止极端情况。
  const baseZoom = defaultZoom(pos)
  const markerScale = Math.max(0.45, Math.min(1.2, (view.zoom / baseZoom) * 0.7))

  // 野生精灵 overlay 同步
  // buildEl 创建完整 DOM 结构,updateEl 只改属性不重建元素,避免 img 重加载闪烁
  const wildBuildEl = useCallback((p) => {
    const el = document.createElement('div')
    el.className = 'map-wild-wrap'
    el.style.cursor = 'help'
    // 宠物头像容器
    const wild = document.createElement('div')
    wild.className = 'map-wild'
    // 头像图
    const img = document.createElement('img')
    img.draggable = false
    img.alt = ''
    wild.appendChild(img)
    el.appendChild(wild)
    // 徽章(预先创建,通过 display 控制显隐)
    const badgeShiny = document.createElement('span')
    badgeShiny.className = 'map-wild-badge shiny'
    badgeShiny.textContent = '异色'
    badgeShiny.style.display = 'none'
    el.appendChild(badgeShiny)
    const badgeColorful = document.createElement('span')
    badgeColorful.className = 'map-wild-badge colorful'
    badgeColorful.textContent = '炫彩'
    badgeColorful.style.display = 'none'
    el.appendChild(badgeColorful)
    const badgePollution = document.createElement('span')
    badgePollution.className = 'map-wild-badge pollution'
    badgePollution.textContent = '污染'
    badgePollution.style.display = 'none'
    el.appendChild(badgePollution)
    // 缓存引用到 el 上,updateEl 直接取用
    el._wildEl = wild
    el._imgEl = img
    el._badgeShiny = badgeShiny
    el._badgeColorful = badgeColorful
    el._badgePollution = badgePollution
    return el
  }, [])
  const wildUpdateEl = useCallback((el, p) => {
    el.title = p._title || ''
    const wild = el._wildEl
    // 更新 stale class
    wild.className = 'map-wild' + (p.stale ? ' stale' : '')
    // 更新描边样式
    if (p._ring) {
      wild.style.borderColor = p._ring.borderColor || ''
      wild.style.boxShadow = p._ring.boxShadow || ''
    } else {
      wild.style.borderColor = ''
      wild.style.boxShadow = ''
    }
    // 更新图片(src 不变时浏览器不重加载)
    const imgEl = el._imgEl
    if (p.img) {
      const src = imgURL(p.img)
      if (imgEl.src !== src) imgEl.src = src
      imgEl.style.display = ''
    } else {
      imgEl.style.display = 'none'
    }
    // 更新徽章显隐
    const ks = p.kinds || []
    el._badgeShiny.style.display = ks.includes('shiny') ? '' : 'none'
    el._badgeColorful.style.display = ks.includes('colorful') && !ks.includes('shiny') ? '' : 'none'
    el._badgePollution.style.display = ks.includes('pollution') ? '' : 'none'
  }, [])
  useOverlaySync(viewerRef, wilds.marks, wildBuildEl, wildUpdateEl, 'id', hasMap)

  // S4 陨星 overlay 同步:用游戏「月陨星」星形图标(白月/紫月两版配色),碰过之后置暗。
  const meteorBuildEl = useCallback(() => {
    const el = document.createElement('img')
    el.className = 'map-meteor'
    el.draggable = false
    el.alt = ''
    return el
  }, [])
  const meteorUpdateEl = useCallback((el, m) => {
    const layer = METEOR_LAYERS.find((l) => l.k === m.kind)
    if (layer) {
      const src = imgURL(layer.icon)
      if (el.getAttribute('src') !== src) el.setAttribute('src', src)
    }
    el.style.setProperty('--meteor-color', layer ? layer.color : '#fff')
    el.className = 'map-meteor' + (m.acted ? ' acted' : '') + (m.stale ? ' stale' : '')
    el.title = (layer ? layer.n : '陨星') + (m.acted ? '(已触碰)' : '') + (m.stale ? '(已离开视野)' : '')
  }, [])
  useOverlaySync(viewerRef, meteors.marks, meteorBuildEl, meteorUpdateEl, 'id', hasMap)

  // S5 龙棋士 overlay:大道具图标 + 大/小角标。big 来自 chess_drop_dice,客户端同款缩放语义。
  const chessBuildEl = useCallback(() => {
    const el = document.createElement('div')
    el.className = 'map-chess-wrap'
    el.style.cursor = 'help'
    const img = document.createElement('img')
    img.className = 'map-chess-img'
    img.draggable = false
    img.alt = ''
    el.appendChild(img)
    const badge = document.createElement('span')
    badge.className = 'map-chess-badge'
    el.appendChild(badge)
    el._img = img
    el._badge = badge
    return el
  }, [])
  const chessUpdateEl = useCallback((el, c) => {
    el.className = 'map-chess-wrap ' + (c.big ? 'big' : 'small') + (c.stale ? ' stale' : '')
    if (el._img.getAttribute('src') !== CHESS_ICON) el._img.setAttribute('src', CHESS_ICON)
    el._badge.textContent = c.big ? '大' : '小'
    el.title = (c.big ? '大龙棋士' : '小龙棋士') + (c.lv ? ` Lv.${c.lv}` : '') + (c.stale ? '(已离开视野)' : '')
  }, [])
  useOverlaySync(viewerRef, chess.marks, chessBuildEl, chessUpdateEl, 'id', hasMap)

  // POI overlay 同步
  const poiBuildEl = useCallback((p) => {
    const el = document.createElement('img')
    el.className = 'map-poi'
    el.draggable = false
    el.style.userSelect = 'none'
    el.style.filter = 'drop-shadow(0 1px 2px rgba(0,0,0,.55))'
    return el
  }, [])
  const poiUpdateEl = useCallback((el, p) => {
    el.className = 'map-poi' + (pois.isSure(p) ? ' sure' : '')
    el.src = imgURL(pois.iconOf[p.k])
    el.title = p.n
  }, [pois])
  useOverlaySync(viewerRef, pois.marks, poiBuildEl, poiUpdateEl, 'id', hasMap)

  // 矿物/植物采集物 overlay:靠近才由后端下发,离开 AOI 即删除。
  const gatherBuildEl = useCallback(() => {
    const el = document.createElement('img')
    el.className = 'map-gather'
    el.draggable = false
    el.alt = ''
    return el
  }, [])
  const gatherUpdateEl = useCallback((el, g) => {
    const layer = GATHER_LAYERS.find((l) => l.k === g.kind)
    el.src = imgURL(layer ? layer.icon : 'worldmap/img_MapIcon_PetPlant_png.webp')
    el.title = g.n || (layer ? layer.n : '采集物')
    el.className = 'map-gather ' + (g.kind || 'plant')
  }, [])
  useOverlaySync(viewerRef, gathers.marks, gatherBuildEl, gatherUpdateEl, 'id', hasMap)

  // 家园小窝 overlay 同步
  const nestBuildEl = useCallback((n) => {
    const el = document.createElement('div')
    el.style.cursor = 'pointer'
    el.style.userSelect = 'none'
    el.style.filter = 'drop-shadow(0 1px 3px rgba(0,0,0,.6))'
    // 宠物头像
    const petImg = document.createElement('img')
    petImg.draggable = false
    petImg.alt = ''
    el.appendChild(petImg)
    // 空窝提示
    const emptySpan = document.createElement('span')
    emptySpan.className = 'map-nest-empty'
    emptySpan.textContent = '空'
    emptySpan.style.display = 'none'
    el.appendChild(emptySpan)
    // 蛋图标
    const eggImg = document.createElement('img')
    eggImg.className = 'map-nest-egg'
    eggImg.draggable = false
    eggImg.alt = ''
    eggImg.style.display = 'none'
    el.appendChild(eggImg)
    el._petImg = petImg
    el._emptySpan = emptySpan
    el._eggImg = eggImg
    return el
  }, [])
  const nestUpdateEl = useCallback((el, n) => {
    el.className = 'map-nest' + (n.pet ? '' : ' empty')
    el.dataset.gid = n.pet ? n.pet.gid : ''
    el.title = nestTitle(n)
    // 宠物头像 / 空窝提示
    if (n.pet && n.pet.img) {
      const src = imgURL(n.pet.img)
      if (el._petImg.src !== src) el._petImg.src = src
      el._petImg.style.display = ''
      el._emptySpan.style.display = 'none'
    } else if (n.pet) {
      el._petImg.style.display = 'none'
      el._emptySpan.style.display = 'none'
    } else {
      el._petImg.style.display = 'none'
      el._emptySpan.style.display = ''
    }
    // 蛋图标
    if (n.egg) {
      const src = imgURL(n.egg.icon)
      if (el._eggImg.src !== src) el._eggImg.src = src
      el._eggImg.style.display = ''
    } else {
      el._eggImg.style.display = 'none'
    }
  }, [])
  useOverlaySync(viewerRef, home.marks, nestBuildEl, nestUpdateEl, 'id', hasMap)

  // 涂色图层 overlay
  // canvas/SVG 常驻,新格子只更新内容,不重建 overlay。PiP 下 canvas 会被搬进另一个
  // document,每次 edge 变化都重建会在切换瞬间丢位图(跑图时涂地突然消失的根因)。
  const paintPathRef = useRef(null)
  useEffect(() => {
    const viewer = viewerRef.current
    if (!viewer || !paint.on || !paint.ready) return
    const rect = new OpenSeadragon.Rect(0, 0, 1, 1)
    const canvas = document.createElement('canvas')
    canvas.className = 'map-paint'
    canvas.width = paint.w
    canvas.height = paint.h
    canvas.style.position = 'absolute'
    canvas.style.pointerEvents = 'none'
    const addCanvas = () => viewer.addOverlay(canvas, rect, OpenSeadragon.Placement.TOP_LEFT)
    addCanvas()
    // 先挂载再绘制:PiP 切换时 canvas 会被 OpenSeadragon 带进另一个 document,
    // 若在挂载前 putImageData,移动/重挂后位图可能被清空。
    paint.attach(canvas)
    // SVG 描边
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
    svg.setAttribute('class', 'map-paint-edge')
    svg.setAttribute('viewBox', `0 0 ${paint.w} ${paint.h}`)
    svg.setAttribute('preserveAspectRatio', 'none')
    svg.style.position = 'absolute'
    svg.style.pointerEvents = 'none'
    svg.style.overflow = 'visible'
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path')
    path.setAttribute('d', paint.edge)
    path.setAttribute('fill', 'none')
    path.setAttribute('stroke', 'rgba(237,233,254,.95)')
    path.setAttribute('stroke-width', '1.2')
    path.setAttribute('vector-effect', 'non-scaling-stroke')
    svg.appendChild(path)
    paintPathRef.current = path
    const addSvg = () => viewer.addOverlay(svg, rect, OpenSeadragon.Placement.TOP_LEFT)
    addSvg()

    // 换场景时 viewer.open() 会清掉所有 overlay,而涂地数据/尺寸可能没变;
    // 不重新挂会一直消失,直到下次画布重建。
    const onOpen = () => {
      if (!canvas.isConnected) {
        addCanvas()
        paint.attach(canvas)
      }
      if (!svg.isConnected) addSvg()
    }
    viewer.addHandler('open', onOpen)

    return () => {
      viewer.removeHandler('open', onOpen)
      paintPathRef.current = null
      paint.attach(null)
      viewer.removeOverlay(canvas)
      viewer.removeOverlay(svg)
    }
  }, [paint.on, paint.ready, paint.w, paint.h, paint.attach, viewerRef, pip.pipOpen])

  // edge 变化(SSE 新格子/重置)只更新 SVG 路径,不重建 overlay。
  useEffect(() => {
    if (paintPathRef.current) paintPathRef.current.setAttribute('d', paint.edge)
  }, [paint.edge])

  // 洞穴层图 overlay
  const layerImgRef = useRef(null)
  useEffect(() => {
    const viewer = viewerRef.current
    if (!viewer || !hasMap) return
    if (pos?.layer && !layerError) {
      const li = pos.layer
      if (!layerImgRef.current) {
        layerImgRef.current = document.createElement('img')
        layerImgRef.current.className = 'map-layer'
        layerImgRef.current.style.pointerEvents = 'none'
        layerImgRef.current.style.userSelect = 'none'
        layerImgRef.current.draggable = false
        layerImgRef.current.onerror = () => setLayerError(true)
      }
      layerImgRef.current.src = imgURL(`bigmap/${li.img}.webp`)
      const rect = new OpenSeadragon.Rect(li.u0, li.v0, li.u1 - li.u0, li.v1 - li.v0)
      viewer.addOverlay(layerImgRef.current, rect, OpenSeadragon.Placement.TOP_LEFT)
    } else if (layerImgRef.current) {
      viewer.removeOverlay(layerImgRef.current)
    }
    return () => {
      if (layerImgRef.current) {
        viewer?.removeOverlay(layerImgRef.current)
      }
    }
  }, [pos?.layer, layerError, hasMap, viewerRef])

  // 跑图航线 overlay:只在卡洛西亚大陆(10003)显示,按圈画 11 条折线。
  // 整张 SVG 以归一化矩形 (0,0,1,1) 铺满底图,viewBox 用 0..1000 方便写坐标;
  // 线宽靠 non-scaling-stroke,缩放时始终是屏幕上的细线(与涂地描边同一套做法)。
  const routeElRef = useRef(null)
  useEffect(() => {
    const viewer = viewerRef.current
    if (!viewer) return
    const show = routeOn && hasMap && pos?.sceneResId === ROUTE_RES
    if (!show) {
      if (routeElRef.current) viewer.removeOverlay(routeElRef.current)
      return
    }
    if (!routeElRef.current) {
      const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
      svg.setAttribute('class', 'map-route')
      svg.setAttribute('viewBox', '0 0 1000 1000')
      svg.setAttribute('preserveAspectRatio', 'none')
      svg.style.position = 'absolute'
      svg.style.pointerEvents = 'none'
      svg.style.overflow = 'visible'
      for (const c of ROUTE_CIRCLES) {
        const path = document.createElementNS('http://www.w3.org/2000/svg', 'path')
        path.setAttribute('d', c.d)
        path.setAttribute('fill', 'none')
        path.setAttribute('stroke', c.color)
        path.setAttribute('stroke-width', '1.4')
        path.setAttribute('stroke-linejoin', 'round')
        path.setAttribute('stroke-linecap', 'round')
        path.setAttribute('vector-effect', 'non-scaling-stroke')
        path.setAttribute('opacity', '0.9')
        svg.appendChild(path)
      }
      routeElRef.current = svg
    }
    const add = () => {
      const el = routeElRef.current
      viewer.addOverlay(el, new OpenSeadragon.Rect(0, 0, 1, 1), OpenSeadragon.Placement.TOP_LEFT)
      // 压到标记层下面:插到 overlay 容器最前面,避免细线盖住精灵头像与玩家箭头
      if (el.parentNode && el.parentNode.firstChild !== el) el.parentNode.insertBefore(el, el.parentNode.firstChild)
    }
    if (!routeElRef.current.isConnected) add()
    // 换场景时 viewer.open() 会清空 overlay,重新挂上(同涂地层)
    const onOpen = () => { if (!routeElRef.current.isConnected) add() }
    viewer.addHandler('open', onOpen)
    return () => viewer.removeHandler('open', onOpen)
  }, [routeOn, hasMap, pos?.sceneResId, viewerRef])

  const applyPos = useCallback((p) => {
    if (p.layerOnly) {
      const li = p.layer ? p.layer.img : ''
      if (li !== layerRef.current) {
        layerRef.current = li
        setLayerError(false)
      }
      setPos((prev) => (prev ? { ...prev, layer: p.layer || null, sceneName: p.sceneName || prev.sceneName } : prev))
      return
    }
    const sceneChanged = p.img !== sceneRef.current
    if (sceneChanged) {
      sceneRef.current = p.img
      setImgError(false)
    }
    const li = p.layer ? p.layer.img : ''
    if (li !== layerRef.current) {
      layerRef.current = li
      setLayerError(false)
    }
    if (sceneChanged || li !== layerRef.current || !dispRef.current) {
      setPos(p)
    }
    if (p.u == null) {
      anchorRef.current = null
      dispRef.current = null
      return
    }
    const TELEPORT_DIST = 0.05
    const prev = dispRef.current
    const teleported = prev && Math.hypot(p.u - prev.u, p.v - prev.v) > TELEPORT_DIST
    if (teleported) {
      view.setFollow(true)
      focusRef.current = { u: p.u, v: p.v }
    }
    anchorRef.current = makeAnchor(p, (sceneChanged || teleported) ? null : dispRef.current, sceneChanged || teleported)
    if (sceneChanged || !dispRef.current) focusRef.current = { u: p.u, v: p.v }
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    let alive = true
    sceneRef.current = null
    openedSceneRef.current = null
    layerRef.current = null
    anchorRef.current = null
    dispRef.current = null
    setPos(null); setImgError(false); setLayerError(false); view.setFollow(true); view.setZoom(ZOOM_FALLBACK)
    getPosition().then((p) => { if (alive && p) applyPos(p) }).catch(() => {})
    return () => { alive = false }
  }, [account, applyPos]) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => subscribe((m) => { if (m.type === 'position') applyPos(m.data) }), [account, applyPos])

  return (
    <div className="map-page">
      <div className="map-layout">
        {!embedded && (
          <LayerPanel pois={pois} gathers={gathers} wilds={wilds} meteors={meteors} chess={chess} paint={paint} collapsed={collapsed}
            route={{ on: routeOn, toggle: () => setRouteOn((v) => !v), count: ROUTE.length, available: pos?.sceneResId === ROUTE_RES }}
            meteorSeason={meteorSeason} onMeteorSeasonChange={setMeteorSeason}
            onClose={() => setCollapsed(true)} />
        )}

        {!pos && <div className="empty">等待位置数据…(需后端正在抓包/回放,且玩家已登录并移动过)</div>}

        {pos && (
        <div className="map-vp-wrap">
        <div className="map-vp" ref={view.containerRef} style={{ '--ms': markerScale }} />
          {!hasMap && (
            <div className="map-nomap-overlay">
              <div className="map-nomap-name">{pos.sceneName || '未知场景'}</div>
              <div className="muted">该场景无底图,仅显示坐标</div>
              <div className="map-coords">X {pos.x} · Y {pos.y} · Z {pos.z}</div>
            </div>
          )}
          {!embedded && (
            <button className="map-btn map-ctrl map-layers-btn" title="图层"
              onClick={() => setCollapsed((c) => !c)}>☰</button>
          )}
          <div className="map-ctrl">
            <button className="map-btn" title="放大" onClick={() => view.zoomAround(1.4, view.vp.w / 2, view.vp.h / 2)}>＋</button>
            <button className="map-btn" title="缩小" onClick={() => view.zoomAround(1 / 1.4, view.vp.w / 2, view.vp.h / 2)}>－</button>
            <button className={'map-btn' + (view.follow ? ' on' : '')}
            title={view.follow ? '跟随中(拖地图暂停)' : '回到当前位置'}
            onClick={() => goToPlayer()}>◎</button>
            {!embedded && pip.supported && (
              <button className={'map-btn' + (pip.pipOpen ? ' on' : '')}
                title="小窗模式" onClick={pip.toggle}>
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                  <rect x="3" y="3" width="18" height="18" rx="2" />
                  <rect x="12" y="12" width="7" height="7" rx="1" fill="currentColor" stroke="none" />
                </svg>
              </button>
            )}
          </div>
        </div>
        )}
      </div>
      {detailGid != null && <PetDetailModal gid={detailGid} onClose={() => setDetailGid(null)} />}
    </div>
  )
}
