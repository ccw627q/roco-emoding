# 修改记录

## 2026-10-23 星陨印记引爆伤害

- 参考 `Bartzh/roco-star-dmg`：星陨威力 = `n² + 24n - 24`，非幻系技能命中时引爆全部层数，额外结算一次幻系伤害（受攻防、幻系克制、减伤影响，不乘连击）。
- 从目标 buff `20940010/20940011` 读取星陨层数；总伤害 = 技能伤害 + 星陨引爆，斩杀/冻结阈值判断均使用合计伤害。
- 技能 tooltip 显示「技能≈X + 星陨引爆≈Y（N层，威力P）= 总≈Z」；标记仍以「星陨印记 ×N」状态徽章展示。
- 新增斩杀线反算：显示「至少 N 层（当前 M 层，已满足/还差 K 层）」；技能本身可杀显示无需星陨，99 层仍不够时明确提示。
- 新增 `TestPvpStarDetonation`：5 层引爆数值、幻系技能不引爆、星陨补足伤害时判斩杀、payload 拆分字段。

## 2026-10-23 去除重复蓄力显示

- 蓄力 buff 不再生成「蓄力」状态徽章，统一由卡片胶囊显示「蓄力中」/「蓄力中:技能名」，避免敌方骨龙同时出现两个蓄力。
- 替补精灵也输出 `charge` 标记，胶囊在替补行同样生效。

## 2026-10-23 技能提示隐藏 damage_param

- 技能 tooltip 与图标 title 的「服务器数值」说明去掉英文 `damage_param`，改为「伤害预览，非实际扣血」。
- `index.html` 增加 `Cache-Control: no-cache`，避免覆盖 exe 后浏览器仍缓存旧入口、继续加载旧 hash 的前端资源。

## 2026-10-23 PVP 天气只显示四种

- PVP 只有落雨(雨天3/4)、沙涌(沙暴6)、冬至(暴风雪5)、惊雷(雷鸣14)四种天气技能；晴天是默认状态，阴天/雾天/小雪等世界天气不显示。
- `pvpWeatherName` 只映射这四种，其余返回空串；前端 `live.weather &&` 自动隐藏胶囊。

## 2026-10-23 实战校验：齿轮扭矩按自身号位、轴承支撑主动能耗

- 实战 bid=2843（轰炸机）对照服务器 `damage_param`：齿轮扭矩在 1/3/4 号位轮转时，只有**自己**换位才加 15；别的技能传动导致整排换位但齿轮扭矩未动时，服务器数值保持不变（106→125→125→143）。`pvpState` 改为 `skillPosChanges[pet][skill]`，齿轮扭矩只读自己的变化次数。
- 轴承支撑相邻减耗被服务器证实：相邻技能 cost 3→2，非相邻仍 3，且 4 号位与 1 号位环形相邻；轴承支撑自身首次使用前服务器仍为 6，改为首次使用后才计自身 -1。
- 钢钻两侧显示威力与服务器一致：齿轮扭矩（70+15n）×1.25=106/125/143，钢铁洪流 70×1.25=88；环形邻位、本系显示威力均正确。
- 实际扣血与本地预估的差距来自敌方双防未下发：反推寂灭骨龙 Pdef≈175、飞行器≈170，而种族值兜底为 207/202；己方轰炸机 base Pd=99 兜底 202、实际 169，同样说明兜底偏高。机制本身一致，拿到 POV 双防后伤害应对齐。
- 后续 bid=2845 已实战验证六自由度与减压阀：六自由度 3 号位邻位显示威力 0/113，差÷4=28，预估 77、实际扣血 76；减压阀相邻时齿轮扭矩服务器威力 50，离开邻位降到 43，回到邻位后受合拍影响升到 68，`nearPow=10` 的环形相邻逻辑正确。
- 钢铁洪流 1 号位服务器显示威力 200=(70+90)×1.25，+90/本系正确；实际 97、预估 81 仍是敌方 Pdef 兜底偏高。

## 2026-10-23 机械系相邻技能与轮班

- 钢钻 `7070030` / 六自由度 `7070200`：解析 `damage_rule=24`，读取两侧技能**界面显示威力**（含本系 1.25、克制、攻防等级）后计算；钢钻为两侧和÷3（替换基础威力），六自由度为自身威力+两侧差÷4。技能位按 1↔4 环形取邻位（1 号位两侧是 4/2）。
- 轮班 `7070220`：从描述兜底「1号位威力+65」，并标记 `choice`；悬浮提示注明按威力加成估算、选额外传动时伤害更低。
- 轴承支撑 `7070060`：自身能耗-1、两侧技能能耗-1（`oc/nc`）；减压阀 `7070250`：自身威力+20、两侧技能威力+10（`op/np`）。服务器 `cost_energy` 优先，缺失时按静态修正兜底并用于涌泉。
- 相邻效果同样按环形技能位计算；技能 tooltip 增加「两侧技能威力 L/R · 和÷3/差÷4」「相邻被动：威力/能耗」。
- 新增 `TestPvpAdjacentMechanics`：钢钻显示威力取整、环形邻位、轮班+65、减压阀+10、轴承支撑自身/相邻能耗、payload 字段。
- 上一批未做的轮班/钢钻/六自由度/轴承支撑/减压阀已全部补齐。

## 2026-10-23 技能能耗提示

- 技能悬浮提示把「当前能量」改为「消耗能量」：基础能耗来自数据表（`ec`，所有技能都生成），当前能耗取服务器 `skill_round_data.cost_energy`。
- 当前能耗与基础不同时显示差额：被对手增加能耗标红「消耗能量 5（基础 3，+2）」，被减耗标绿；减到 0 也正常显示 0（新增 `pvpInt32Value`，不受 proto3 零值缺省影响）。
- `used_original_skill` 只取显式非零能耗，避免历史条目把当前能耗覆盖成 0。
- 新增 `TestPvpSkillCostDisplay`：基础/增加/减到 0 三种情况的 payload 字段正确。

