import React, { useState, useEffect, useContext } from 'react'
import { getEggs, subscribe } from '../../api'
import { AccountContext } from '../../context'
import { imgURL } from '../../components/icons'
import { PetDetailModal } from '../../components/PetDetailModal'
import { fmtTime, pctHot, voiceHot } from '../../utils/format'
import { Marks } from '../../components/badges'
import { hatchProgress } from './hatch'

// 精灵蛋页面:单栏布局。顶部孵蛋器横条 + 背包紧凑卡片网格。
// 点击背包卡片展开/收起详情(孵化进度+双亲快照)。
// 排序复刻游戏内背包的两种(见 docs/data.md 3.6 与 internal/pet.SortEggs)。
const SORTS = [
  { k: 'quality', label: '品质' },
  { k: 'obtained', label: '获取时间' },
]

const HATCH_SLOTS = 3

export default function EggList() {
  const account = useContext(AccountContext)
  const [sort, setSort] = useState('quality')
  const [order, setOrder] = useState('desc')
  const [search, setSearch] = useState('')
  const [data, setData] = useState({ eggs: [] })
  const [detailGid, setDetailGid] = useState(null)
  const [expanded, setExpanded] = useState(null)
  const [now, setNow] = useState(() => Date.now())

  const load = () => getEggs({ search, sort, order })
    .then((d) => setData(d || { eggs: [] })).catch(() => {})

  useEffect(() => { load() }, [account, sort, order, search]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => subscribe((m) => { if (m.type === 'eggs' || m.type === 'open') load() }), [account, sort, order, search]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(id)
  }, [])

  const hatching = data.eggs.filter((e) => e.hatching)
  const bag = data.eggs.filter((e) => !e.hatching)
  const slots = Math.max(HATCH_SLOTS, hatching.length)

  return (
    <div className="eggs-page">
      {/* 顶部栏:标题 + 汇总 + 搜索 + 排序 */}
      <div className="eggs-topbar">
        <div className="eggs-col-t">精灵蛋 <span className="muted">{data.eggs.length} 颗</span></div>
        <div className="eggs-sorts">
          {SORTS.map((s) => (
            <button key={s.k} className={'chip' + (sort === s.k ? ' on' : '')}
              onClick={() => setSort(s.k)}>{s.label}</button>
          ))}
          <button className="btn" onClick={() => setOrder((o) => (o === 'desc' ? 'asc' : 'desc'))}
            title="反向排序">{order === 'desc' ? '↓' : '↑'}</button>
        </div>
        <input className="input eggs-search" placeholder="搜索蛋名/物种" value={search}
          onChange={(e) => setSearch(e.target.value)} />
      </div>

      {/* 孵蛋器横条 */}
      <div className="eggs-incu-bar">
        <span className="eggs-incu-label">孵蛋器 <span className="muted">{hatching.length}/{slots}</span></span>
        <div className="eggs-incu-slots">
          {Array.from({ length: slots }, (_, i) => hatching[i]).map((e, i) => (
            e ? <EggIncubating key={e.gid} egg={e} now={now} onPet={setDetailGid} />
              : <div key={'s' + i} className="egg-slot-empty">空</div>
          ))}
        </div>
      </div>

      {/* 背包网格 */}
      <section className="eggs-bag">
        {bag.length === 0
          ? <div className="empty">背包里没有精灵蛋(需后端抓到背包全量:游戏内打开一次背包即可)</div>
          : (
            <div className="egg-grid">
              {bag.map((e) => (
                <EggBagCard key={e.gid} egg={e} now={now} onPet={setDetailGid}
                  expanded={expanded === e.gid} onToggle={() => setExpanded((v) => v === e.gid ? null : e.gid)} />
              ))}
            </div>
          )}
      </section>

      {detailGid != null && <PetDetailModal gid={detailGid} onClose={() => setDetailGid(null)} />}
    </div>
  )
}

// 孵蛋器中的蛋:紧凑横条卡片,显示蛋图+名称+进度条
function EggIncubating({ egg, now, onPet }) {
  const p = hatchProgress(egg, now)
  return (
    <div className="egg-incu-card">
      <img className="egg-icon-sm" src={imgURL(egg.icon)} alt="" draggable={false} />
      <div className="egg-incu-info">
        <span className="egg-incu-name">{egg.name}</span>
        {p && (
          <div className="egg-hatch-inline">
            <div className="egg-bar"><div className="egg-bar-fill" style={{ width: p.pct + '%' }} /></div>
            <span className={p.pct >= 100 ? 'val-hot-hi' : 'muted'}>{p.pct >= 100 ? '可破壳' : p.pct + '%'}</span>
          </div>
        )}
      </div>
      {egg.petImg && <img className="egg-pet-sm" src={imgURL(egg.petImg)} alt="" title={egg.species} draggable={false} />}
    </div>
  )
}

