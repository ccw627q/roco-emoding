// PVP 伤害预估所需静态表(由 scripts/gen_pvp_dmg.py 从解包 Bin 配置导出):
// 技能威力/伤害类型/系别、系别克制倍率、种族值与精灵系别、buff 效果。
// 公式来源 https://rocopvp.tzrain.wiki/battle-use-guide:
//
//	有效威力 = (基础威力 + 固定加威力) x (1 + 本次技能威力%合计)
//	显示威力 = round(有效威力 x 本系1.25 x 克制倍率 x 攻防等级 x 其他威力乘区)
//	预计伤害 = floor(round(攻击 x 显示威力 x 等级系数) / 防御) x 最终乘区
//	等级系数 = (等级 x 45 / 100 + 10) / 41;攻防等级 = (1 + 攻↑ + 防↓) / (1 + 防↑ + 攻↓)
//	先手条件:优先级相同时比速度,顺风/破空/扇风等「若先于敌方攻击」项仅在先手时计入;
//	双系守方的克制倍率按模拟器规则合成(双克制 3、双抵抗 1/4、一增一减 1)。
package gamedata

import (
	_ "embed"
	"encoding/json"
	"strconv"
)

// SkillBattle 是技能的伤害相关参数。
type SkillBattle struct {
	Power    int32 `json:"p"`            // 基础威力(dam_para[0])
	DamType  int32 `json:"d"`            // 伤害类型:2=物攻 3=魔攻(其余为属性/无直接伤害)
	Elem     int32 `json:"t"`            // 技能系别(skill_dam_type,对应 TYPE_DICTIONARY id)
	Hits     int32 `json:"h,omitempty"`  // 连击段数(EFFECT_CONF order32,缺省=1;乱打=5)
	Freeze   int32 `json:"fz,omitempty"` // 每段施加的冻结层数(打喷嚏=1;0=不施加)
	Burn     int32 `json:"bu,omitempty"` // 每段施加的灼烧层数(引燃=10)
	Poison   int32 `json:"po,omitempty"` // 每段施加的中毒层数(毒针=1)
	Parasite int32 `json:"pa,omitempty"` // 每段施加的寄生层数(孢子=3)
	// 敌方每有1层星陨印记连击+1(多维击打 7190260;幻系不引爆印记,只加段数)。
	StarHits bool  `json:"xh,omitempty"`
	GMode    int32 `json:"gm,omitempty"` // 威力永久增长:1=每次入场+N 2=每次使用后+N 3=每回合结束+N 4=每用1次其他ge系技能翻倍 5=每击败敌方翻倍 6=每用1次其他ge系技能+N 7=每用过其他系技能+N 8=每应对成功+N 9=上回合未用攻击技能+N(绵里藏针)
	GAdd     int32 `json:"ga,omitempty"` // 每次触发的威力增长值(从 desc「威力永久+N」解析)
	GElem    int32 `json:"ge,omitempty"` // 触发系别 id(模式 4/6:其他该系技能使用次数)
	// 能量威力表(魔能爆):索引=当前能量 0..10,值=威力;有表时不再用 Power。
	EnergyPower []int32 `json:"ep,omitempty"`
	// 先手条件(skill_priority 5=常规,>5 先制,<5 后制;同优先级比双方当前速度):
	Priority   int32 `json:"pr,omitempty"` // 技能优先级
	FirstPower int32 `json:"fp,omitempty"` // 先手时本次技能威力+N%(扇风)
	FirstHits  int32 `json:"fh,omitempty"` // 先手时连击段数(疾风刺 1→3)
	// 当前能量相关(按出战宠当前能量,见 pvpEstDamage):
	EnergyCost     int32 `json:"ec,omitempty"`  // 技能能耗(energy_cost[0])
	ExhaustPower   int32 `json:"xp,omitempty"`  // 使用后能量耗尽时固定加威力(触底强击+120)
	PerEnergyPower int32 `json:"pe,omitempty"`  // 每有1点当前能量固定加威力(甜蜜陷阱+10)
	PerCostPower   int32 `json:"pcp,omitempty"` // 本技能每 -1 能耗固定加威力(涌泉+10)
	// 敌方能量相关:
	EnemyEnergyCmp int32 `json:"ecmp,omitempty"` // 1=<= 2==
	EnemyEnergyVal int32 `json:"eev,omitempty"`  // 条件阈值
	CondDamagePct  int32 `json:"cdm,omitempty"`  // 条件最终伤害倍率(百分比,500=5倍)
	EnemyEnergyPow int32 `json:"epp,omitempty"`  // 敌方每1点能量的技能威力%(万分比,-1000=-10%)
	// 变威力(闪击/鸣沙陷阱):按属性差每 30 点一档加威力。
	StatTierStat  int32   `json:"st,omitempty"` // 4=物防 6=速度
	StatTierPower []int32 `json:"tb,omitempty"` // 差值 1-30/31-60/…/271+ 的加威力表
	// 按已损失生命分档增减威力(damage_rule 10):每失去 HpStepPct/10000 生命,威力+HpStepPower。
	// HpTarget:0=自己(彗星/垂死反击/血契) 1=敌方(燃尽)。
	HpStepPct   int32 `json:"hsp,omitempty"`
	HpStepPower int32 `json:"hpw,omitempty"`
	HpTarget    int32 `json:"ht,omitempty"`
	// 迸发(order93):入场后的首次行动加威力(电弧+40/天旋地转+30/引雷+20)。
	BurstPower int32 `json:"bp,omitempty"`
	// 技能自身带迸发(任意形态,含不加威力的 超导 能耗-2/双联脉冲 使用次数+1/雷暴 复制):
	// 首次行动触发即算一次「生效过的迸发」,供雷暴(7110240)全队累计。
	BurstCast bool `json:"bq,omitempty"`
	// 雷暴(7110240)类迸发:获得所有「生效过的」迸发,每触发 1 次本技能威力+N(能耗+1 不建模)。
	BurstCopy int32 `json:"bc,omitempty"`
	// 敌方对位携带光系技能时本次固定加威力(透镜实验 7060260 +50;只看目标那一只的技能)。
	LightCarryPower int32 `json:"lg,omitempty"`
	// 自己生命比例大于 Pct% 时本次固定加威力(筛管奔流 80%+75 / 撒花 80%+50)。
	HpAbovePct   int32 `json:"hga,omitempty"`
	HpAbovePower int32 `json:"hgp,omitempty"`
	// 选择技能(描述含「选择：」):黑加尔「一意孤行」会额外释放1次相同效果,
	// 伤害按完整两次结算;状态类选择技能也计入特性冷却。
	ForkSkill bool `json:"fc,omitempty"`
	// 条件加威力(damage_rule 29):ct 0=自己 1/2=敌方;cb=指定 buff;ck=2 减益 26 印记;cpow=加威力。
	CondTarget int32 `json:"ct,omitempty"`
	CondBuff   int32 `json:"cb,omitempty"`
	CondKind   int32 `json:"ck,omitempty"`
	CondPower  int32 `json:"cpow,omitempty"`
	// 对混血精灵(非本系血脉等)的最终伤害%(色散 +50)。
	MixedPct int32 `json:"mp,omitempty"`
	// 天气条件(雪原狩猎等):天气 id(暴风雪=5,雨天=3/4)+ 本次固定加威力/威力%。
	Weather      int32 `json:"w,omitempty"`
	WeatherPower int32 `json:"wp,omitempty"`
	WeatherPct   int32 `json:"wpp,omitempty"`
	// 蓄力技能:需要蓄力一回合,下回合释放(龙系吹炎/升龙咆哮等)。
	Charge bool `json:"ch,omitempty"`
	// 上回合使用状态技能时本次固定加威力(见招拆招+55)。
	LastStatusPower int32 `json:"lsp,omitempty"`
	// 机械系技能位(BUFFBASE order117):按第 1~4 号位的固定威力/连击/能耗/先手修正。
	// 下标 0 对应 1 号位;空/缺省表示该号位无修正。
	SlotPower []int32 `json:"sp,omitempty"`
	SlotCost  []int32 `json:"sc,omitempty"`
	SlotHits  []int32 `json:"sh,omitempty"`
	SlotPrio  []int32 `json:"sq,omitempty"`
	// 传动:回合开始时按层结算,带有传动 X 的技能与后面技能交换 X 层(可叠加)。
	Transmit int32 `json:"tr,omitempty"`
	// 位置固定(主轴/锁芯):此技能位置不会改变,传动结算时保持原号位。
	FixedPos bool `json:"fx,omitempty"`
	// 二选一:号位威力加成或额外传动(轮班);伤害预估按威力加成,额外传动另选则更低。
	Choice bool `json:"chc,omitempty"`
	// 齿轮扭矩等(BUFFBASE order106):每回合技能位发生变化时,本技能永久 +N 威力。
	PosChangePower int32 `json:"gp,omitempty"`
	// 两侧技能威力(damage_rule 24):AdjMode 1=两侧威力和 2=两侧威力差,
	// AdjDiv 为除数(钢钻 3,六自由度 4),AdjPct 是数据里的百分比写法(33/25)。
	AdjMode int32 `json:"adm,omitempty"`
	AdjDiv  int32 `json:"adv,omitempty"`
	AdjPct  int32 `json:"adp,omitempty"`
	// 相邻技能被动(减压阀 两侧+10威力 / 轴承支撑 两侧-1能耗)。
	NearPower int32 `json:"np,omitempty"`
	NearCost  int32 `json:"nc,omitempty"`
	// 本技能被动永久修正(减压阀 自身+20威力 / 轴承支撑 自身-1能耗)。
	OwnPower int32 `json:"op,omitempty"`
	OwnCost  int32 `json:"oc,omitempty"`
}