## 2026-10-23 机械系技能位与齿轮扭矩

- 解析 `skill_round_data.pos` 到 `pvpPet.SkillPos`（只在当前技能列表读，历史 `used_original_skill` 不取 pos），PVP 技能按 1~4 号位排序并显示槽位徽标。
- `gen_pvp_dmg.py` 解析 BUFFBASE order117：槽位限定的威力/能耗/连击/先手标记（`sp/sc/sh/sq`），覆盖械斗 +60、钢铁洪流 +90、离子震荡 +40、传感器 1/3 号位连击+1、磁暴 +30、齿轮切开能耗-2、机械1 10×号位、拖拉机 1 号位先手+1。
- `pvpEstDamage` 按当前号位结算槽位威力/连击/先手；先手基础值 0 先归一为常规 5，再加槽位修正（避免拖拉机 +1 被当成后制）。
- 解析 BUFFBASE order106：齿轮扭矩每回合技能位变化永久 +15 威力（`gp`）；`pvpTrackPositions` 在 0x131a 回合快照后比较 `SkillPos`，同回合最多计一次，`posChanges` 参与伤害预估。
- 技能 tooltip 增加「技能位：N 号位 · 使用后传动 N 格」、当前槽位加成与齿轮扭矩累计；pvp_full_20261022 复核：圣剑-X 实际 4 次位置变化，与 UI「位置变化 4 次 × +15」一致。
- 轮班/钢钻/六自由度/轴承支撑/减压阀等相邻规则已在后续「机械系相邻技能与轮班」补齐；啮合传递等其余被动仍待补。

## 2026-10-23 涌泉与能量刃

- 解析 `skill_round_data.cost_energy` 到 `pvpPet.SkillCost`；新增 `PerCostPower`（`pcp`），涌泉 `7050390` 标记 `pcp:10`，按基础能耗与当前能耗差每 -1 加 10 威力。
- 解析每技能 `cast_cnt`、`restraint_types.restraint_type` 到 `pvpPet.SkillCastCnt/SkillRestraint`；快照 cast_cnt 增加且 restraint_type=1 时累计 `SkillResponses`。
- 新增增长模式 `GMode=8`：每应对成功 1 次 +N；能量刃 `7020570` 标记 `gm:8, ga:90`。
- `gen_pvp_dmg.py` 增加「本技能能耗每-1，威力+N」与「每应对成功1次…威力永久+N」解析。
- 新增 `TestPvpCostAndResponseGrowth`：涌泉 6→4 能耗约 1.22 倍；能量刃 2 次应对约 3.25 倍；cast_cnt/restraint_type 合并累计测试。
- 注意：能量刃的成功次数由服务器 cast_cnt 增量 + restraint_type==1 推断，需真实对局再验证一次；如果该字段表示的是技能应对类型而非结果，需要调整判据。

## 2026-10-23 过曝与分侧施法计数

- `st.casts` / `st.elemCasts` 改为按 pet_id 分侧记录（0x1324 实时施法、排除被动触发），不再只统计我方出战宠。
- 新增增长模式 `GMode=7`：每使用过 1 个其他系别技能，威力永久 +N；过曝 `7060120` 标记 `gm:7, ga:30`。
- 同时修正迫近攻击等 `GMode=2/4/6` 在敌方侧的累计错误。
- `gen_pvp_dmg.py` 增加「每使用过1个其他系别技能…威力永久+N」解析。
- 新增 `TestPvpOtherElementGrowth`：两只水系技能使过曝 +60、过曝自身光系不计、另一只宠次数不串入；迫近攻击按 pet 分侧 +90。

## 2026-10-23 见招拆招（上回合状态技能）

- `SkillBattle` 增加 `lsp`：若**紧邻上一回合**使用状态技能，本次技能固定加威力；见招拆招 `7020430` 标记 `lsp:55`。
- `pvpState.lastSkillRound` 记录双方施法所属回合：0x131a 的 perform_cmd 按 `round-1` 记录，0x1324 实时行动按当前 `round` 记录。
- 伤害预估只认 `lastSkillRound == round-1`，且上一技能不是物攻/魔攻伤害技能（状态/防御类）；其他回合或伤害技能不触发。
- `gen_pvp_dmg.py` 增加「若上回合使用状态技能…本次技能威力+N」解析。
- 新增 `TestPvpLastStatusSkill`：状态技后打见招拆招约为原伤害 1.85 倍，伤害技/隔一回合不触发。

## 2026-10-23 龙系蓄力状态

- 龙系吹炎/升龙咆哮/龙之利爪等 10 个需蓄力技能标记 `ch`；释放后服务器下发 `20880010`/`20880020` 时显示「蓄力」状态徽章。
- `pvpState.lastSkill` 记录最近一次非被动施法；蓄力中若最近技能是蓄力技能，卡片显示「蓄力中:吹炎」，否则显示「蓄力中」。
- 技能 tooltip 增加「需蓄力:下回合释放;伤害为释放时预估」；伤害数字仍表示释放时伤害，不改成当回合 0。
- `gen_pvp_dmg.py` 增加 buff order88 蓄力标记与技能描述「蓄力，」解析；「无需蓄力/可以在蓄力状态下使用」不标记为需蓄力。
- 新增 `TestPvpChargeState`：吹炎需蓄力、架势不需、蓄力徽章/技能标记/payload 名称正确。

## 2026-10-23 冻结斩杀线

