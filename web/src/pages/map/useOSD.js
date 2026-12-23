import { useState, useEffect, useRef, useCallback } from 'react'
import OpenSeadragon from 'openseadragon'
import { ZOOM_MIN, ZOOM_MAX, ZOOM_FALLBACK, clamp } from './motion'

// useOSD — OpenSeadragon viewer 封装:
// - 在 containerRef 内创建一个内部 div 给 OpenSeadragon 用(React 不碰它,避免重渲染清除 OSD 内部 DOM)
// - simpleImage 模式:单张 webp 底图
// - 暴露 zoom/follow 状态 + viewport API
// - 手势(拖动/滚轮/捏合)全部由 OpenSeadragon 内置处理
// - onTap:点击检测(canvas-click 事件)
// follow 跟随:每帧由 MapPage 的 RAF 循环调 panTo;拖动时监听 pan 事件取消跟随。

export function useOSD(active, onTap, onUserZoom) {
  const containerRef = useRef(null) // 外层容器(React 管理,设置 className/style)
  const viewerRef = useRef(null)
  const [vp, setVp] = useState({ w: 0, h: 0 })
  const [zoom, setZoom] = useState(ZOOM_FALLBACK)
  const [follow, setFollow] = useState(true)
  const focusRef = useRef({ u: 0.5, v: 0.5 })
  const stRef = useRef({ zoom, follow, vp })
  stRef.current = { zoom, follow, vp }
  const zoomKeepFollowRef = useRef(false)
  const setZoomKeepFollow = useCallback((v) => { zoomKeepFollowRef.current = v }, [])
  const followResumeRef = useRef(null)
  // 程序性 panTo 标记:RAF 循环调 panTo 时设 true,避免 pan 事件误取消跟随
  const programmaticPanRef = useRef(false)
  // 程序性 zoom 标记:openScene/goToPlayer 等设缩放时设 true,避免被当作用户手动缩放
  const programmaticZoomRef = useRef(false)
  // 场景初始缩放就绪标记:viewer.open() 内部会先触发一次归位 zoom=1,就绪前不计为用户缩放
  const sceneReadyRef = useRef(false)
  const userZoomedRef = useRef(false)
  const tapCb = useRef(onTap)
  tapCb.current = onTap
  const userZoomCb = useRef(onUserZoom)
  userZoomCb.current = onUserZoom

  // 初始化 viewer
  useEffect(() => {
    if (!active || !containerRef.current) return

    // 创建内部 div:OpenSeadragon 独占,React 不管理其子元素
    const osdDiv = document.createElement('div')
    osdDiv.style.cssText = 'position:absolute;inset:0;width:100%;height:100%'
    containerRef.current.appendChild(osdDiv)

    const viewer = OpenSeadragon({
      element: osdDiv,
      showNavigationControl: false,
      showFullPageControl: false,
      showHomeControl: false,
      showZoomControl: false,
      defaultZoomLevel: null, // 让 OpenSeadragon 自动 fit
      minZoomLevel: ZOOM_MIN,
      maxZoomLevel: ZOOM_MAX,
      visibilityRatio: 0.1,
      constrainDuringPan: false,
      wrapHorizontal: false,
      wrapVertical: false,
      gestureSettingsMouse: { clickToZoom: false, dblClickToZoom: false, pinchToZoom: true, scrollToZoom: true, dragToPan: true },
      gestureSettingsTouch: { clickToZoom: false, dblClickToZoom: false, pinchToZoom: true, dragToPan: true },
      // OSD 默认键盘里 F 翻转、R 旋转、0 复位、WASD/方向键平移；小窗里很容易误触。
      // 地图操作已有按钮/拖动/滚轮,不需要这套快捷键。
      keyboardNavEnabled: false,
      immediateRender: true,
      blendTime: 0,
      autoResize: true,
      preserveImageSizeOnResize: true,
      animationTime: 0,          // 缩放/平移动画时间:0=即时,消除延迟感
      zoomPerScroll: 1.3,        // 滚轮每次缩放倍率
      zoomPerSecond: 0,          // 捏合缩放速度(0=即时跟随手指)
    })

    viewerRef.current = viewer

    // 视口尺寸
    const updateVp = () => {
      const el = containerRef.current
      if (el) setVp({ w: el.clientWidth, h: el.clientHeight })
    }
    const ro = new ResizeObserver(updateVp)
    ro.observe(containerRef.current)
    updateVp()

    // 缩放事件:只在动画结束时更新 React 状态,避免每帧重渲染
    let zoomRaf = 0
    viewer.addHandler('zoom', () => {
      const isUser = sceneReadyRef.current && !programmaticZoomRef.current
      if (isUser && !zoomKeepFollowRef.current) setFollow(false)
      if (isUser) userZoomedRef.current = true
      if (zoomRaf) return
      zoomRaf = requestAnimationFrame(() => {
        zoomRaf = 0
        const z = viewer.viewport.getZoom(true)
        setZoom(z)
        if (isUser) userZoomCb.current?.(z)
      })
    })

    // 平移事件(仅用户拖动取消跟随,程序性 panTo 不取消)
    viewer.addHandler('pan', () => {
      if (programmaticPanRef.current) return
      if (!zoomKeepFollowRef.current) setFollow(false)
    })

    // 点击检测
    viewer.addHandler('canvas-click', (e) => {
      if (e.originalEvent && e.originalEvent.target) {
        tapCb.current?.(e.originalEvent.target)
      }
    })

    // PiP: 拖动后延迟恢复跟随
    viewer.addHandler('canvas-release', () => {
      if (zoomKeepFollowRef.current) {
        if (followResumeRef.current) clearTimeout(followResumeRef.current)
        followResumeRef.current = setTimeout(() => {
          setFollow(true)
          followResumeRef.current = null
        }, 1500)
      }
    })

    return () => {
      ro.disconnect()
      viewer.destroy()
      osdDiv.remove()
      viewerRef.current = null
    }
  }, [active])

  // 以视口某点为锚缩放
  const zoomAround = useCallback((factor, px, py) => {
    const viewer = viewerRef.current
    if (!viewer) return
    const viewport = viewer.viewport
    const point = viewport.pointFromPixel(new OpenSeadragon.Point(px, py))
    const z = viewport.getZoom(true)
    const nz = clamp(z * factor, ZOOM_MIN, ZOOM_MAX)
    viewport.zoomTo(nz, point, true)
  }, [])

  const setZoomVal = useCallback((z) => {
    const viewer = viewerRef.current
    if (!viewer) return
    viewer.viewport.zoomTo(z, null, true)
  }, [])

  // 打开底图(换场景)
  const openScene = useCallback((imgUrl, defaultZoomLevel) => {
    const viewer = viewerRef.current
    if (!viewer) return
    // 在 open 之前记住当前缩放——open() 会重置视口,之后就读不到原来的值了
    let savedZoom = 0
    if (sceneReadyRef.current) {
      try { savedZoom = viewer.viewport.getZoom(true) } catch (e) {}
    }
    sceneReadyRef.current = false
    // 先注册 handler 再调用 open,避免图片缓存时 open 事件先触发导致漏掉
    const applyZoom = () => {
      try {
        // 用户手动调过缩放:保持之前的缩放级别,只定位到玩家
        // 没手动调过(首次打开/重置后):用默认缩放
        const targetZoom = (userZoomedRef.current && savedZoom > 0)
          ? savedZoom
          : (defaultZoomLevel || savedZoom || 1)
        programmaticZoomRef.current = true
        viewer.viewport.zoomTo(targetZoom, null, true)
        const f = focusRef.current
        if (f) viewer.viewport.panTo(new OpenSeadragon.Point(f.u, f.v), true)
        programmaticZoomRef.current = false
        sceneReadyRef.current = true
        setZoom(targetZoom)
      } catch (e) {
        programmaticZoomRef.current = false
        sceneReadyRef.current = true
      }
    }
    function handler() {
      applyZoom()
      viewer.removeHandler('open', handler)
    }
    viewer.addHandler('open', handler)
    viewer.open({ type: 'image', url: imgUrl })
    // 兜底:如果图片已缓存导致 open 已同步触发过,这里也设一次
    requestAnimationFrame(() => {
      if (viewer.world.getItemCount() > 0) applyZoom()
    })
  }, [focusRef])

  const remeasure = useCallback(() => {
    const el = containerRef.current
    if (el) setVp({ w: el.clientWidth, h: el.clientHeight })
  }, [])

  useEffect(() => () => { if (followResumeRef.current) clearTimeout(followResumeRef.current) }, [])

  // 定位到玩家:立即跳转 + 开启跟随
  const goToPlayer = useCallback(() => {
    const viewer = viewerRef.current
    const f = focusRef.current
    setFollow(true)
    if (viewer && f) {
      programmaticPanRef.current = true
      viewer.viewport.panTo(new OpenSeadragon.Point(f.u, f.v), true)
      programmaticPanRef.current = false
    }
  }, [focusRef, viewerRef])

  return {
    containerRef, viewerRef, vp, zoom, setZoom: setZoomVal, follow, setFollow,
    focusRef, stRef, zoomAround, openScene, remeasure, setZoomKeepFollow,
    programmaticPanRef, goToPlayer,
  }
}
