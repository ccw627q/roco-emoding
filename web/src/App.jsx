import React, { Suspense, useEffect, useState } from 'react'
import { NavLink, Outlet, useLocation } from 'react-router-dom'
import { getAccounts, getCurrentAccount, setCurrentAccount, getIcons } from './api'
import { AccountContext, IconsContext } from './context'
import { dropBoxFilter } from './pages/pet-list/filters'
import { useStoredJSON } from './hooks/useStoredState'

const BG_NIGHT = '#0d1117'
const BG_DAY = '#eef2f7'

// 判断背景色是否偏亮,用于切换页面级标题/空状态的文字颜色。
function isLightColor(hex) {
  const m = /^#([0-9a-f]{6})$/i.exec(hex || '')
  if (!m) return false
  const n = parseInt(m[1], 16)
  const r = (n >> 16) & 255, g = (n >> 8) & 255, b = n & 255
  return (r * 299 + g * 587 + b * 114) / 1000 > 150
}

function hexToRgb(hex) {
  const m = /^#([0-9a-f]{6})$/i.exec(hex || '')
  if (!m) return null
  const n = parseInt(m[1], 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}

// 按背景色生成整套页面配色:白天用浅色面板,黑夜/深色自定义用深色面板。
// 表格使用同一套变量的 tbl-* 子集,保证所有面板、文字、边框一起跟随。
function themePalette(bg) {
  const a = hexToRgb(bg)
  if (!a) return {}
  const mix = (b, p) => {
    const c = hexToRgb(b)
    const v = a.map((x, i) => Math.round(x * (1 - p) + c[i] * p))
    return '#' + v.map((x) => x.toString(16).padStart(2, '0')).join('')
  }
  if (isLightColor(bg)) {
    const fg = '#1f2328', dim = '#6e7781'
    return {
      '--bg': bg,
      '--bg-1': mix('#ffffff', 0.78),
      '--bg-2': mix('#000000', 0.045),
      '--bg-3': mix('#000000', 0.09),
      '--line': mix('#000000', 0.16),
      '--fg': fg, '--fg-2': '#424a53', '--fg-dim': dim,
      '--accent': '#0969da', '--gold': '#9a6700', '--green': '#1a7f37', '--red': '#cf222e',
      '--shadow': '0 4px 16px rgba(0, 0, 0, .12)',
      '--tbl-bg': mix('#ffffff', 0.55),
      '--tbl-head': mix('#ffffff', 0.62),
      '--tbl-hover': mix('#000000', 0.06),
      '--tbl-line': mix('#000000', 0.18),
      '--tbl-fg': fg, '--tbl-fg-dim': dim,
      '--tbl-selected': mix('#0969da', 0.2),
    }
  }
  return {
    '--bg': bg,
    '--bg-1': mix('#ffffff', 0.08),
    '--bg-2': mix('#ffffff', 0.13),
    '--bg-3': mix('#ffffff', 0.18),
    '--line': mix('#ffffff', 0.18),
    '--fg': '#e6edf3', '--fg-2': '#c9d1d9', '--fg-dim': '#8b949e',
    '--accent': '#4c8dff', '--gold': '#f5b942', '--green': '#3fb950', '--red': '#f85149',
    '--shadow': '0 4px 16px rgba(0, 0, 0, .35)',
    '--tbl-bg': mix('#ffffff', 0.08),
    '--tbl-head': mix('#ffffff', 0.08),
    '--tbl-hover': mix('#ffffff', 0.13),
    '--tbl-line': mix('#ffffff', 0.18),
    '--tbl-fg': 'rgba(255,255,255,.85)', '--tbl-fg-dim': 'rgba(255,255,255,.6)',
    '--tbl-selected': mix('#4c8dff', 0.18),
  }
}

const NAV = [
  { to: '/pets', label: '宠物列表', icon: '🐾' },
  { to: '/events', label: '捕获事件', icon: '🔔' },
  { to: '/eggs', label: '精灵蛋', icon: '🥚' },
  { to: '/map', label: '实时地图', icon: '🗺️' },
  { to: '/meteor', label: '陨石识别', icon: '🌠' },
  { to: '/pvp', label: 'PVP', icon: '⚔️' },
  { to: '/debug', label: '调试', icon: '🐞' },
]

// uidOf 从账号键 "UID:<user_id>" 取出 user_id(用于展示 nickname(user_id))。
const uidOf = (acc) => (acc || '').replace(/^UID:/, '')

// App 全局壳:顶栏导航 + 账号切换 + 底部 tab(移动),并分发账号/图标两个全局 Context。
export default function App() {
  const [accounts, setAccounts] = useState([])
  const [account, setAccount] = useState(getCurrentAccount())
  const [icons, setIcons] = useState({ stat: {} })
  const [bgPref, setBgPref] = useStoredJSON(localStorage, 'ui.bgPref', { mode: 'night', color: '' }, (v, fallback) => ({
    mode: v && (v.mode === 'day' || v.mode === 'custom') ? v.mode : 'night',
    color: v && typeof v.color === 'string' ? v.color : '',
  }))
  const bgColor = bgPref.mode === 'custom' && /^#[0-9a-f]{6}$/i.test(bgPref.color)
    ? bgPref.color
    : (bgPref.mode === 'day' ? BG_DAY : BG_NIGHT)
  const location = useLocation()
  // 双击当前激活的导航项:平滑滚动回页面顶部(非激活项照常跳转,不滚动)
  const onNavDoubleClick = (to) => () => {
    if (location.pathname === to) window.scrollTo({ top: 0, behavior: 'smooth' })
  }

  // 全局固定图标只随游戏版本变,拉一次即可。
  useEffect(() => { getIcons().then((d) => setIcons(d || { stat: {} })).catch(() => {}) }, [])
  // 网页背景色:按背景亮度生成整套页面配色(面板/文字/边框/表格一起跟随)。
  useEffect(() => {
    const root = document.documentElement
    root.dataset.bgLight = isLightColor(bgColor) ? '1' : '0'
    const palette = themePalette(bgColor)
    for (const [k, v] of Object.entries(palette)) root.style.setProperty(k, v)
  }, [bgColor])

  // 拉账号列表;当前无选中(或选中的已不存在)时默认选最近活跃的第一个。
  useEffect(() => {
    getAccounts().then((list) => {
      list = list || []
      setAccounts(list)
      const cur = getCurrentAccount()
      if ((!cur || !list.some((a) => a.account === cur)) && list.length) {
        setCurrentAccount(list[0].account)
        setAccount(list[0].account)
      }
    }).catch(() => {})
  }, [])

  // 切换账号:更新 api.js 当前账号、清掉与旧账号绑定的盒子筛选,再切 state
  // (下方 <main key={account}> 据此重挂各页,让其以新账号重新拉数据)。
  const switchAccount = (a) => {
    if (!a || a === account) return
    setCurrentAccount(a)
    dropBoxFilter()
    setAccount(a)
  }

  // 白天/黑夜只换页面背景色;自定义颜色由右上角色板写入 localStorage。
  const toggleBg = () => setBgPref({ mode: bgPref.mode === 'day' ? 'night' : 'day', color: '' })
  const bgIcon = bgPref.mode === 'day' ? '☀️' : bgPref.mode === 'custom' ? '🎨' : '🌙'
  const bgTitle = bgPref.mode === 'day' ? '当前：白天背景，点击切到黑夜' : bgPref.mode === 'custom' ? '当前：自定义背景，点击切到白天' : '当前：黑夜背景，点击切到白天'

  const navLinks = (base) => NAV.map((n) => (
    <NavLink key={n.to} to={n.to} onDoubleClick={onNavDoubleClick(n.to)}
      className={({ isActive }) => base + (isActive ? ' active' : '')}>
      <span className={base === 'tab' ? 'tab-icon' : 'nav-icon'}>{n.icon}</span>
      <span className={base === 'tab' ? 'tab-label' : 'nav-label'}>{n.label}</span>
    </NavLink>
  ))

  return (
    <AccountContext.Provider value={account}>
      <IconsContext.Provider value={icons}>
      <div className="app">
        <header className="topbar">
          <div className="brand">恶魔叮</div>
          <nav className="topnav">{navLinks('navlink')}</nav>
          <div className="topbar-right">
            {accounts.length > 0 && (
              <select
                className="select account-select"
                value={account} onChange={(e) => switchAccount(e.target.value)}
                title="切换账号(玩家)"
              >
                {accounts.map((a) => (
                  <option key={a.account} value={a.account}>{a.name} (UID:{uidOf(a.account)})</option>
                ))}
              </select>
            )}
            <div className="bg-controls">
              <button className="btn btn-icon bg-toggle" title={bgTitle} onClick={toggleBg}>{bgIcon}</button>
              <input
                type="color"
                className="bg-color"
                value={bgColor}
                title="自定义网页背景色"
                aria-label="自定义网页背景色"
                onChange={(e) => setBgPref({ mode: 'custom', color: e.target.value })}
              />
            </div>
          </div>
        </header>

        <main className="content" key={account}>
          <Suspense fallback={<div className="page-loading"><span className="page-loading-dot" />加载中…</div>}>
            <Outlet />
          </Suspense>
        </main>

        <nav className="bottomnav">{navLinks('tab')}</nav>
      </div>
      </IconsContext.Provider>
    </AccountContext.Provider>
  )
}