- 冻结 `20580010` / `28910337` 按层数计算：每层 5% 最大生命的斩杀线，上限 100%；冰系精灵免疫（不是每层直接扣血）。
- `pvpDmgTarget` 增加 `freeze/freezeThreshold`；技能伤害结算后若剩余生命 ≤ 冻结阈值，技能 `kill=true`，直接标斩杀。
- PVP payload 增加 `freeze:{s,pct,hp,lethal,immune}`；出战卡/替补行新增冻结胶囊：`冻结×N · ≤X%`、`冻结斩杀`、`冻结免疫`。
- 新增 `TestPvpFreezeThreshold`：4 层/400 生命阈值 80、技能把生命打到 81 以下时判冻结斩杀、冰系免疫、payload 字段正确。
- 冻结本身不额外扣血；阈值判断只按本技能伤害估算，持续伤害未计入。

## 2026-10-23 暴风雪天气特性/技能条件

- `BuffEffect` 增加 `w` 天气条件：冰雪魂魄 `20231260` 标记为「暴风雪时冰系技能威力+100%」，非暴风雪时不生效；仍按特性展示。
- `SkillBattle` 增加 `w/wp/wpp`：雪原狩猎 `7090460` 标记 `w:5, wp:50`，暴风雪时本次固定威力 +50。
- `pvpBuffStages` 增加天气过滤（3/4 视为雨天），技能天气威力/百分比在有效威力前并入；雨天全局 +75% 保持独立逻辑。
- `gen_pvp_dmg.py`：从特性描述提取天气条件挂到同名特性 buff；从技能描述解析「天气为X时本次技能威力+N/%」。
- 新增 `TestPvpBlizzardTraitSkill`：暴风雪下冰雪魂魄+雪原狩猎约为晴天的 3 倍；雨天测试仍通过。

## 2026-10-23 雨天天气增伤

- 0x1316 解析 `weather_id`（1 晴/2 阴/3 小雨/4 大雨/5 暴雪/6 沙暴/14 雷鸣…），小雨/大雨统一视为雨天；PVP payload 增加 `weather`/`rain`，前端标题显示天气胶囊。
- 伤害预估：雨天时**水系技能威力 +75%**，并入威力百分比后一起结算，再乘本系/克制/攻防等级，与 Evenstar 计算器的 `rainPowerPercentAdd=0.75` 一致；非水系技能不受影响。
- 新增 `TestPvpRainWeather`：雨天水系伤害约为晴天的 1.75 倍、非水系不变、小雨/大雨一致、天气名映射正确。
- 注：目前只把「雨天」作为全局增伤；暴风雪/沙暴等其余天气的增伤多来自特性/技能 buff（如冰雪魂魄+100%冰系），随服务器 buff 结算，未自造全局倍率。

## 2026-10-23 特性 buff 按自身 pet_feature 同名识别

- 修复「悼亡」等特性 buff 被显示成「力增×21/魔增×21」：同一 buff_id 可能被敌方效果引用，`buff_battle.json` 里未必标 `t`，但自身 `pet_feature` 与 buff 同名时仍应按特性展示。
- `pvpPetBrief`：增加 `FeatureName` 同名兜底；冰钻敌方标记 `20340060` 仍不会被误判为特性。
- `petbase_battle.json` 增加 `fn`（特性中文名），`gen_pvp_dmg.py` 从 `PETBASE_CONF.pet_feature` 生成；并修复 `direct_traits` 解析被动技能嵌套 `EFFECT_CONF` 的自身 buff。
- 新增 `TestPvpTraitByFeatureName` 回归：恶魔狼王 5016 + 悼亡 20011542×21 输出单个特性徽章；海枝枝身上的冰钻标记不输出特性。

## 2026-10-22 前端字体可读性调整

- 去掉 `-webkit-font-smoothing: antialiased`（Windows 上会关掉 ClearType，使 14px 中文发虚），并加 `text-size-adjust: 100%` 防止手机字体放大。
- 字体栈改为 `Inter` 优先，西文/数字用 Inter，中文回退微软雅黑 UI/微软雅黑。
- 顶部导航对齐 4937 表头：系统 UI 字体栈、14px/600、22px 行高、85% 白，激活白色；底部 tab 12px/600。
- 筛选分组标签、checkbox/radio、toggle/type-trigger 统一为 14px/400、`rgba(255,255,255,.85)`、行高 1.5；表格行高 1.5，表头用 `--fg-2`。
- 与地图图层侧栏（14px/85% 白）和 candymo 参考计算器的排版观感对齐。
- 宠物列表名称对齐 4937 参考页：`.cards .pet-name, table.pets .pet-name` 使用系统 UI 字体栈、14px/800、22px 行高、85% 白；事件流等复用 `.pet-name` 的区域不受影响。
- 改动：`web/src/styles/{base,shell,panel,list}.css`，重新构建 `internal/server/web`。

## 2026-10-22 candymo 离线数据补全

- 新增 `scripts/enrich_candymo.py`：从 candymo 公开接口拉取 `skills/all`、`combat/petbase`、`combat/passive_damage_modifiers/{feature}`（以及可选的逐 buff modifier），缓存到 `tools/tmp/candymo/` 后离线生成；运行时不依赖网络。
- `petbase_battle.json`：按特性 `pet_feature` 的被动修正生成一次性入场特性 `fe`（音速犬专注力 20010014×10 等 5 个形态）；先手特性 `ff` 增补顺风/破空（如 20210070），不再只靠手写。
- 只把描述含「入场首回合/首次/第一回合/下一次」的特性当一次性 `fe`；「入场时获得…永久/每次」类特性由服务器 buff 持续下发，记入报告并跳过，避免只加一回合。
- 新增 `skill_buff_levels.json`：272 个技能的 `skill_result.buff_group_level`，如跌落 20010030×5、专注力 20010014×10；用层数优先于 BUFF_CONF.add_max 生成 `fe`。
- 报告 `tools/tmp/candymo_report.json`：补全条目、跳过的持久入场特性、缺失 buff；`--buff-report --apply-buffs` 只自动补「始终生效」的静态属性/威力乘区，带「触发后生效/使用X系技能后」等条件的只记报告。
- 首次全量核对：77 个 buff 只有条件型 modifier（触发后/使用某系技能后），静态乘区无缺口，因此 `buff_battle.json` 未改动。
- 验证：`go test ./internal/pipeline` 通过；音速犬 3070/3071/3870/3871/13000160 的 `fe` 均为专注力×10。

