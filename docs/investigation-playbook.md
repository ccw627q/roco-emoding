# PVP / 陨石字段排查手册

面向下一次游戏更新后出现「新字段查不到 / 伤害对不上 / 图标缺失」时快速接手。结论按 2026-10-28 的代码和抓包整理。

## 0. 对局中实时查看

先启动 `dist-windows\恶魔叮.exe` 并开始抓包，然后在仓库根运行：

```powershell
node scripts\pvpwatch\watch_pvp_sse.mjs
Get-Content tools\tmp\pvp_sse_watch.log -Wait -Tail 5
```

它订阅 `http://127.0.0.1:4939/api/stream?all=1`，只落盘 `type:"pvp"` 的完整状态（bid/round/双方出战宠/血量/速度/buff/技能预估），也能直接看 PVP 页面。SSE 没有历史回放，必须在对局前启动。完整命令（实时、原始 pcap、缓存 key、大世界回放）见 `docs/pvp-capture.md`。

## 1. 先决定是否有可用的原始包

- **必须在目标对局开始前开始抓包。** 连接建立后再开抓，pcap 里没有 `0x1002 ACK` 的会话密钥，`pcapdump` 会报 0 条消息。
- 推荐命令（管理员权限，网卡按实际名称/描述匹配）：

```powershell
go build -o tools\bin\livepcap.exe .\cmd\livepcap
tools\bin\livepcap.exe -dev Intel -out tools\tmp\pvp_live_YYYYMMDD_HHMMSS.pcap -secs 900
```

- 抓晚了也不必重开：新版 GUI 的「断网重连」会删除到游戏服务器的 8195 TCP 连接，让游戏重连并产生新的 `0x1002 ACK`；按钮需要管理员权限。
- 如果 pcap 没有握手，仍可用 App 缓存的会话密钥离线解密：
  1. 复制 `dist-windows\rocom.db`、`rocom.db-wal`、`rocom.db-shm` 到 `tools\tmp\rocom_snapshot.db*`。
  2. 直接运行仓库内的 `pvpdecode`（按 opcode 打印 prototext）：
     ```powershell
     go build -o tools\bin\pvpdecode.exe .\cmd\pvpdecode
     tools\bin\pvpdecode.exe -pcap tools\tmp\pvp_live.pcap -db tools\tmp\rocom_snapshot.db -op 0x131a,0x1324 > tools\tmp\pvp_dump.txt
     ```
  3. 需要逐击状态回放/预估时，再用临时 Go test/工具：`store.New("tools/tmp/rocom_snapshot.db", gd)`，`capture.NewEngine(8195)`，设置 `eng.Keys = store`，再 `RunOffline(pcap)`，并在 `pipeline.handle` 前手动设 `p.connAccount[session] = "UID:<id>"`（没有登录包时）。
  4. 这套方法能把 pcapdump 完全解不开的抓包解出 1400+ 条消息。
- `debug`/`scan` SSE 只保留每个 opcode **最近样本的前 128 字节**，不能还原完整 perform 包；不要把 scan 样本当成完整数据源。

## 2. PVP 逐击对比流程

1. 用 `0x1316` 建队，`0x131a` 看回合/队伍数据，`0x1324` 看施法、伤害和 `pet_sync_info`；`0x132c` 结束。
2. 在每条 `0x1324` **处理前**快照 `connState.pvp`，处理后再读血量变化；同一包里的 `hp_change` 汇总到目标。
3. 施法记录直接读 `Next.BattleSkillCast` 直属字段；描述符在运行时可能把标量标成 repeated，读取时要兼容 List（见 `pvpInt32Any`）。
4. `BattleSkillCast.skill_id` 常见为 **技能 ID×100**（如 `704020000`）；查表失败时再除以 100。这个错误会让所有按技能 ID 累计的成长次数为 0。
5. 对比时区分：
   - 目标未死：实际扣血可用于计算误差。
   - 目标被打死：`hp_change` 被剩余血量截断，只能判断「预估是否足够斩杀」，不能拿实际值反推原始伤害。
   - 同一包若混入星陨/毒/灼烧/其他效果，先按 `group_id`/`source_id` 拆开；不要把全部扣血算给一次技能。
