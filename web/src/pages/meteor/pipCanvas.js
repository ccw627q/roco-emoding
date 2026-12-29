import { imgURL } from '../../components/icons'
import { voiceRange, sizeRange, voicePct, pctHot, voiceHot } from '../../utils/format'

// iOS 画中画专用 Canvas 2D 渲染器:
// 固定 720x410 画幅(无黑边、中途不改尺寸),与 PC/Android 的 2x3 通用「目标」卡片保持完全一致。
// 替代 html-to-image DOM 截图,避免 WKWebView 丢 WebP 图标、发糊、切后台卡帧与高耗电。

export const PIP_WIDTH = 720
export const PIP_HEIGHT = 410

const STAT_KEYS = { 1: 'hp', 2: 'attack', 3: 'spAttack', 4: 'defense', 5: 'spDefense', 6: 'speed' }
const FONT_SANS = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Helvetica Neue", sans-serif'

const imgCache = new Map()

function getCachedImg(relPath, onLoad) {
  if (!relPath) return null
  const url = imgURL(relPath)
  let rec = imgCache.get(url)
  if (!rec) {
    rec = { img: null, state: 'loading', listeners: new Set() }
    imgCache.set(url, rec)
    const im = new Image()
    im.onload = () => {
      rec.img = im
      rec.state = 'ok'
      const cbs = [...rec.listeners]
      rec.listeners.clear()
      cbs.forEach((fn) => fn())
    }
    im.onerror = () => {
      rec.state = 'err'
      rec.listeners.clear()
    }
    im.src = url
  }
  if (rec.state === 'ok') return rec.img
  if (rec.state === 'loading' && onLoad) rec.listeners.add(onLoad)
  return null
}

function typeColor(t) {
  if (!t) return '#8b949e'
  if (t === '异色') return '#f8519a'
  if (t === '污染') return '#9d6bf5'
  if (t === '奇异') return '#58a6ff'
  if (t.indexOf('混乱') === 0) return '#f0883e'
  return '#8b949e'
}

function hotColor(cls) {
  if (cls === 'val-hot-hi') return '#e3b341'
  if (cls === 'val-hot-lo') return '#58a6ff'
  return '#e6edf3'
}

function roundRectPath(ctx, x, y, w, h, r) {
  const rad = Math.min(r, w / 2, h / 2)
  ctx.beginPath()
  ctx.moveTo(x + rad, y)
  ctx.arcTo(x + w, y, x + w, y + h, rad)
  ctx.arcTo(x + w, y + h, x, y + h, rad)
  ctx.arcTo(x, y + h, x, y, rad)
  ctx.arcTo(x, y, x + w, y, rad)
  ctx.closePath()
}

function fitText(ctx, text, maxW) {
  if (!text) return ''
  if (ctx.measureText(text).width <= maxW) return text
  let s = String(text)
  while (s.length > 1 && ctx.measureText(s + '…').width > maxW) {
    s = s.slice(0, -1)
  }
  return s + '…'
}

function drawStatPill(ctx, x, y, iconPath, up, onAsset) {
  const w = 44
  const h = 28
  roundRectPath(ctx, x, y, w, h, 8)
  ctx.fillStyle = up ? 'rgba(63, 185, 80, 0.18)' : 'rgba(248, 81, 73, 0.18)'
  ctx.fill()
  ctx.strokeStyle = up ? 'rgba(63, 185, 80, 0.45)' : 'rgba(248, 81, 73, 0.45)'
  ctx.lineWidth = 1.2
  ctx.stroke()

  const ic = getCachedImg(iconPath, onAsset)
  if (ic) {
    ctx.drawImage(ic, x + 6, y + 5, 18, 18)
  }
  ctx.font = `800 17px ${FONT_SANS}`
  ctx.fillStyle = up ? '#3fb950' : '#f85149'
  ctx.textBaseline = 'middle'
  ctx.fillText(up ? '↑' : '↓', x + (ic ? 26 : 15), y + h / 2 + 0.5)
  return w
}