## 2026-10-22 音速犬专注力按每次入场触发

- 特性「专注力」（音速犬 base 3071，`pet_feature=200149`）是每次入场首回合获得物攻+100%，此前只依赖服务器快照里的 buff，换下再上没有兜底。
- `petbase_battle.json` 为 3071 增加 `fe:[[20010014,10]]`：专注力 buff +10%×10 层；`gen_pvp_dmg.py` 新增从 `PETBASE_CONF.pet_feature` 被动技能描述（入场/登场）与 `BUFF_CONF.add_max` 生成入场特性 buff 的逻辑，后续重生成会保留。
- 伤害预估：`pvpEstDamage` 只在入场回合、且该宠尚未行动（`burstPending`）时补入；首次非被动行动会清除 `burstPending`，特性用一次即失效，入场回合结束仍未行动也会过期；换下再上会重新触发。服务器快照已带同 ID/同名 buff 时不重复叠加（以服务器为准）。
- 卡片：`pvpEntryBuffPet` 在同一条件下为出战宠补出专注力×10 徽章（副本，不修改原始快照），行动后/过期即消失。
- 验证：`TestPvpEntryTrait` 用攻255/目标物防166/跌落120、恶克水幽2×，入场时 665，同一回合用一次后 332，入场回合未行动过期 332，换下再上 665，服务器已带 buff 不翻倍；Pdef 161 时为 686，差 3%。
- 改动：`internal/gamedata/dmgcalc.go`、`internal/gamedata/data/petbase_battle.json`、`internal/pipeline/pvp.go`、`scripts/gen_pvp_dmg.py`、`internal/pipeline/pvp_entry_trait_test.go`。

## 2026-10-22 启动器自动抓包

### 启动器（cmd/rocom-capture/gui_windows.go）

- 窗口显示后自动开始抓包并启动 Web 服务，无需手动点击「应用」。
- 原「应用」按钮改为「启动/停止」切换：运行中显示「停止」，点击即停止；停止/失败后显示「启动」，点击重新开始。
- 无可用网卡时（Npcap 未安装或未识别）不自动重试，沿用网卡枚举时的错误提示。

### 地图隐藏精灵筛选（2026-10-22）

- 实时地图图层侧栏新增「隐藏精灵」分组：按种类多选，勾选后该种类不再绘制到地图上；图层与奖牌计数、稀有宠物提醒同步排除。
- 列表含当前场景出现的种类（带数量与头像）以及已隐藏但暂时不在视野内的种类（计数 0，便于取消勾选）；支持搜索与一键清空。
- 选择持久化在 localStorage `map.wildHidden.v1`，跨场景、跨刷新生效；种类名缺失时用 cfgId 归类。
- 改动：`web/src/pages/map/useWildPets.js`、`LayerPanel.jsx`、`web/src/styles/map.css`。

### PVP 连击次数修正徽章（2026-10-22）

- 战斗 buff 新增连击次数修正徽章（BUFFBASE order 45 的加值型）：减益显示「连击-1×层数」，增益显示「连击+N×层数」，悬浮提示注明已计入伤害预估。
- 伤害公式沿用 `pvpBuffStages.comboAdd`：段数先加值、再乘百分比，最低 1 段、上限 20 段（见 `internal/pipeline/pvp.go` 的 `pvpEstDamage`）。
- 改动：`internal/pipeline/pvp.go`、`web/src/pages/pvp/Pvp.jsx`。

### 0x131a 回合增量解析修复（2026-10-22）

- 根因：0x131a 的宠物增量实际在 `perform_cmd.perform_info.data_update.pet`（单数），旧代码只扫 `battle_pet_info` / `pets`，导致回合内 buff/技能更新被整体忽略，界面停留在 0x1316 入场快照（实测烈焰战神「爆燃」21 层只显示 6 层）。
- 新增 `pvpMergeDataUpdates`：所有 `state_type` 都处理 `data_update.pet/pets`，按 `data_update.uin` 归属双方并合并四维/技能/buff，避免双方 pet_id 重号串队。
- 用本次 pcap 回放验证：「爆燃」层数随回合 6→9→12→15→18→21；入场时的 6 层快照已被后续回合正确覆盖。
- 仍遗留：观战敌方技能列表仍为空，需继续确认敌方技能是否走 `used_original_skill` 等其他子结构。

### PVP 特性 buff 与普通状态分开显示（2026-10-22）

- 特性判定：buff 名出现在 `SKILL_CONF` 的 type=2 被动/特性技能名中，且不同时是主动技能名（排除「入梦」「践踏」两个歧义名）。`buff_battle.json` 为这些 buff 增加 `t:true` 与 `d` 描述。
- 后端 `pvpPetBrief`：特性 buff 只输出一枚按名字的徽章（如「爆燃×21」「图书守卫者」），不再拆成力增/魔增；普通技能 buff 仍按力增/魔增/减速/连击等状态展示。伤害公式不变，特性的攻防加成照常进入乘区。
- 前端 `BuffBadges` 拆成「特性 / 状态」两组：特性金色徽章、显示 buff 名与层数，悬浮显示描述；状态组维持原样。
- 验证：本次 pcap 回放中烈火战神「爆燃」×21 归入特性，减速印记/力增仍归状态；前端 mock 验证「特性 爆燃×21 / 状态 力增×6、连击-1×3」与「特性 图书守卫者 / 状态 魔防减×5」。
- 改动：`scripts/gen_pvp_dmg.py`、`internal/gamedata/{dmgcalc.go,data/buff_battle.json}`、`internal/pipeline/pvp.go`、`web/src/pages/pvp/Pvp.jsx`、`web/src/styles/pvp.css`。

