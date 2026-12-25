import React, { useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { IconsContext } from '../context'
import { imgURL, useImgFallback, InlineIcon } from './icons'
import { glassCard, glassLabel } from '../utils/format'

// 宠物名称行内的各种小徽标(性别/异色炫彩/血脉/形态/蛋组/系别/搭档标记)。

// Gender 渲染性别符号(♂ 蓝、♀ 粉,加大加粗,字体差异下也易辨)。
export function Gender({ g }) {
  if (g !== '♂' && g !== '♀') return null
  return <span className={'gender ' + (g === '♂' ? 'male' : 'female')}>{g}</span>
}

// Form 渲染地区/季节形态徽标(普通宠物为空)。
export function Form({ form }) {
  if (!form) return null
  return <span className="mark mark-form" title="形态">{form}</span>
}

// MarkIcon 渲染单个异色/炫彩标记图;无图或加载失败退化为原文字徽标(异/彩)。
function MarkIcon({ src, title, fallback, cls }) {
  const [bad, onError] = useImgFallback(src)
  if (src && !bad) {
    return <img className="mark-img" src={imgURL(src)} alt={title} title={title} onError={onError} />
  }
  return <span className={'mark ' + cls} title={title}>{fallback}</span>
}

// 赛季炫彩小标:优先用游戏图集里的赛季图标(异色赛季用专门的异色版),
// 图集缺图时退回红桃/四叶草/月亮等符号。
const SEASON_MARK = {
  1: { bg: '#1a1430', fg: '#e6d14c' }, // 暗夜拾光:月亮
  2: { bg: '#3a0f16', fg: '#e5576f' }, // 狂欢怪谈:红桃
  3: { bg: '#1f2a12', fg: '#8bd45a' }, // 铅字幻梦:四叶草
  4: { bg: '#202832', fg: '#b9c3cf' }, // 月涌狂想:月亮
  5: { bg: '#1e1030', fg: '#d4af37' }, // 圣龙宝藏
  1000: { bg: '#141414', fg: '#e8e8e8' }, // 黑白
}

function SeasonMark({ id, label, shiny }) {
  const [badYise, setBadYise] = useState(false)
  const [bad, setBad] = useState(false)
  const useYise = !!shiny && !badYise
  const src = imgURL(`dazzling/season_${id}${useYise ? '_yise' : ''}.webp`)
  if (!bad) {
    return <img className="mark-season-img" src={src} alt={label} aria-label={label}
      onError={() => (useYise ? setBadYise(true) : setBad(true))} />
  }
  const s = SEASON_MARK[id] || SEASON_MARK[1]
  let glyph
  if (id === 2) {
    glyph = <path d="M12 21.2C10.6 19.9 3.4 14.1 3.4 8.9C3.4 5.7 5.7 3.6 8.5 3.6C10.2 3.6 11.4 4.5 12 5.6C12.6 4.5 13.8 3.6 15.5 3.6C18.3 3.6 20.6 5.7 20.6 8.9C20.6 14.1 13.4 19.9 12 21.2Z" fill="currentColor" />
  } else if (id === 3) {
    glyph = (
      <>
        <circle cx="12" cy="6.4" r="4.1" fill="currentColor" />
        <circle cx="17.6" cy="12" r="4.1" fill="currentColor" />
        <circle cx="12" cy="17.6" r="4.1" fill="currentColor" />
        <circle cx="6.4" cy="12" r="4.1" fill="currentColor" />
        <path d="M12 15.5V22" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
      </>
    )
  } else if (id === 1000) {
    glyph = (
      <>
        <circle cx="12" cy="12" r="8.2" fill="none" stroke="currentColor" strokeWidth="1.8" />
        <path d="M12 3.8a8.2 8.2 0 0 0 0 16.4z" fill="currentColor" />
      </>
    )
  } else {
    glyph = <path d="M17.2 3.2a9.2 9.2 0 1 0 4.2 15.1A7.4 7.4 0 0 1 17.2 3.2Z" fill="currentColor" />
  }
  return (
    <span className="mark-season-ic" title={label} style={{ background: s.bg, color: s.fg }}>
      <svg viewBox="0 0 24 24" aria-hidden="true">{glyph}</svg>
    </span>
  )
}

// ColorfulMark 渲染炫彩标记;悬停/聚焦时用游戏原版色卡弹出预览。
// 赛季炫彩用小符号标记(红桃/四叶草/月亮),普通炫彩保留原炫彩图标。
function ColorfulMark({ p, icons }) {
  const glass = p.glass
  const card = glassCard(glass)
  const label = glassLabel(glass) || '炫彩'
  const season = !!(glass && glass.hiddenId)
  // 赛季炫彩优先于通用「异色炫彩」图标:同一只宠同时异色+赛季炫彩时,
  // 名字下应显示该赛季专属图标(异色版),不能退回 img_yisexuancai。
  const useSeasonGlyph = season
  const iconSrc = useSeasonGlyph ? '' : (p.shiny && icons.shinyColorful ? icons.shinyColorful : icons.colorful)
  const [bad, onError] = useImgFallback(iconSrc)
  const [pos, setPos] = useState(null)
  const [cardBad, setCardBad] = useState(false)
  const wrapRef = useRef(null)
  const show = () => {
    if (!card) return
    const r = wrapRef.current && wrapRef.current.getBoundingClientRect()
    if (!r) return
    const w = 110, h = 70
    let left = r.right + 6
    if (left + w > window.innerWidth - 8) left = Math.max(8, r.left - w - 6)
    const top = Math.max(8, Math.min(r.top + r.height / 2 - h / 2, window.innerHeight - h - 8))
    setCardBad(false)
    setPos({ left, top })
  }
  const hide = () => setPos(null)
  return (
    <span
      ref={wrapRef}
      className="mark-wrap"
      tabIndex={0}
      onMouseEnter={show}
      onMouseLeave={hide}
      onFocus={show}
      onBlur={hide}
    >
      {useSeasonGlyph
        ? <SeasonMark id={glass.hiddenId} label={label} shiny={p.shiny} />
        : iconSrc && !bad
          ? <img className="mark-img" src={imgURL(iconSrc)} alt={label} aria-label={label} onError={onError} />
          : <span className="mark mark-colorful" aria-label={label}>彩</span>}
      {pos && createPortal(
        <span className="dazzling-pop" style={{ left: pos.left, top: pos.top }}>
          {card && !cardBad
            ? <img src={imgURL(card)} alt={label} onError={() => setCardBad(true)} />
            : <span
                className="dazzling-fallback"
                aria-label={label}
                style={{ background: `linear-gradient(135deg, ${(glass && glass.c1) || '#555'}, ${(glass && glass.c2) || '#222'})` }}
              />}
        </span>,
        document.body,
      )}
    </span>
  )
}

// Marks 渲染异色/炫彩标记(优先游戏图标;两者兼具用合成的异色炫彩图)。
export function Marks({ p }) {
  const icons = React.useContext(IconsContext)
  if (!p) return null
  if (p.colorful) return <ColorfulMark p={p} icons={icons} />
  if (p.shiny) return <MarkIcon src={icons.shiny} title="异色" fallback="异" cls="mark-shiny" />
  return null
}

// Blood 渲染血脉(主图标 + 中文短名);iconOnly=仅图标(列表用,名称落到 title)。
export function Blood({ p, iconOnly }) {
  if (!p || !p.blood) return null
  return (
    <span className="blood" title={'血脉 ' + p.blood}>
      <InlineIcon src={p.bloodIcon} className="blood-ic" alt={p.blood} />{!iconOnly && p.blood}
    </span>
  )
}

// EggGroups 展示宠物蛋组(繁殖组)标签,每个组名 hover 显示官方描述;无蛋组返回 null。
export function EggGroups({ groups }) {
  if (!groups || !groups.length) return null
  return (
    <span className="egg-groups">
      {groups.map((g) => (
        <span key={g.id} className="egg-group" title={g.desc ? `蛋组 · ${g.desc}` : '蛋组'}>{g.name}</span>
      ))}
    </span>
  )
}

// Types 渲染系别(icons 与 types 一一对应,前置属性小图);plain=去掉色块背景,仅图标+文字。
export function Types({ types, icons, plain }) {
  const list = types || []
  const cls = plain ? 'type type-plain' : 'type'
  return (
    <>
      {list.map((t, i) => (
        <span key={i} className={cls} data-t={t}>
          <InlineIcon src={icons && icons[i]} className="type-ic" alt="" />{t}
        </span>
      ))}
      {list.length === 0 && <span className="muted">-</span>}
    </>
  )
}

// PetMark 渲染搭档标记徽章(橙色外框底 img_collect + 白色标记符号),叠在头像左上角;
// 无标记(值 0=无)或缺符号图时不渲染。
export function PetMark({ p }) {
  const icons = React.useContext(IconsContext)
  if (!p || !p.partnerMarkIcon || p.partnerMark === '无') return null
  return (
    <span className="pet-mark" title={p.partnerMark}>
      {icons.partnerFrame && <img className="pet-mark-frame" src={imgURL(icons.partnerFrame)} alt="" />}
      <img className="pet-mark-ic" src={imgURL(p.partnerMarkIcon)} alt={p.partnerMark} />
    </span>
  )
}
