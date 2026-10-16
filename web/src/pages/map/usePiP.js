import { useState, useCallback, useRef, useEffect } from 'react'
import OpenSeadragon from 'openseadragon'

// usePiP — Chrome Document Picture-in-Picture 小窗模式(Chrome 116+)
// 把地图视口移到独立悬浮窗中,玩游戏时地图置顶显示。
// OpenSeadragon 的 MouseTracker 绑在主 document 上,PiP 窗口里的鼠标事件不会被捕获。
// 所以在 PiP body 上挂原生 pointer/wheel 监听器:
// - pointerdown/move/up 转发给 OSD 内部 canvas 的 MouseTracker(setPointerCapture)
// - 拖动时取消跟随,释放后 1.5s 自动恢复跟随
export function usePiP({ vpRef, viewerRef, setFollow, setZoomKeepFollow, remeasure }) {
  const [pipOpen, setPipOpen] = useState(false)
  const pipWinRef = useRef(null)
  const placeholderRef = useRef(null)
  const followResumeRef = useRef(null)
  const draggingRef = useRef(false)
  const downTargetRef = useRef(null)

  const toggle = useCallback(async () => {
    if (pipWinRef.current) { pipWinRef.current.close(); return }

    if (!('documentPictureInPicture' in window)) {
      alert('需要 Chrome 116+ 才能使用地图小窗模式')
      return
    }

    const el = vpRef?.current
    if (!el) return

    // 占位符:关窗时把地图移回来
    const ph = document.createElement('div')
    ph.className = 'map-pip-placeholder'
    ph.textContent = '地图在小窗中显示'
    el.parentNode.insertBefore(ph, el)
    placeholderRef.current = ph

    const pip = await documentPictureInPicture.requestWindow({
      width: 480, height: 480,
    })
    pipWinRef.current = pip

    // 复制样式表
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
      'margin:0;height:100%;overflow:hidden;background:#0d1117;touch-action:none;overscroll-behavior:contain'

    // 先开启「缩放/平移不取消跟随」,再移动容器——否则移动过程中 OSD 触发 pan 会把跟随取消
    setZoomKeepFollow?.(true)

    // 移动容器到 PiP
    pip.document.body.appendChild(el)
    el.classList.add('pip-mode')

    // 自动跟随 + 触发重算
    setFollow?.(true)
    requestAnimationFrame(() => remeasure?.())
    setTimeout(() => remeasure?.(), 120)

    // 在 PiP body 上挂原生事件:转发给 OSD 内部 canvas + 拖动/释放跟随逻辑
    const pipBody = pip.document.body

    const findOsdCanvas = () => {
      // OpenSeadragon 的 canvas 元素在容器内
      return el.querySelector('.openseadragon-canvas') ||
             el.querySelector('canvas')
    }

    const onPointerDown = (e) => {
      // 如果点的是控件按钮,不处理
      if (e.target.closest?.('.map-btn') || e.target.closest?.('.map-ctrl')) return
      draggingRef.current = false
      downTargetRef.current = e.target
      const canvas = findOsdCanvas()
      if (canvas) {
        // 转发给 OSD canvas
        canvas.dispatchEvent(new PointerEvent('pointerdown', {
          pointerId: e.pointerId,
          pointerType: e.pointerType,
          clientX: e.clientX,
          clientY: e.clientY,
          bubbles: true,
          cancelable: true,
        }))
        try { canvas.setPointerCapture(e.pointerId) } catch {}
      }
    }

    const onPointerMove = (e) => {
      const canvas = findOsdCanvas()
      if (canvas) {
        canvas.dispatchEvent(new PointerEvent('pointermove', {
          pointerId: e.pointerId,
          pointerType: e.pointerType,
          clientX: e.clientX,
          clientY: e.clientY,
          bubbles: true,
          cancelable: true,
        }))
      }
      // 如果有按下的 pointer,标记为拖动并取消跟随
      if (e.buttons > 0 && !draggingRef.current) {
        draggingRef.current = true
        setFollow?.(false)
        if (followResumeRef.current) { clearTimeout(followResumeRef.current); followResumeRef.current = null }
      }
    }

    const onPointerUp = (e) => {
      const canvas = findOsdCanvas()
      if (canvas) {
        canvas.dispatchEvent(new PointerEvent('pointerup', {
          pointerId: e.pointerId,
          pointerType: e.pointerType,
          clientX: e.clientX,
          clientY: e.clientY,
          bubbles: true,
          cancelable: true,
        }))
        try { canvas.releasePointerCapture(e.pointerId) } catch {}
      }
      // 释放后 1.5s 自动恢复跟随
      if (draggingRef.current) {
        if (followResumeRef.current) clearTimeout(followResumeRef.current)
        followResumeRef.current = setTimeout(() => {
          setFollow?.(true)
          followResumeRef.current = null
          draggingRef.current = false
        }, 1500)
      }
    }

    const onWheel = (e) => {
      e.preventDefault?.()
      const viewer = viewerRef?.current
      if (!viewer) return
      // 直接调用 OSD viewport 缩放,不靠合成 WheelEvent 转发——
      // 合成事件在 PiP document 里可能被 OSD 的 MouseTracker 忽略,导致缩放不生效。
      // 不硬限制,让 OSD 内部 maxZoomLevel 统一控制,跟浏览器一致。
      const factor = e.deltaY < 0 ? 1.5 : 1 / 1.5
      const viewport = viewer.viewport
      const z = viewport.getZoom(true)
      const nz = z * factor
      // 以鼠标位置为锚点缩放
      const rect = el.getBoundingClientRect()
      const px = e.clientX - rect.left
      const py = e.clientY - rect.top
      const point = viewport.pointFromPixel(new OpenSeadragon.Point(px, py))
      viewport.zoomTo(nz, point, true)
    }

    pipBody.addEventListener('pointerdown', onPointerDown)
    pipBody.addEventListener('pointermove', onPointerMove)
    pipBody.addEventListener('pointerup', onPointerUp)
    pipBody.addEventListener('pointercancel', onPointerUp)
    pipBody.addEventListener('wheel', onWheel, { passive: false })

    // 关闭时移回 + 清理
    pip.addEventListener('pagehide', () => {
      pipBody.removeEventListener('pointerdown', onPointerDown)
      pipBody.removeEventListener('pointermove', onPointerMove)
      pipBody.removeEventListener('pointerup', onPointerUp)
      pipBody.removeEventListener('pointercancel', onPointerUp)
      pipBody.removeEventListener('wheel', onWheel)
      if (followResumeRef.current) { clearTimeout(followResumeRef.current); followResumeRef.current = null }
      if (placeholderRef.current && el) {
        placeholderRef.current.parentNode.insertBefore(el, placeholderRef.current)
        placeholderRef.current.remove()
        placeholderRef.current = null
        el.classList.remove('pip-mode')
      }
      pipWinRef.current = null
      setPipOpen(false)
      setZoomKeepFollow?.(false)
      requestAnimationFrame(() => remeasure?.())
      setTimeout(() => remeasure?.(), 120)
    })

    setPipOpen(true)
  }, [vpRef, viewerRef, setFollow, setZoomKeepFollow, remeasure])

  useEffect(() => () => {
    pipWinRef.current?.close()
  }, [])

  const supported = typeof window !== 'undefined' &&
    'documentPictureInPicture' in window

  return { pipOpen, toggle, supported }
}