### 放晴等元素威力 buff（2026-10-22）

- `BUFFBASE order=23` 支持 `param[0]` 限定系别：`buff_battle.json` 新增 `ep/ea`（元素 id→技能威力%/固定加威力），不再把所有威力 buff 当全系。
- `pvpBuffStages` / `pvpEstDamage` 按技能系别取对应修正：5 层「放晴」（buff 20230900，光系技能威力+10%/层）使光系技能威力 +50%，非光系技能不变。
- 威力类 buff 现在也会显示：没有四维变化也输出 `k:"e"` 徽章，单系显示如「光系威力+50%」「威力+50」，归入「状态」组；悬浮显示 buff 名与描述。
- 验证：pcap 回放中霹雳迪迪带「威力提升×5」显示为「光系威力+50%」，落雷/色散伤害预估随 +50% 提升；单测覆盖光系/非光系及 5 层叠加。
- 改动：`scripts/gen_pvp_dmg.py`、`internal/gamedata/{dmgcalc.go,data/buff_battle.json}`、`internal/pipeline/pvp.go`、`web/src/pages/pvp/Pvp.jsx`。

### 0x131a 敌方已用技能与服务器伤害（2026-10-22）

- `data_update.other.pets` 并入对方队伍：补齐敌方名字/属性/buff，并把每只宠物 `used_original_skill` 中的技能合并到技能列表。该字段**只包含对方已经用过的技能**，未使用技能不会提前下发；已用技能随回合累积，最多 4 个。
- `enrichPvpPet` 同时读取 `skill_round_data` 与 `used_original_skill`；新增 `SkillDamage` 合并到宠物状态。
- `data_update.pet_skill`（只覆盖我方 pet_id 401-406）的 `skills.damage_params.damage_param` 作为**服务器伤害数值**接入：我方技能显示「伤N」，悬浮注明“服务器下发伤害（非实际扣血）”，并保留公式预估 `~N`。该值每个技能每回合都有，是服务器伤害预览，不是实际扣血。
- 验证：pcap 回放中炮米花显示已用技能「暖气/闪燃」、燃薪虫「火焰护盾」、古卷「先发制人」；我方技能显示服务器伤害值。
- 改动：`internal/pipeline/pvp.go`、`web/src/pages/pvp/Pvp.jsx`、`web/src/styles/pvp.css`。

### PVP 连击技能总伤害与显示口径（2026-10-22）

- `pvpEstDamage` 现在同时返回最终段数 `hits`，技能 payload 增加 `hits`；多段技能的主显示改为 `N段≈总伤害`，例如 `5段≈165`。
- 公式预估的 `dmg` 是**总伤害**（每段 `per` × 段数 `hits`）；悬浮提示展开为「N 段 × 每段≈M，总伤害≈T」。
- 主数字改回公式预估（按防御、等级、系别克制、buff 等计算的血量伤害），不再用 `damage_param` 顶替；服务器值移到悬浮提示，标注“非实际扣血/伤害预览”。
- 服务器值只作为补充；没有公式伤害的技能才回退显示 `伤S`。
- 改动：`internal/pipeline/pvp.go`、`web/src/pages/pvp/Pvp.jsx`、`internal/pipeline/combo_badge_test.go`。

### 魔能爆能量威力（2026-10-22）

- 「魔能爆」是 `damage_rule=36 + energy_rule=1`：`dam_para[1..11]/10000` 是 0–10 能量对应的威力表（45/70/90/110/135/155/165/180/190/200/210），当前代码只用了 `dam_para[0]`（1/20），所以完全没按能量计算。
- 生成器为 7020550/7880058 两个版本都写入 `ep` 威力表（PVP 版数值是 PVE 的 5% 缩放，取威力最高的版本，避免误用缩放值）。
- `pvpPet` 解析 `battle_common_pet_info.energy`；`pvpEstDamage` 对带 `ep` 的技能按当前能量查表（超过 10 按 10），再走原七阶段伤害公式；技能悬浮提示显示当前能量。
- 单测：同一属性目标下，0 能量伤害 60、10 能量伤害 284（威力 45→210），验证能量表生效。
- 改动：`scripts/gen_pvp_dmg.py`、`internal/gamedata/{dmgcalc.go,data/skill_battle.json}`、`internal/pipeline/pvp.go`、`internal/pipeline/combo_badge_test.go`、`web/src/pages/pvp/Pvp.jsx`。

## 2026-10-16 PVP 对战/观战 与 陨星识别

### PVP 对战界面（internal/pipeline/pvp.go + web/src/pages/pvp/Pvp.jsx + web/src/styles/pvp.css）

- 双方仅展示当前出战精灵：名字、类型、等级、血量，以及速度/物攻/魔攻/物防/魔防属性。
- 技能改为 4 个技能图标展示（图标来自解包 skills.json + FeatureIcon 资源），悬浮显示中文技能名。
- 界面两侧显示对战玩家 UIN（我方绿色、敌方粉色，ID 长度不固定自适应）。
- 双方均显示完整 6 只队伍精灵：出战宠自动移到主卡位，其余替补列于下方，出战位变更时轮换；替补宠带 26px 小技能图标行。
- 精灵卡标签改为血脉/特殊标签（首领、巨兽、黑魔法、异核、污染、奇异），不再显示特性/异色。

