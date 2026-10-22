import React, { useEffect, useRef, useState } from 'react'
import { subscribe } from '../../api'
import { imgURL } from '../../components/icons'

// PVP 对战 —— 实时显示敌我双方当前出战精灵。
// 数据源:后端 SSE type:"pvp"(见 internal/pipeline/pvp.go)。
//   data = { ts, state, in, round, mode, bid,
//            me:{uin,name,pet:{petId,gid,name,lv,typeName,hp,maxHp,spd,patk,matk,
//                  skills:[{id,name,icon,desc,dmg?,kill?}]}} ,
//            foe:{...} }
// pet 为该侧当前出战宠;skills 为其当前 4 个技能(icon 为相对路径,前端拼 /img/;
// desc 为技能描述,鼠标停留弹提示卡显示 名称+描述)。
// 我方技能带 dmg(对敌方出战宠的公式预估伤害,见后端 pvpEstDamage)与 kill(可斩杀)。
// 双方另有 others:该侧其余精灵的信息(含各自技能),出战位变更时轮换。
// bid 为对局标识:同一场对局内(观战 a→b 换视角)数据不重置,只对调两侧面板。
// 头部 ⇄ 按钮可手动对调两侧面板(仅换位置,不动已积累的数据),换对局时自动复位。

// 类型配色与陨石识别一致(异色/污染/奇异/混乱·X/首领/普通)。
function typeColor(t) {
  if (!t) return '#8b949e'
  if (t === '异色') return '#f8519a'
  if (t === '污染') return '#9d6bf5'
  if (t === '奇异') return '#58a6ff'
  if (t === '首领' || t === '巨兽') return '#e3b341'
  if (t === '黑魔法' || t === '异核') return '#db61a2'
  if (t.indexOf('混乱') === 0) return '#f0883e'
  return '#8b949e'
}

// SkillTip 技能悬浮提示卡:fixed 定位,显示 技能名 + 描述(desc)。
function SkillTip({ tip }) {
  if (!tip) return null
  return (
    <div className={'pvp-skill-tip' + (tip.below ? ' below' : '')} style={{ left: tip.x, top: tip.y }}>
      <div className="pvp-skill-tip-name">{tip.name}</div>
      {tip.desc ? <div className="pvp-skill-tip-desc">{tip.desc}</div>
        : <div className="pvp-skill-tip-desc muted">暂无技能描述</div>}
      {tip.energy != null && (
        <div className="pvp-skill-tip-desc">当前能量 {tip.energy}</div>
      )}
      {tip.dmg > 0 && (
        <div className="pvp-skill-tip-desc">
          公式预估：{tip.hits > 1
            ? `${tip.hits} 段 × 每段≈${Math.max(1, Math.round(tip.dmg / tip.hits))}，总伤害≈${tip.dmg}`
            : `伤害≈${tip.dmg}`}
          （按防御/属性计算的血量伤害）
        </div>
      )}
      {tip.srv > 0 && (
        <div className="pvp-skill-tip-desc">服务器数值 {tip.srv}（damage_param，非实际扣血）</div>
      )}
    </div>
  )
}

