import React, { useEffect, useRef, useState } from 'react'
import { imgURL } from './icons'

// 炫彩头像 canvas 渲染器(参考 4937 的共享渲染思路):
// - 不挂 CSS filter/mask/逐元素动画;每个可见头像一块小 canvas。
// - 共用一个 rAF 循环,只画 IntersectionObserver 判定可见的目标;滚动时暂停,停下恢复。
// - 轮廓、双色流光、4 种粒子全部在 canvas 里画,颜色取解包 glass 配色。
// 画布内部按 dpr 放大,但上限 2,与列表 48px 头像匹配。

const SHAPES = {
  '四角星': { d: 'M12 0C13.2 8.4 15.6 10.8 24 12C15.6 13.2 13.2 15.6 12 24C10.8 15.6 8.4 13.2 0 12C8.4 10.8 10.8 8.4 12 0Z' },
  '爱心': { d: 'M12 21.2C10.6 19.9 3.4 14.1 3.4 8.9C3.4 5.7 5.7 3.6 8.5 3.6C10.2 3.6 11.4 4.5 12 5.6C12.6 4.5 13.8 3.6 15.5 3.6C18.3 3.6 20.6 5.7 20.6 8.9C20.6 14.1 13.4 19.9 12 21.2Z' },
  '方块': { d: 'M12 1.2L22.8 12L12 22.8L1.2 12Z' },
  '镂空五角星': { d: 'M12 1.6L14.7 9.1H22.6L16.2 13.7L18.6 21.1L12 16.6L5.4 21.1L7.8 13.7L1.4 9.1H9.3Z', hollow: true },
}
const PATHS = Object.fromEntries(Object.entries(SHAPES).map(([k, v]) => [k, new Path2D(v.d)]))
const imageCache = new Map()

// 赛季炫彩 UI 材质参数(从游戏 MI_UI_PetDazz_Season* 提取):
// S1 的 ColorGlassy1/2 在 2s A → 1s 过渡 → 2s B → 1s 过渡 之间轮播,
// 形成紫/黄边框;FlowLight/StarColor 用于流光和星点。
const SEASON_AURA = {
  1: { a: '#C0A3FF', b: '#FFDC3F', stayA: 2, stayB: 2, trans: 1 },
  2: { a: '#301919', b: '#F05353', stayA: 2, stayB: 2, trans: 1 },
  3: { a: '#F47CAA', b: '#E8FF7C', stayA: 2, stayB: 2, trans: 1 },
  4: { a: '#B3B3B3', b: '#686868', stayA: 2, stayB: 2, trans: 1 },
  5: { a: '#994FD3', b: '#E63946', stayA: 2, stayB: 2, trans: 1 },
  1000: { a: '#999999', b: '#040404', stayA: 2, stayB: 2, trans: 1 },
}

function hexRgb(hex) {
  const v = parseInt(hex.replace('#', ''), 16)
  return [(v >> 16) & 255, (v >> 8) & 255, v & 255]
}

function mixRgb(a, b, t) {
  return [
    Math.round(a[0] + (b[0] - a[0]) * t),
    Math.round(a[1] + (b[1] - a[1]) * t),
    Math.round(a[2] + (b[2] - a[2]) * t),
  ]
}

function cssRgb(c) {
  return `rgb(${c[0]},${c[1]},${c[2]})`
}

function getImage(url) {
  if (!imageCache.has(url)) {
    imageCache.set(url, new Promise((resolve, reject) => {
      const img = new Image()
      img.onload = () => resolve(img)
      img.onerror = reject
      img.src = url
    }))
  }
  return imageCache.get(url)
}

function makeCanvas(w, h) {
  const node = document.createElement('canvas')
  node.width = w
  node.height = h
  return { node, ctx: node.getContext('2d') }
}

function particleSpots(gid) {
  const base = [[30, 26], [64, 22], [40, 58], [70, 62], [51, 40]]
  return base.map(([x, y], i) => ({
    x: x + ((gid >> (i * 3)) & 5) - 2,
    y: y + ((gid >> (i * 2 + 1)) & 5) - 2,
    size: 5 + ((gid >> (i + 2)) & 3),
    rotate: ((gid + i * 37) % 60) - 30,
    phase: (gid % 17) / 4 + i * 1.7,
  }))
}

