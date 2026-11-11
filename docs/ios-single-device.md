# iOS 单机版(恶魔叮 App + sing-box)

在一台 iPhone 上完成「玩游戏 + 实时解析 + 网页看数据」,不依赖第二台设备、不需要 Mac、不需要付费开发者账号。

## 为什么是这套方案

| 曾经的方案 | 为什么不行 |
| --- | --- |
| iSH 里跑 linux 版 | QX 按 IP 分流不认来源 App,中转出站又被抓回自己,无限环回 |
| Surge 的 `SRC-PORT` 直连 | 规则模式是 Surge Pro 订阅功能 |
| 自己写 NetworkExtension | 需要付费开发者 + `packet-tunnel-provider` 特权,免费自签拿不到 |

现在这条:自签 App 提供 SOCKS5 + 内嵌网页,VPN 工具只负责把游戏的 8195 流量塞进来。

## 链路

```
游戏 ──▶ sing-box TUN ──▶ 127.0.0.1:4938(恶魔叮 SOCKS5)
                              └─▶ 127.0.0.1:7890(sing-box mixed 入站)
                                     └─▶ 直连游戏服务器

解析结果 ──▶ http://127.0.0.1:4939(WKWebView / Safari 都能看)
```

关键点:**恶魔叮自己出去的那一跳必须走回环**。它连 `7890` 让 sing-box 代为发起真实连接——sing-box 自己的流量不会进自己的 TUN,环回问题从根上消失。

早期版本试过「绑定源端口 2000–2010 + 按源端口直连」,在 iOS 上会稳定报 `no route to host`,已降级为兜底逻辑(`mobileios/upstream.go` 里 `dialOut`)。

## 一、云端出包(没有 Mac)

仓库 push 到 `master` 且改动涉及 `mobileios/`、`ios/`、`internal/`、`go.mod` 时会自动触发;也可以手动:

> GitHub → Actions → **iOS** → Run workflow

流水线做的事:

1. `gomobile bind -target=ios -o ios/Frameworks/Mobileios.xcframework ./mobileios`
2. `xcodegen generate`(工程来自 [ios/project.yml](../ios/project.yml))
3. `xcodebuild` 未签名构建,打包 `Emoding-unsigned.ipa`
4. 上传 artifact(失败时把 `error:` 行写进运行摘要)

跑完后到那次运行的页面最底部 **Artifacts** 下载 `Emoding-unsigned-ipa`,解压得到 `Emoding-unsigned.ipa`。

## 二、签名安装(Windows + Sideloadly)

依赖:iTunes **官网 exe 版**(微软商店版不认)和 iCloud。

1. iPhone 连数据线,手机上点「信任此电脑」
2. Sideloadly 里拖入 ipa,填 Apple ID,点 **Start**,中途输密码和双重认证验证码
3. 卡在 `Installing… 83%` 时:**先在手机上把「恶魔叮」从后台划掉**,再点 `↻` 重来(覆盖安装时旧进程还在跑就会卡)
4. 首次打开前两道门:
   - 设置 → 通用 → VPN 与设备管理 → 开发者 App → 信任
   - 设置 → 隐私与安全性 → 开发者模式 → 打开并重启

免费 Apple ID 签的包 **7 天过期**,过期后重新用 Sideloadly 签一次即可;想省事可以装 AltStore / SideStore 自动续签。

## 三、sing-box 配置

App Store 装 `sing-box`(作者 SagerNet;国区没有就换外区 Apple ID)。新建配置,粘这段:

```json
{
  "log": { "level": "info", "timestamp": true },
  "inbounds": [
    { "type": "tun", "tag": "tun-in", "address": ["172.19.0.1/30"], "mtu": 1500, "auto_route": true },
    { "type": "mixed", "tag": "local-in", "listen": "127.0.0.1", "listen_port": 7890 }
  ],
  "outbounds": [
    { "type": "socks", "tag": "emoding", "server": "127.0.0.1", "server_port": 4938, "version": "5" },
    { "type": "direct", "tag": "direct" }
  ],
  "route": {
    "rules": [
      { "inbound": ["local-in"], "outbound": "direct" },
      { "source_port_range": ["2000:2010"], "outbound": "direct" },
      { "port": [8195], "outbound": "emoding" }
    ],
    "final": "direct"
  }
}
```

