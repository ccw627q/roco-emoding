import React, { Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { Link, NavLink, Outlet, useLocation } from 'react-router-dom'
import { getAccounts, getCurrentAccount, setCurrentAccount, getIcons, getLink } from './api'
import { AccountContext, IconsContext } from './context'
import { ShellControls } from './components/ShellControls'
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
  { to: '/pets', label: '宠物列表', img: '/home-icons/pets-star.webp' },
  // 捕获事件只在电脑端出现;手机底部 tab 位置紧,不占一格。
  { to: '/events', label: '捕获事件', img: '/home-icons/events-star.webp', desktopOnly: true },
  { to: '/map', label: '实时地图', img: '/home-icons/map.webp' },
  { to: '/meteor', label: '龙棋士', img: '/home-icons/longqishi.webp' },
  { to: '/pvp', label: 'PVP', img: '/home-icons/pvp.webp' },
  // 调试页只在电脑端顶栏出现；手机底部 tab 位置紧,不占一格。
  { to: '/debug', label: '调试', icon: '🐞', desktopOnly: true },
]

// Android 壳(WebView)会注入 window.EmoNative；PC 上没有这个对象，开关就不渲染。
function useNativeVpn() {
  const native = typeof window !== 'undefined' ? window.EmoNative : null
  const [on, setOn] = useState(false)
  const lastTap = useRef(0)
  useEffect(() => {
    if (!native) return
    const tick = () => { try { setOn(!!native.vpnOn()) } catch { /* 原生未就绪 */ } }
    tick()
    const id = setInterval(tick, 2000)
    return () => clearInterval(id)
  }, [native])
  // 一次触摸可能触发两次 click，而状态要等服务处理完才变；800ms 内只认第一次。
  const toggleVpn = () => {
    const now = Date.now()
    if (now - lastTap.current < 800) return
    lastTap.current = now
    try {
      native.setVpn(!native.vpnOn())
    } catch (e) {
      console.log('[vpn] toggle failed: ' + e)
    }
  }
  return { available: !!native, on, toggleVpn }
}

// Web 界面是否允许局域网访问:开启后热点里的 iPhone 可以用浏览器打开同一页面。
function useNativeLan() {
  const native = typeof window !== 'undefined' ? window.EmoNative : null
  const [on, setOn] = useState(false)
  useEffect(() => {
    if (!native) return
    const tick = () => { try { setOn(!!native.httpLanOn()) } catch { /* 原生未就绪 */ } }
    tick()
    const id = setInterval(tick, 2000)
    return () => clearInterval(id)
  }, [native])
  const toggleLan = () => {
    const next = !on
    try {
      native.setHttpLan(next)
      setOn(next)
      if (next) {
        const url = native.pageAddr ? native.pageAddr() : ''
        alert(url ? '局域网访问已开启，iPhone 用浏览器打开：\n' + url
          : '局域网访问已开启，但没检测到热点地址（先打开热点）')
      }
    } catch (e) {
      console.log('[lan] toggle failed: ' + e)
    }
  }
  return { available: !!native, on, toggleLan }
}

// B 端接入 IP:默认自动挑(避开当前上网网卡),设置面板里可以自由指定,
// 本机同时连着 WiFi 和移动数据时尤其有用。
function useNativeSocksIp() {
  const native = typeof window !== 'undefined' ? window.EmoNative : null
  const [value, setValue] = useState('')
  const [list, setList] = useState([])
  const refresh = useCallback(() => {
    if (!native) return
    try { setValue(native.socksIp ? native.socksIp() : '') } catch { /* 原生未就绪 */ }
    try {
      const arr = JSON.parse((native.listIps && native.listIps()) || '[]')
      setList(Array.isArray(arr) ? arr : [])
    } catch { setList([]) }
  }, [native])
  useEffect(() => { refresh() }, [refresh])
  const choose = (ip) => {
    setValue(ip)
    try { native.setSocksIp(ip) } catch { /* 原生未就绪 */ }
  }
  return { available: !!native && !!native.listIps, list, value, choose, refresh }
}

// 游戏连接指示灯:定时问后端有没有活跃的游戏端口连接,2 秒一次足够。
function useGameOnline() {
  const [on, setOn] = useState(false)
  useEffect(() => {
    let alive = true
    const tick = () => {
      getLink().then((d) => { if (alive) setOn(!!d?.online) }).catch(() => {})
    }
    tick()
    const id = setInterval(tick, 2000)
    return () => { alive = false; clearInterval(id) }
  }, [])
  return on
}

