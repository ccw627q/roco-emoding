import React, { useContext, useState } from 'react'
import { IconsContext } from '../../context'
import { ALL_TYPES, ALL_EGG_GROUPS, HOT_NATURES, HOT_NATURE_NAMES } from '../../constants'
import { InlineIcon } from '../../components/icons'
import { CATCH_RANGES } from './filters'

// FilterPanel 筛选侧栏:桌面常驻左列,移动端为侧滑抽屉(collapsed 控制开合)。
// children 为顶部的位置示意图(BoxMap)插槽;筛选状态由父级持有,经 set 增量更新。
// 布局参照参考图:等级 → 声音 → 体重 → 奖牌 → 身高 → 异色/炫彩 → 性别 →
// 捕捉时间 → 系别 → 性格 → 蛋组 → 盒子 → 天分 → 特长 → 佩戴奖牌 → 标记
export default function FilterPanel({ filter, options, total, collapsed, onClose, set, toggleType, reset, children }) {
  const icons = useContext(IconsContext)
  const [typesOpen, setTypesOpen] = useState(false)
  const selectedTypes = filter.types || []
  const activeCount = countActiveFilters(filter)
  return (
    <>
      <div className={'filters-backdrop' + (collapsed ? '' : ' show')} onClick={onClose} />
      <aside className={'filters' + (collapsed ? ' collapsed' : '')}>
        <div className="filters-bar">
          <span className="filters-title">筛选</span>
          <button className="icon-btn" onClick={onClose} aria-label="关闭筛选">✕</button>
        </div>
        {children}

        {/* 重置筛选按钮:带红色角标显示当前激活的筛选条件数 */}
        <button className="filter-reset-btn" onClick={reset} disabled={activeCount === 0}>
          <span className="filter-reset-icon">↻</span>
          <span>重置筛选</span>
          {activeCount > 0 && <span className="filter-reset-badge">{activeCount}</span>}
        </button>

        {/* 1. 等级 */}
        <div className="filter-group">
          <label>等级</label>
          <div className="range">
            <input className="input" type="number" placeholder="最小" value={filter.levelMin || ''} onChange={(e) => set({ levelMin: e.target.value })} />
            <span className="muted">至</span>
            <input className="input" type="number" placeholder="最大" value={filter.levelMax || ''} onChange={(e) => set({ levelMax: e.target.value })} />
          </div>
        </div>

        {/* 2. 声音 */}
        <div className="filter-group">
          <label>声音</label>
          <div className="range">
            <input className="input" type="number" placeholder="0" value={filter.voiceMin || ''} onChange={(e) => set({ voiceMin: e.target.value })} />
            <span className="muted">至</span>
            <input className="input" type="number" placeholder="100" value={filter.voiceMax || ''} onChange={(e) => set({ voiceMax: e.target.value })} />
            <span className="muted">%</span>
          </div>
          <ToggleGroup
            opts={[['', 'ALL'], ['rough', '粗嗓门'], ['melodious', '婉转声'], ['custom', '自定义']]}
            value={filter.voiceTag || ''}
            onChange={(v) => set({ voiceTag: v })}
          />
        </div>

        {/* 3. 体重 */}
        <div className="filter-group">
          <label>体重</label>
          <div className="range">
            <input className="input" type="number" placeholder="0" value={filter.weightMin || ''} onChange={(e) => set({ weightMin: e.target.value })} />
            <span className="muted">至</span>
            <input className="input" type="number" placeholder="100" value={filter.weightMax || ''} onChange={(e) => set({ weightMax: e.target.value })} />
            <span className="muted">%</span>
          </div>
          <ToggleGroup
            opts={[['', 'ALL'], ['tiny', '小不点'], ['big', '大块头'], ['custom', '自定义']]}
            value={filter.weightTag || ''}
            onChange={(v) => set({ weightTag: v })}
          />
        </div>

        {/* 4. 奖牌 */}
        <div className="filter-group">
          <label>奖牌</label>
          <ToggleGroup
            opts={[['', 'ALL'], ['single', '单牌'], ['double', '双牌']]}
            value={filter.medalTag || ''}
            onChange={(v) => set({ medalTag: v, medal: '' })}
          />
        </div>

        {/* 5. 身高 */}
        <div className="filter-group">
          <label>身高</label>
          <div className="range">
            <input className="input" type="number" placeholder="0" value={filter.heightMin || ''} onChange={(e) => set({ heightMin: e.target.value })} />
            <span className="muted">至</span>
            <input className="input" type="number" placeholder="100" value={filter.heightMax || ''} onChange={(e) => set({ heightMax: e.target.value })} />
            <span className="muted">%</span>
          </div>
        </div>

        {/* 6. 异色/炫彩:OR=含此变异 / NOT=排除此变异,下拉选具体变异类型 */}
        <div className="filter-group">
          <label>异色/炫彩</label>
          <div className="filter-row">
            <ToggleGroup
              opts={[['OR', 'OR'], ['NOT', 'NOT']]}
              value={filter.mutationLogic || 'OR'}
              onChange={(v) => {
                const patch = { mutationLogic: v }
                const val = v === 'OR' ? '1' : '0'
                if (filter.shiny) patch.shiny = val
                if (filter.colorful) patch.colorful = val
                set(patch)
              }}
            />
            <select className="select" value={filter.mutationSel || ''} onChange={(e) => {
              const sel = e.target.value
              const logic = filter.mutationLogic || 'OR'
              const val = logic === 'OR' ? '1' : '0'
              const patch = { mutationSel: sel }
              patch.shiny = (sel === 'shiny' || sel === 'both') ? val : ''
              patch.colorful = (sel === 'colorful' || sel === 'both') ? val : ''
              set(patch)
            }}>
              <option value="">全部</option>
              <option value="shiny">异色</option>
              <option value="colorful">炫彩</option>
              <option value="both">异色+炫彩</option>
            </select>
          </div>
        </div>

        {/* 7. 性别 */}
        <div className="filter-group">
          <label>性别</label>
          <ToggleGroup
            opts={[['', 'ALL'], ['♂', '♂'], ['♀', '♀']]}
            value={filter.gender || ''}
            onChange={(v) => set({ gender: v })}
          />
        </div>

        {/* 9. 捕捉时间 */}
        <div className="filter-group">
          <label>捕捉时间</label>
          <select className="select" value={filter.catchRange || ''} onChange={(e) => set({ catchRange: e.target.value })}>
            {CATCH_RANGES.map(([v, lbl]) => <option key={v || 'all'} value={v}>{lbl}</option>)}
          </select>
        </div>

        {/* 10. 系别:收纳折叠,点击展开弹出 chips + OR/AND 逻辑 */}
        <div className="filter-group">
          <label>系别</label>
          <button
            className="select type-trigger"
            onClick={() => setTypesOpen((o) => !o)}
            type="button"
          >
            {selectedTypes.length ? `${selectedTypes.join(' / ')} (${selectedTypes.length})` : '全部'}
            <span className="type-trigger-arrow">{typesOpen ? '▲' : '▼'}</span>
          </button>
          {typesOpen && (
            <div className="type-popup">
              <ToggleGroup
                opts={[['OR', 'OR'], ['AND', 'AND']]}
                value={filter.typeLogic || 'OR'}
                onChange={(v) => set({ typeLogic: v })}
              />
              <div className="chips">
                {ALL_TYPES.map((t) => (
                  <span key={t} className={'chip' + (selectedTypes.includes(t) ? ' on' : '')} onClick={() => toggleType(t)}>
                    <InlineIcon src={icons.type && icons.type[t]} className="chip-ic" alt="" />{t}
                  </span>
                ))}
              </div>
            </div>
          )}
        </div>

        {/* 11. 性格 */}
        <NatureSelect filter={filter} set={set} />

        {/* 15. 蛋组 */}
        <div className="filter-group">
          <label>蛋组</label>
          <div className="filter-row">
            <ToggleGroup
              opts={[['OR', 'OR'], ['AND', 'AND']]}
              value={filter.eggLogic || 'OR'}
              onChange={(v) => set({ eggLogic: v })}
            />
          </div>
          <select className="select" value={filter.eggGroup || ''} onChange={(e) => set({ eggGroup: e.target.value })}>
            <option value="">全部</option>
            {ALL_EGG_GROUPS.map((g) => <option key={g} value={g}>{g}</option>)}
          </select>
        </div>

        {/* 19. 盒子 */}
        <div className="filter-group">
          <label>盒子</label>
          <div className="filter-row">
            <ToggleGroup
              opts={[['OR', 'OR'], ['NOT', 'NOT']]}
              value={filter.boxLogic || 'OR'}
              onChange={(v) => set({ boxLogic: v })}
            />
          </div>
          <select className="select" value={filter.box || ''} onChange={(e) => set({ box: e.target.value })}>
            <option value="">全部</option>
            {(options.box || []).map((b) => <option key={b} value={b}>{b}</option>)}
          </select>
        </div>

        {/* 20. 天分 */}
        <Select label="天分" opts={options.talentRank} value={filter.talentRank} onChange={(v) => set({ talentRank: v })} />

        {/* 21. 特长 */}
        <Select label="特长" opts={options.speciality} value={filter.speciality} onChange={(v) => set({ speciality: v })} />

        {/* 23. 标记 */}
        <Select label="标记" opts={options.partnerMark} value={filter.partnerMark} onChange={(v) => set({ partnerMark: v })} />

        <div className="filters-foot">
          <button className="btn" onClick={reset}>重置</button>
          <button className="btn primary" onClick={onClose}>查看 {total} 只</button>
        </div>
      </aside>
    </>
  )
}

