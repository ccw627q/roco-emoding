import React, { useContext, useEffect, useRef, useState } from 'react'
import { AccountContext } from '../../context'
import { getLivePvp, subscribeLivePvp, clearLivePvp } from './live'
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
      {tip.extra && (
        <div className="pvp-skill-tip-desc">额外技能：不占 1~4 号位，不参与传动/相邻机制</div>
      )}
      {tip.charge && (
        <div className="pvp-skill-tip-desc">需蓄力:下回合释放;伤害为释放时预估</div>
      )}
      {tip.cost != null && (
        <div className={'pvp-skill-tip-desc pvp-skill-tip-cost' +
          (tip.costBase != null ? (tip.cost > tip.costBase ? ' up' : tip.cost < tip.costBase ? ' down' : '') : '')}>
          消耗能量 {tip.cost}
          {tip.costBase != null ? `（基础 ${tip.costBase}，${tip.cost - tip.costBase > 0 ? '+' : ''}${tip.cost - tip.costBase}）` : ''}
        </div>
      )}
      {tip.pos > 0 && (
        <div className="pvp-skill-tip-desc">
          技能位：{tip.pos} 号位{tip.tr > 0
            ? ` · 回合开始传动 ${tip.tr} 格${tip.trTrait > 0
              ? `（技能 ${tip.trSkill || 0} + 特性 ${tip.trTrait}）` : ''}`
            : ''}
        </div>
      )}
      {tip.adjMode > 0 && (
        <div className="pvp-skill-tip-desc">
          两侧技能威力：{tip.adjL} / {tip.adjR} · {tip.adjMode === 1
            ? `和÷${tip.adjDiv} = ${tip.adjVal}`
            : `差÷${tip.adjDiv} = +${tip.adjVal}`}
        </div>
      )}
      {tip.nearPow > 0 && (
        <div className="pvp-skill-tip-desc">相邻被动：威力+{tip.nearPow}</div>
      )}
      {tip.nearCost != null && tip.nearCost !== 0 && (
        <div className="pvp-skill-tip-desc">
          相邻被动：能耗{tip.nearCost > 0 ? '+' : ''}{tip.nearCost}
        </div>
      )}
      {tip.choice && (
        <div className="pvp-skill-tip-desc">
          {tip.slotPow > 0
            ? `二选一：伤害按 +${tip.slotPow} 威力估算；选「额外传动」时伤害更低`
            : '二选一：当前位置只能选额外传动，不影响伤害'}
        </div>
      )}
      {(tip.slotPow || tip.slotHits || tip.slotCost || tip.slotPrio) && (
        <div className="pvp-skill-tip-desc">
          当前槽位加成：
          {[
            tip.slotPow ? `威力${tip.slotPow > 0 ? '+' : ''}${tip.slotPow}` : '',
            tip.slotHits ? `连击+${tip.slotHits}` : '',
            tip.slotCost ? `能耗${tip.slotCost > 0 ? '+' : ''}${tip.slotCost}` : '',
            tip.slotPrio ? `先手${tip.slotPrio > 0 ? '+' : ''}${tip.slotPrio}` : '',
          ].filter(Boolean).join('，')}
        </div>
      )}
      {tip.gp > 0 && (
        <div className="pvp-skill-tip-desc">
          齿轮扭矩：位置变化 {tip.gpN || 0} 次 × +{tip.gp} 威力
          {tip.gpN > 0 ? `（已 +${tip.gp * tip.gpN}）` : ''}
        </div>
      )}
      {tip.copiedFrom > 0 && (
        <div className="pvp-skill-tip-desc pvp-skill-tip-trait">
          由「{tip.copiedName || '取念'}」复制，能耗已按服务器下发值显示
        </div>
      )}
      {tip.hitsExtra > 0 && (
        <div className="pvp-skill-tip-desc pvp-skill-tip-trait">
          侵蚀：目标中毒/印记 +{tip.hitsExtra} 段连击（已计入段数与总伤害）
        </div>
      )}
      {tip.starHits > 0 && (
        <div className="pvp-skill-tip-desc pvp-skill-tip-star">
          星陨印记：敌方 {tip.starHits} 层，本次连击 +{tip.starHits}（已计入段数与总伤害）
        </div>
      )}
      {tip.dmg > 0 && (
        <div className="pvp-skill-tip-desc">
          {tip.star > 0
            ? `公式预估：技能${tip.hits > 1 ? ` ${tip.hits} 段` : ''}≈${tip.skillDmg} + 星陨引爆≈${tip.star} = 总伤害≈${tip.dmg}`
            : `公式预估：${tip.hits > 1
              ? `${tip.hits} 段 × 每段≈${Math.max(1, Math.round(tip.dmg / tip.hits))}，总伤害≈${tip.dmg}`
              : `伤害≈${tip.dmg}`}`}
          （按防御/属性计算的血量伤害）
        </div>
      )}
      {tip.dmgAlt > 0 && (
        <div className="pvp-skill-tip-desc">
          第二档≈{tip.dmgAlt}：双防未下发时按种族无个体基础面板估（主档为个体10）
        </div>
      )}
      {tip.star > 0 && (
        <div className="pvp-skill-tip-desc pvp-skill-tip-star">
          星陨引爆：{tip.starStacks} 层{tip.starCake > 0 ? `（含雪糕 +${tip.starCake}）` : ''} · 威力 {tip.starPower} · 额外幻系伤害≈{tip.star}（已计入总伤害与斩杀）
        </div>
      )}
      {tip.starNeed != null && (
        <div className={'pvp-skill-tip-desc pvp-skill-tip-star' + (tip.starNeedOK ? '' : ' bad')}>
          {!tip.starNeedOK
            ? '星陨 99 层仍不足以斩杀'
            : tip.starNeed === 0
              ? '技能本身即可斩杀，无需星陨'
              : `星陨斩杀线：至少 ${tip.starNeed} 层（当前 ${tip.starStacks} 层${tip.starCake > 0 ? `，含雪糕 +${tip.starCake}` : ''}，${tip.starNeed <= tip.starStacks ? '已满足' : `还差 ${tip.starNeed - tip.starStacks} 层`}）`}
        </div>
      )}
      {tip.freeze > 0 && (
        <div className={'pvp-skill-tip-desc pvp-skill-tip-frost' + (tip.freezeKill ? ' kill' : '')}>
          冻结 +{tip.freeze} 层{tip.freezeTrait ? `（含${tip.freezeTrait} +${tip.freezeTraitN}）` : ''}
          {' '}· 结算后斩杀线 {tip.freezePct}%{tip.freezeHp > 0 ? `（${tip.freezeHp} HP）` : ''}
          {tip.freezeKill ? ' · 当前可直接斩杀' : ''}
        </div>
      )}
      {tip.freezeImmune && (
        <div className="pvp-skill-tip-desc muted">目标冰系，免疫冻结</div>
      )}
      {tip.burn > 0 && (
        <div className={'pvp-skill-tip-desc pvp-skill-tip-burn' + (tip.burnImmune ? ' muted' : '')}>
          灼烧 +{tip.burn} 层{tip.burnTrait ? `（含${tip.burnTrait} +${tip.burnTraitN}）` : ''}
          {' '}· 结算后 {tip.burnAfter} 层 · 回合末≈{tip.burnDmg}
          {tip.burnGrow ? ` · 煤渣草：下回合增至 ${tip.burnNext} 层` : ` · 随后衰减至 ${tip.burnNext} 层`}
          {tip.burnImmune ? ' · 火系免疫' : ''}
        </div>
      )}
      {tip.poison > 0 && (
        <div className={'pvp-skill-tip-desc pvp-skill-tip-poison' + (tip.poisonImmune ? ' muted' : '')}>
          中毒 +{tip.poison} 层{tip.poisonTrait ? `（含${tip.poisonTrait} +${tip.poisonTraitN}）` : ''}
          {' '}· 结算后 {tip.poisonAfter} 层 · 回合末≈{tip.poisonDmg}
          {tip.poisonMarkDmg > 0 ? `（含印记≈${tip.poisonMarkDmg}）` : ''}
          {tip.poisonImmune ? ' · 毒系免疫（印记仍结算）' : ''}
        </div>
      )}
      {tip.parasite > 0 && (
        <div className={'pvp-skill-tip-desc pvp-skill-tip-parasite' + (tip.parasiteImmune ? ' muted' : '')}>
          寄生 +{tip.parasite} 层{tip.parasiteTrait ? `（含${tip.parasiteTrait} +${tip.parasiteTraitN}）` : ''}
          {' '}· 结算后 {tip.parasiteAfter} 层 · 回合末≈{tip.parasiteDmg}（敌方回等量）
          {tip.parasiteImmune ? ' · 草系免疫' : ''}
        </div>
      )}
      {tip.dotKill && !tip.kill && (
        <div className="pvp-skill-tip-desc pvp-skill-tip-dot">
          回合末状态可击杀：直接伤害≈{tip.dmg || 0} + 灼烧/中毒/寄生≈{tip.dotDmg} = ≈{tip.dotTotal}
        </div>
      )}
      {tip.srv > 0 && (
        <div className="pvp-skill-tip-desc">服务器数值 {tip.srv}（伤害预览，非实际扣血）</div>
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
  'ch': '蓄力',
}
function buffLabel(b) {
  if (b.k === 'e') return b.l || b.n
  if (b.k === 'c+' || b.k === 'c-') return `连击${b.v > 0 ? '+' : ''}${b.v}`
  return BUFF_LABEL[b.k] || b.n
}
function buffTitle(b) {
  const base = b.n + (b.s > 1 ? ` ×${b.s}` : '')
  if (b.k === 't') return `特性 · ${base}${b.d ? ' · ' + b.d : ''}`
  if (b.k === 'ch') return base + ' · 蓄力中,下回合释放蓄力技能'
  if (b.k === 'c+' || b.k === 'c-') return base + ' · 连击次数修正已计入伤害预估'
  return b.d ? `${base} · ${b.d}` : base
}
function BuffBadge({ b }) {
  const kind = b.k === 't' ? 'trait' : (b.k === 'ch' ? 'charge' : (b.k === 'e' || b.k.endsWith('+') ? 'up' : 'dn'))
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

// 状态图标:内联 SVG,避免依赖字体/表情符号。
function SnowIcon() {
  return (
    <svg className="pvp-chip-ico" viewBox="0 0 24 24" aria-hidden="true">
      <g stroke="currentColor" strokeWidth="2" strokeLinecap="round" fill="none">
        <path d="M12 2v20M3.3 7l17.4 10M20.7 7 3.3 17" />
        <path d="M12 5.5 9.5 3M12 5.5 14.5 3M12 18.5 9.5 21M12 18.5 14.5 21" />
      </g>
    </svg>
  )
}
function BoltIcon() {
  return (
    <svg className="pvp-chip-ico" viewBox="0 0 24 24" aria-hidden="true">
      <path d="M13 2 5 14h6l-1 8 8-12h-6l1-8z" fill="currentColor" />
    </svg>
  )
}
function PoisonIcon() {
  return (
    <svg className="pvp-chip-ico" viewBox="0 0 24 24" aria-hidden="true">
      <path d="M12 2s6 7.2 6 12a6 6 0 0 1-12 0c0-4.8 6-12 6-12z" fill="currentColor" />
      <circle cx="10" cy="13" r="1.5" fill="rgba(0,0,0,.35)" />
    </svg>
  )
}
function FlameIcon() {
  return (
    <svg className="pvp-chip-ico" viewBox="0 0 24 24" aria-hidden="true">
      <path d="M12 2c2.2 4.2 5.4 6.1 5.4 10.2A5.4 5.4 0 0 1 12 17.6a5.4 5.4 0 0 1-5.4-5.4c0-2.1 1.1-3.3 2.2-4.4.1 2.1 1 3 2 3.2-.3-3.2 0-5.9 1.2-9z" fill="currentColor" />
    </svg>
  )
}
function ParasiteIcon() {
  return (
    <svg className="pvp-chip-ico" viewBox="0 0 24 24" aria-hidden="true">
      <path d="M12 22c0-6.2 2.8-9.6 7.5-11-4.7-1.4-7.5-4.8-7.5-11-0 6.2-2.8 9.6-7.5 11 4.7 1.4 7.5 4.8 7.5 11z" fill="currentColor" />
    </svg>
  )
}

// HpBar 游戏同款血条:绿色圆角条 + 居中「当前 / 上限」。
// 冻结在左侧画出斩杀区与冻结线;引电把即将扣除的血量画成条尾的斜纹预览。
function HpBar({ pet, compact, assumeFull = true }) {
  const hp = pet?.hp
  const max = pet?.maxHp
  const hasMax = max > 0
  // hpKnown 区分「当前血量 0」与「还没收到当前血量」。
  // 出战宠未同步时先按满血占位；场下精灵不补发历史血量，未同步就显示「— / 上限」。
  const hpKnown = pet?.hpKnown ?? (hp > 0)
  const assumed = hasMax && !hpKnown && assumeFull
  const unsynced = hasMax && !hpKnown && !assumeFull
  const shownHp = hasMax ? (hpKnown ? Math.max(0, hp || 0) : assumed ? max : 0) : 0
  const dead = hasMax && hpKnown && shownHp <= 0
  const pct = hasMax ? Math.max(0, Math.min(100, (shownHp / max) * 100)) : 0
  const f = pet?.freeze
  const freezePct = hasMax && !unsynced && !dead && f && f.s > 0 && !f.immune ? Math.min(100, f.pct) : 0
  const s = pet?.shock
  const shockActive = !!(s && s.s > 0 && !s.immune)
  const shockDmg = hasMax && !unsynced && !dead && shockActive ? (s.s >= 2 ? s.dmg : s.next) : 0
  const shockPct = hasMax && shockDmg > 0 ? Math.min(pct, (shockDmg / max) * 100) : 0
  const lethal = !!(s && s.lethal && !s.immune)
  const poison = pet?.poison
  const poisonStacks = (poison?.s || 0) + (poison?.m || 0)
  const poisonDmg = hasMax && !unsynced && !dead && poisonStacks > 0 ? poison.dmg : 0
  const poisonParts = []
  if (poison?.s > 0) poisonParts.push(poison.immune ? `中毒${poison.s}层免疫` : `中毒${poison.s}层≈${poison.pdmg}`)
  if (poison?.m > 0) poisonParts.push(`印记${poison.m}层≈${poison.mdmg}`)
  const poisonPct = hasMax && poisonDmg > 0 ? Math.min(pct, (poisonDmg / max) * 100) : 0
  const burn = pet?.burn
  const burnDmg = hasMax && !unsynced && !dead && burn?.s > 0 ? burn.dmg : 0
  const parasite = pet?.parasite
  const parasiteDmg = hasMax && !unsynced && !dead && parasite?.s > 0 ? parasite.dmg : 0
  const dualPreview = shockPct > 0 && poisonPct > 0
  const title = hasMax
    ? unsynced
      ? `生命上限 ${max}（当前血量未同步；中途加入不会补发历史血量，等该宠下次血量变化或上场后更新）`
      : [
        assumed ? `生命上限 ${max}（当前生命尚未下发，先按满血显示）` : `生命 ${shownHp} / ${max}（${Math.round(pct)}%）${dead ? ' · 已力竭' : ''}`,
        freezePct > 0 ? `冻结线 ${f.pct}%：剩余 ≤ ${f.hp} HP 时力竭` : '',
        shockDmg > 0 ? `引电${s.s >= 2 ? '引爆' : '叠满 2 层引爆'}将扣 ≈${shockDmg} HP` : '',
        poisonDmg > 0 ? `中毒/印记回合末将扣 ≈${poisonDmg} HP（${poisonParts.join(' + ')}${poison.resist && !poison.immune ? '，中毒部分效果抗性 -50% 已计入' : ''}）` : '',
        burnDmg > 0 ? `灼烧 ${burn.s} 层回合末将扣 ≈${burnDmg} HP${burn.grow ? '（煤渣草：层数不减半，下回合继续增长）' : `，随后衰减至 ${burn.nextS} 层`}` : '',
        parasiteDmg > 0 ? `寄生 ${parasite.s} 层回合末将扣 ≈${parasiteDmg} HP（敌方回复等量生命）` : '',
      ].filter(Boolean).join('\n')
    : '生命上限未下发，等待服务器数据'
  return (
    <div className={'pvp-hpbar' + (compact ? ' sm' : '') + (hasMax ? '' : ' unknown') + (unsynced ? ' unsynced' : '') + (assumed ? ' assumed' : '') + (dead ? ' dead' : '') + (shockActive ? ' shocked' : '') + (dualPreview ? ' dual-preview' : '')}>
      <div className="pvp-hpbar-track" title={title}>
        {hasMax && !unsynced && <div className="pvp-hpbar-fill" style={{ width: `${pct}%` }} />}
        {freezePct > 0 && <div className="pvp-hpbar-frost" style={{ width: `${freezePct}%` }} />}
        {shockPct > 0 && (
          <div className={'pvp-hpbar-incoming' + (lethal ? ' lethal' : '')}
            style={{ left: `${pct - shockPct}%`, width: `${shockPct}%` }} />
        )}
        {poisonPct > 0 && (
          <div className="pvp-hpbar-poison"
            style={{ left: `${pct - poisonPct}%`, width: `${poisonPct}%` }} />
        )}
        {freezePct > 0 && <div className="pvp-hpbar-frost-line" style={{ left: `${freezePct}%` }} />}
        <span className="pvp-hpbar-text">{hasMax ? (unsynced ? `— / ${max}` : `${shownHp} / ${max}`) : '— / —'}</span>
      </div>
      {(shockDmg > 0 || poisonDmg > 0 || burnDmg > 0 || parasiteDmg > 0) && (
        <span className="pvp-hpbar-deltas">
          {shockDmg > 0 && (
            <span className={'pvp-hpbar-delta' + (lethal ? ' lethal' : '')}
              title={lethal ? '引电引爆可直接斩杀' : '引电将扣除的血量预览'}>−{shockDmg}</span>
          )}
          {poisonDmg > 0 && (
            <span className="pvp-hpbar-delta poison"
              title={`中毒/印记回合末预计扣血${poison.immune ? '（中毒对毒系无效，仅印记结算）' : poison.resist ? '（中毒部分效果抗性已减半）' : ''}`}>−{poisonDmg}</span>
          )}
          {burnDmg > 0 && (
            <span className={'pvp-hpbar-delta burn' + (burn.lethal ? ' lethal' : '')}
              title={`灼烧回合末预计扣血${burn.lethal ? '，可直接打倒' : ''}；${burn.grow ? '煤渣草在场，层数改为增长' : `随后衰减至 ${burn.nextS} 层`}`}>−{burnDmg}</span>
          )}
          {parasiteDmg > 0 && (
            <span className={'pvp-hpbar-delta parasite' + (parasite.lethal ? ' lethal' : '')}
              title={`寄生回合末预计扣血${parasite.lethal ? '，可直接打倒' : ''}，敌方回复等量生命`}>−{parasiteDmg}</span>
          )}
        </span>
      )}
    </div>
  )
}

// 大雪球(小雪人/雪怪):显示已用不同冰系技能进度(0/2、1/2)和累计触发次数。
function SnowmanChip({ pet }) {
  const s = pet?.snowman
  const n = s?.n || 0
  if (n <= 0) return null // 只在场上用过至少一个冰系技能后显示
  const need = s.need || 2
  const trig = s.trig || 0
  const ready = n + 1 >= need
  const title = `大雪球：已使用 ${n}/${need} 个不同冰系技能，累计触发 ${trig} 次` +
    (ready
      ? '；再用 1 个不同冰系技能，敌方获得 4 层冻结（20% 斩杀线）'
      : `；再用 ${need - n} 个不同冰系技能触发`)
  return (
    <span className={'pvp-snowman' + (ready ? ' ready' : '')} title={title}>
      大雪球 <b>{n}/{need}</b>{trig > 0 ? ` ×${trig}` : ''}
    </span>
  )
}

// 冻结:每层 5% 最大生命的斩杀线,不是每层直接扣血;冰系精灵免疫。
function FreezeChip({ pet }) {
  const f = pet?.freeze
  if (!f || !(f.s > 0)) return null
  const main = f.immune ? '冻结免疫' : f.lethal ? '冻结斩杀' : `冻结 ×${f.s}`
  const sub = f.immune ? '冰系' : f.lethal ? '已低于斩杀线' : `≤${f.pct}% 力竭`
  const title = f.immune
    ? `冻结 ${f.s} 层(冰系精灵免疫)`
    : `冻结 ${f.s} 层:剩余生命 ≤ ${f.pct}%(${f.hp} HP)时力竭`
  return (
    <span className={'pvp-freeze' + (f.immune ? ' immune' : f.lethal ? ' lethal' : '')} title={title}>
      <SnowIcon />{main}<em>{sub}</em>
    </span>
  )
}

// 蓄力状态:龙系技能需要蓄力一回合,下回合释放;优先显示正在蓄的技能名。
function ChargeChip({ pet }) {
  if (!pet?.charge) return null
  const label = pet?.chargeSkill ? `蓄力中:${pet.chargeSkill}` : '蓄力中'
  return <span className="pvp-charge" title="蓄力中:下回合释放蓄力技能,伤害为释放时预估">{label}</span>
}

// 引电:2 层自动引爆,造成 25% 最大生命的电系伤害;只吃电系克制/抵抗。
function ShockChip({ pet, weather }) {
  const s = pet?.shock
  if (!s || !(s.s > 0)) return null
  const lethal = s.lethal && !s.immune
  const mult = s.immune ? '电系免疫'
    : s.mult > 1 ? `电系克制×${s.mult}`
      : s.mult < 1 ? `电系抵抗×${s.mult}` : '电系×1'
  const base = `引电 ${s.s} 层：每 2 层引爆，造成 25% 最大生命电系伤害（${mult}）`
  const detail = s.immune
    ? '；电系精灵免疫引电'
    : s.s >= 2
      ? `；当前引爆≈${s.dmg} HP${s.lethal ? '，可直接斩杀' : ''}`
      : `；再获得 1 层（共 2 层）引爆≈${s.next} HP`
  const thunder = weather === '雷鸣' ? '；雷鸣天气下电系技能会附加引电' : ''
  return (
    <span className={'pvp-shock' + (s.immune ? ' immune' : lethal ? ' lethal' : '')}
      title={base + detail + thunder}>
      <BoltIcon />引电
      {!s.immune && (
        <span className="pvp-shock-pips" aria-label={`${s.s} 层`}>
          <i className={s.s >= 1 ? 'on' : ''} /><i className={s.s >= 2 ? 'on' : ''} />
        </span>
      )}
      <em>{s.immune ? '免疫' : s.s >= 2 ? `引爆≈${s.dmg}` : `2层≈${s.next}`}</em>
    </span>
  )
}

// 中毒/印记:回合结束受到 3% 最大生命 × 层数;中毒对毒系无效,印记对毒系照常结算。
function PoisonChip({ pet }) {
  const p = pet?.poison
  const ps = p?.s || 0
  const ms = p?.m || 0
  if (!p || ps + ms <= 0) return null
  const pdmg = p.pdmg ?? (p.immune ? 0 : p.dmg)
  const mdmg = p.mdmg ?? 0
  const immunePoison = !!p.immune
  const label = ps > 0 && ms > 0 ? `中毒${ps}·印记${ms}` : ps > 0 ? `中毒 ×${ps}` : `印记 ×${ms}`
  const main = immunePoison ? (ms > 0 ? `印记 ×${ms}` : '中毒免疫') : label
  const sub = immunePoison && ms === 0 ? '毒系' : `回合末≈${pdmg + mdmg}`
  const parts = []
  if (ps > 0) parts.push(immunePoison ? `中毒 ${ps} 层(毒系免疫)` : `中毒 ${ps} 层≈${pdmg}`)
  if (ms > 0) parts.push(`中毒印记 ${ms} 层≈${mdmg}`)
  const title = parts.join(' + ') + ';回合结束结算' +
    (!immunePoison && p.resist ? '(中毒部分效果抗性 -50% 已计入)' : '')
  return (
    <span className={'pvp-poison' + (immunePoison && ms === 0 ? ' immune' : '')} title={title}>
      <PoisonIcon />{main}<em>{sub}</em>
    </span>
  )
}

// 灼烧:回合末 2% 生命 × 层数,火系免疫;常规层数减半,燃薪虫「煤渣草」在场时改为增长。
function BurnChip({ pet }) {
  const b = pet?.burn
  if (!b || !(b.s > 0)) return null
  const immune = !!b.immune
  const grow = !!b.grow
  const main = immune ? '灼烧免疫' : `灼烧 ×${b.s}`
  const sub = immune ? '火系' : grow ? `回合末≈${b.dmg} · 增长` : `回合末≈${b.dmg}`
  const title = immune
    ? `灼烧 ${b.s} 层(火系精灵免疫)`
    : `灼烧 ${b.s} 层:回合末受到 2% 生命 × 层数的火系伤害≈${b.dmg} HP` +
      (grow
        ? `;煤渣草在场,层数不减半,下回合增至 ${b.nextS} 层(回合末≈${b.nextDmg})`
        : `;随后衰减至 ${b.nextS} 层(回合末≈${b.nextDmg})`)
  return (
    <span className={'pvp-burn' + (immune ? ' immune' : grow ? ' grow' : '')} title={title}>
      <FlameIcon />{main}<em>{sub}</em>
    </span>
  )
}

// 寄生:回合末 2% 生命 × 层数,并给敌方回复等量生命;草系免疫,层数不衰减。
function ParasiteChip({ pet }) {
  const p = pet?.parasite
  if (!p || !(p.s > 0)) return null
  const immune = !!p.immune
  const title = immune
    ? `寄生 ${p.s} 层(草系精灵免疫)`
    : `寄生 ${p.s} 层:回合末受到 2% 生命 × 层数伤害≈${p.dmg} HP,敌方回复等量生命`
  return (
    <span className={'pvp-parasite' + (immune ? ' immune' : '')} title={title}>
      <ParasiteIcon />{immune ? '寄生免疫' : `寄生 ×${p.s}`}
      <em>{immune ? '草系' : `回合末≈${p.dmg}`}</em>
    </span>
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
  if (pet?.spdRange && !(pet?.spd > 0)) return '实际速度未下发,显示可能范围'
  if (pet?.spdBase > 0) {
    return pet.spdBase === pet.spd
      ? `服务器速度 ${pet.spdBase}`
      : `服务器速度 ${pet.spdBase}，速度 buff 后 ${pet.spd}`
  }
  return undefined
}

// 技能图标角标:直接伤害 > 冻结 > 状态附加 > 回合末补刀 > 服务器数值。
function skillBadge(s, extra = false) {
  const pre = extra ? '额外技能 ' : ''
  if (s.dmg > 0) {
    const alt = s.dmgAlt > 0 ? `/${s.dmgAlt}` : ''
    return {
      cls: (s.kill || s.killAlt) ? ' kill' : '',
      text: (s.kill || s.killAlt) ? '斩杀' : (s.hits > 1 ? `${s.hits}段≈${s.dmg}${alt}` : `≈${s.dmg}${alt}`),
      title: `${pre}公式预估${s.hits > 1 ? ` ${s.hits} 段、总伤害` : ''}≈${s.dmg}（血量伤害）${s.dmgAlt > 0 ? `；第二档≈${s.dmgAlt}（双防未下发,按种族无个体基础面板估）` : ''}${s.srv > 0 ? `；服务器数值 ${s.srv}（非实际扣血）` : ''}${s.charge ? '；需蓄力，下回合释放' : ''}`,
    }
  }
  if (s.freeze > 0) {
    return {
      cls: s.freezeKill ? ' kill' : ' frost',
      text: s.freezeKill ? '冻结斩杀' : `冻结+${s.freeze}`,
      title: `${pre}冻结 +${s.freeze} 层；结算后斩杀线 ${s.freezePct}%${s.freezeHp > 0 ? `（${s.freezeHp} HP）` : ''}${s.freezeKill ? '，当前可直接斩杀' : ''}`,
    }
  }
  if (s.dotKill && !s.kill) {
    return {
      cls: ' kill',
      text: '回合杀',
      title: `${pre}回合末灼烧/中毒/寄生≈${s.dotDmg}，连同直接伤害≈${s.dotTotal}，可击杀`,
    }
  }
  if (s.burn > 0) {
    return {
      cls: ' burn',
      text: s.burnImmune ? '灼烧免疫' : `灼烧+${s.burn}`,
      title: `${pre}灼烧 +${s.burn} 层；结算后 ${s.burnAfter} 层，回合末≈${s.burnDmg}${s.burnGrow ? `，煤渣草使下回合增至 ${s.burnNext} 层` : `，随后衰减至 ${s.burnNext} 层`}${s.burnImmune ? '；目标火系免疫' : ''}`,
    }
  }
  if (s.poison > 0) {
    return {
      cls: ' poison',
      text: s.poisonImmune ? '中毒免疫' : `中毒+${s.poison}`,
      title: `${pre}中毒 +${s.poison} 层；结算后 ${s.poisonAfter} 层，回合末≈${s.poisonDmg}${s.poisonImmune ? '；目标毒系免疫(印记仍结算)' : ''}`,
    }
  }
  if (s.parasite > 0) {
    return {
      cls: ' parasite',
      text: s.parasiteImmune ? '寄生免疫' : `寄生+${s.parasite}`,
      title: `${pre}寄生 +${s.parasite} 层；结算后 ${s.parasiteAfter} 层，回合末≈${s.parasiteDmg}（敌方回等量）${s.parasiteImmune ? '；目标草系免疫' : ''}`,
    }
  }
  if (s.srv > 0) {
    return { cls: ' srv', text: `伤${s.srv}`, title: `${pre}服务器数值 ${s.srv}（伤害预览，非实际扣血）` }
  }
  return null
}

// PetCard 当前出战精灵:头部(名字/类型/等级/能量)+ buff 徽章 + 四维(生命/速度/物攻/魔攻)+ 4 技能图标。
function PetCard({ pet, onTip, onTipHide, weather }) {
  const skills = pet?.skills || []
  const extras = pet?.extraSkills || []
  return (
    <div className="pvp-pet">
      <div className="pvp-pet-top">
        <b className="pvp-pet-name">{pet?.name || '未知'}</b>
        {pet?.natureName && (
          <span className="pvp-pet-nature" title={`性格 ${pet.natureName}(面板四维已含性格 ±10% 加成)`}>
            {pet.natureName}
          </span>
        )}
        <span className="pvp-pet-type" style={{ color: typeColor(pet?.typeName) }}>{pet?.typeName || '—'}</span>
        <span className="pvp-pet-lv">Lv.{pet?.lv || '?'}</span>
        {pet?.posStale && (
          <span className="pvp-pet-sim" title="换观战方向后该侧技能位断流，当前顺序是按传动规则本地模拟的">
            技能位模拟
          </span>
        )}
        <span className="pvp-pet-energy" title="当前能量(魔能爆、触底强击等技能威力与它有关)">
          能量 <b>{energyText(pet)}</b>
        </span>
      </div>
      <HpBar pet={pet} />
      <BuffBadges buffs={pet?.buffs} />
      <div className="pvp-pet-grid pvp-pet-grid-3">
        <div className="pvp-pet-cell"><span>速度</span><b title={speedTitle(pet)}>{speedText(pet)}</b></div>
        <div className="pvp-pet-cell"><span>物攻</span><b>{pet?.patk > 0 ? pet.patk : '—'}</b></div>
        <div className="pvp-pet-cell"><span>魔攻</span><b>{pet?.matk > 0 ? pet.matk : '—'}</b></div>
      </div>
      <div className="pvp-pet-defs">
        <span>物防 <b>{pet?.pdef > 0 ? pet.pdef : '—'}</b></span>
        <span>魔防 <b>{pet?.mdef > 0 ? pet.mdef : '—'}</b></span>
        <FreezeChip pet={pet} />
        <SnowmanChip pet={pet} />
        <ChargeChip pet={pet} />
        <PoisonChip pet={pet} />
        <BurnChip pet={pet} />
        <ParasiteChip pet={pet} />
        <ShockChip pet={pet} weather={weather} />
      </div>
      <div className="pvp-pet-skills">
        {skills.length ? skills.map((s) => {
          const badge = skillBadge(s)
          return (
            <div key={s.id} className="pvp-skill">
              {s.pos > 0 && <span className="pvp-skill-pos" title={`技能位 ${s.pos}`}>{s.pos}</span>}
              {s.icon
                ? <img className="pvp-skill-icon" src={imgURL(s.icon)} alt={s.name}
                    onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide} />
                : <div className="pvp-skill-icon pvp-skill-none"
                    onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide}>{(s.name || '?').slice(0, 2)}</div>}
              {badge && (
                <span className={'pvp-skill-dmg' + badge.cls} title={badge.title}>{badge.text}</span>
              )}
            </div>
          )
        })
          : <span className="pvp-skill-empty muted">技能获取中…</span>}
      </div>
      {extras.length > 0 && (
        <div className="pvp-extra-skills">
          <span className="pvp-extra-label">额外技能</span>
          {extras.map((s) => {
            const badge = skillBadge(s, true)
            return (
              <div key={s.id} className="pvp-skill pvp-skill-extra">
                {s.icon
                  ? <img className="pvp-skill-icon pvp-skill-extra-icon" src={imgURL(s.icon)} alt={s.name}
                      onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide} />
                  : <div className="pvp-skill-icon pvp-skill-extra-icon pvp-skill-none"
                      onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide}>{(s.name || '?').slice(0, 2)}</div>}
                {badge && (
                  <span className={'pvp-skill-dmg' + badge.cls} title={badge.title}>{badge.text}</span>
                )}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

// PetBrief 替补精灵一行:名字/类型/等级 + 生命与四维 + 技能图标(出战位变更时自动轮换)。
function PetBrief({ pet, onTip, onTipHide, weather }) {
  const skills = pet?.skills || []
  const extras = pet?.extraSkills || []
  return (
    <div className="pvp-bench-row">
      <div className="pvp-bench-line">
        <b className="pvp-bench-name">{pet?.name || '未知'}</b>
        {pet?.natureName && (
          <span className="pvp-pet-nature" title={`性格 ${pet.natureName}(面板四维已含性格 ±10% 加成)`}>
            {pet.natureName}
          </span>
        )}
        <BuffBadges buffs={pet?.buffs} />
        <span className="pvp-bench-type" style={{ color: typeColor(pet?.typeName) }}>{pet?.typeName || '—'}</span>
        <span className="pvp-bench-lv">Lv.{pet?.lv || '?'}</span>
      </div>
      <HpBar pet={pet} compact assumeFull={false} />
      <div className="pvp-bench-line pvp-bench-attrs">
        <span>速 <b title={speedTitle(pet)}>{speedText(pet)}</b></span>
        <span>物 <b>{pet?.patk > 0 ? pet.patk : '—'}</b></span>
        <span>魔 <b>{pet?.matk > 0 ? pet.matk : '—'}</b></span>
        <span>双防 <b>{pet?.pdef > 0 ? pet.pdef : '—'} / {pet?.mdef > 0 ? pet.mdef : '—'}</b></span>
        <span>能量 <b>{energyText(pet)}</b></span>
        <FreezeChip pet={pet} />
        <ChargeChip pet={pet} />
        <PoisonChip pet={pet} />
        <BurnChip pet={pet} />
        <ParasiteChip pet={pet} />
        <ShockChip pet={pet} weather={weather} />
      </div>
      {skills.length > 0 && (
        <div className="pvp-bench-skills">
          {skills.map((s) => (
            <span key={s.id} className="pvp-bench-skill">
              {s.pos > 0 && <span className="pvp-skill-pos sm" title={`技能位 ${s.pos}`}>{s.pos}</span>}
              {s.icon
                ? <img className="pvp-skill-icon pvp-skill-sm" src={imgURL(s.icon)} alt={s.name}
                    onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide} />
                : <div className="pvp-skill-icon pvp-skill-sm pvp-skill-none"
                    onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide}>{(s.name || '?').slice(0, 2)}</div>}
            </span>
          ))}
        </div>
      )}
      {extras.length > 0 && (
        <div className="pvp-bench-skills pvp-bench-extra">
          <span className="pvp-extra-label">额外</span>
          {extras.map((s) => (
            <span key={s.id} className="pvp-bench-skill">
              {s.icon
                ? <img className="pvp-skill-icon pvp-skill-sm" src={imgURL(s.icon)} alt={s.name}
                    onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide} />
                : <div className="pvp-skill-icon pvp-skill-sm pvp-skill-none"
                    onMouseEnter={(e) => onTip(e, s)} onMouseLeave={onTipHide}>{(s.name || '?').slice(0, 2)}</div>}
            </span>
          ))}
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
function TeamPanel({ label, team, side, onTip, onTipHide, weather }) {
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
        ? <PetCard pet={team.pet} onTip={onTip} onTipHide={onTipHide} weather={weather} />
        : <div className="pvp-team-empty muted">暂无出战精灵</div>}
      {others.length > 0 && (
        <div className="pvp-bench">
          <div className="pvp-bench-title">其余精灵 <b>{others.length}</b></div>
          {others.map((o) => <PetBrief key={o.petId} pet={o} onTip={onTip} onTipHide={onTipHide} weather={weather} />)}
        </div>
      )}
    </div>
  )
}

export default function Pvp() {
  const account = useContext(AccountContext)
  const [live, setLive] = useState(null) // 最近一条 pvp 状态(切 tab 后从缓存恢复)
  const [swapped, setSwapped] = useState(false) // 手动对调两侧面板(仅换位置,不动数据)
  const [tip, setTip] = useState(null) // 技能悬浮提示卡 {name, desc, x, y, below}
  const bidRef = useRef(null) // 上一场的对局标识:变化即视为换了对局

  // showTip 在图标上方弹提示卡;靠近视口顶部时翻到下方,并钳住水平位置。
  const showTip = (e, s) => {
    const r = e.currentTarget.getBoundingClientRect()
    const below = r.top < 180
    const x = Math.min(Math.max(r.left + r.width / 2, 125), window.innerWidth - 125)
    setTip({
      name: s.name, desc: s.desc, charge: s.charge, extra: s.extra, dmg: s.dmg, hits: s.hits, hitsExtra: s.hitsExtra, starHits: s.starHits, kill: s.kill,
      copiedFrom: s.copiedFrom, copiedName: s.copiedName,
      srv: s.srv, cost: s.cost, costBase: s.costBase, pos: s.pos, tr: s.tr, trTrait: s.trTrait, trSkill: s.trSkill, gp: s.gp, gpN: s.gpN,
      freeze: s.freeze, freezePct: s.freezePct, freezeHp: s.freezeHp, freezeKill: s.freezeKill, freezeImmune: s.freezeImmune,
      freezeTrait: s.freezeTrait, freezeTraitN: s.freezeTraitN,
      burn: s.burn, burnTrait: s.burnTrait, burnTraitN: s.burnTraitN, burnAfter: s.burnAfter, burnDmg: s.burnDmg,
      burnNext: s.burnNext, burnGrow: s.burnGrow, burnImmune: s.burnImmune,
      poison: s.poison, poisonTrait: s.poisonTrait, poisonTraitN: s.poisonTraitN, poisonAfter: s.poisonAfter,
      poisonDmg: s.poisonDmg, poisonMarkDmg: s.poisonMarkDmg, poisonImmune: s.poisonImmune,
      parasite: s.parasite, parasiteTrait: s.parasiteTrait, parasiteTraitN: s.parasiteTraitN,
      parasiteAfter: s.parasiteAfter, parasiteDmg: s.parasiteDmg, parasiteImmune: s.parasiteImmune,
      dotDmg: s.dotDmg, dotKill: s.dotKill, dotTotal: s.dotTotal,
      slotPow: s.slotPow, slotHits: s.slotHits, slotCost: s.slotCost, slotPrio: s.slotPrio,
      adjMode: s.adjMode, adjDiv: s.adjDiv, adjL: s.adjL, adjR: s.adjR, adjVal: s.adjVal,
      nearPow: s.nearPow, nearCost: s.nearCost, choice: s.choice,
      star: s.star, starStacks: s.starStacks, starPower: s.starPower, starCake: s.starCake, skillDmg: s.skillDmg,
      starNeed: s.starNeed, starNeedOK: s.starNeedOK,
      x, y: below ? r.bottom + 8 : r.top - 8, below,
    })
  }
  const hideTip = () => setTip(null)

  useEffect(() => {
    const cached = getLivePvp(account)
    if (cached) {
      bidRef.current = cached.bid ?? null
      setLive(cached)
    }
    const unsub = subscribeLivePvp(account, (data) => {
      if (bidRef.current !== null && bidRef.current !== data.bid) setSwapped(false)
      bidRef.current = data.bid ?? null
      setLive(data)
    })
    return unsub
  }, [account])

  const active = !!live?.in
  const me = swapped ? live?.foe : live?.me
  const foe = swapped ? live?.me : live?.foe

  return (
    <div className="pvp-page">
      <div className="pvp-head">
        <h2>PVP 对战</h2>
        <div className="pvp-head-side">
          {live?.weather && (
            <span className="pvp-weather" title={live.rain
              ? '雨天:水系技能威力 +75%'
              : live.weather === '雷鸣'
                ? '雷鸣:电系技能会叠加引电；2 层引爆 25% 最大生命，伤害吃电系克制/抵抗'
                : `当前天气:${live.weather}`}>
              {live.weather}
            </span>
          )}
          {live && <span className="pvp-round">回合 <b>{live.round || 0}</b></span>}
          <button className="btn btn-icon" onClick={() => setSwapped((v) => !v)}
            title="对调我方/敌方面板(只换位置,不刷新已积累的精灵数据,便于对比)">⇄</button>
          <button className="btn btn-icon" onClick={() => { clearLivePvp(account); bidRef.current = null; setLive(null) }} title="清除当前展示(等待下一场对战)">↻</button>
          <span className={'meteor-listen' + (active ? ' on' : '')}>
            <span className="meteor-listen-dot" />{active ? '对战中' : '监听中'}
          </span>
        </div>
      </div>

      {live?.me || live?.foe ? (
        <div className="pvp-arena">
          <TeamPanel label="我方" team={me} side="me" onTip={showTip} onTipHide={hideTip} weather={live?.weather} />
          <div className="pvp-vs">VS</div>
          <TeamPanel label="敌方" team={foe} side="foe" onTip={showTip} onTipHide={hideTip} weather={live?.weather} />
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
