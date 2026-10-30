import React from 'react'

const uidOf = (acc) => (acc || '').replace(/^UID:/, '')

// 账号切换 + 背景主题控件。顶栏和独立首页共用，避免两套状态/样式。
export function ShellControls({
  accounts = [],
  account,
  switchAccount,
  bgIcon,
  bgTitle,
  toggleBg,
  bgColor,
  setBgPref,
  className = '',
}) {
  return (
    <div className={'shell-controls ' + className}>
      {accounts.length > 0 && (
        <select
          className="select account-select"
          value={account}
          onChange={(e) => switchAccount(e.target.value)}
          title="切换账号(玩家)"
        >
          {accounts.map((a) => (
            <option key={a.account} value={a.account}>
              {a.name} (UID:{uidOf(a.account)})
            </option>
          ))}
        </select>
      )}
      <div className="bg-controls">
        <button className="btn btn-icon bg-toggle" title={bgTitle} onClick={toggleBg}>
          {bgIcon}
        </button>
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
  )
}