// PetCombat 是物种的战斗静态信息(系别与六维种族值)。
type PetCombat struct {
	Types []int32 `json:"u"` // 系别列表(可双系)
	Hp    int32   `json:"hp"`
	Pa    int32   `json:"pa"`
	Sa    int32   `json:"sa"`
	Pd    int32   `json:"pd"` // 物防种族值
	Sd    int32   `json:"sd"` // 魔防种族值
	Sp    int32   `json:"sp"`
	// 能量上限(PETBASE_CONF.max_energy,常规 10);PVP 卡片显示「当前/上限」用。
	MaxEnergy int32 `json:"em,omitempty"`
	// 特性固有的先手 buff(顺风/破空等,由 pet_feature 被动技能下发):服务器快照里
	// 尚未出现时,伤害预估仍按先手条件静态补入。
	FeatureFirst []int32 `json:"ff,omitempty"`
	// 特性每次入场下发的自身属性 buff(如音速犬专注力 +10%×10),元素为 [buffID, 层数]:
	// 服务器快照未带时,入场当回合的伤害预估按此静态补入。
	FeatureEntry [][2]int32 `json:"fe,omitempty"`
	// 特性技能中文名(PETBASE_CONF.pet_feature -> SKILL_CONF.name):同名 buff 视为自身特性,
	// 避免「悼亡」这类 buff_id 同时被敌方效果引用时被误判成普通力增/魔增。
	FeatureName string `json:"fn,omitempty"`
}