export function drawMeteorPipCard(ctx, data, { icons = {}, medalIcons = {}, onAsset } = {}) {
  const W = PIP_WIDTH
  const H = PIP_HEIGHT

  // 清屏为深色底
  ctx.save()
  ctx.fillStyle = '#0d1117'
  ctx.fillRect(0, 0, W, H)

  const active = !!data?.in
  const meteor = data?.meteor !== false
  const mutLabel = data?.typeName || '未知'
  const mutColor = typeColor(data?.typeName)
  const typeIconPath = mutLabel === '异色' ? (icons.shiny || data?.bloodIcon) : data?.bloodIcon
  const shinyState = data?.shinyState || ''
  const shinyExact = !!data?.shinyExact
  const prob = data?.prob

  const hp = data?.hp
  const max = data?.max
  const h = data?.height || 0
  const w = data?.weight || 0
  const v = data?.voice ?? 0
  const vKnown = h > 0
  const hPct = data?.heightPct
  const wPct = data?.weightPct
  const wTag = sizeRange(wPct)
  const vTag = vKnown ? voiceRange(v) : null
  const wTagIcon = wTag === '大块头' ? medalIcons?.[1001] : wTag === '小不点' ? medalIcons?.[1002] : ''
  const vTagIcon = vTag === '婉转声' ? medalIcons?.[1026] : vTag === '粗嗓门' ? medalIcons?.[1025] : ''
  const vPct = vKnown ? voicePct(v) : null
  const natPos = data?.naturePos || 0
  const natNeg = data?.natureNeg || 0

  const rawName = data?.enemy || data?.star || ''
  const shellPet = data?.shellPet || null
  const isShellName = rawName && (rawName === '龙棋士' || (data?.star && rawName === data.star))
  const petName = shellPet?.name || (isShellName ? '' : rawName)
  const petImgPath = shellPet?.img || data?.img || ''
  const displayName = meteor ? (petName || '目标') : (data?.enemy || '目标')
  const speciality = data?.speciality && data.speciality !== '无' ? data.speciality : ''
  const badgeLabel = !data ? '待机' : (!meteor ? '野生' : (data.star || '奇遇'))
  const isShiny = mutLabel === '异色' || shinyState === 'shiny'
  const hasMedal = !!(wTag || vTag)
  const hpPct = max > 0 && hp != null ? Math.max(0, Math.min(100, (hp / max) * 100)) : 0

  // 外卡片容器
  const cx = 14, cy = 14, cw = W - 28, ch = H - 28
  roundRectPath(ctx, cx, cy, cw, ch, 20)
  const bgGrad = ctx.createLinearGradient(0, cy, 0, cy + ch * 0.55)
  bgGrad.addColorStop(0, '#1c232d')
  bgGrad.addColorStop(1, '#141920')
  ctx.fillStyle = bgGrad
  ctx.fill()
  ctx.lineWidth = isShiny || hasMedal ? 2.5 : 1.5
  ctx.strokeStyle = isShiny
    ? 'rgba(248, 81, 154, 0.85)'
    : hasMedal
      ? 'rgba(227, 179, 65, 0.78)'
      : active
        ? 'rgba(76, 141, 255, 0.65)'
        : 'rgba(255, 255, 255, 0.12)'
  ctx.stroke()

  // —— 顶栏:头像 + 精灵名 + 等级 + 右侧动态胶囊 ——
  const avX = cx + 22, avY = cy + 16, avSize = 54
  ctx.save()
  ctx.beginPath()
  ctx.arc(avX + avSize / 2, avY + avSize / 2, avSize / 2, 0, Math.PI * 2)
  ctx.closePath()
  ctx.fillStyle = '#212833'
  ctx.fill()
  const avImg = getCachedImg(petImgPath, onAsset)
  if (avImg) {
    ctx.clip()
    ctx.drawImage(avImg, avX, avY, avSize, avSize)
  } else {
    ctx.font = `600 24px ${FONT_SANS}`
    ctx.fillStyle = 'rgba(139, 148, 158, 0.65)'
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'
    ctx.fillText('❖', avX + avSize / 2, avY + avSize / 2 + 1)
  }
  ctx.restore()

  ctx.beginPath()
  ctx.arc(avX + avSize / 2, avY + avSize / 2, avSize / 2, 0, Math.PI * 2)
  ctx.strokeStyle = 'rgba(255, 255, 255, 0.16)'
  ctx.lineWidth = 2
  ctx.stroke()

  // 右侧动态状态胶囊(待机 / 野生 / 动态战斗名)
  ctx.font = `600 18px ${FONT_SANS}`
  const badgeTextW = ctx.measureText(badgeLabel).width
  const badgePadX = 14
  const dotSpace = active ? 16 : 0
  const badgeW = badgeTextW + badgePadX * 2 + dotSpace
  const badgeH = 34
  const badgeX = cx + cw - 22 - badgeW
  const badgeY = avY + (avSize - badgeH) / 2
  roundRectPath(ctx, badgeX, badgeY, badgeW, badgeH, 17)
  ctx.fillStyle = active ? 'rgba(63, 185, 80, 0.14)' : '#212833'
  ctx.fill()
  ctx.strokeStyle = active ? 'rgba(63, 185, 80, 0.48)' : 'rgba(255, 255, 255, 0.12)'
  ctx.lineWidth = 1.4
  ctx.stroke()
  if (active) {
    ctx.beginPath()
    ctx.arc(badgeX + badgePadX + 4, badgeY + badgeH / 2, 5, 0, Math.PI * 2)
    ctx.fillStyle = '#3fb950'
    ctx.fill()
  }
  ctx.fillStyle = active ? '#3fb950' : '#8b949e'
  ctx.textAlign = 'left'
  ctx.textBaseline = 'middle'
  ctx.fillText(badgeLabel, badgeX + badgePadX + dotSpace, badgeY + badgeH / 2 + 0.5)

  // 特长胶囊(常驻在状态胶囊左侧:未下发特长时保持灰色「特长」不动,下发有效特长时亮起并显示具体名称)
  const specLabel = speciality || '特长'
  let rightLimit = badgeX - 10
  ctx.font = `${speciality ? '700' : '600'} 17px ${FONT_SANS}`
  const sw = ctx.measureText(specLabel).width + 22
  const sx = rightLimit - sw
  roundRectPath(ctx, sx, badgeY, sw, badgeH, 17)
  ctx.fillStyle = speciality ? 'rgba(56, 189, 248, 0.14)' : '#212833'
  ctx.fill()
  ctx.strokeStyle = speciality ? 'rgba(56, 189, 248, 0.48)' : 'rgba(255, 255, 255, 0.12)'
  ctx.lineWidth = 1.2
  ctx.stroke()
  ctx.fillStyle = speciality ? '#38bdf8' : '#8b949e'
  ctx.fillText(specLabel, sx + 11, badgeY + badgeH / 2 + 0.5)
  rightLimit = sx - 8
  // 未实锤时的异色概率胶囊(紧挨特长/状态胶囊左侧,避免撑高画布)
  if (meteor && !shinyExact && !data?.base && prob != null) {
    const pText = `异色 ${(Math.min(Math.max(prob, 0), 1) * 100).toFixed(1)}%`
    ctx.font = `700 17px ${FONT_SANS}`
    const pw = ctx.measureText(pText).width + 22
    const px = rightLimit - pw
    roundRectPath(ctx, px, badgeY, pw, badgeH, 17)
    ctx.fillStyle = 'rgba(236, 72, 153, 0.16)'
    ctx.fill()
    ctx.strokeStyle = 'rgba(236, 72, 153, 0.45)'
    ctx.lineWidth = 1.2
    ctx.stroke()
    ctx.fillStyle = '#f472b6'
    ctx.fillText(pText, px + 11, badgeY + badgeH / 2 + 0.5)
    rightLimit = px - 10
  }

  // 精灵名 + Lv 胶囊
  const nameX = avX + avSize + 14
  const lvText = data?.lv > 0 ? `Lv.${data.lv}` : ''
  ctx.font = `600 17px ${FONT_SANS}`
  const lvW = lvText ? ctx.measureText(lvText).width + 18 : 0
  const nameMaxW = Math.max(80, rightLimit - nameX - (lvW ? lvW + 10 : 0))
  ctx.font = `700 26px ${FONT_SANS}`
  const fittedName = fitText(ctx, displayName, nameMaxW)
  ctx.fillStyle = '#f0f6fc'
  ctx.textAlign = 'left'
  ctx.textBaseline = 'middle'
  ctx.fillText(fittedName, nameX, avY + avSize / 2 + 1)
  if (lvText) {
    const actualNameW = ctx.measureText(fittedName).width
    const lx = nameX + actualNameW + 10
    const ly = avY + (avSize - 28) / 2
    roundRectPath(ctx, lx, ly, lvW, 28, 14)
    ctx.fillStyle = '#212833'
    ctx.fill()
    ctx.strokeStyle = 'rgba(255, 255, 255, 0.12)'
    ctx.lineWidth = 1.2
    ctx.stroke()
    ctx.font = `600 16px ${FONT_SANS}`
    ctx.fillStyle = '#8b949e'
    ctx.fillText(lvText, lx + 9, ly + 14.5)
  }

  // 顶栏分割线
  const divY = avY + avSize + 14
  ctx.beginPath()
  ctx.moveTo(cx + 20, divY)
  ctx.lineTo(cx + cw - 20, divY)
  ctx.strokeStyle = 'rgba(255, 255, 255, 0.08)'
  ctx.lineWidth = 1.2
  ctx.stroke()

  // —— 2 列 × 3 行特征卡片网格 ——
  const gx = cx + 20
  const gy = divY + 14
  const gapX = 12
  const gapY = 10
  const cellW = (cw - 40 - gapX) / 2
  const cellH = (cy + ch - 18 - gy - gapY * 2) / 3

  const drawCell = (col, row, label, hotMode, drawVal) => {
    const x = gx + col * (cellW + gapX)
    const y = gy + row * (cellH + gapY)
    roundRectPath(ctx, x, y, cellW, cellH, 13)
    if (hotMode === 'shiny') {
      const g = ctx.createLinearGradient(x, y, x + cellW, y + cellH)
      g.addColorStop(0, 'rgba(248, 81, 154, 0.18)')
      g.addColorStop(0.75, '#1c222b')
      ctx.fillStyle = g
    } else if (hotMode === 'medal') {
      const g = ctx.createLinearGradient(x, y, x + cellW, y + cellH)
      g.addColorStop(0, 'rgba(227, 179, 65, 0.16)')
      g.addColorStop(0.75, '#1c222b')
      ctx.fillStyle = g
    } else {
      ctx.fillStyle = '#1c222b'
    }
    ctx.fill()
    ctx.lineWidth = 1.3
    ctx.strokeStyle = hotMode === 'shiny'
      ? 'rgba(248, 81, 154, 0.55)'
      : hotMode === 'medal'
        ? 'rgba(227, 179, 65, 0.55)'
        : 'rgba(255, 255, 255, 0.07)'
    ctx.stroke()

    ctx.font = `500 17px ${FONT_SANS}`
    ctx.fillStyle = '#8b949e'
    ctx.textAlign = 'left'
    ctx.textBaseline = 'top'
    ctx.fillText(label, x + 16, y + 11)

    drawVal(x, y, cellW, cellH)
  }

  // (0,0) 性格
  drawCell(0, 0, '性格', '', (x, y, cwCell, chCell) => {
    const vy = y + chCell - 24
    const natStr = data?.natureName || '—'
    ctx.font = `700 23px ${FONT_SANS}`
    ctx.fillStyle = '#e6edf3'
    ctx.textBaseline = 'middle'
    ctx.fillText(natStr, x + 16, vy)
    let px = x + 16 + ctx.measureText(natStr).width + 10
    if (natPos > 0) {
      const k = STAT_KEYS[natPos]
      px += drawStatPill(ctx, px, vy - 14, icons.stat && icons.stat[k], true, onAsset) + 6
    }
    if (natNeg > 0) {
      const k = STAT_KEYS[natNeg]
      drawStatPill(ctx, px, vy - 14, icons.stat && icons.stat[k], false, onAsset)
    }
  })

  // (1,0) 类型
  drawCell(1, 0, '类型', isShiny ? 'shiny' : '', (x, y, cwCell, chCell) => {
    const vy = y + chCell - 24
    let px = x + 16
    const ic = getCachedImg(typeIconPath, onAsset)
    if (ic) {
      ctx.drawImage(ic, px, vy - 13, 26, 26)
      px += 33
    }
    ctx.font = `700 23px ${FONT_SANS}`
    ctx.fillStyle = mutColor
    ctx.textBaseline = 'middle'
    ctx.fillText(mutLabel, px, vy)
    px += ctx.measureText(mutLabel).width + 8
    if (data?.bloodName && !mutLabel.includes(data.bloodName)) {
      ctx.font = `500 18px ${FONT_SANS}`
      ctx.fillStyle = 'rgba(230, 237, 243, 0.78)'
      ctx.fillText(fitText(ctx, data.bloodName, x + cwCell - px - 12), px, vy + 1)
    }
  })

  // (0,1) 血量 + 血条
  drawCell(0, 1, '血量', '', (x, y, cwCell, chCell) => {
    const vy = y + chCell - 25
    const txt = max ? `${hp ?? '?'} / ${max}` : '—'
    ctx.font = `700 23px ${FONT_SANS}`
    ctx.fillStyle = '#e6edf3'
    ctx.textBaseline = 'middle'
    ctx.fillText(txt, x + 16, vy)
    if (max > 0) {
      ctx.save()
      roundRectPath(ctx, x, y, cwCell, chCell, 13)
      ctx.clip()
      ctx.fillStyle = 'rgba(255, 255, 255, 0.08)'
      ctx.fillRect(x, y + chCell - 5, cwCell, 5)
      const hpGrad = ctx.createLinearGradient(x, 0, x + cwCell, 0)
      hpGrad.addColorStop(0, '#3fb950')
      hpGrad.addColorStop(1, '#56d364')
      ctx.fillStyle = hpGrad
      ctx.fillRect(x, y + chCell - 5, cwCell * (hpPct / 100), 5)
      ctx.restore()
    }
  })

  // (1,1) 身高 + 百分比
  drawCell(1, 1, '身高', '', (x, y, _cwCell, chCell) => {
    const vy = y + chCell - 24
    const txt = h > 0 ? `${(h / 100).toFixed(2)} m` : '—'
    ctx.font = `700 23px ${FONT_SANS}`
    ctx.fillStyle = '#e6edf3'
    ctx.textBaseline = 'middle'
    ctx.fillText(txt, x + 16, vy)
    if (hPct != null) {
      const px = x + 16 + ctx.measureText(txt).width + 8
      ctx.font = `600 18px ${FONT_SANS}`
      ctx.fillStyle = '#58a6ff'
      ctx.fillText(`${hPct.toFixed(1)}%`, px, vy + 0.5)
    }
  })

  // (0,2) 体重 + 奖牌 + 百分比
  drawCell(0, 2, '体重', wTag ? 'medal' : '', (x, y, _cwCell, chCell) => {
    const vy = y + chCell - 24
    const wCls = pctHot(wPct)
    const txt = w > 0 ? `${(w / 1000).toFixed(3)} kg` : '—'
    ctx.font = `700 22px ${FONT_SANS}`
    ctx.fillStyle = hotColor(wCls)
    ctx.textBaseline = 'middle'
    ctx.fillText(txt, x + 16, vy)
    let px = x + 16 + ctx.measureText(txt).width + 8
    if (wTag) {
      const mImg = getCachedImg(wTagIcon, onAsset)
      if (mImg) {
        ctx.drawImage(mImg, px, vy - 12, 24, 24)
        px += 30
      } else {
        ctx.font = `700 17px ${FONT_SANS}`
        ctx.fillStyle = hotColor(wCls)
        ctx.fillText(wTag, px, vy)
        px += ctx.measureText(wTag).width + 8
      }
    }
    if (wPct != null) {
      ctx.font = `600 18px ${FONT_SANS}`
      ctx.fillStyle = '#58a6ff'
      ctx.fillText(`${wPct.toFixed(1)}%`, px, vy + 0.5)
    }
  })

  // (1,2) 声音 + 奖牌 + 百分比
  drawCell(1, 2, '声音', vTag ? 'medal' : '', (x, y, _cwCell, chCell) => {
    const vy = y + chCell - 24
    const vCls = vKnown ? voiceHot(v) : ''
    const txt = vKnown ? `${v}` : '—'
    ctx.font = `700 23px ${FONT_SANS}`
    ctx.fillStyle = hotColor(vCls)
    ctx.textBaseline = 'middle'
    ctx.fillText(txt, x + 16, vy)
    let px = x + 16 + ctx.measureText(txt).width + 8
    if (vTag) {
      const mImg = getCachedImg(vTagIcon, onAsset)
      if (mImg) {
        ctx.drawImage(mImg, px, vy - 12, 24, 24)
        px += 30
      } else {
        ctx.font = `700 17px ${FONT_SANS}`
        ctx.fillStyle = vTag === '婉转声' ? '#e3b341' : '#58a6ff'
        ctx.fillText(vTag, px, vy)
        px += ctx.measureText(vTag).width + 8
      }
    }
    if (vKnown && vPct != null) {
      ctx.font = `600 18px ${FONT_SANS}`
      ctx.fillStyle = '#58a6ff'
      ctx.fillText(`${vPct.toFixed(1)}%`, px, vy + 0.5)
    }
  })

  ctx.restore()
}