### PVP 数据解析修复

- 敌方换宠没有专用 `change_pet` 事件：改为从技能施法消息的 `caster_id` 反推敌方出战宠，未知 caster 自动入册为敌方出战位。
- 宠物归属只按玩家 UIN 判定（pet_id 号段每回合会对调，按号段判定会串队）。
- CHANGE 消息必须先于 CAST 消息处理，否则敌方宠会串到我方显示。
- 每回合扫描 0x1324 与 0x131a（回合开始/结束）消息中全部 `battle_pet_info` 节点，自动补齐缺失的宠物名字、属性与 4 技能列表。
- 敌方 4 个技能在回合结束时由服务器 `skill_round_data` 一次性下发（观战与参战均可），已移除旧的"按施法记录增量收集敌方技能"兜底逻辑（不再自动记录敌方施法技能）。
- 技能图标去重，避免同一技能重复显示。

### 同一场对局换观战视角（battle_id 判据）

- 以 0x1316 `init_info.battle_id` / 0x131a `state_info.battle_id` 作为"同一场对局"判据。
- 同一局内先观战 A 再切观战 B：不重置已积累的双方精灵数据（技能/血量），按 `player_team` 换人自动把两侧面板整体对调；换真正的新对局才重置。
- 前端头部新增 ⇄ 按钮：手动对调我方/敌方面板（只换位置不动数据），换对局时自动复位。

### PVP 伤害预估（scripts/gen_pvp_dmg.py + internal/gamedata/dmgcalc.go）

- 按 rocopvp.tzrain.wiki 官方七阶段伤害公式实现预估，经官方样例（岚鸟 vs 奇丽花 = 332）验证。
- 数据源为本地解包配置：技能威力/物魔分类（SKILL_CONF）、属性克制表（TYPE_DICTIONARY）、种族值（PETBASE_CONF）、buff 效果（BUFF_CONF/BUFFBASE_CONF）。
- 优先使用双方实测攻防值，敌方防御缺失时按种族值公式兜底；解析 `battle_inside_pet_info.buffs` 折算威力加成、攻防等级与减伤乘区。
- 我方每个直接伤害技能下方显示近似伤害；预估伤害 ≥ 敌方当前血量时显示红色"斩杀"；增益/属性类技能不显示数字。
- 未计入：条件威力加成、连击、伤害波动、变威力技能（按官方页面说明为近似值）。

### 陨星识别

- 权重字段后追加百分位显示：按 PetBase 权重区间计算并钳位 0-100，与宠物列表/野生精灵同一算法（internal/pipeline/meteor.go + web/src/pages/meteor/Meteor.jsx），全屏与画中画均生效。

## 2026-10-17 PVP 技能描述悬浮 与 威力增长/翻倍预估

### 技能悬浮描述（scripts/gen_pvp_dmg.py + internal/gamedata/dmgcalc.go + web/src/pages/pvp/Pvp.jsx）

- 导出 SKILL_CONF.desc 为 skill_desc.json（约 1982 条）并 embed，技能 payload 增加 desc 字段。
- 前端悬浮提示卡 SkillTip：鼠标停留技能图标显示名称+描述（fixed 定位，图标上方弹出、近顶时翻到下方），无描述显示"暂无技能描述"；出战宠与替补宠图标均生效。

### 威力增长预估（可计数触发类，pvp.go + dmgcalc.go + gen_pvp_dmg.py）

- skill_battle.json 新增增长参数 gm/ga/ge：从技能 desc 解析「威力永久+N」与触发语句，共 6 种模式：
  1. 每次入场+N（如落雷） 2. 每次使用后+N 3. 每回合结束+N 4. 每用1次其他ge系技能翻倍（如山火） 5. 每击败敌方翻倍（如阳火增辉） 6. 每用1次其他ge系技能+N（如光能聚集）。
- 计数来源：入场=我方出战宠变更边沿；施法=0x1324 实测（0x131a 回放不重复计）；分系施法按技能系别累加；击败=敌方出战宠阵亡 false→true 边沿。
- 预估时按模式折算当前威力（翻倍上限 12 次），再进入官方七阶段公式。
- 近似说明：落雷首次入场按基础威力计；击败按我方整体计；暖阳"使用后重置"未建模；条件类 buff 其余技能未计入。

### 技能描述净化 与 力增/魔增、携带道具展示（2026-10-18）

- skill_desc.json 导出去掉 `<desc_id=..>`/`<span ..>` 等富文本占位标签，悬浮描述不再显示代码 id。
- 力增/魔增检测：出战宠与替补宠 payload 输出身上影响物攻/魔攻的 buff（正=增 负=减，带层数与 BUFF_CONF 中文名），前端徽章显示 力增/力减/魔增/魔减（绿增红减，悬浮提示 buff 全名）。
- 携带道具展示：解析 BattleRoleInfo.items（BattleItemInfo: item_conf_id/num/is_equipped），道具名查 BAG_ITEM_CONF（如 进化之力/光合治愈/愿力强化），显示在玩家 ID 旁的金色徽章（已装备高亮、未装备半透明、多份显示 ×N）。
- 修复断网重连进程退出：items 解析对 uint32 字段误用 .Int() panic 导致 0x1316 整条丢弃（我方阵容空白），新增 pvpInt32 按字段类型读取；pipeline.Run 逐条消息 recover（panic 只丢该条并记栈）；GUI 无控制台，stderr 重定向到 rocom-capture-crash.log 兜底。
- 力增/魔增换宠残留修复：battle_pet_info.buffs 每回合全量重发，合并改为无条件覆盖（未下发即清空），击鼓传花/天鹅洁癖继承由服务器为新宠下发 buffs 自然保留。

### 连击类技能伤害预估（2026-10-19）

