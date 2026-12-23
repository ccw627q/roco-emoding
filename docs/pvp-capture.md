# PVP 抓包/观察工具

面向下一次接手：对局中可以实时看状态，需要逐击/协议字段时再抓原始 pcap。

## 0. 前置

- 启动 `dist-windows\恶魔叮.exe`，在 GUI 里开始抓包（默认绑定 `127.0.0.1:4939`）。
- SSE 没有历史回放，**在目标对局开始前**启动观察器。
- 原始 pcap 需要 Npcap；抓包/断网重连需要管理员权限。
- Node.js 18+（只用内置 `fetch`，无 npm 依赖）。

## 1. 实时 PVP 状态（推荐先看这个）

```powershell
cd E:\rocom-capture
node scripts\pvpwatch\watch_pvp_sse.mjs
# 另开窗口看落盘结果
Get-Content tools\tmp\pvp_sse_watch.log -Wait -Tail 5
```

- 只接收 SSE 中 `type:"pvp"` 的事件，按 JSONL 追加，字段包括 `bid/round/me/foe`，以及当前出战宠的 `name/hp/maxHp/spd/spdBase/buffs/skills`（我方技能带公式预估 `dmg/kill`）。
- 也可以直接开 `http://127.0.0.1:4939/` 的 PVP 页面。
- 连接串可用环境变量覆盖：`$env:PVP_STREAM_URL = "http://127.0.0.1:4939/api/stream?all=1"`。

## 2. 原始 pcap（逐击、buff 层数、协议字段）

### 2.1 抓包

```powershell
go build -o tools\bin\livepcap.exe .\cmd\livepcap
tools\bin\livepcap.exe -dev Intel -out tools\tmp\pvp_live_YYYYMMDD_HHMMSS.pcap -secs 900
```

- `-dev` 按网卡描述/名称模糊匹配；不确定时先运行一次，程序会列出设备。
- 目标端口默认 `8195`（GCP TCP）。
- **必须在目标对局前开始抓**；结束时 pcap 里若有新连接的 `0x1002 ACK`，就带 AES key。
- 如果抓晚了没有握手：仍然可以抓，后续解码用 App 缓存的会话密钥（见 2.3）。
- 新版 GUI 的「断网重连」会删除 8195 连接，让游戏重连并产生新的 `0x1002 ACK`，适合临时补 key。

### 2.2 有握手时直接解码

```powershell
go build -o tools\bin\pcapdump.exe .\cmd\pcapdump
tools\bin\pcapdump.exe -pcap tools\tmp\pvp_live.pcap -op 0x131a -limit 100
```

常用 opcode：

| opcode | 内容 |
|---|---|
| `0x1316` | PVP ENTER（双方队伍） |
| `0x131a` | 回合开始（队伍/技能/buff/血量同步） |
| `0x1324` | 行动结算（施法、伤害、换宠、buff 变化） |
| `0x132c` | 战斗结束 |
| `0x1336` | 游戏内 Tab 战报（历史换宠链表） |

### 2.3 没有握手：用缓存 key 离线解码

1. 复制 App 的密钥库（程序运行时也可以复制，WAL 一并带上）：

```powershell
copy dist-windows\rocom.db       tools\tmp\rocom_snapshot.db
copy dist-windows\rocom.db-wal   tools\tmp\rocom_snapshot.db-wal
copy dist-windows\rocom.db-shm   tools\tmp\rocom_snapshot.db-shm
```

2. 用仓库内的 `pvpdecode` 打印 0x1316/0x131a/0x1324 等消息的完整 prototext：

```powershell
go build -o tools\bin\pvpdecode.exe .\cmd\pvpdecode
tools\bin\pvpdecode.exe -pcap tools\tmp\pvp_live.pcap -db tools\tmp\rocom_snapshot.db -op 0x131a,0x1324 > tools\tmp\pvp_dump.txt
```

- key 在 App 的 `sessions` 表里按连接缓存，24h 内有效；如果缓存过期，需要游戏重连/重登产生新的 `0x1002 ACK`。
- `pvpdecode` 不做账号归属，只按 opcode 解码，适合离线看树；需要逐击和状态回放时用 `docs/investigation-playbook.md` 里的快照流程。

### 2.3.1 全字段检查（抓完必做）

`pvpfull` 按描述符把 PVP/战斗相关消息的整棵字段树全部打出来，不按 `pvp.go` 已消费字段裁剪；解码失败/未知字段/疑似漏字段会在 SUMMARY 显式标记。