// BuffEffect 是一条 buff(BUFF_CONF id,战场战斗消息下发的 buff_id 同此)对伤害
// 公式各乘区的贡献。百分数值均为万分比(1000=10%),可为负。
type BuffEffect struct {
	Name   string `json:"n,omitempty"`   // buff 中文名(BUFF_CONF.name,PVP 界面徽章用)
	Desc   string `json:"d,omitempty"`   // buff 描述(悬浮提示用)
	Trait  bool   `json:"t,omitempty"`   // 特性/被动技能 buff(单独展示,不拆成力增/魔增)
	AtkU   int32  `json:"a,omitempty"`   // 攻击方物攻提升%(万分比,可为负)
	MatkU  int32  `json:"m,omitempty"`   // 攻击方魔攻提升%
	AtkD   int32  `json:"ad,omitempty"`  // 攻击方物攻降低%(万分比,攻防等级分母;跌落自用)
	MatkD  int32  `json:"mad,omitempty"` // 攻击方魔攻降低%(万分比,攻防等级分母)
	PdefU  int32  `json:"pu,omitempty"`  // 防守方物防提升%(攻防等级分母)
	MdefU  int32  `json:"mu,omitempty"`  // 防守方魔防提升%
	PdefD  int32  `json:"pd,omitempty"`  // 防守方物防降低%(攻防等级分子)
	MdefD  int32  `json:"md,omitempty"`  // 防守方魔防降低%
	SpdU   int32  `json:"su,omitempty"`  // 速度提升%(万分比,可为负;仅速度判定/徽章用)
	SpdAdd int32  `json:"sf,omitempty"`  // 速度固定点数(减速印记 -10/层等;仅速度判定/徽章用)
	PowPct int32  `json:"pp,omitempty"`  // 本次技能威力%(有效威力层)
	PowAdd int32  `json:"pf,omitempty"`  // 固定加威力(有效威力层)
	// 指定技能固定加威力(BUFFBASE order64 mode7/type1,如超级糖果的隐藏 +60):技能id→固定威力。
	SkillPowAdd map[int32]int32 `json:"spw,omitempty"`
	// 限定系别的技能威力修正(如放晴「光系技能威力+10%/层」):元素id→万分比/固定值
	ElemPowPct map[int32]int32 `json:"ep,omitempty"`
	ElemPowAdd map[int32]int32 `json:"ea,omitempty"`
	// 迸发(order93,被动授予):入场后的首次行动加威力;be=限定系别(0=全部)。
	BurstPower int32 `json:"bp,omitempty"`
	BurstElem  int32 `json:"be,omitempty"`
	// 该 buff 让攻击技能获得迸发(任意形态,含不加威力的 生物电 能耗-2 等);
	// 首次行动触发时算一次「生效过的迸发」(雷暴累计用)。
	BurstOn bool `json:"bq,omitempty"`
	// 状态分类(BUFF_CONF.type):1=增益 2=减益(萌化/冻结/中毒等) 4=印记/标记。
	// 变形活画按敌方增益层数加威力/速度,Gain 由生成器写入。
	Gain   bool  `json:"g,omitempty"`
	Debuff bool  `json:"db,omitempty"`
	Mark   bool  `json:"mk,omitempty"`
	Reduce int32 `json:"dr,omitempty"` // 受到伤害降低%(最终乘区)
	// 仅先手时生效(顺风/破空/扇风类「若先于敌方攻击」):同优先级需攻击方速度更高。
	First bool `json:"f,omitempty"`
	// 天气条件(冰雪魂魄「暴风雪时冰系威力+100%」等):0=无天气条件;
	// 3/4 都表示雨天,其余按 WEATHER_CONF id 精确匹配。
	Weather int32 `json:"w,omitempty"`
	// 蓄力状态(20880010/20880020):龙系蓄力中,仅用于展示/提示。
	Charge bool `json:"ch,omitempty"`
	// 连击段数修正(BUFFBASE order45,攻击方身上生效):
	ComboAdd int32 `json:"ca,omitempty"` // 连击数+每层(连击/落井下石/超导为负)
	ComboPct int32 `json:"cp,omitempty"` // 连击数+百分比(暴风眼+100、无差别过滤-50)
	ComboFix int32 `json:"cf,omitempty"` // 连击数固定为 N(过滤类)
}