- 技能连击段数：EFFECT_CONF effect_order=32 导出为 skill_battle.json 的 h 字段（乱打=5、音波弹=1），预估伤害 = 单段伤害 x 段数，斩杀判定按总伤害。
- 连击 buff（BUFFBASE order=45/92，攻击方身上生效）：加值（连击/落井下石+1、按层）、百分比（暴风眼+100%、28930012 无差别过滤-50%）、固定（无差别过滤=2/深陷泥沼=3/强制过滤=1，固定值优先）；段数上限 20 防溢出。
- 超导（2045004）配置文本写"连击-1"，实际为技能能耗-2（用户确认），已从连击建模排除。

### PVP 道具白名单、五维 buff 徽章、攻降 debuff 预估、大师局敌方全队（2026-10-21）

- 道具白名单：items 字段混发背包道具(100xxx)与捕捉球(105xxx)，每侧只能携带一件战斗道具，按白名单 104001 光合治愈/104002 愿力强化/104007 进化之力过滤（实测只有携带的那件会出现在 items 里）；PVP ITEMS 探针证实 is_equipped 无区分度（背包道具全标 true），不作为判据。
- buff 徽章五维扩展：出战宠徽章按 BUFFBASE order=1 属性码 29-36/6 输出 力增/力减、魔增/魔减、物防增/减、魔防增/减、速度增/减（叠加态=随机16层攻防等级/速度提升池，每层+10%），前端 BUFF_LABEL 对应中文标签；同一 buff 含多属性时各出一枚。
- 攻降 debuff 计入伤害预估：属性码 33/34（物攻/魔攻等级降低，如跌落自用物攻-50%=5 层）导出为 buff_battle.json 的 ad/mad，按官网公式进攻防等级分母 `(1+攻↑+防↓)/(1+防↑+攻↓)`，按层数累加；属性码 2-5（直接百分比增减）语义未验证，移出公式（此前误加曾致预估虚高）。
- 大师局敌方完整队伍：PVP PROBE 整树探针发现 enemy_team 只下发首发 1 只，敌方全部 6 只（含种族值与 skill_round_data）在 `init_info.others[0].pets` 下发；pvpMergeOthers 校验归属（others 的 role_uin 为 0 或等于敌方 uin）后并入敌方队，换视角路径同样处理，大师局进场即可见敌方 6 只替补。
- buff 徽章去重保险：解析时同一 buff_id 多条下发合并层数，保证每个 buff 只出一枚徽章；徽章只反映当前出战宠的全量 buffs（每回合重发、换宠清空）。
- 工具脚本：watch_131a.py 重写为全量监听（所有消息记 opcode/方向/名称/长度/账号，战斗消息加 *，输出 pvp_all.log）；PVP ITEMS 与 PVP PROBE 为调查探针，验证完可删。

## 2026-10-22 PVP 先手条件、固定加威力与双系克制

### 先手条件（scripts/gen_pvp_dmg.py + internal/gamedata/dmgcalc.go + internal/pipeline/pvp.go）

- 从 SKILL_CONF/BUFF_CONF 识别「若先于敌方攻击 / 先手攻击 / 先出手」类效果，buff_battle.json 增加 `f` 标记：顺风、破空、风起印记、扇风临时 buff 等。
- 伤害预估新增 `pvpActsFirst`：skill_priority 5=常规，>5 先制、<5 后制；同优先级严格比较双方当前速度。未先手时跳过带 `f` 的 buff，避免把上回合残留的顺风继续计入。
- 特性固有顺风/破空：petbase 的 `pet_feature` 被动技能对应 buff 写入 `ff`，服务器快照尚未下发时也按先手条件静态补入；同 ID/同名版本去重，避免与已下发 buff 叠加两次。
- 技能自身先手加成：扇风「本次技能威力+50%」导出为 `fp`，疾风刺「1连击改为3连击」导出为 `fh`；均只在先手时生效。
- 实测校验：本地对局回放中岚鸟（春天的样子，base 3285，玩家昵称为「圣羽翼王」）速度 220 对绒光优优 304（慢）时顺风不计入，对寂灭骨龙 159（快）时正常计入；真正的圣羽翼王（base 3397，特性 200211）不在岚鸟家族，不带顺风。

### 公式对齐

- 固定加威力改为按 buff 层数累计（羽化加速每层 +10，两层 +20；此前只加一次），徽章也显示累计值。
- 双系守方克制倍率按 rocopvp 模拟器规则合成：双系都克制取 3、都抵抗取 1/4、一增一减取 1，其余按乘积；替换原先「取最大倍率」的近似。
- 有效威力钳位到 0，避免负威力。
- 新增 TestPvpFirstStrike 覆盖顺风先/后手、扇风威力、疾风刺连击、固定威力叠层、优先级判定与双系克制。

### 当前能量显示与能量威力技能

- PVP 双方出战卡与替补行显示当前能量/上限（常规上限 10；异常上限只显示当前值），payload 增加 `hasEnergy`/`maxEnergy`。
- skill_battle.json 增加技能能耗 `ec` 与两类当前能量威力：触底强击 `xp`（使用后能量耗尽 +120）、甜蜜陷阱 `pe`（每有 1 点当前能量 +10）；魔能爆保留原 0~10 能量威力表。
- 敌方能量类：穿膛（敌方能量 ≤2 时 5 倍伤害）、背袭（敌方能量 =0 时 20 倍）、坟场搏击（敌方每 1 能量技能威力 -10%）；目标能量未知时不套用条件。
- 变威力技能：闪击（速度差）、鸣沙陷阱（物防差）按 30 点一档加威力（1–30 +20 … 271+ +140），与基础 60 威力相加；任一属性缺失时按基础威力。地3（速度越慢越高）和侵蚀龙卷（参数带非零偏移）暂未并入。
- 新增 TestPvpEnergySkills 覆盖触底强击低能量增益、甜蜜陷阱随能量增长、穿膛/背袭/坟场搏击、卡片能量字段和羽化加速「威力+20」徽章。
- 新增 TestPvpStatTierSkills 覆盖闪击/鸣沙的属性差档位边界与伤害变化。