```powershell
go build -o tools\bin\pvpfull.exe .\cmd\pvpfull
tools\bin\pvpfull.exe -pcap tools\tmp\pvp_live_xxx.pcap -db tools\tmp\rocom_snapshot.db > tools\tmp\pvp_full.txt
Select-String -Path tools\tmp\pvp_full.txt -Pattern 'SUMMARY|选中 opcode|需要人工检查|全量解码' -Context 0,5
```

- 默认选中名字含 `Battle`/`Pvp` 的 opcode，以及 0x1300-0x13ff、0x146d-0x1474、0x1a66-0x1a67 内 `opmsg.json` 未映射的新 opcode；未选中的 opcode 会在汇总里列次数，不会静默丢。
- 尾部 `tsf4g` 前的随机长度残余是协议校验/填充；工具会把残余按「正常填充」和「疑似描述符外字段」区分并都打 hex，后者会进 CHECK。
- `-op 0x1316,0x131a` 可只看指定 opcode，`-all` 解全部 opcode，`-limit N` 限每个 opcode 详细打印条数（超出计入 omitted）。

### 2.4 用 pcap 回放大世界

大世界和 PVP 走同一个 GCP 连接（TCP 8195），只要抓包时人在大世界，pcap 里就有移动、进场景、AOI、野生宠、花种等消息。常用 opcode：

| opcode | 内容 |
|---|---|
| `0x0133` | 自己移动/朝向（c2s） |
| `0x0152` / `0x015c` | 进入场景 / 传送 |
| `0x014a` | 周边实体快照 |
| `0x0413` / `0x0414` | AOI 批量/区域动作 |
| `0x0375` | 花种/首领/传说目录 |

把 pcap 回放给工具看地图（用带缓存 key 和账号映射的 DB 副本，回放数据写入副本，不污染正式库）：

```powershell
copy dist-windows\rocom.db       tools\tmp\world.db
copy dist-windows\rocom.db-wal   tools\tmp\world.db-wal
copy dist-windows\rocom.db-shm   tools\tmp\world.db-shm

.\dist-windows\恶魔叮.exe -pcap tools\tmp\world.pcap -db tools\tmp\world.db
# 打开 http://127.0.0.1:4939/ 的地图页
```

只看原始字段：

```powershell
tools\bin\pvpdecode.exe -pcap tools\tmp\world.pcap -db tools\tmp\world.db -op 0x0133,0x0152,0x015c,0x014a,0x0413,0x0414
```

注意：

- 如果 pcap 只覆盖 PVP 对局期间，大世界没有在更新，里面没有移动/AOI 数据；要在跑图、进场景、刷野生宠时抓。
- 中途开始抓没有 `0x1002 ACK` 时，必须用 App 缓存的 key；缓存过期就解码不了；没有登录包时账号归属可能缺失。
- pcap 提供的是位置/实体数据，底图/图标仍来自 `internal/gamedata`，不是包里直接带图片。
- 回放模式是命令行模式，不会有 GUI 窗口，但 Web 服务会起来。

## 3. 日志对时

```powershell
Get-Content dist-windows\meteor_capture.log -Wait -Tail 50
```

- 关键行：`PVP ENTER`、`PVP CAST caster=... skill=...`、`PVP CHANGE`、`PVP OPREPORT`。
- 日志里的 `skill=704020000` 通常是 **技能 ID×100**，查表时除以 100。
- SSE/`pvp_dump.txt` 与日志都按本地时间，直接按时间戳对齐；目标被打死时 `hp_change` 会被剩余血量截断，不能反推完整伤害。

## 4. 远程（iPad/小火箭等）

让朋友的 iPad 走代理/VPN，只把游戏的 TCP 8195 转到你的 VPS/主机，在出口侧抓 8195：

- 小火箭规则：`IP-CIDR,<游戏服务器IP>/32,PROXY`；
- VPS 侧：`tcpdump -i any -n -s0 -w game.pcap 'tcp port 8195'`；
- key 仍然来自这次新连接的 `0x1002 ACK`；抓包要在朋友重连前开始。

## 5. 参考

- 字段/公式/坑：`docs/investigation-playbook.md`
- PVP 实现：`internal/pipeline/pvp.go`
- 工具源码：`cmd/livepcap`、`cmd/pcapdump`、`cmd/pvpdecode`