// ToggleGroup: 横排按钮式单选(ALL / 选项1 / 选项2 / ...),选中态高亮。
function ToggleGroup({ opts, value, onChange }) {
  return (
    <div className="toggle-group">
      {opts.map(([v, label]) => (
        <button
          key={v || 'all'}
          className={'toggle-btn' + (value === v ? ' on' : '')}
          onClick={() => onChange(v)}
          type="button"
        >{label}</button>
      ))}
    </div>
  )
}

// 性格下拉:热门性格逐项列出(带六维影响),「其他」= 排除全部热门项(natureExclude)。
function NatureSelect({ filter, set }) {
  return (
    <div className="filter-group">
      <label>性格</label>
      <select
        className="select"
        value={filter.natureExclude ? '__other__' : filter.nature || ''}
        onChange={(e) => {
          const v = e.target.value
          if (v === '__other__') set({ nature: '', natureExclude: HOT_NATURE_NAMES.join(',') })
          else set({ nature: v, natureExclude: '' })
        }}
      >
        <option value="">全部</option>
        {HOT_NATURES.map(([n, eff]) => (
          <option key={n} value={n}>{n}（{eff}）</option>
        ))}
        <option value="__other__">其他</option>
      </select>
    </div>
  )
}

function Select({ label, opts, value, onChange }) {
  return (
    <div className="filter-group">
      <label>{label}</label>
      <select className="select" value={value || ''} onChange={(e) => onChange(e.target.value)}>
        <option value="">全部</option>
        {(opts || []).map((o) => <option key={o} value={o}>{o}</option>)}
      </select>
    </div>
  )
}

// countActiveFilters 统计当前激活了多少个筛选条件(不含分页/排序),用于重置按钮的角标。
function countActiveFilters(f) {
  let n = 0
  if (f.levelMin || f.levelMax) n++
  if (f.voiceMin || f.voiceMax || f.voiceTag) n++
  if (f.weightMin || f.weightMax || f.weightTag) n++
  if (f.medalTag) n++
  if (f.heightMin || f.heightMax) n++
  if (f.shiny || f.colorful || f.mutationSel) n++
  if (f.gender) n++
  if (f.catchRange) n++
  if (f.types && f.types.length) n++
  if (f.nature || f.natureExclude) n++
  if (f.eggGroup) n++
  if (f.box) n++
  if (f.talentRank) n++
  if (f.speciality) n++
  if (f.partnerMark) n++
  return n
}