//go:embed data/skill_battle.json
var skillBattleJSON []byte

//go:embed data/type_data.json
var typeDataJSON []byte

//go:embed data/petbase_battle.json
var petbaseBattleJSON []byte

//go:embed data/buff_battle.json
var buffBattleJSON []byte

//go:embed data/skill_desc.json
var skillDescJSON []byte

//go:embed data/item_names.json
var itemNamesJSON []byte

// loadDmgCalc 解析三张伤害预估表进 DB。
func (db *DB) loadDmgCalc() error {
	var sbRaw map[string]SkillBattle
	if err := json.Unmarshal(skillBattleJSON, &sbRaw); err != nil {
		return err
	}
	sb := make(map[int32]SkillBattle, len(sbRaw))
	for k, v := range sbRaw {
		if id, err := strconv.ParseInt(k, 10, 32); err == nil {
			sb[int32(id)] = v
		}
	}
	var tdRaw struct {
		Names     map[string]string             `json:"names"`
		Restraint map[string]map[string]float32 `json:"restraint"`
	}
	if err := json.Unmarshal(typeDataJSON, &tdRaw); err != nil {
		return err
	}
	typeNames := make(map[int32]string, len(tdRaw.Names))
	for k, v := range tdRaw.Names {
		if id, err := strconv.ParseInt(k, 10, 32); err == nil {
			typeNames[int32(id)] = v
		}
	}
	restraint := make(map[int32]map[int32]float32, len(tdRaw.Restraint))
	for ka, row := range tdRaw.Restraint {
		a, err := strconv.ParseInt(ka, 10, 32)
		if err != nil {
			continue
		}
		m := make(map[int32]float32, len(row))
		for kd, v := range row {
			if d, err := strconv.ParseInt(kd, 10, 32); err == nil {
				m[int32(d)] = v
			}
		}
		restraint[int32(a)] = m
	}
	var pbRaw map[string]PetCombat
	if err := json.Unmarshal(petbaseBattleJSON, &pbRaw); err != nil {
		return err
	}
	pbc := make(map[int32]PetCombat, len(pbRaw))
	for k, v := range pbRaw {
		if id, err := strconv.ParseInt(k, 10, 32); err == nil {
			pbc[int32(id)] = v
		}
	}
	db.skillBattle = sb
	db.typeNames = typeNames
	db.restraint = restraint
	db.petCombat = pbc
	db.petFeatureNames = make(map[string]bool)
	for _, pc := range pbc {
		if pc.FeatureName != "" {
			db.petFeatureNames[pc.FeatureName] = true
		}
	}

	var beRaw map[string]BuffEffect
	if err := json.Unmarshal(buffBattleJSON, &beRaw); err != nil {
		return err
	}
	be := make(map[int32]BuffEffect, len(beRaw))
	for k, v := range beRaw {
		if id, err := strconv.ParseInt(k, 10, 32); err == nil {
			be[int32(id)] = v
		}
	}
	db.buffEffects = be

	var sdRaw map[string]string
	if err := json.Unmarshal(skillDescJSON, &sdRaw); err != nil {
		return err
	}
	sd := make(map[int32]string, len(sdRaw))
	for k, v := range sdRaw {
		if id, err := strconv.ParseInt(k, 10, 32); err == nil {
			sd[int32(id)] = v
		}
	}
	db.skillDesc = sd

	var inRaw map[string]string
	if err := json.Unmarshal(itemNamesJSON, &inRaw); err != nil {
		return err
	}
	in := make(map[int32]string, len(inRaw))
	for k, v := range inRaw {
		if id, err := strconv.ParseInt(k, 10, 32); err == nil {
			in[int32(id)] = v
		}
	}
	db.itemNames = in
	return nil
}