// 背包卡片:紧凑网格布局,点击展开详情
function EggBagCard({ egg, now, onPet, expanded, onToggle }) {
  return (
    <div className={'egg-bag-card' + (expanded ? ' expanded' : '')} onClick={onToggle}>
      <div className="egg-bag-head">
        <img className="egg-icon" src={imgURL(egg.icon)} alt="" draggable={false} />
        <div className="egg-bag-name" title={egg.name}>{egg.name}</div>
        <div className="egg-bag-marks">
          {egg.shiny || egg.colorful
            ? <span className="egg-type" title={egg.typeName}><Marks p={egg} /></span>
            : egg.typeIcon
              ? <img className="egg-type" src={imgURL(egg.typeIcon)} alt="" title={egg.typeName} draggable={false} />
              : null}
        </div>
      </div>

      {(egg.medals || []).length > 0 && (
        <div className="egg-bag-tags">
          {(egg.medals || []).map((m) => (
            <span key={m.dim} className="egg-chip" title={`${DIM_NAME[m.dim] || ''}奖牌`}>{m.name}</span>
          ))}
        </div>
      )}

      <div className="egg-bag-stats">
        <div className="egg-bag-stat">
          <span className="muted">重量</span>
          <span className={pctHot(egg.weightPct) || ''}>{egg.weightKg ? egg.weightKg + 'kg' : '—'}</span>
          {egg.weightPct != null && <span className={'egg-bag-pct ' + (pctHot(egg.weightPct) || '')}>{egg.weightPct.toFixed(0)}%</span>}
        </div>
        <div className="egg-bag-stat">
          <span className="muted">声音</span>
          <span className={egg.voice != null && egg.voiceMax == null ? voiceHot(egg.voice) : ''}>{voiceText(egg) || '—'}</span>
        </div>
        <div className="egg-bag-stat">
          <span className="muted">高度</span>
          <span>{egg.heightM ? egg.heightM + 'm' : '—'}</span>
        </div>
        <div className="egg-bag-stat egg-bag-time" title={`获得时间 ${fmtTime(egg.obtainedAt)}`}>
          <span className="muted">时间</span>
          <span>{timeText(egg.obtainedAt)}</span>
        </div>
      </div>

      {/* 展开详情:孵化进度 + 双亲 + 孵出物种 */}
      {expanded && (
        <div className="egg-bag-detail" onClick={(e) => e.stopPropagation()}>
          {egg.petImg && (
            <div className="egg-bag-species">
              <img className="egg-pet" src={imgURL(egg.petImg)} alt="" draggable={false} />
              <span className="muted">{egg.species}</span>
            </div>
          )}
          <Parents p={egg.parents} onPet={onPet} />
          {egg.srcName && <div className="egg-bag-src muted">来源: {egg.srcName}</div>}
        </div>
      )}
    </div>
  )
}

const DIM_NAME = { 2: '体型', 3: '嗓音' }

function voiceText(egg) {
  if (egg.voice == null) return ''
  return egg.voiceMax != null ? `${egg.voice}~${egg.voiceMax}` : String(egg.voice)
}

function timeText(ts) {
  const s = fmtTime(ts)
  return s.slice(5) // 去掉年份,留 "月-日 时:分"
}

// Parents 双亲快照
function Parents({ p, onPet }) {
  const rows = []
  if (p?.mother) rows.push(['♀', p.mother])
  for (const f of p?.fathers || []) rows.push(['♂', f])
  return (
    <div className="egg-parents">
      {rows.length === 0 && <div className="egg-parent-ph2">无双亲记录</div>}
      {rows.slice(0, 2).map(([role, x], i) => (
        <button key={i} className="egg-parent" onClick={() => onPet(x.gid)}
          title={`点击查看${role === '♀' ? '母本' : '父本'}详情` +
            (p.ambiguous && role === '♂' ? ' · 串窝:父本不唯一' : '')}>
          {x.img ? <img src={imgURL(x.img)} alt="" draggable={false} /> : <span className="egg-parent-noimg">🐾</span>}
          <span className="egg-parent-txt">
            {role} {x.name}
            {x.weightPct != null && <span className={pctHot(x.weightPct)}> W {Math.round(x.weightPct)}%</span>}
            {x.voice != null && ` V ${x.voice}`}
            {x.nature ? ` ${x.nature}` : ''}
            {p.ambiguous && role === '♂' && <span className="egg-amb">?</span>}
          </span>
        </button>
      ))}
      {rows.length === 1 && <div className="egg-parent-ph2">父本未知</div>}
    </div>
  )
}
