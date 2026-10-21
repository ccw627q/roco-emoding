// PVP 伤害预估所需静态表(由 scripts/gen_pvp_dmg.py 从解包 Bin 配置导出):
// 技能威力/伤害类型/系别、系别克制倍率、种族值与精灵系别、buff 效果。
// 公式来源 https://rocopvp.tzrain.wiki/battle-use-guide:
//
//	有效威力 = (基础威力 + 固定加威力) x (1 + 本次技能威力%合计)
//	显示威力 = round(有效威力 x 本系1.25 x 克制倍率 x 攻防等级 x 其他威力乘区)
//	预计伤害 = floor(round(攻击 x 显示威力 x 等级系数) / 防御) x 最终乘区
//	等级系数 = (等级 x 45 / 100 + 10) / 41;攻防等级 = (1 + 攻↑ + 防↓) / (1 + 防↑ + 攻↓)
package gamedata

import (
	_ "embed"
	"encoding/json"
	"strconv"
)

// SkillBattle 是技能的伤害相关参数。
type SkillBattle struct {
	Power   int32 `json:"p"`            // 基础威力(dam_para[0])
	DamType int32 `json:"d"`            // 伤害类型:2=物攻 3=魔攻(其余为属性/无直接伤害)
	Elem    int32 `json:"t"`            // 技能系别(skill_dam_type,对应 TYPE_DICTIONARY id)
	Hits    int32 `json:"h,omitempty"`  // 连击段数(EFFECT_CONF order32,缺省=1;乱打=5)
	GMode   int32 `json:"gm,omitempty"` // 威力永久增长:1=每次入场+N 2=每次使用后+N 3=每回合结束+N 4=每用1次其他ge系技能翻倍 5=每击败敌方翻倍 6=每用1次其他ge系技能+N
	GAdd    int32 `json:"ga,omitempty"` // 每次触发的威力增长值(从 desc「威力永久+N」解析)
	GElem   int32 `json:"ge,omitempty"` // 触发系别 id(模式 4/6:其他该系技能使用次数)
	// 能量威力表(魔能爆):索引=当前能量 0..10,值=威力;有表时不再用 Power。
	EnergyPower []int32 `json:"ep,omitempty"`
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
	SpdU   int32  `json:"su,omitempty"`  // 速度提升%(万分比,可为负;仅 PVP 徽章展示用)
	PowPct int32  `json:"pp,omitempty"`  // 本次技能威力%(有效威力层)
	PowAdd int32  `json:"pf,omitempty"`  // 固定加威力(有效威力层)
	// 限定系别的技能威力修正(如放晴「光系技能威力+10%/层」):元素id→万分比/固定值
	ElemPowPct map[int32]int32 `json:"ep,omitempty"`
	ElemPowAdd map[int32]int32 `json:"ea,omitempty"`
	Reduce     int32           `json:"dr,omitempty"` // 受到伤害降低%(最终乘区)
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
		Restraint map[string]map[string]float64 `json:"restraint"`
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
	restraint := make(map[int32]map[int32]float64, len(tdRaw.Restraint))
	for ka, row := range tdRaw.Restraint {
		a, err := strconv.ParseInt(ka, 10, 32)
		if err != nil {
			continue
		}
		m := make(map[int32]float64, len(row))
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
func (db *DB) Restrain(atk, def int32) float64 {
	if r := db.restraint[atk][def]; r != 0 {
		return r
	}
	return 1
}

// TypeName 系别 id 的中文名(草/火/翼…)。
func (db *DB) TypeName(id int32) string { return db.typeNames[id] }

// PetCombatOf 按 base_conf_id(petbase id)查系别与种族值。
func (db *DB) PetCombatOf(base int32) (PetCombat, bool) {
	v, ok := db.petCombat[base]
	return v, ok
}

// BuffEffectOf 按 buff_id(BUFF_CONF id)查该 buff 对伤害公式各乘区的贡献。
func (db *DB) BuffEffectOf(id int32) (BuffEffect, bool) {
	v, ok := db.buffEffects[id]
	return v, ok
}