// 属性 buff 徽章:后端 buffs=[{n:buff名,k:通道+方向(p物攻/m魔攻/d物防/f魔防/s速度/c连击/e威力/t特性),s:层数,v?连击每层修正,d?描述,l?威力标签}]。
// 特性(被动技能)单独一行,直接显示特性名;普通 buff 仍用通道标签(力增/魔增…);威力类显示如「光系威力+50%」。
const BUFF_LABEL = {
  'p+': '力增', 'p-': '力减',
  'm+': '魔增', 'm-': '魔减',
  'd+': '物防增', 'd-': '物防减',
  'f+': '魔防增', 'f-': '魔防减',
  's+': '速度增', 's-': '速度减',
}
function buffLabel(b) {
  if (b.k === 'e') return b.l || b.n
  if (b.k === 'c+' || b.k === 'c-') return `连击${b.v > 0 ? '+' : ''}${b.v}`
  return BUFF_LABEL[b.k] || b.n
}
function buffTitle(b) {
  const base = b.n + (b.s > 1 ? ` ×${b.s}` : '')
  if (b.k === 't') return `特性 · ${base}${b.d ? ' · ' + b.d : ''}`
  if (b.k === 'c+' || b.k === 'c-') return base + ' · 连击次数修正已计入伤害预估'
  return b.d ? `${base} · ${b.d}` : base
}
function BuffBadge({ b }) {
  const kind = b.k === 't' ? 'trait' : (b.k === 'e' || b.k.endsWith('+') ? 'up' : 'dn')
  return (
    <span className={'pvp-buff ' + kind} title={buffTitle(b)}>
      {b.k === 't' ? b.n : buffLabel(b)}{!(b.k === 'e' && b.l) && b.s > 1 ? `×${b.s}` : ''}
    </span>
  )
}
function BuffBadges({ buffs }) {
  if (!buffs || !buffs.length) return null
  const traits = buffs.filter((b) => b.k === 't')
  const rest = buffs.filter((b) => b.k !== 't')
  return (
    <div className="pvp-buffs">
      {traits.length > 0 && (
        <div className="pvp-buff-group">
          <span className="pvp-buff-group-label">特性</span>
          {traits.map((b, i) => <BuffBadge key={i} b={b} />)}
        </div>
      )}
      {rest.length > 0 && (
        <div className="pvp-buff-group">
          {traits.length > 0 && <span className="pvp-buff-group-label">状态</span>}
          {rest.map((b, i) => <BuffBadge key={i} b={b} />)}
        </div>
      )}
    </div>
  )
}

// 当前能量:常规宠显示「当前 / 上限」;上限异常(99/9999 等首领值)只显示当前。
function energyText(pet) {
  if (!pet?.hasEnergy) return '—'
  const max = pet.maxEnergy
  return max > 0 && max <= 20 ? `${pet.energy} / ${max}` : `${pet.energy}`
}

// 速度:服务器未下发实际速度时显示 speed_min~speed_max 范围。
function speedText(pet) {
  if (pet?.spd > 0) return pet.spd
  return pet?.spdRange || '—'
}
function speedTitle(pet) {
  return pet?.spdRange && !(pet?.spd > 0) ? '实际速度未下发,显示可能范围' : undefined
}

// PetCard 当前出战精灵:头部(名字/类型/等级/能量)+ buff 徽章 + 四维(生命/速度/物攻/魔攻)+ 4 技能图标。
function PetCard({ pet, onTip, onTipHide }) {
  const skills = pet?.skills || []
  return (
    <div className="pvp-pet">
      <div className="pvp-pet-top">
        <b className="pvp-pet-name">{pet?.name || '未知'}</b>
        <span className="pvp-pet-type" style={{ color: typeColor(pet?.typeName) }}>{pet?.typeName || '—'}</span>
        <span className="pvp-pet-lv">Lv.{pet?.lv || '?'}</span>
        <span className="pvp-pet-energy" title="当前能量(魔能爆、触底强击等技能威力与它有关)">
          能量 <b>{energyText(pet)}</b>
        </span>
      </div>
      <BuffBadges buffs={pet?.buffs} />
      <div className="pvp-pet-grid">
        <div className="pvp-pet-cell"><span>生命</span>
          <b>{pet?.hp > 0 ? pet.hp : '—'}{pet?.maxHp > 0 ? ` / ${pet.maxHp}` : ''}</b></div>
        <div className="pvp-pet-cell"><span>速度</span><b title={speedTitle(pet)}>{speedText(pet)}</b></div>
        <div className="pvp-pet-cell"><span>物攻</span><b>{pet?.patk > 0 ? pet.patk : '—'}</b></div>
        <div className="pvp-pet-cell"><span>魔攻</span><b>{pet?.matk > 0 ? pet.matk : '—'}</b></div>
      </div>
      <div className="pvp-pet-defs">
        <span>物防 <b>{pet?.pdef > 0 ? pet.pdef : '—'}</b></span>
        <span>魔防 <b>{pet?.mdef > 0 ? pet.mdef : '—'}</b></span>
      </div>
      <div className="pvp-pet-skills">
        {skills.length ? skills.map((s) => (
          <div key={s.id} className="pvp-skill">
            {s.icon
              ? <img className="pvp-skill-icon" src={imgURL(s.icon)} alt={s.name}
                  onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide} />
              : <div className="pvp-skill-icon pvp-skill-none"
                  onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide}>{(s.name || '?').slice(0, 2)}</div>}
            {(s.dmg > 0 || s.srv > 0) && (
              <span className={'pvp-skill-dmg' + (s.dmg > 0 ? (s.kill ? ' kill' : '') : ' srv')}
                title={s.dmg > 0
                  ? `公式预估${s.hits > 1 ? ` ${s.hits} 段、总伤害` : ''}≈${s.dmg}（血量伤害）${s.srv > 0 ? `；服务器数值 ${s.srv}（非实际扣血）` : ''}`
                  : `服务器数值 ${s.srv}（damage_param，非实际扣血）`}>
                {s.dmg > 0
                  ? (s.kill ? '斩杀' : (s.hits > 1 ? `${s.hits}段≈${s.dmg}` : `≈${s.dmg}`))
                  : `伤${s.srv}`}
              </span>
            )}
          </div>
        ))
          : <span className="pvp-skill-empty muted">技能获取中…</span>}
      </div>
    </div>
  )
}

