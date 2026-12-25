import React, { useEffect, useRef, useState } from 'react'

const uidOf = (acc) => (acc || '').replace(/^UID:/, '')

// 账号切换 + 设置入口(背景模式/背景色 + 原生 VPN、局域网开关)，顶栏和独立首页共用。
export function ShellControls({
  accounts = [],
  account,
  switchAccount,
  bgIcon,
  bgTitle,
  bgLabel,
  toggleBg,
  bgColor,
  setBgPref,
  vpn,
  lan,
  socks,
  online,
  className = '',
}) {
  const [open, setOpen] = useState(false)
  const [acctOpen, setAcctOpen] = useState(false)
  const [ovLocked, setOvLocked] = useState(() => {
    try { return !!window.EmoNative?.overlayLocked?.() } catch { return true }
  })
  const hasOvLock = typeof window !== 'undefined' && !!window.EmoNative?.setOverlayLocked
  const wrapRef = useRef(null)
  const acctRef = useRef(null)

  // 打开面板时重新枚举一次网卡地址(切换 WiFi/热点的场景)，并同步悬浮窗穿透锁定状态。
  useEffect(() => {
    if (!open) return
    socks?.refresh?.()
    if (hasOvLock) {
      try { setOvLocked(!!window.EmoNative.overlayLocked()) } catch { /* 忽略 */ }
    }
  }, [open, socks?.refresh, hasOvLock])

  const toggleOvLock = () => {
    const next = !ovLocked
    setOvLocked(next)
    try { window.EmoNative?.setOverlayLocked?.(next) } catch { /* 忽略 */ }
  }

  // 点面板外面或按 Esc 收起；触摸与鼠标都监听，WebView 里都能关掉。
  useEffect(() => {
    if (!open && !acctOpen) return
    const onDown = (e) => {
      if (open && wrapRef.current && !wrapRef.current.contains(e.target)) setOpen(false)
      if (acctOpen && acctRef.current && !acctRef.current.contains(e.target)) setAcctOpen(false)
    }
    const onKey = (e) => {
      if (e.key === 'Escape') { setOpen(false); setAcctOpen(false) }
    }
    window.addEventListener('mousedown', onDown)
    window.addEventListener('touchstart', onDown)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('mousedown', onDown)
      window.removeEventListener('touchstart', onDown)
      window.removeEventListener('keydown', onKey)
    }
  }, [open, acctOpen])

  // Android 壳(WebView)注入 EmoNative 才有 VPN/局域网两行；PC 版只有背景相关的。
  const native = !!(vpn?.available || lan?.available)
  const cur = accounts.find((a) => a.account === account)

  return (
    <div className={'shell-controls ' + className}>
      {accounts.length > 0 && (
        <div className="account-wrap" ref={acctRef}>
          <button
            type="button"
            className={'account-avatar' + (acctOpen ? ' open' : '')}
            onClick={() => { setAcctOpen((v) => !v); setOpen(false) }}
            title={`${cur?.name || ''} (UID:${uidOf(account)})${cur?.headName ? ` · 头像 ${cur.headName}` : ''} · 点击切换账号`}
            aria-haspopup="menu"
            aria-expanded={acctOpen}
          >
            <img src={cur?.headImg ? `/img/${cur.headImg}` : '/home-icons/pets-star.webp'} alt="" />
            {/* 连接指示灯移到头像左下角:有活跃的游戏端口连接为绿,断开为红 */}
            <span
              className={'link-dot corner' + (online ? ' on' : '')}
              title={online ? '已连接游戏' : '未连接游戏'}
              aria-label={online ? '已连接游戏' : '未连接游戏'}
            />
          </button>
          {acctOpen && (
            <div className="account-pop" role="menu">
              <div className="account-pop-head">
                <span className="account-pop-title">账号切换</span>
                <span className={'account-pop-link' + (online ? ' on' : '')}>
                  <i className={'link-dot' + (online ? ' on' : '')} />
                  {online ? '已连接' : '未连接'}
                </span>
              </div>
              <div className="account-pop-list">
                {accounts.map((a) => {
                  const active = a.account === account
                  return (
                    <button
                      type="button"
                      key={a.account}
                      role="menuitemradio"
                      aria-checked={active}
                      className={'account-item' + (active ? ' active' : '')}
                      onClick={() => {
                        if (!active) switchAccount(a.account)
                        setAcctOpen(false)
                      }}
                    >
                      <img
                        className="account-item-ava"
                        src={a.headImg ? `/img/${a.headImg}` : '/home-icons/pets-star.webp'}
                        alt=""
                      />
                      <span className="account-item-info">
                        <span className="account-item-name">{a.name || `UID:${uidOf(a.account)}`}</span>
                        <span className="account-item-sub">UID {uidOf(a.account)}</span>
                      </span>
                      {active && <span className="account-item-check" aria-hidden="true">✓</span>}
                    </button>
                  )
                })}
              </div>
            </div>
          )}
        </div>
      )}
      <div className="settings-wrap" ref={wrapRef}>
        <button
          className={'btn btn-icon settings-btn' + (open ? ' on' : '')}
          onClick={() => { setOpen(!open); setAcctOpen(false) }}
          title="设置：背景、VPN 抓包、局域网访问、接入 IP"
          aria-haspopup="true"
          aria-expanded={open}
        >
          ⚙ 设置
        </button>
        {open && (
          <div className="settings-pop" role="menu">
            <button className="settings-item" onClick={toggleBg} title={bgTitle}>
              <span className="settings-ico">{bgIcon}</span>
              <span>背景模式</span>
              <span className="state">{bgLabel}</span>
            </button>
            <label className="settings-item settings-color" title="自定义网页背景色">
              <span className="settings-ico">🎨</span>
              <span>背景色</span>
              <input
                type="color"
                className="bg-color"
                value={bgColor}
                aria-label="自定义网页背景色"
                onChange={(e) => setBgPref({ mode: 'custom', color: e.target.value })}
              />
            </label>
            {native && <div className="settings-sep" />}
            {vpn?.available && (
              <button
                className={'settings-item' + (vpn.on ? ' on' : '')}
                onClick={vpn.toggleVpn}
                title={vpn.on ? 'VPN 抓包已开启，点击关闭' : 'VPN 抓包已关闭，点击开启'}
              >
                <span className="vpn-dot" />
                <span>VPN 抓包</span>
                <span className="state">{vpn.on ? '已开启' : '已关闭'}</span>
              </button>
            )}
            {lan?.available && (
              <button
                className={'settings-item' + (lan.on ? ' on' : '')}
                onClick={lan.toggleLan}
                title={lan.on ? '局域网访问已开启，点击关闭' : '局域网访问已关闭，点击允许热点内的设备打开页面'}
              >
                <span className="vpn-dot" />
                <span>局域网访问</span>
                <span className="state">{lan.on ? '已开启' : '已关闭'}</span>
              </button>
            )}
            {hasOvLock && (
              <button
                className={'settings-item' + (ovLocked ? ' on' : '')}
                onClick={toggleOvLock}
                title={ovLocked ? '悬浮窗当前锁定穿透（不挡点击），点击解锁拖动/缩放' : '悬浮窗当前可拖动/双指缩放，点击锁定穿透'}
              >
                <span className="vpn-dot" />
                <span>小窗穿透</span>
                <span className="state">{ovLocked ? '已锁定' : '可拖动'}</span>
              </button>
            )}
            {socks?.available && (
              <label className="settings-item settings-ip"
                title="B 端(电脑/热点设备)接入用的 IP；自动会挑一个可用局域网地址">
                <span className="settings-ico">🌐</span>
                <span>接入 IP</span>
                <select
                  className="select settings-ip-select"
                  value={socks.value}
                  onChange={(e) => socks.choose(e.target.value)}
                  aria-label="B 端接入 IP"
                >
                  <option value="">自动</option>
                  {socks.list.map((it) => (
                    <option key={it.ip} value={it.ip}>
                      {it.ip}{it.active ? ' · 上网中' : ''}
                    </option>
                  ))}
                </select>
              </label>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