6. 服务器 `damage_param` 是预览值，不是实际伤害；以 `pet_sync_info.hp_change` 为准。
7. **取念/复写替换技能**：同一 `pos` 会同时下发「原技能(禁用)」和复制技能，复制条目的 `change_src_skill=源技能×100`（如 `702085000`）。按 `change_src_skill` 剔除原技能，技能栏显示复制技能；`cost_energy` 已含取念 -2，不要再减。实现见 `enrichPvpPet` 的 `replaced/copiedFrom`。
8. **中毒 ≠ 中毒印记**：`20070010/28810018` 是中毒，毒系免疫且吃效果抗性；`20070011/20070012` 是印记，毒系照常掉血（不要套用中毒免疫）。两者回合末都按 3%×层数；「侵蚀」(20910010/28910128，厉毒修萝 base 3420) 实测按中毒+印记层数追加连击（bid=14738 r11 目标只有 M2、无中毒，仍打出 4 段）。印记可单独 tick（`BPT_DAMAGE.source_id=20070011`）。
9. **中毒 tick 不总是 3%**：bid=14738 实测 0.17×~2× 浮动（蟹老板 5 层 125 vs 公式 62，伊贝粉粉 2 印记 58 vs 29，绒光优优 2 印记 11 vs 23）。隐藏减伤/易伤未解析，优先展示/回填服务器实际 `damage_result`，不要硬编码全局倍率。
10. **游戏内 Tab 战报（0x1335→0x1336）不能覆盖实时出战**：`change_pet_op` 是历史换宠链表（服务器按 round 倒序，同 round 内顺序也不等于实时顺序）。旧逻辑无条件重放最后一条并改 active，会把面板切回上一只/切到无当前数据的宠。现在只有该侧 active 未知或实时 HP=0/已阵亡时才采用战报换宠；实时存活时战报只补身份。

### 已知的字段/公式坑

- **敌方双防**：`battle_attr[4]/[5]` 可能为 0；`battle_common_pet_info.attribute_info` 的
  `defense/special_defense.base_value + effort_add` 是实际面板，优先使用（`pvpAttrActual`）。
- **双攻**：出战双方通常能从 `battle_attr` 拿到；场下/缺失时不要凭空猜。攻击/速度受性格影响，`attribute_info` 的原始值不一定等于面板。
- **成长技能**：`GMode 2`（每次使用 +N）、`GMode 4`（每用其他系技能翻倍）依赖 `st.casts`/`st.elemCasts`。先确认施法 ID 和次数正确，再谈公式。
- **天光 7060220**：元素随天气（雨→水、暴风雪/小雪→冰、沙暴→地、雷鸣→电；晴天/无天气→光），影响本系、克制、系别 buff、雨天加成和星陨条件。
- **r33 天光 226 仍未完全归因**：报文只有一条 226 伤害，无冻结/额外段、无暴击/护盾、无克制、晴天；candymo 和本公式都是 173/174。已排除 order35/130（哨兵/攻击后触发）、order17/40（天光系别变体）、攻击方物攻 token；目标 405 有 `20010826/20010830/20860020/20490390×4`，r32 目标 406 没有同组 token。下一步是解析 `buff_data`、wrapper→BUFFBASE 的 order 1/35/40/86/102/130 和 `20860020` 随机池选中项；**不要加全局 +30% 或归因冻结**。

## 3. 陨石外壳 / 内精灵

- 外壳阶段 `battle_common_pet_info` 只有占位单位（如 `金月陨星 base=9004`），`weight=500000`、`voice` 是占位值，不能当真。
- 击破后，下一条 `0x131a` 会出现内精灵的 `battle_common_pet_info`，字段与野生宠一致：
  - 体重原值 ÷1000 = 千克；百分位用 `PetBase.WeightLow/High` + `pet.SizePercentile`。
  - 声音 int32，范围约 -100~100。