// App 全局壳:顶栏导航 + 账号切换 + 底部 tab(移动),并分发账号/图标两个全局 Context。
// 首页(功能导航)是独立外壳:隐藏顶栏/底部 tab,账号与主题控件由首页 header 复用。
export default function App() {
  const [accounts, setAccounts] = useState([])
  const [account, setAccount] = useState(getCurrentAccount())
  const vpn = useNativeVpn()
  const lan = useNativeLan()
  const socks = useNativeSocksIp()
  const online = useGameOnline()
  const [icons, setIcons] = useState({ stat: {} })
  const [bgPref, setBgPref] = useStoredJSON(localStorage, 'ui.bgPref', { mode: 'night', color: '' }, (v, fallback) => ({
    mode: v && (v.mode === 'day' || v.mode === 'custom') ? v.mode : 'night',
    color: v && typeof v.color === 'string' ? v.color : '',
  }))
  const bgColor = bgPref.mode === 'custom' && /^#[0-9a-f]{6}$/i.test(bgPref.color)
    ? bgPref.color
    : (bgPref.mode === 'day' ? BG_DAY : BG_NIGHT)
  const location = useLocation()
  const isHome = location.pathname === '/' || location.pathname === '/home'
  // 悬浮窗里加载的是 ?overlay=1#/meteor:整页透明,只留紧凑卡片。
  const overlayMode = typeof window !== 'undefined' && new URLSearchParams(window.location.search).has('overlay')
  useEffect(() => {
    document.documentElement.classList.toggle('overlay-mode', overlayMode)
  }, [overlayMode])
  // 龙棋士悬浮窗:页面只剩紧凑卡片,外壳（顶栏/底栏）要藏掉。
  const [pip, setPip] = useState(overlayMode)
  useEffect(() => {
    const onIn = () => setPip(true)
    const onOut = () => setPip(false)
    window.addEventListener('emoding:pip', onIn)
    window.addEventListener('emoding:pip-exit', onOut)
    return () => {
      window.removeEventListener('emoding:pip', onIn)
      window.removeEventListener('emoding:pip-exit', onOut)
    }
  }, [])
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
  const bgLabel = bgPref.mode === 'day' ? '白天' : bgPref.mode === 'custom' ? '自定义' : '黑夜'

  // 调试页只在电脑端顶栏出现；手机(含横屏顶栏)和底部 tab 都不占位置。
  const native = typeof window !== 'undefined' && !!window.EmoNative
  const navLinks = (base) => NAV.filter((n) => !n.desktopOnly || (base !== 'tab' && !native)).map((n) => (
    <NavLink key={n.to} to={n.to} onDoubleClick={onNavDoubleClick(n.to)}
      className={({ isActive }) => base + (isActive ? ' active' : '')}>
      <span className={base === 'tab' ? 'tab-icon' : 'nav-icon'}>
        {n.img ? <img className="nav-icon-img" src={n.img} alt="" draggable="false" /> : n.icon}
      </span>
      <span className={base === 'tab' ? 'tab-label' : 'nav-label'}>{n.label}</span>
    </NavLink>
  ))

  const controls = { accounts, account, switchAccount, bgIcon, bgTitle, bgLabel, toggleBg, bgColor, setBgPref, vpn, lan, socks, online }

  return (
    <AccountContext.Provider value={account}>
      <IconsContext.Provider value={icons}>
      <div className={'app' + (pip ? ' pip-mode' : '')}>
        {!isHome && (
          <header className="topbar">
            <Link className="brand" to="/" title="返回功能导航">恶魔叮</Link>
            <nav className="topnav">{navLinks('navlink')}</nav>
            <ShellControls className="topbar-right" {...controls} />
          </header>
        )}

        <main className={'content' + (isHome ? ' content-home' : '')} key={account}>
          <Suspense fallback={<div className="page-loading"><span className="page-loading-dot" />加载中…</div>}>
            <Outlet context={{ controls }} />
          </Suspense>
        </main>

        {!isHome && <nav className="bottomnav">{navLinks('tab')}</nav>}
      </div>
      </IconsContext.Provider>
    </AccountContext.Provider>
  )
}
