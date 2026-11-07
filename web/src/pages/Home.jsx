import React, { useEffect, useState } from 'react'
import { Link, useOutletContext } from 'react-router-dom'
import { ShellControls } from '../components/ShellControls'
import { getVersion } from '../api'

// 功能导航卡：只列已经实现的页面，避免首页出现 404。
const CARDS = [
  { to: '/pets', title: '宠物筛选', desc: '属性、性格、技能与培养数据', icon: '/home-icons/pets-star.webp', accent: '#35d9ff', scale: 1.55 },
  { to: '/events', title: '捕获事件', desc: '捕捉记录、球耗与实时统计', icon: '/home-icons/events-star.webp', accent: '#8CD9E2', scale: 1.15 },
  { to: '/eggs', title: '精灵蛋', desc: '蛋组匹配、孵化与数量统计', icon: '/home-icons/egg.webp', accent: '#f5c542', scale: 1.3 },
  { to: '/map', title: '实时地图', desc: '大陆地图、宠物与角色实时位置', icon: '/home-icons/map.webp', accent: '#6ee7b7', scale: 1.3 },
  { to: '/meteor', title: '龙棋士', desc: 'S5 龙棋士与奇遇点位', icon: '/home-icons/longqishi.webp', accent: '#c084fc', scale: 0.95 },
  { to: '/pvp', title: 'PVP 对战', desc: '实时血量、技能与伤害预估', icon: '/home-icons/pvp.webp', accent: '#f97373', scale: 1.45 },
]

export default function Home() {
  const { controls } = useOutletContext()
  const [version, setVersion] = useState('')
  useEffect(() => {
    let alive = true
    getVersion().then((d) => { if (alive && d?.version) setVersion(d.version) })
    return () => { alive = false }
  }, [])

  return (
    <div className="home-page">
      <div className="home-shell">
        <header className="home-header">
          <div className="home-header-main">
            <div className="brand-mark" aria-hidden="true"><span className="brand-mark-core" /></div>
            <div>
              <h1 className="home-title">恶魔叮{version && <span className="home-version">v{version}</span>}</h1>
              <p className="home-subtitle">功能导航</p>
            </div>
          </div>
          <ShellControls className="home-header-actions" {...controls} />
        </header>

        <nav className="home-grid" aria-label="功能导航">
          {CARDS.map((c, i) => (
            <Link
              key={c.to}
              to={c.to}
              className="home-card"
              style={{ '--accent': c.accent, '--icon-scale': c.scale }}
            >
              <span className="home-card-index">{String(i + 1).padStart(2, '0')}</span>
              <div className="home-card-icon-wrap">
                <img className="home-card-icon" src={c.icon} alt="" draggable="false" />
              </div>
              <div className="home-card-body">
                <h2 className="home-card-title">{c.title}</h2>
                <p className="home-card-desc">{c.desc}</p>
              </div>
              <span className="home-card-action" aria-hidden="true">
                <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
                  <path d="M9 5l7 7-7 7" />
                </svg>
              </span>
            </Link>
          ))}
        </nav>
      </div>
    </div>
  )
}