const PARTICLE_FPS = 30
const BLEED_PX = 4

// 12 方向均匀外扩描边,避免中心缩放导致细长耳朵/触角描边歪斜或一侧偏厚。
function drawDilatedMask(ctx, img, x, y, w, h, radius) {
  const steps = 12
  for (let i = 0; i < steps; i++) {
    const a = (i / steps) * Math.PI * 2
    ctx.drawImage(img, x + Math.cos(a) * radius, y + Math.sin(a) * radius, w, h)
  }
  ctx.drawImage(img, x, y, w, h)
  ctx.globalCompositeOperation = 'source-in'
  ctx.fillStyle = '#fff'
  ctx.fillRect(0, 0, ctx.canvas.width, ctx.canvas.height)
  ctx.globalCompositeOperation = 'source-over'
}

class DazzleRenderer {
  constructor() {
    this.targets = new Set()
    this.frame = 0
    this.last = 0
    this.scrollUntil = 0
    this.resumeTimer = 0
    document.addEventListener('visibilitychange', () => {
      if (!document.hidden) this.request()
    })
    window.addEventListener('scroll', () => {
      this.scrollUntil = performance.now() + 120
      if (this.resumeTimer) clearTimeout(this.resumeTimer)
      this.resumeTimer = setTimeout(() => {
        this.resumeTimer = 0
        if (this.targets.size) this.request()
      }, 130)
    }, { passive: true, capture: true })
  }

  add(target) {
    if (!this.targets.has(target)) this.targets.add(target)
    target.visible = true
    if (!target.ready && !target.loading) {
      target.loading = true
      getImage(target.src).then((img) => {
        target.loading = false
        if (target.disposed) return
        this.build(target, img)
        this.draw(target, performance.now() / 1000)
        this.request()
      }).catch(() => {
        target.loading = false
        target.onError && target.onError()
      })
    } else if (target.ready) {
      this.draw(target, performance.now() / 1000)
      this.request()
    }
  }

  remove(target) {
    target.visible = false
    this.targets.delete(target)
  }

  request() {
    if (!this.frame) this.frame = requestAnimationFrame(this.tick)
  }

  build(t, img) {
    const dpr = Math.min(window.devicePixelRatio || 1, 2)
    const pad = Math.round(BLEED_PX * dpr)
    const inner = Math.round(t.size * dpr)
    const W = inner + pad * 2
    const H = W
    t.dpr = dpr
    t.pad = pad
    t.inner = inner
    t.W = W
    t.H = H
    t.canvas.width = W
    t.canvas.height = H
    t.canvas.style.width = (t.size + BLEED_PX * 2) + 'px'
    t.canvas.style.height = (t.size + BLEED_PX * 2) + 'px'
    t.ctx = t.canvas.getContext('2d')

    t.img = makeCanvas(W, H)
    t.img.ctx.drawImage(img, pad, pad, inner, inner)
    t.mask = makeCanvas(W, H)
    t.mask.ctx.drawImage(img, pad, pad, inner, inner)

    // 赛季/隐藏炫彩:仅按 hiddenId 判定,避免新格式 type=2(爱心粒子)被误判。
    t.season = !!t.season
    t.aura = t.season
      ? (SEASON_AURA[t.hiddenId] || {
          a: t.c1, b: t.c2, stayA: 2, stayB: 2, trans: 1,
        })
      : null
    if (t.aura) {
      t.rgbA = hexRgb(t.aura.a)
      t.rgbB = hexRgb(t.aura.b)
      t.glowColor = t.aura.a
    } else {
      t.glowColor = t.c2
    }

    // 12 方向均匀外扩剪影(在出血留白内绘制,四边不被切平)。
    t.shape = makeCanvas(W, H)
    const radius = (t.season ? 2.6 : 1.9) * dpr
    drawDilatedMask(t.shape.ctx, img, pad, pad, inner, inner, radius)

    // 静态外发光:给外扩剪影填主光色并模糊,垫在最底层。
    const glow = makeCanvas(W, H)
    glow.ctx.drawImage(t.shape.node, 0, 0)
    glow.ctx.globalCompositeOperation = 'source-in'
    glow.ctx.fillStyle = t.glowColor
    glow.ctx.fillRect(0, 0, W, H)
    glow.ctx.globalCompositeOperation = 'source-over'
    t.glow = makeCanvas(W, H)
    t.glow.ctx.filter = `blur(${(t.season ? 2.8 : 2.4) * dpr}px)`
    t.glow.ctx.globalAlpha = t.season ? 0.5 : 0.42
    t.glow.ctx.drawImage(glow.node, 0, 0)
    t.glow.ctx.filter = 'none'
    t.glow.ctx.globalAlpha = 1

    t.rim = makeCanvas(W, H)
    t.particles = makeCanvas(W, H)
    t.spots = particleSpots(t.gid || 0)
    const shapeKey = t.season ? '四角星' : (SHAPES[t.particle] ? t.particle : '四角星')
    t.path = PATHS[shapeKey]
    t.hollow = !!SHAPES[shapeKey].hollow
    t.ready = true
    t.onReady && t.onReady()
  }