// PetBrief 替补精灵一行:名字/类型/等级 + 生命与四维 + 技能图标(出战位变更时自动轮换)。
function PetBrief({ pet, onTip, onTipHide }) {
  const skills = pet?.skills || []
  return (
    <div className="pvp-bench-row">
      <div className="pvp-bench-line">
        <b className="pvp-bench-name">{pet?.name || '未知'}</b>
        <BuffBadges buffs={pet?.buffs} />
        <span className="pvp-bench-type" style={{ color: typeColor(pet?.typeName) }}>{pet?.typeName || '—'}</span>
        <span className="pvp-bench-lv">Lv.{pet?.lv || '?'}</span>
      </div>
      <div className="pvp-bench-line pvp-bench-attrs">
        <span>生命 <b>{pet?.hp > 0 ? pet.hp : '—'}{pet?.maxHp > 0 ? ` / ${pet.maxHp}` : ''}</b></span>
        <span>速 <b title={speedTitle(pet)}>{speedText(pet)}</b></span>
        <span>物 <b>{pet?.patk > 0 ? pet.patk : '—'}</b></span>
        <span>魔 <b>{pet?.matk > 0 ? pet.matk : '—'}</b></span>
        <span>双防 <b>{pet?.pdef > 0 ? pet.pdef : '—'} / {pet?.mdef > 0 ? pet.mdef : '—'}</b></span>
        <span>能量 <b>{energyText(pet)}</b></span>
      </div>
      {skills.length > 0 && (
        <div className="pvp-bench-skills">
          {skills.map((s) => (s.icon
            ? <img key={s.id} className="pvp-skill-icon pvp-skill-sm" src={imgURL(s.icon)} alt={s.name}
                onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide} />
            : <div key={s.id} className="pvp-skill-icon pvp-skill-sm pvp-skill-none"
                onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide}>{(s.name || '?').slice(0, 2)}</div>))}
        </div>
      )}
    </div>
  )
}

// CopyID 玩家 ID 一键复制:优先 Clipboard API,HTTP/局域网非安全上下文回退到 execCommand。
function CopyID({ uin }) {
  const [copied, setCopied] = useState(false)
  const copy = async (e) => {
    e.stopPropagation()
    const text = String(uin)
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text)
      } else {
        throw new Error('clipboard unavailable')
      }
    } catch {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      try { document.execCommand('copy') } finally { document.body.removeChild(ta) }
    }
    setCopied(true)
    setTimeout(() => setCopied(false), 1200)
  }
  return (
    <button type="button" className={'pvp-copy-id' + (copied ? ' copied' : '')}
      title={copied ? `已复制 ID ${uin}` : `复制玩家 ID ${uin}`} onClick={copy}>
      {copied ? '已复制' : '复制'}
    </button>
  )
}

