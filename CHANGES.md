# 修改记录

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

## 工程约定

- Windows 构建：`CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui"`（无控制台窗口，双击不卡死），图标资源用 go-winres patch。
- 前端 `npm run build` 产物输出到 `internal/server/web`（go:embed 目录），必须先重建前端再编译 exe。
- 二进制（*.exe/*.dll）、抓包产物、解包大目录（parsed/RocoTools 等）不入库，见 .gitignore。