// ItemName 查道具中文名(BAG_ITEM_CONF/BATTLE_ITEM_CONF,PVP 携带道具展示用),未收录返回 ""。
func (db *DB) ItemName(id int32) string { return db.itemNames[id] }

// SkillDesc 查技能描述文案(SKILL_CONF.desc,PVP 悬浮提示用),未收录返回 ""。
func (db *DB) SkillDesc(id int32) string { return db.skillDesc[id] }

// SkillBattleOf 查技能伤害参数(SKILL_CONF id,即技能 id 本体)。
func (db *DB) SkillBattleOf(id int32) (SkillBattle, bool) {
	v, ok := db.skillBattle[id]
	return v, ok
}

// Restrain 攻击系别 atk 打防御系别 def 的倍率(2/1/0.5;表外按 1)。
func (db *DB) Restrain(atk, def int32) float32 {
	if r := db.restraint[atk][def]; r != 0 {
		return r
	}
	return 1
}

// RestrainMulti 攻击系别 atk 打多系防守方的合成倍率,规则与 rocopvp 模拟器一致:
// 单系取原倍率;双系中一增一减取 1;双系都克制取 3(不是 4);双系都抵抗取 1/4;
// 其余按乘积(如 2x1=2)。无有效系别按 1。
func (db *DB) RestrainMulti(atk int32, defs []int32) float32 {
	vals := make([]float32, 0, len(defs))
	for _, d := range defs {
		if d <= 0 {
			continue
		}
		vals = append(vals, db.Restrain(atk, d))
	}
	if len(vals) == 0 {
		return 1
	}
	if len(vals) == 1 {
		return vals[0]
	}
	hasUp, hasDown, allUp, allDown := false, false, true, true
	var prod float32 = 1.0
	for _, v := range vals {
		switch {
		case v > 1:
			hasUp = true
			allDown = false
		case v < 1:
			hasDown = true
			allUp = false
		default:
			allUp, allDown = false, false
		}
		prod *= v
	}
	switch {
	case hasUp && hasDown:
		return 1
	case allUp:
		return 3
	case allDown:
		return 0.25
	default:
		return prod
	}
}

// TypeName 系别 id 的中文名(草/火/翼…)。
func (db *DB) TypeName(id int32) string { return db.typeNames[id] }

// PetCombatOf 按 base_conf_id(petbase id)查系别与种族值。
func (db *DB) PetCombatOf(base int32) (PetCombat, bool) {
	v, ok := db.petCombat[base]
	return v, ok
}

// IsPetFeatureName 判断 name 是否为某个物种的 pet_feature(特性)名称。
func (db *DB) IsPetFeatureName(name string) bool {
	return name != "" && db.petFeatureNames[name]
}

// BuffEffectOf 按 buff_id(BUFF_CONF id)查该 buff 对伤害公式各乘区的贡献。
func (db *DB) BuffEffectOf(id int32) (BuffEffect, bool) {
	v, ok := db.buffEffects[id]
	return v, ok
}
