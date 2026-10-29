import React from 'react'
import { Avatar } from '../../components/avatar'
import { Types, Marks, Gender, Blood } from '../../components/badges'
import { Six, StatRange } from '../../components/stats'
import { fmtTime, voiceRange, sizeRange, voicePct } from '../../utils/format'

// 桌面端宠物表格(按 4937 的密集列表还原:头像+等级角标、ID/图鉴ID/位置、系别/蛋组等)。
// itemProps(p) 由父级注入行交互(单击选中/双击详情/右键长按菜单)。
// sorts 是多列排序列表 [{key, dir}](顺序即优先级),点表头可叠加多列(见 PetList.sortBy)。
export default function PetTable({ pets, selected, sorts, onSort, itemProps }) {
  const arrow = (k) => {
    const i = sorts.findIndex((s) => s.key === k)
    if (i < 0) return null
    return (
      <>
        {sorts[i].dir === 'desc' ? ' ▲' : ' ▼'}
        {sorts.length > 1 && <span className="sort-idx">{i + 1}</span>}
      </>
    )
  }
  const title = (p) => p.species && p.name && p.name !== p.species ? `${p.species}(${p.name})` : (p.species || p.name || '-')
  const pos = (p) => {
    if (p.box) {
      const row = Math.floor(p.box.slot / 6) + 1
      const col = (p.box.slot % 6) + 1
      return `${p.box.boxId}盒 ${row}行${col}列`
    }
    if (p.team) return `大世界 ${p.team.teamIdx + 1}-${p.team.pos + 1}`
    return '-'
  }
  const talent = (p) => p.talentRank ? p.talentRank.replace(/的天分$/, '') : '-'
  return (
    <div className="table-wrap">
      <table className="pets">
        <thead>
          <tr>
            <th className="col-pet">宠物</th>
            <th onClick={() => onSort('boxpos')}>位置{arrow('boxpos')}</th>
            <th>系别</th>
            <th>蛋组</th>
            <th>性格</th>
            <th onClick={() => onSort('voice')}>声音{arrow('voice')}</th>
            <th title="按百分位排序" onClick={() => onSort('weight')}>体重{arrow('weight')}</th>
            <th title="按百分位排序" onClick={() => onSort('height')}>身高{arrow('height')}</th>
            <th>形态</th>
            <th>天分</th>
            <th>特长</th>
            <th>佩戴奖牌</th>
            <th>六维</th>
            <th onClick={() => onSort('catchTime')}>捕捉时间{arrow('catchTime')}</th>
          </tr>
        </thead>
        <tbody>
          {pets.map((p) => (
            <tr key={p.gid} className={p.gid === selected ? 'selected' : ''} {...itemProps(p)}>
              <td className="col-pet">
                <div className="pet-cell">
                  <div className="pet-av">
                    <Avatar p={p} fx />
                    <span className="pet-lv" title={`等级 ${p.level}`}>{p.level}</span>
                  </div>
                  <div className="pet-main">
                    <div className="pet-line">
                      <span className="pet-name" title={p.name || p.species}>{title(p)}</span>
                      <Gender g={p.gender} />
                    </div>
                    <div className="pet-tags">
                      <Marks p={p} />
                      <Blood p={p} />
                    </div>
                  </div>
                </div>
              </td>
              <td>{pos(p)}</td>
              <td><div className="type-stack"><Types types={p.types} icons={p.typeIcons} plain /></div></td>
              <td>
                {p.eggGroups && p.eggGroups.length
                  ? <div className="egg-stack">{p.eggGroups.map((g) => (
                      <span key={g.id} className="egg-name" title={g.desc || '蛋组'}>{g.name.endsWith('组') ? g.name : g.name + '组'}</span>
                    ))}</div>
                  : '-'}
              </td>
              <td>{p.nature || '-'}</td>
              <td>
                <div className="stat-stack">
                  {voiceRange(p.voice) && <span className="stat-tag">{voiceRange(p.voice)}</span>}
                  <span className="stat-value">{p.voice}</span>
                  {voicePct(p.voice) != null && <span className="stat-pct">{voicePct(p.voice).toFixed(2)}%</span>}
                </div>
              </td>
              <td>
                <div className="stat-stack">
                  {sizeRange(p.weightPct) && <span className="stat-tag">{sizeRange(p.weightPct)}</span>}
                  <StatRange value={p.weightKg} min={p.weightMin} max={p.weightMax} pct={p.weightPct} unit=" kg" stacked />
                </div>
              </td>
              <td>
                <StatRange value={p.heightM} min={p.heightMin} max={p.heightMax} pct={p.heightPct} unit=" m" stacked />
              </td>
              <td>{p.form || '-'}</td>
              <td>{talent(p)}</td>
              <td>{p.speciality || '-'}</td>
              <td>{p.medal || '-'}</td>
              <td><Six p={p} /></td>
              <td className="muted">{fmtTime(p.catchTime)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