// TeamPanel 一侧:玩家名 + 当前出战精灵卡片 + 其余精灵(双方都显示,含各自技能)。
function TeamPanel({ label, team, side, onTip, onTipHide }) {
  const others = team?.others || []
  return (
    <div className={'pvp-team' + (side === 'me' ? ' pvp-team-me' : ' pvp-team-foe')}>
      <div className="pvp-team-head">
        <span className="pvp-team-label">{label}</span>
        <span className="pvp-team-player">{team?.name || '—'}</span>
        {team?.uin ? (
          <span className="pvp-team-uid-wrap">
            <span className="pvp-team-uid" title="玩家 ID">ID {team.uin}</span>
            <CopyID uin={team.uin} />
          </span>
        ) : null}
        {(team?.items || []).map((it) => (
          <span key={it.id} className={'pvp-team-item' + (it.eq ? ' eq' : '')}
            title={it.name + (it.eq ? '（已装备）' : '（未装备）') + (it.num > 1 ? ` ×${it.num}` : '')}>
            {it.name}{it.num > 1 ? `×${it.num}` : ''}
          </span>
        ))}
      </div>
      {team?.pet
        ? <PetCard pet={team.pet} onTip={onTip} onTipHide={onTipHide} />
        : <div className="pvp-team-empty muted">暂无出战精灵</div>}
      {others.length > 0 && (
        <div className="pvp-bench">
          <div className="pvp-bench-title">其余精灵 <b>{others.length}</b></div>
          {others.map((o) => <PetBrief key={o.petId} pet={o} onTip={onTip} onTipHide={onTipHide} />)}
        </div>
      )}
    </div>
  )
}

export default function Pvp() {
  const [live, setLive] = useState(null) // 最近一条 pvp 状态
  const [swapped, setSwapped] = useState(false) // 手动对调两侧面板(仅换位置,不动数据)
  const [tip, setTip] = useState(null) // 技能悬浮提示卡 {name, desc, x, y, below}
  const bidRef = useRef(null) // 上一场的对局标识:变化即视为换了对局

  // showTip 在图标上方弹提示卡;靠近视口顶部时翻到下方,并钳住水平位置。
  const showTip = (e, s) => {
    const r = e.currentTarget.getBoundingClientRect()
    const below = r.top < 180
    const x = Math.min(Math.max(r.left + r.width / 2, 125), window.innerWidth - 125)
    setTip({ name: s.name, desc: s.desc, x, y: below ? r.bottom + 8 : r.top - 8, below })
  }
  const hideTip = () => setTip(null)

  useEffect(() => {
    const unsub = subscribe((m) => {
      if (m.type !== 'pvp' || !m.data) return
      if (bidRef.current !== null && bidRef.current !== m.data.bid) setSwapped(false)
      bidRef.current = m.data.bid ?? null
      setLive(m.data)
    })
    return unsub
  }, [])

  const active = !!live?.in
  const me = swapped ? live?.foe : live?.me
  const foe = swapped ? live?.me : live?.foe

  return (
    <div className="pvp-page">
      <div className="pvp-head">
        <h2>PVP 对战</h2>
        <div className="pvp-head-side">
          {live && <span className="pvp-round">回合 <b>{live.round || 0}</b></span>}
          <button className="btn btn-icon" onClick={() => setSwapped((v) => !v)}
            title="对调我方/敌方面板(只换位置,不刷新已积累的精灵数据,便于对比)">⇄</button>
          <button className="btn btn-icon" onClick={() => setLive(null)} title="清除当前展示(等待下一场对战)">↻</button>
          <span className={'meteor-listen' + (active ? ' on' : '')}>
            <span className="meteor-listen-dot" />{active ? '对战中' : '监听中'}
          </span>
        </div>
      </div>

      {live?.me || live?.foe ? (
        <div className="pvp-arena">
          <TeamPanel label="我方" team={me} side="me" onTip={showTip} onTipHide={hideTip} />
          <div className="pvp-vs">VS</div>
          <TeamPanel label="敌方" team={foe} side="foe" onTip={showTip} onTipHide={hideTip} />
        </div>
      ) : (
        <div className="meteor-wait">
          <div className="meteor-spinner" />
          <div className="meteor-wait-text">等待 PVP 对战</div>
          <div className="meteor-wait-sub muted">
            进入与其他玩家的对战后,这里会实时显示双方当前出战精灵的名字、等级、类型、
            生命/速度/物攻/魔攻,以及它的 4 个技能图标
          </div>
        </div>
      )}
      <SkillTip tip={tip} />
    </div>
  )
}