| 配置 | 作用 |
| --- | --- |
| `tun` 入站 | 接管整机流量(VPN 本体) |
| `mixed` 入站 7890 | 给恶魔叮用的出口入口 |
| `inbound: local-in → direct` | 从 7890 进来的连接一律直连,**必须排第一条** |
| `source_port_range 2000-2010 → direct` | 兜底:直连模式下的源端口放行 |
| `port 8195 → emoding` | 把游戏流量送进恶魔叮 |
| `final: direct` | 其它流量全直连 |

## 四、日常使用顺序

1. 打开「恶魔叮」,等它显示 Web 界面(账号旁是**红灯**)
2. 打开 sing-box,启动这个配置
3. 进游戏
4. 回「恶魔叮」看灯:**绿 = 正在解析**

注意:

- 「恶魔叮」靠静音音频占住 audio 后台模式常驻,**不要从后台划掉**,划掉 SOCKS5 就断了
- 同时只能有一个 VPN 生效,Surge / QX 要先关掉
- 手机重启后需要重新打开一次「恶魔叮」

## 五、排查

App 自带日志接口,Safari 打开 <http://127.0.0.1:4939/api/log> 就能看最近 64 KB 日志(不需要连电脑)。

| 日志现象 | 结论 / 处理 |
| --- | --- |
| 只有「启动 / Web 界面」两行,没有 `SOCKS5 请求` | sing-box 没把流量送到:检查 `server_port` 是否为 4938、8195 规则是否还是 `emoding` |
| `出口失败: … dial tcp :2010->…: no route to host` | 跑的是 1.0.3 之前的版本,装新版 |
| `本地代理 127.0.0.1:7890 不可用` | sing-box 缺 `mixed` 入站,或没加 `inbound: local-in → direct` |
| `SOCKS5 请求` 疯狂重复、灯一直绿但游戏卡住 | 环回,检查规则顺序 |
| 灯一直是红 | 没有 8195 连接进来,先确认游戏真的在尝试登录 |

其它入口:

- 灯:账号旁小圆点,2 秒轮询 `/api/link`,依据是解析引擎当前是否有活跃 8195 连接
- 设置面板:顶栏 ⚙ → 背景模式 / 背景色 / 局域网访问(iOS 版因为没有原生桥,只显示背景相关项)

## 六、改完代码怎么更新到手机

1. 改 `mobileios/` 或 `ios/` 下的代码
2. 需要覆盖安装时改一下版本号:[ios/project.yml](../ios/project.yml) 的 `CFBundleShortVersionString` / `CFBundleVersion`
3. push 到 `master`,等 Actions 变绿
4. 下载 artifact → 手机上先把「恶魔叮」划掉 → Sideloadly 覆盖安装

## 七、参数速查

| 端口 / 路径 | 用途 |
| --- | --- |
| `4939` | Web 界面(`http://127.0.0.1:4939`)、`/api/log` |
| `4938` | 恶魔叮的 SOCKS5 入口(sing-box 的 `emoding` 出站指向这里) |
| `7890` | sing-box `mixed` 入站,恶魔叮的出站走这里 |
| `2000–2010` | 兜底直连时的固定源端口段 |
| `8195` | 游戏协议端口(解析目标) |
| `Documents/emoding.db` | App 沙盒里的 SQLite 数据库 |
| `Documents/emoding.log` | 日志文件(与 `/api/log` 内容一致) |

相关代码:

- [mobileios/mobileios.go](../mobileios/mobileios.go) — 启动、SOCKS5 入口、`/api/log`
- [mobileios/upstream.go](../mobileios/upstream.go) — 出站:先走 7890,再兜底直连
- [mobileios/dial_ios.go](../mobileios/dial_ios.go) — 兜底直连的源端口绑定
- [ios/Emoding/Core.swift](../ios/Emoding/Core.swift) — 起 Go 核心 + 后台保活
- [ios/Emoding/WebView.swift](../ios/Emoding/WebView.swift) — WKWebView 壳
- [.github/workflows/ios.yml](../.github/workflows/ios.yml) — 云端构建