### 双防显示、观战换视角与双方伤害

- PVP 卡片新增物防/魔防显示：我方由 `battle_inside_pet_info.battle_attr` 完整下发；敌方在普通对局中 `patk/matk/pdef/mdef` 全部为 0（实测双方六只均为 0），显示为「—」，伤害暂用种族值兜底。
- 观战使用对方 ID/切换到被观战方视角时，对方成为 `player_team`，双防与攻击会完整下发；`mergePvpTeam` 补上 Pdef/Mdef 合并（只在非 0 时覆盖），同一对局换视角后两侧完整面板都保留。
- 双方技能都输出对对方出战宠的公式预估（此前只有我方）；换到对方视角后，对方双防/攻击补齐，两侧都能看到真实防御下的伤害。新增 TestPvpPovSwapDefense。

### 冰钻特性归属与伤害

- `20340060` 冰钻是服务器放在**敌方出战宠身上的层数标记**（记录对方技能总能耗），不是布鲁斯的自身特性；生成器按 `effect_order=4` 的目标排除敌方施加的同名 buff，不再显示为「特性」。
- 布鲁斯自身的特性 buff `20630190`/`28910052` 补入 buff 表并显示为「冰钻」，描述为「敌方携带技能总能耗每有1点，自己攻击时威力+10%」。
- 伤害预估读取敌方 `20340060` 层数，布鲁斯带冰钻特性时按每层 +10% 技能威力计入。新增 TestPvpIceDrillTrait。

### 按已损失生命的威力技能

- `damage_rule 10` 统一接入：彗星（自己每失 5% 生命 -10 威力）、垂死反击（每失 5% +5）、燃尽（敌方每失 5% -5）、血契（每失 10% +15）。
- 使用当前/上限生命按 5% 或 10% 一档向下取整；自己类看攻击方 HP，燃尽看敌方 HP；当前 HP 未同步时退回基础威力。
- 实测回放：古卷执政官 HP 314/410 时彗星预估 790（满血 948），与 240→200 威力比例一致。新增 TestPvpHpStepSkills。

### 迸发（入场后的首次行动）

- `order93` 迸发接入伤害：技能自带 电弧 +40、天旋地转 +30、引雷 +20；被动授予的迸发（如电流刺激 +40）按 buff 的 `bp/be` 计算。
- 预估值只在当前出战宠「入场后尚未行动」时计入迸发；非被动技能首次施法后清除，被动触发不算首次行动。新增 `TestPvpBurst`。
- 连续负荷延长迸发回合、迸发能耗类效果暂未建模。

### 条件加威力（破罐破摔 / 萌化）

- `damage_rule 29` 接入：破罐破摔（自己带减益 +60）、急中生智（自己带减益 +40）、拆礼物（敌方带萌化 +100）、极寒领域（敌方带冻结 +60）、星痕（敌方带印记 +40）。
- buff 表增加 `db`（减益，BUFF_CONF.type=2，含萌化/冻结/中毒/连击等）与 `mk`（印记，type=4）；萌化没有数值乘区时也会在状态区显示徽章。
- 萌化造成的实际属性降低以服务器 `battle_attr` 为准，公式不重复扣；破罐破摔等条件按当前 buff 判定。新增 TestPvpConditionalPower。

### 减速印记与有效速度

- `BUFFBASE order1` 速度码 6 分成两种量纲：`<100` 为固定点数（减速印记 -10/层、速度提升 +10/层），`>=100` 为万分比（速度+30% 等）。
- 新增实际速度计算：面板速度 + 固定点数后乘百分比；先手、闪击速度差、速度徽章都改用实际速度，卡片显示的速度也改为实际值（`spdBase` 保留面板原值）。
- 实测记录里速冻给敌方 2 层减速印记时，实际速度按 -20 参与先手/闪击，不再只看面板速度。新增 TestPvpSpeedBuffs。

### 落雷入场成长与色散混血

- 入场次数改为双方都记录（`entries` 按 pet_id），观战换视角后落雷等「每次入场威力永久+40」不会从基础 35 重新算；POV 对调时计数保留。
- 色散补上「对混血精灵伤害+50%」：目标是非本系血脉（含首领/污染/奇异等）时按最终伤害乘 1.5；新增 TestPvpEntryGrowth / TestPvpMixedBlood。

### 敌方速度范围兜底

- 服务器有时只给敌方 `battle_common_pet_info.speed_min/speed_max`，不下发 `battle_attr[6]` 实际速度；解析这两个字段并随合并保留。
- 卡片实际速度未知时显示 `speed_min~speed_max` 范围（悬浮提示“实际速度未下发”），不再显示 `—`；实际速度存在时仍显示实际值并参与先手/闪击计算。新增 TestPvpSpeedBuffs 覆盖。

### PVP 玩家 ID 一键复制

- PVP 双方玩家 ID 旁新增「复制」按钮，优先使用 Clipboard API；局域网 HTTP 等非安全上下文回退到 `execCommand('copy')`。
- 点击后按钮短暂显示「已复制」，方便观战切视角时复制对方 ID。

## 工程约定

- Windows 构建：`CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui"`（无控制台窗口，双击不卡死），图标资源用 go-winres patch。
- 前端 `npm run build` 产物输出到 `internal/server/web`（go:embed 目录），必须先重建前端再编译 exe。
- 二进制（*.exe/*.dll）、抓包产物、解包大目录（parsed/RocoTools 等）不入库，见 .gitignore。