  draw(t, time) {
    if (!t.ready || !t.ctx) return
    const { ctx, W, H, pad, inner, dpr } = t
    ctx.clearRect(0, 0, W, H)

    // 1. 底层柔和外发光
    if (t.glow) ctx.drawImage(t.glow.node, 0, 0)

    // 2. 双色旋转流光轮廓(普通炫彩用配色 c1/c2;赛季炫彩用赛季主副色 + 呼吸明暗)
    const rc = t.rim.ctx
    rc.clearRect(0, 0, W, H)
    rc.globalCompositeOperation = 'source-over'
    rc.drawImage(t.shape.node, 0, 0)
    rc.globalCompositeOperation = 'source-in'
    let cA = t.c1
    let cB = t.c2
    if (t.season && t.aura) {
      const a = t.aura
      const cycle = a.stayA + a.trans + a.stayB + a.trans
      const p = ((time + (t.gid % 13) * 0.17) % cycle + cycle) % cycle
      let mix
      if (p < a.stayA) mix = 0
      else if (p < a.stayA + a.trans) mix = (p - a.stayA) / a.trans
      else if (p < a.stayA + a.trans + a.stayB) mix = 1
      else mix = 1 - (p - (a.stayA + a.trans + a.stayB)) / a.trans
      cA = cssRgb(mixRgb(t.rgbA, t.rgbB, mix))
      cB = cssRgb(mixRgb(t.rgbB, t.rgbA, mix))
    }
    const speed = t.season ? 0.75 : 0.45
    let grad
    if (rc.createConicGradient) {
      grad = rc.createConicGradient(time * speed, W / 2, H / 2)
    } else {
      grad = rc.createLinearGradient(0, 0, W, H)
    }
    grad.addColorStop(0, cA)
    grad.addColorStop(0.5, cB)
    grad.addColorStop(1, cA)
    rc.fillStyle = grad
    rc.fillRect(0, 0, W, H)
    rc.globalCompositeOperation = 'source-over'
    ctx.drawImage(t.rim.node, 0, 0)

    // 3. 宠物头像本体
    ctx.drawImage(t.img.node, 0, 0)

    // 4. 脸部/主体粒子与赛季扫光(裁切在宠物剪影内部)
    const pc = t.particles.ctx
    pc.clearRect(0, 0, W, H)

    if (t.season && t.aura) {
      // 赛季专属斜向流光扫过头像本体
      const sweep = ((time * 0.42 + (t.gid % 11) * 0.13) % 1.6) - 0.3
      const sx = pad + sweep * inner
      const band = pc.createLinearGradient(sx - inner * 0.35, pad, sx + inner * 0.35, pad + inner)
      band.addColorStop(0, 'rgba(255,255,255,0)')
      band.addColorStop(0.45, cA)
      band.addColorStop(0.55, 'rgba(255,255,255,0.85)')
      band.addColorStop(0.65, cB)
      band.addColorStop(1, 'rgba(255,255,255,0)')
      pc.save()
      pc.globalAlpha = 0.28
      pc.fillStyle = band
      pc.fillRect(pad, pad, inner, inner)
      pc.restore()
    }

    t.spots.forEach((q, i) => {
      const phase = time * 1.8 + q.phase
      const alpha = (t.season ? 0.2 : 0.25) + (t.season ? 0.65 : 0.68) * (0.5 + 0.5 * Math.sin(phase))
      const scale = (q.size * dpr / 24) * (0.75 + 0.25 * Math.sin(phase * 0.8))
      pc.save()
      pc.translate(pad + (q.x / 100) * inner, pad + (q.y / 100) * inner)
      pc.rotate(((q.rotate + time * 18) * Math.PI) / 180)
      pc.scale(scale, scale)
      pc.translate(-12, -12)
      pc.globalAlpha = alpha
      const color = i === 4 ? '#fff' : i % 2 ? cB : cA
      pc.shadowColor = color
      pc.shadowBlur = 2 * dpr
      if (t.hollow) {
        pc.strokeStyle = color
        pc.lineWidth = 1.8
        pc.stroke(t.path)
      } else {
        pc.fillStyle = color
        pc.fill(t.path)
      }
      pc.restore()
    })
    pc.globalCompositeOperation = 'destination-in'
    pc.drawImage(t.mask.node, 0, 0)
    pc.globalCompositeOperation = 'source-over'
    ctx.drawImage(t.particles.node, 0, 0)
  }

