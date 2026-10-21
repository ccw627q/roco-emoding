# 修改记录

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