- 已用 `tools/tmp/meteor.pcap` 验证：外壳 `weight=500000/voice=31`，击破后 `噼啪鸟 base=3444 height=213 weight=123389 voice=-74`；后续回合还会重发不同个体的体重/声音。
- 因此「查不到内精灵体重/声音」通常不是服务器没发，而是：
  1. 还在外壳阶段；
  2. 查的是落库宠物列表（没捕捉不会入库）；
  3. 陨石状态刷新条件 `u.Mut != 0 || u.Blood != 0 || enemyName == ""` 不满足（普通无突变/无血统且已有旧名字时可能保留旧值）。`meteor.go` 里 `enemyH/enemyW/enemyVoice` 只在 ENTER/ROUND 更新，`0x1324` 只处理血量。

## 4. 游戏更新 / 资源构建

`update_game.ps1` 的顺序：

1. 解包 → `bin2json.py` → `gen_gamedata.py` / `gen_images.py` / `gen_icons.py` / `gen_bigmap.py`（以仓库根为 CWD）。
2. 构建 web → 编译 `dist-windows\恶魔叮.exe` → `go-winres patch`。

容易踩的点：

- 脚本会 `Set-Location $PSScriptRoot`，从任意目录调用都以仓库根为 CWD；手工单独运行 `gen_*` 时仍必须自己切到仓库根，否则图片会写到 `E:\internal\...`，exe 仍 embed 旧图，表现为前端 404 破图。
- 脚本开头会检查 `恶魔叮.exe` 是否在运行；运行时 exe 被占用，编译会失败，先关闭。
- 脚本编译 `dist-windows\恶魔叮.exe` 后会同步复制到根目录 `E:\rocom-capture\恶魔叮.exe`，两处都会更新；仍建议快捷方式固定指向 `dist-windows`。
- 图片生成必须在 `go build` 之前；只重启 web 不够，Go embed 是编译期。
- 更新后重启 exe；浏览器 `Ctrl+F5`，避免旧 JS/CSS 或 404 图片缓存。
- 新宠图标缺失先查 `internal/gamedata/data/img/{HeadIcon,BigHeadIcon256,Pet256}` 是否已有对应 base；再查 exe 是否为新构建、是否启动的是 dist 还是根目录。
- 游戏数据基线：不要用旧的 `parsed` 快照；按 [[project-game-data-update-analysis]] 的方法生成 `parsed-prev` / `parsed-update` 对比上一版，再同步 `internal/gamedata/data`。

## 5. 关键代码位置

| 用途 | 位置 |
|---|---|
| PVP 队伍/回合/伤害 | `internal/pipeline/pvp.go`（`pvpEnter`/`pvpRound`/`pvpPerform`/`pvpCalcDamage`） |
| 施法解析/归一化 | `collectPvpSkillCasts`、`pvpInt32Any` |
| 双防实际面板 | `pvpAttrActual`、`pvpDmgTarget` |
| 成长威力 | `pvpGrowthPower`、`pvpPerform` 的 `st.casts`/`st.elemCasts` |
| 天光换系别 | `pvpEffectiveElem` |
| 陨石外壳/内精灵 | `internal/pipeline/meteor.go`（`collectBattleUnits`、`meteorEnter`/`meteorRound`） |
| 野生宠字段 | `internal/pipeline/wildpets.go`、`internal/scene/star.go` |
| 更新脚本 | `update_game.ps1`、`scripts/gen_*.py` |
| PVP 实时观察 | `scripts/pvpwatch/watch_pvp_sse.mjs` |
| 原始 pcap 解码 | `cmd/pvpdecode`（缓存 key） / `cmd/pcapdump`（含握手） |

## 6. 当前未完成

- 中毒/印记 tick 的隐藏减伤/易伤乘区未解析（见 §2.9）；下一步优先把 `BPT_DAMAGE.source_id=20070010/11` 的实际值回填到面板。
- PVP wrapper buff（`BUFF_CONF.buff_base_ids` → `BUFFBASE_CONF`）和 `buff_data` 还没有进入伤害乘区；这是 r33 天光 +30% 最可疑的来源。
- `20860020` 随机池（示弱/赤子之心/甜心护盾/萌化/撒娇/生日蛋糕/超级糖果）的实际选中项未暴露，无法判断是否降低目标魔防。
- 陨石内精灵在「无突变、无血统、已有旧名字」时的刷新边界未修。
