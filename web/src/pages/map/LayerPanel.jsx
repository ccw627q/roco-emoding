import React, { useState } from 'react'
import { imgURL } from '../../components/icons'
import { WILD_LAYERS, MEDALS } from './useWildPets'
import { GATHER_LAYERS } from './useGathers'
import { METEOR_LAYERS, METEOR_SEASONS, METEOR_OFF } from './useMeteors'
import { CHESS_ICON } from './useChess'
import { CLOUD_LAYERS } from './useClouds'
import { useStoredFlag } from '../../hooks/useStoredState'

// LayerPanel 图层侧栏:POI 图层开关;可收集图层行右侧另有收集模式小开关
// (开 = 隐藏该图层已收集的点,判定来源见 usePois.js)。
//
// 「野生宠物」一段拆成两截:基本层(全部野生 / 异色/炫彩 / 污染 / 稀有提醒) +
// 「奖牌筛选」一段(4 个分数阈值筛选器,各自独立勾选 + 拖动条)。奖牌走 MEDALS 数据模型,
// 在前端按 p.voice / p.weightPct 现算而非后端预判——加减奖牌不用改协议。
// 「隐藏精灵」按种类名多选(当前场景出现的 + 已隐藏但不在视野的),勾选后不画到地图上。
//
// 家园小窝不在此列:那层始终开着,不给开关也不占图例(见 useHomeNests.js)。
// 复用宠物列表那套 .filters:桌面常驻左列,移动端为侧滑抽屉(collapsed 控制开合)。
export default function LayerPanel({ pois, gathers, wilds, meteors, chess, clouds, paint, collapsed, onClose, meteorSeason, onMeteorSeasonChange }) {
  const { kinds, poiOn, togglePoi, collectOn, toggleCollect } = pois
  const [speciesOpen, setSpeciesOpen] = useState(false)
  const [speciesQ, setSpeciesQ] = useState('')
  const [meteorOpen, setMeteorOpen] = useStoredFlag(localStorage, 'map.meteor.open.v1', true)
  const hiddenCount = wilds.hidden.size
  const q = speciesQ.trim().toLowerCase()
  const speciesList = q
    ? wilds.species.filter((s) => s.n.toLowerCase().includes(q) || s.k.toLowerCase().includes(q))
    : wilds.species
  return (
    <>
      <div className={'filters-backdrop' + (collapsed ? '' : ' show')} onClick={onClose} />
      <aside className={'filters map-filters' + (collapsed ? ' collapsed' : '')}>
        <div className="filters-bar">
          <span className="filters-title">图层</span>
        </div>
        <div className="filter-group">
          <label>地图图标</label>
          {kinds.length === 0 && <span className="muted" style={{ fontSize: 13 }}>该场景暂无可显示的图标</span>}
          {kinds.filter((k) => !k.collect).map((k) => (
            <div className="map-layer-row" key={k.k}>
              <button className={'map-layer-btn' + (poiOn.has(k.k) ? ' on' : '')}
                onClick={() => togglePoi(k.k)}>
                <img src={imgURL(k.icon)} alt="" draggable={false} />
                <span className="map-layer-name">{k.n}</span>
                <span className="muted">{k.num}</span>
              </button>
              {k.collect && (
                <button className={'map-collect-btn' + (collectOn.has(k.k) ? ' on' : '')}
                  onClick={() => toggleCollect(k.k)} disabled={!poiOn.has(k.k)}
                  title="收集模式:隐藏已收集的点(需先开启图层)" aria-label={`${k.n}收集模式`}
                  aria-pressed={collectOn.has(k.k)}>✓</button>
              )}
            </div>
          ))}
        </div>
        <div className="filter-group">
          <label>采集物</label>
          {GATHER_LAYERS.map(({ k, n, icon }) => (
            <div className="map-layer-row" key={k}>
              <button className={'map-layer-btn' + (gathers.on.has(k) ? ' on' : '')}
                onClick={() => gathers.toggle(k)}
                title={gathers.num[k] ? `${n}：当前视野 ${gathers.num[k]} 个` : `${n}：靠近时自动显示`}>
                <img src={imgURL(icon)} alt="" draggable={false} />
                <span className="map-layer-name">{n}</span>
                <span className="muted">{gathers.num[k] || 0}</span>
              </button>
            </div>
          ))}
        </div>
        <div className="filter-group">
          <label>野生宠物</label>
          {/* 稀有宠物出现提醒:开启后会向系统通知 API 申请权限,新出现的命中异色/炫彩/
              污染/勾选奖牌的宠物会发系统通知。每批最多 5 条免得刷屏(见 useWildPets)。 */}
          <div className="map-layer-row">
            <button className={'map-layer-btn map-notify-btn' + (wilds.notify ? ' on' : '')}
              onClick={() => wilds.setNotifyEnabled(!wilds.notify)}
              disabled={!wilds.notifySupported}
              title={wilds.notifyBlocked ? '通知权限被拒,请到浏览器站点设置里放行'
                : (wilds.notifySupported ? '新出现稀有宠物时弹系统通知' : '当前浏览器不支持通知')}>
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                <path d="M18 8a6 6 0 1 0-12 0c0 7-3 9-3 9h18s-3-2-3-9" />
                <path d="M13.7 21a2 2 0 0 1-3.4 0" />
              </svg>
              <span className="map-layer-name">稀有宠物出现提醒</span>
              <span className="muted">{wilds.notify ? '开' : (wilds.notifyBlocked ? '已拒' : '关')}</span>
            </button>
          </div>
          {WILD_LAYERS.map(({ k, n, color }) => {
            // 计数含灰点(与图上标记一致),悬浮再拆开说明其中多少已离开视野。
            const num = wilds.num[k] || 0
            const gone = wilds.numStale[k] || 0
            return (
              <div className="map-layer-row" key={k}>
                <button className={'map-layer-btn map-wild-btn' + (wilds.on.has(k) ? ' on' : '')}
                  onClick={() => wilds.toggle(k)}
                  title={gone ? `视野内 ${num - gone} · 已离开视野 ${gone}` : undefined}>
                  <span className="map-wild-swatch" style={{ borderColor: color }} />
                  <span className="map-layer-name">{n}</span>
                  <span className="muted">{num}</span>
                </button>
              </div>
            )
          })}
        </div>
        <div className="filter-group">
          <div className="medal-group-head">
            <label>隐藏精灵</label>
            {hiddenCount > 0 && (
              <button className="filter-reset-btn" onClick={wilds.clearHidden}
                title="恢复显示所有精灵">清空</button>
            )}
          </div>
          <button className={'type-trigger map-species-trigger' + (hiddenCount ? ' has-hidden' : '')}
            onClick={() => setSpeciesOpen((o) => !o)} type="button"
            title="勾选后该种类不再显示在地图上">
            <span>{hiddenCount ? `已隐藏 ${hiddenCount} 种` : '选择要隐藏的精灵'}</span>
            <span className="type-trigger-arrow">{speciesOpen ? '▲' : '▼'}</span>
          </button>
          {speciesOpen && (
            <div className="type-popup map-species-popup">
              <input className="input map-species-search" placeholder="搜索精灵名称"
                value={speciesQ} onChange={(e) => setSpeciesQ(e.target.value)} aria-label="搜索精灵名称" />
              <div className="map-species-list">
                {wilds.species.length === 0 && <span className="muted map-species-empty">当前场景没有野生精灵</span>}
                {wilds.species.length > 0 && speciesList.length === 0 &&
                  <span className="muted map-species-empty">没有匹配的精灵</span>}
                {speciesList.map((s) => {
                  const off = wilds.hidden.has(s.k)
                  return (
                    <button className={'map-species-row' + (off ? ' on' : '')} key={s.k}
                      type="button" onClick={() => wilds.toggleHidden(s.k)}
                      title={off ? '已隐藏,点击恢复显示' : '点击隐藏该精灵'}
                      aria-pressed={off}>
                      <span className="medal-check-box">
                        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round">
                          <polyline points="20 6 9 17 4 12" />
                        </svg>
                      </span>
                      {s.img && <img src={imgURL(s.img)} alt="" draggable={false} />}
                      <span className="map-layer-name">{s.n}</span>
                      <span className="muted">{s.num}</span>
                    </button>
                  )
                })}
              </div>
            </div>
          )}
        </div>
        <div className="filter-group">
          <div className="medal-group-head">
            <label>奖牌筛选</label>
            <button className={'medal-mode-btn' + (wilds.medalMode === 'and' ? ' on' : '')}
              onClick={wilds.toggleMedalMode}
              title={wilds.medalMode === 'and' ? 'AND 模式:体重 AND 嗓音 都要满足' : 'OR 模式:满足任意一个奖牌即可'}>
              {wilds.medalMode === 'and' ? 'AND' : 'OR'}
            </button>
          </div>
          {MEDALS.map((md) => {
            const [lo, hi, step] = md.slider
            const st = wilds.medalStates[md.k] || { enabled: false, threshold: md.def }
            const num = wilds.medalNum[md.k] || 0
            const gone = wilds.medalNumStale[md.k] || 0
            return (
              <div className={'medal-row' + (st.enabled ? ' on' : '')} key={md.k}
                style={{ '--medal-color': md.color }}>
                <button className="medal-check-btn"
                  onClick={() => wilds.toggleMedal(md.k)}
                  aria-pressed={st.enabled}
                  title={gone ? `视野内 ${num - gone} · 已离开视野 ${gone}` : undefined}>
                  <span className="medal-check-box">
                    <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round">
                      <polyline points="20 6 9 17 4 12" />
                    </svg>
                  </span>
                  <span className="medal-check-swatch" style={{ background: md.color }} />
                  <span className="medal-check-name">{md.n}</span>
                  <span className="medal-check-count">{num}</span>
                </button>
                <div className="medal-slider">
                  <input type="range" min={lo} max={hi} step={step} value={st.threshold}
                    onChange={(e) => wilds.setMedalThreshold(md.k, Number(e.target.value))}
                    disabled={!st.enabled} />
                  <span className="medal-val">{st.threshold}</span>
                </div>
              </div>
            )
          })}
        </div>
        <div className="filter-group map-meteor-group">
          <div className="map-section-head">
            <button className="map-section-toggle" type="button"
              onClick={() => setMeteorOpen((o) => !o)} aria-expanded={meteorOpen}
              title={meteorOpen ? '收起奇遇图层' : '展开奇遇图层'}>
              <span className={'map-section-arrow' + (meteorOpen ? ' open' : '')}>▶</span>
              <span className="map-section-title">奇遇</span>
              <span className="map-season-tag">{meteorSeason === METEOR_OFF ? '已关闭' : meteorSeason}</span>
            </button>
            <select className="map-season-select" value={meteorSeason}
              onChange={(e) => onMeteorSeasonChange(e.target.value)}
              title="选择要显示的奇遇版本;赛季结束后可切换到「不显示」">
              {METEOR_SEASONS.map((s) => <option key={s.id} value={s.id}>{s.n}</option>)}
              <option value={METEOR_OFF}>不显示</option>
            </select>
          </div>
          {/* S6 奇遇云朵:按 npc_cfg_id 区分白/双色/莓果/彩虹/新年云与大奇遇门。 */}
          {meteorOpen && meteorSeason === 'S6' && CLOUD_LAYERS.map(({ k, n, short, color, bg }) => {
            const cnt = clouds?.num?.[k] || 0
            const active = clouds?.on?.has(k)
            return (
              <div className="map-layer-row" key={k}>
                <button className={'map-layer-btn map-cloud-btn' + (active ? ' on' : '')}
                  style={{ '--cloud-color': color }}
                  onClick={() => clouds.toggle(k)}
                  title={`当前视野 ${cnt} 个${n}`}>
                  <span className="map-cloud-dot" style={{ background: bg }}>{short}</span>
                  <span className="map-layer-name">{n}</span>
                  <span className="muted">{cnt}</span>
                </button>
              </div>
            )
          })}
          {/* S5 连续捕捉龙棋士:大模型必掉骰子(chess_drop_dice),小模型不掉;
              两个独立开关便于只盯大棋士。 */}
          {meteorOpen && meteorSeason === 'S5' && (
            <>
              <div className="map-layer-row">
                <button className={'map-layer-btn map-chess-btn' + (chess.on.has('big') ? ' on' : '')}
                  onClick={() => chess.toggle('big')}
                  title={`当前视野 ${chess.big} 只大龙棋士`}>
                  <img className="map-chess-ico big" src={CHESS_ICON} alt="" draggable={false} />
                  <span className="map-layer-name">大龙棋士</span>
                  <span className="muted">{chess.big}</span>
                </button>
              </div>
              <div className="map-layer-row">
                <button className={'map-layer-btn map-chess-btn' + (chess.on.has('small') ? ' on' : '')}
                  onClick={() => chess.toggle('small')}
                  title={`当前视野 ${chess.small} 只小龙棋士`}>
                  <img className="map-chess-ico small" src={CHESS_ICON} alt="" draggable={false} />
                  <span className="map-layer-name">小龙棋士</span>
                  <span className="muted">{chess.small}</span>
                </button>
              </div>
              {chess.stale > 0 && <div className="map-chess-legend muted">已离开视野 {chess.stale} 只</div>}
            </>
          )}
          {/* S4 陨星(白月/紫月)在捕捉精灵时随机出现;碰过之后地图上的图标置暗(见 useMeteors)。 */}
          {meteorOpen && meteorSeason === 'S4' && METEOR_LAYERS.map(({ k, n, icon }) => {
            const num = meteors.num[k] || 0
            const acted = meteors.numActed[k] || 0
            return (
              <div className="map-layer-row" key={k}>
                <button className={'map-layer-btn map-meteor-btn' + (meteors.on.has(k) ? ' on' : '')}
                  onClick={() => meteors.toggle(k)}
                  title={acted ? `已触碰 ${acted}` : undefined}>
                  <img className="map-meteor-ico" src={imgURL(icon)} alt="" draggable={false} />
                  <span className="map-layer-name">{n}</span>
                  <span className="muted">{num}</span>
                </button>
              </div>
            )
          })}
          {meteorOpen && meteorSeason === METEOR_OFF && (
            <div className="map-section-empty muted">奇遇图层已关闭；在右侧选择赛季可重新显示。</div>
          )}
        </div>
        <div className="filter-group">
          <label>涂色模式</label>
          <div className="map-layer-row">
            <button className={'map-layer-btn' + (paint.on ? ' on' : '')}
              onClick={paint.toggle} disabled={!paint.available}
              title={paint.available ? '把「刷新过野生精灵」的区域涂色' : '该场景没有底图,无法涂色'}>
              <span className="map-paint-swatch" />
              <span className="map-layer-name">刷新过精灵的区域</span>
            </button>
            {/* 重置只清当前场景/当前层。误点代价不小(要重走一遍),故要确认一次。 */}
            <button className="map-collect-btn on" onClick={() => {
              if (window.confirm('清空本场景已涂的区域?重来一遍要重新走。')) paint.reset()
            }} disabled={!paint.available} title="重置本场景的涂色" aria-label="重置涂色">↺</button>
          </div>
        </div>
        <div className="filters-foot">
          <button className="btn primary" onClick={onClose}>查看地图</button>
        </div>
      </aside>
    </>
  )
}