  tick = (now) => {
    this.frame = 0
    if (document.hidden) return
    if (now < this.scrollUntil) return
    if (now - this.last < 1000 / PARTICLE_FPS) {
      this.frame = requestAnimationFrame(this.tick)
      return
    }
    this.last = now
    const time = now / 1000
    let drew = 0
    for (const t of this.targets) {
      if (t.visible && t.ready) {
        this.draw(t, time)
        drew++
      }
    }
    if (drew) this.frame = requestAnimationFrame(this.tick)
  }
}

const renderer = new DazzleRenderer()

// 列表用:注册一个 canvas 目标;未就绪/离开视口时用普通 img 占位。
export function DazzleCanvas({ p, src, className, onError }) {
  const canvasRef = useRef(null)
  const imgRef = useRef(null)
  const onErrorRef = useRef(onError)
  onErrorRef.current = onError
  const [ready, setReady] = useState(false)
  const [active, setActive] = useState(false)
  const glass = p.glass
  const url = imgURL(src)
  useEffect(() => {
    const canvas = canvasRef.current
    const img = imgRef.current
    if (!canvas || !img || !glass) return
    const measured = Math.round(img.getBoundingClientRect().width) || 48
    const target = {
      canvas, src: url, gid: p.gid || 0, c1: glass.c1, c2: glass.c2,
      hiddenId: glass.hiddenId || 0,
      season: !!glass.hiddenId,
      particle: glass.particle, type: glass.type, size: measured,
      visible: false, ready: false, loading: false, disposed: false,
      onReady: () => setReady(true),
      onError: () => { onErrorRef.current && onErrorRef.current() },
    }
    const io = new IntersectionObserver(([e]) => {
      setActive(e.isIntersecting)
      if (e.isIntersecting) renderer.add(target)
      else renderer.remove(target)
    }, { rootMargin: '180px 0px' })
    io.observe(img)
    return () => {
      io.disconnect()
      target.disposed = true
      renderer.remove(target)
    }
  }, [p.gid, url, glass?.c1, glass?.c2, glass?.particle, glass?.type, glass?.hiddenId])
  return (
    <>
      <img
        ref={imgRef}
        className={className}
        src={url}
        alt={p.species}
        loading="lazy"
        onError={onError}
        style={{ visibility: ready && active ? 'hidden' : 'visible' }}
      />
      <canvas
        ref={canvasRef}
        className={className + ' dazzle-canvas'}
        aria-hidden="true"
        style={{
          position: 'absolute',
          left: -BLEED_PX,
          top: -BLEED_PX,
          borderRadius: 0,
          background: 'transparent',
          pointerEvents: 'none',
          display: active && ready ? 'block' : 'none',
        }}
      />
    </>
  )
}
