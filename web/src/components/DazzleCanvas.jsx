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

class DazzleRenderer {
  constructor() {
    this.targets = new Set()
    this.frame = 0
    this.last = 0
    document.addEventListener('visibilitychange', () => {
      if (!document.hidden) this.request()
    })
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
    const W = Math.round(t.size * dpr)
    const H = W
    t.dpr = dpr
    t.W = W
    t.H = H
    t.canvas.width = W
    t.canvas.height = H
    t.canvas.style.width = t.size + 'px'
    t.canvas.style.height = t.size + 'px'
    t.ctx = t.canvas.getContext('2d')

    t.img = makeCanvas(W, H)
    t.img.ctx.drawImage(img, 0, 0, W, H)
    t.mask = makeCanvas(W, H)
    t.mask.ctx.drawImage(img, 0, 0, W, H)

    // 把剪影按多个比例描粗,得到轮廓 shape(白色 alpha);原图盖上去后只剩外圈。
    t.shape = makeCanvas(W, H)
    const grow = 2 * dpr
    const sMax = 1 + (2 * grow) / W
    for (let i = 0; i <= 8; i++) {
      const s = 1 + (sMax - 1) * i / 8
      const w = W * s
      const h = H * s
      t.shape.ctx.drawImage(img, (W - w) / 2, (H - h) / 2, w, h)
    }
    t.shape.ctx.globalCompositeOperation = 'source-in'
    t.shape.ctx.fillStyle = '#fff'
    t.shape.ctx.fillRect(0, 0, W, H)
    t.shape.ctx.globalCompositeOperation = 'source-over'

    // 静态外发光:给剪影填第二色,模糊后垫在最底层。
    const glow = makeCanvas(W, H)
    glow.ctx.drawImage(t.shape.node, 0, 0)
    glow.ctx.globalCompositeOperation = 'source-in'
    glow.ctx.fillStyle = t.c2
    glow.ctx.fillRect(0, 0, W, H)
    glow.ctx.globalCompositeOperation = 'source-over'
    t.glow = makeCanvas(W, H)
    t.glow.ctx.filter = 'blur(3px)'
    t.glow.ctx.globalAlpha = 0.4
    t.glow.ctx.drawImage(glow.node, 0, 0)
    t.glow.ctx.filter = 'none'
    t.glow.ctx.globalAlpha = 1

    t.rim = makeCanvas(W, H)
    t.particles = makeCanvas(W, H)
    t.spots = particleSpots(t.gid || 0)
    t.path = PATHS[t.particle] || PATHS[t.type === 2 ? '镂空五角星' : '四角星']
    t.hollow = !!(SHAPES[t.particle] || SHAPES[t.type === 2 ? '镂空五角星' : '四角星']).hollow
    t.ready = true
    t.onReady && t.onReady()
  }

  draw(t, time) {
    if (!t.ready || !t.ctx) return
    const { ctx, W, H, dpr } = t
    ctx.clearRect(0, 0, W, H)
    if (t.glow) ctx.drawImage(t.glow.node, 0, 0)

    // 双色流光轮廓:每帧用变化的 conic 渐变给 shape 上色。
    const rc = t.rim.ctx
    rc.clearRect(0, 0, W, H)
    rc.globalCompositeOperation = 'source-over'
    rc.drawImage(t.shape.node, 0, 0)
    rc.globalCompositeOperation = 'source-in'
    let grad
    if (rc.createConicGradient) {
      grad = rc.createConicGradient(time * 0.45, W / 2, H / 2)
    } else {
      grad = rc.createLinearGradient(0, 0, W, H)
    }
    grad.addColorStop(0, t.c1)
    grad.addColorStop(0.5, t.c2)
    grad.addColorStop(1, t.c1)
    rc.fillStyle = grad
    rc.fillRect(0, 0, W, H)
    rc.globalCompositeOperation = 'source-over'
    ctx.drawImage(t.rim.node, 0, 0)
    ctx.drawImage(t.img.node, 0, 0)

    // 粒子:绘制到临时画布,再用原图 alpha 裁掉精灵之外的部分。
    const pc = t.particles.ctx
    pc.clearRect(0, 0, W, H)
    t.spots.forEach((q, i) => {
      const phase = time * 1.8 + q.phase
      const alpha = 0.3 + 0.7 * (0.5 + 0.5 * Math.sin(phase))
      const scale = (q.size * dpr / 24) * (0.75 + 0.25 * Math.sin(phase * 0.8))
      pc.save()
      pc.translate((q.x / 100) * W, (q.y / 100) * H)
      pc.rotate(((q.rotate + time * 18) * Math.PI) / 180)
      pc.scale(scale, scale)
      pc.translate(-12, -12)
      pc.globalAlpha = alpha
      const color = i === 4 ? '#fff' : i % 2 ? t.c2 : t.c1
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
    const target = {
      canvas, src: url, gid: p.gid || 0, c1: glass.c1, c2: glass.c2,
      particle: glass.particle, type: glass.type, size: 48,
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
  }, [p.gid, url, glass?.c1, glass?.c2, glass?.particle, glass?.type])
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
        style={{ position: 'absolute', inset: 0, display: active && ready ? 'block' : 'none' }}
      />
    </>
  )
}
