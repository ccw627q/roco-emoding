package pipeline

// PVP 对战的实时识别与双方精灵数据展示。
// 数据源(描述符树经 cmd/descdump 核对):
//   - 0x1316 ENTER  : init_info.player_team / enemy_team(BattleRoleInfo)各含
//                    base(role_uin/name/side)与 pets(BattlePetInfo)列表。
//   - 0x131a ROUND  : 回合开始/选人/选招;perform_cmd.perform_info.data_update.pet(单数)
//                    下发宠物增量(battle_inside_pet_info 带 buffs/skill_round_data/
//                    battle_attr,battle_common_pet_info 带名字/等级/血统),uin 标识归属玩家。
//                    参战方据此补敌方技能(跨回合并集累积);观战方(无 0x1316 ENTER)
//                    据此直接建敌方队伍。
//   - 0x1324 PERFORM: sync_data.pet_sync_info(BattlePetSyncInfo)按 pet_id 同步血量
//                    (hp_change/hp_result);perform_cmd.perform_info.battle_skill_cast
//                    记录施法(caster_id=pet_id + skill_id),仅用于标记当前出战宠。
//   - 0x132c FINISH : 战斗结束。
// 敌我判据:enemy_team.base.role_uin>0 且不等于己方 role_uin(PVE 野生/陨星的敌方
// 是怪物/NPC,role_uin=0);陨星战由 detectEnemyBattleIn 排除,交 meteor 管线处理。
// pets 子树里 battle_inside_pet_info 提供 pet_id 与出战位 pos(>=0 出战、-1 替补)、
// 四维 battle_attr(下标 1 生命/2 物攻/3 魔攻/6 速度)、当前 4 技能 skill_round_data
// (type==1);battle_common_pet_info(PetData)提供 gid/name/level/mutation_type/blood_id,
// 两者按同株聚合。展示时每侧输出当前出战宠 + 其余精灵(含各自技能)。

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/pet"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// pvpPet 是战场上一只精灵的快照(pet_id 用于与血量/技能同步关联)。
// Pos/Hp/Patk/Matk/Spd/Skills 来自 battle_inside_pet_info,须 protoreflect 直读
// (collectLeaves 展平会丢 repeated 下标,且 pos 与 skill_round_data.pos 同名易混)。
type pvpPet struct {
	PetID         int32
	Gid           int32
	Name          string
	Base          int32
	Mut           int32
	Blood         int32
	Lv            int32
	Nature        int32           // battle_common_pet_info.nature 性格 id(对手上场即下发,板凳位为占位 0)
	Pos           int32           // 出战站位:>=0 出战位,-1 替补席
	HasPos        bool            // 是否已收到 pos 字段
	Hp            int32           // battle_attr[1] 生命上限
	Patk          int32           // battle_attr[2] 物攻
	Matk          int32           // battle_attr[3] 魔攻
	Pdef          int32           // battle_attr[4] 物防(伤害预估用)
	Mdef          int32           // battle_attr[5] 魔防(伤害预估用)
	PdefAttr      int32           // attribute_info.defense.base_value+effort_add(敌方隐藏面板时的实际双防)
	MdefAttr      int32           // attribute_info.special_defense.base_value+effort_add
	Spd           int32           // battle_attr[6] 速度
	SpdMin        int32           // battle_common_pet_info.speed_min(实际速度未下发时的可能范围)
	SpdMax        int32           // battle_common_pet_info.speed_max
	Energy        int32           // 当前能量(battle_common_pet_info.energy)
	HasEnergy     bool            // 是否收到 energy 字段
	Skills        []int32         // 当前 4 个主技能 id(skill_round_data type==1,pos 1~4)
	SkillsFull    bool            // Skills 是否来自完整 4 技能快照(借用/隐藏条款换技能时整体替换)
	SkillPosFresh bool            // 本回合是否收到服务器新的技能位(skill_round_data.pos);false=该侧转观战后断流
	PosStale      bool            // 技能位是否为断流后本地模拟值(前端可标“模拟”)
	ExtraSkills   []int32         // 夺目等额外技能(pos 5~7,最多3个;不参与号位/传动/相邻机制)
	SkillDamage   map[int32]int32 // 技能 id → 服务器 damage_param(伤害预览,非实际扣血)
	// 技能动态元数据(skill_round_data):当前实际能耗、服务器累计使用次数、
	// 最近一次应对结果(1成功/-1失败/0无),以及本地观测到的应对成功次数。
	SkillCost       map[int32]int32
	SkillCastCnt    map[int32]int32
	SkillRestraint  map[int32]int32
	SkillResponses  map[int32]int32
	SkillPos        map[int32]int32 // 技能 id → 当前技能位(1~4,skill_round_data.pos;机械系槽位/传动用)
	SkillCopiedFrom map[int32]int32 // 复制技能 id → 源技能 id(取念/复写/借用,PVP 技能栏展示用)
	Buffs           []pvpBuff       // 当前身上 buff(battle_inside_pet_info.buffs,伤害预估用)
}

// pvpBuff 是一层战场 buff:buff_id 即 BUFF_CONF id,stack 为层数。
type pvpBuff struct {
	ID    int32
	Stack int32
}

// pvpInt32 按字段实际类型读取数值为 int32:无符号(uint32/uint64/fixed*)与枚举走
// .UInt()/.Enum(),有符号走 .Int()——对 uint32 字段调 .Int() 会 panic(type mismatch)。
func pvpInt32(pm protoreflect.Message, name string) (int32, bool) {
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || !pm.Has(fd) {
		return 0, false
	}
	return pvpInt32Value(pm, name)
}

// pvpInt32Value 读字段值,不要求 proto3 标量有 presence:显式下发的 0
// (如技能能耗被减到 0)与「字段不存在」等价,但调用方需要拿到 0。
func pvpInt32Value(pm protoreflect.Message, name string) (int32, bool) {
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil {
		return 0, false
	}
	v := pm.Get(fd)
	switch fd.Kind() {
	case protoreflect.Uint32Kind, protoreflect.Uint64Kind,
		protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
		return int32(v.Uint()), true
	case protoreflect.EnumKind:
		return int32(v.Enum()), true
	default:
		return int32(v.Int()), true
	}
}

// pvpInt32Any 同 pvpInt32,但字段在运行时若被描述符标成 repeated,取第一个元素。
// BattleSkillCast 的 caster_id/target_id 等在不同描述符版本里出现过 repeated,
// 直接 pvpInt32 会对 List 调用 Uint() 而 panic。
func pvpInt32Any(pm protoreflect.Message, name string) (int32, bool) {
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || !pm.Has(fd) {
		return 0, false
	}
	if fd.IsList() {
		l := pm.Get(fd).List()
		if l.Len() == 0 {
			return 0, false
		}
		v := l.Get(0)
		switch fd.Kind() {
		case protoreflect.Uint32Kind, protoreflect.Uint64Kind,
			protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
			return int32(v.Uint()), true
		case protoreflect.EnumKind:
			return int32(v.Enum()), true
		default:
			return int32(v.Int()), true
		}
	}
	return pvpInt32(pm, name)
}

// pvpAttrActual 读取 attribute_info 的某一项实际面板:base_value + effort_add。
// 对防御类属性,该值等于 battle_attr 的面板值(已验证);攻击/速度受性格影响,只用于双防。
func pvpAttrActual(ai protoreflect.Message, name string) int32 {
	fd := ai.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || !ai.Has(fd) {
		return 0
	}
	m := ai.Get(fd).Message()
	base, ok := pvpInt32(m, "base_value")
	if !ok {
		return 0
	}
	effort, _ := pvpInt32(m, "effort_add")
	return base + effort
}

// pvpTeam 是一侧玩家及其上阵精灵。
type pvpTeam struct {
	Uin   int32
	Name  string
	Pets  []pvpPet
	Items []pvpItem // 玩家携带的战斗道具(BattleRoleInfo.items,进化之力/光合治愈/愿力强化等)
}

// pvpBattleItem 是 PVP 战斗道具白名单(BAG_ITEM_CONF id):光合治愈/愿力强化/进化之力。
// items 字段混发背包普通道具(100xxx)与捕捉球(105xxx),但每侧只能携带一件战斗道具,
// 实测只有携带的那一件会出现在 items 里,白名单过滤即可。
var pvpBattleItem = map[int32]bool{104001: true, 104002: true, 104007: true}

// pvpItem 是玩家携带的一条战斗道具(BattleItemInfo)。
type pvpItem struct {
	ConfID int32 // item_conf_id(BAG_ITEM_CONF id,查中文名用)
	Num    int32 // num 持有数量
	Eq     bool  // is_equipped 是否已装备(战斗中可用)
}

// pvpState 是单条连接的 PVP 观测态(换对局即重置,换视角只对调两侧面板)。
type pvpState struct {
	inBattle   bool
	spectating bool  // 观战模式:中途进观战收不到 0x1316 ENTER,靠回合末 data_update 建敌方队
	battleID   int32 // 当前对局标识(0x1316 init_info.battle_id / 0x131a state_info.battle_id)
	round      int32
	weather    int32 // 0x1316 weather_id(1=默认晴天不显示;3小雨/4大雨/5暴雪/6沙暴/14雷鸣…)
	mode       int32 // battle_mode 原值(日志与前端透传,判据未依赖)
	me         pvpTeam
	foe        pvpTeam
	meActive   int32                     // 我方当前出战宠 pet_id
	foeActive  int32                     // 敌方当前出战宠 pet_id
	hp         map[int32]int32           // pet_id → 最新血量(pet_sync_info.hp_result)
	entries    map[int32]int32           // 双方 pet_id → 入场次数(落雷等威力增长类技能预估)
	entryRound map[int32]int32           // 双方 pet_id → 最近一次入场所属回合(专注力等「入场首回合」特性)
	casts      map[int32]map[int32]int32 // 双方 pet_id → skill_id → 已使用次数(威力增长类技能预估)
	elemCasts  map[int32]map[int32]int32 // 双方 pet_id → 系别id → 该系技能已使用次数(其他系触发类)
	// 大雪球(小雪人/雪怪):pet_id → 本轮已用过的不同冰系技能;第 2 个不同冰系技能触发 4 层冻结后清空。
	snowmanIce map[int32]map[int32]bool
	// 大雪球累计触发次数(用于界面显示特性已发动多少次)。
	snowmanTrig map[int32]int32
	// 机械系传动:skill_round_data.pos 变化即位置变化(齿轮扭矩每回合 +15 威力),
	// posSnap 保存上一回合的技能位快照,posRound 防止同一回合重复计数。
	posSnap  map[int32]map[int32]int32
	posRound map[int32]int32
	// skillPosChanges 按“技能自身”累计号位变化:齿轮扭矩只在自己的号位变化时 +15,
	// 其他技能传动导致整排换位但齿轮扭矩没动时不计。
	skillPosChanges map[int32]map[int32]int32
	// 迸发(order93):入场后的首次行动有效;active 变化标记,非被动技能施法后清除。
	burstPending map[int32]bool
	// pet_id → 本场已触发过的迸发次数;雷暴(7110240)按该宠所在全队累计次数加威力。
	burstUses map[int32]int32
	// 冥古龙「恶龙的奢望」(200327):pet_id → 伪等级(入场=真实+39,回合末-10,击杀+20)。
	// 服务器每回合下发按伪等级重算的六维,但 level 字段恒为真实等级,伪等级只能本地推。
	evilLv map[int32]int32
	// pet_id → skill_id → 上回合未使用攻击技能时该技能已累计的永久加威力次数(绵里藏针)。
	noAtkGrow map[int32]map[int32]int32
	// pet_id → 最近一次触发「一意孤行」额外释放的回合(黑加尔:使用选择技能后
	// 额外释放1次相同效果,触发后隔 1 回合才能再次触发)。
	choiceRepeatRound map[int32]int32
	lastSkill         map[int32]int32 // 双方 pet_id → 最近一次非被动施法技能(蓄力展示用)
	lastSkillRound    map[int32]int32 // 双方 pet_id → 最近一次施法所属回合(上回合状态技能条件)
	lastFoeAct        int32           // 上一次敌方出战宠:变化即视为新入场一次
	kills             int32           // 我方击败敌方宠次数(翻倍类预估)
	lastFoeDn         bool            // 上一拍敌方出战宠阵亡态:变为 true 即记一次击败
	lastMeAct         int32           // 上一次我方出战宠:变化即视为新入场一次
	meDown            bool            // 我方出战宠已阵亡,等待换新宠(死亡换宠常不发 change_pet,用于归队未知宠)
	foeDown           bool            // 敌方同上
}

// reset 清空观测态并按对局标识重置(battleID=0 表示对局未知或已退出)。
func (st *pvpState) reset(battleID int32) {
	st.inBattle, st.spectating = false, false
	st.battleID = battleID
	st.round, st.weather, st.mode = 0, 0, 0
	st.me, st.foe = pvpTeam{}, pvpTeam{}
	st.meActive, st.foeActive = 0, 0
	st.hp = map[int32]int32{}
	st.entries = map[int32]int32{}
	st.entryRound = map[int32]int32{}
	st.casts = map[int32]map[int32]int32{}
	st.elemCasts = map[int32]map[int32]int32{}
	st.snowmanIce = map[int32]map[int32]bool{}
	st.snowmanTrig = map[int32]int32{}
	st.posSnap = map[int32]map[int32]int32{}
	st.posRound = map[int32]int32{}
	st.skillPosChanges = map[int32]map[int32]int32{}
	st.burstPending = map[int32]bool{}
	st.burstUses = map[int32]int32{}
	st.evilLv = map[int32]int32{}
	st.noAtkGrow = map[int32]map[int32]int32{}
	st.choiceRepeatRound = map[int32]int32{}
	st.lastSkill = map[int32]int32{}
	st.lastSkillRound = map[int32]int32{}
	st.kills, st.lastFoeDn, st.lastMeAct, st.lastFoeAct = 0, false, 0, 0
	st.meDown, st.foeDown = false, false
}

// pvpIsRain 雨天(小雨/大雨):0x1316 weather_id 3/4。
func pvpIsRain(id int32) bool { return id == 3 || id == 4 }

// pvpWeatherMatch 天气条件匹配:3/4 视为同一种雨天;未知(0)时不排除,避免缺数据漏算。
func pvpWeatherMatch(cond, cur int32) bool {
	if cond == 0 || cur == 0 {
		return true
	}
	if (cond == 3 || cond == 4) && (cur == 3 || cur == 4) {
		return true
	}
	return cond == cur
}

func pvpWeatherOf(st *pvpState) int32 {
	if st == nil {
		return 0
	}
	return st.weather
}

// pvpEffectiveElem 返回技能实际结算系别。天光(7060220)的系别跟随当前天气:
// 雨天=水、暴风雪/小雪=冰、沙暴=地、雷鸣=电;晴天/无天气沿用本身的光系。
func pvpEffectiveElem(st *pvpState, id, base int32) int32 {
	if id != 7060220 {
		return base
	}
	switch pvpWeatherOf(st) {
	case 3, 4:
		return 5
	case 5, 9:
		return 9
	case 6:
		return 8
	case 14:
		return 11
	}
	return 6
}

// 冻结:每层为最大生命 5% 的斩杀线,冰系精灵免疫;不是每层直接扣血。
var pvpFreezeBuffIDs = map[int32]bool{20580010: true, 28910337: true}

func pvpFreezeStacks(buffs []pvpBuff) int32 {
	var n int32
	for _, b := range buffs {
		if !pvpFreezeBuffIDs[b.ID] {
			continue
		}
		s := b.Stack
		if s < 1 {
			s = 1
		}
		n += s
	}
	return n
}

// 星陨印记(20940010/20940011):受到非幻系技能攻击时引爆,按层数结算额外幻系伤害。
var pvpStarBuffIDs = map[int32]bool{20940010: true, 20940011: true}

// 条件特性:服务器有时会下发标记 buff 而不是最终属性 buff;以下 ID 用于识别特性本身。
var pvpCarnivalTraitBuffIDs = map[int32]bool{
	21450010: true, 20111570: true, 28910198: true, 28910199: true,
}
var pvpChordTraitBuffIDs = map[int32]bool{21580030: true, 28910235: true}
var pvpEyeTraitBuffIDs = map[int32]bool{20401120: true}

// 月牙雪糕(月牙雪熊特性):使用攻击技能时,敌方每有 1 层冻结,攻击前叠 1 层星陨印记。
var pvpCakeTraitBuffIDs = map[int32]bool{20231130: true, 20011577: true}

// 恶龙的奢望(冥古龙特性 200327):入场伪等级=真实+39,回合末-10(一直扣),
// 7100370 击杀+20;伪等级<80 时受到伤害+40%。20010823 是服务器挂在冥古龙身上的特性标记。
const (
	pvpEvilDragonBuffID = 20010823
	pvpEvilDragonKillSkill = 7100370
)

// 变形活画:行动时敌方每有 1 层增益,本次技能威力 +10%、速度 +5。
// 20401010/20401020 是服务器挂在对方身上的标记,不能用来判定本宠是否拥有该特性。
var pvpMimicTraitBuffIDs = map[int32]bool{20630080: true, 28910166: true}

// 血型吸引:敌方每携带 1 种系别的技能,自己攻击时威力 +10。
var pvpBloodTraitBuffIDs = map[int32]bool{20890050: true}

// 状态附加特性:技能命中时按系别/能耗额外给目标上灼烧、中毒、寄生或冻结。
// 20401010/20401020 这类敌方标记不能用来判定归属,统一用 pvpOwnTrait 按 pet_feature 判断。
var (
	pvpSoulBurnTraitBuffIDs = map[int32]bool{
		20230840: true, 20230850: true, 28910083: true, 28910084: true,
	}
	pvpCornTraitBuffIDs = map[int32]bool{
		20350890: true, 20350900: true, 28910209: true, 28910210: true,
	}
	pvpBioAlkaliTraitBuffIDs     = map[int32]bool{20350270: true, 28910001: true}
	pvpHighBioAlkaliTraitBuffIDs = map[int32]bool{20350460: true, 28910243: true}
	pvpPoisonGlandTraitBuffIDs   = map[int32]bool{20530050: true, 28910067: true}
	pvpPoisonPowderTraitIDs      = map[int32]bool{20350060: true}
	pvpPoisonClawTraitIDs        = map[int32]bool{20350070: true}
	pvpDiffusionErosionTraitIDs  = map[int32]bool{20230410: true, 28910015: true}
	pvpDissolveTraitBuffIDs      = map[int32]bool{1064001: true, 1880008: true}
	pvpDissolveCorrodeTraitIDs   = map[int32]bool{1064011: true, 1880060: true}
	pvpGreedyTraitBuffIDs        = map[int32]bool{20770090: true, 20770100: true}
	// 煤渣草:在场时所有灼烧的衰减变为增长(燃薪虫)。
	pvpCinderTraitBuffIDs = map[int32]bool{20230800: true, 21110010: true, 28910127: true}
)

func (p *Pipeline) pvpTraitActive(u *pvpPet, name string, buffIDs map[int32]bool) bool {
	if u == nil {
		return false
	}
	if pc, ok := p.db.PetCombatOf(u.Base); ok && pc.FeatureName == name {
		return true
	}
	for _, b := range u.Buffs {
		if buffIDs[b.ID] {
			return true
		}
	}
	return false
}

// pvpOwnTrait 只按物种自身的 pet_feature 判定特性归属;物种数据缺失时才退回 buff 标记。
// 服务器会把对手特性的标记 buff 挂到本侧精灵(如沉铁兽「变形活画」),不能仅凭敌方标记
// 就把特性算到自己头上。
func (p *Pipeline) pvpOwnTrait(u *pvpPet, name string, buffIDs map[int32]bool) bool {
	if u == nil {
		return false
	}
	if pc, ok := p.db.PetCombatOf(u.Base); ok && pc.FeatureName != "" {
		return pc.FeatureName == name
	}
	for _, b := range u.Buffs {
		if buffIDs[b.ID] {
			return true
		}
	}
	return false
}

// pvpGainStacks 统计「增益」层数:BUFF_CONF.type=1(增加属性/威力/连击、降能耗、吸血、过载等),
// 不含减益、印记、特性。变形活画按这个层数加威力与速度。
func (p *Pipeline) pvpGainStacks(buffs []pvpBuff) int32 {
	var n int32
	for _, b := range buffs {
		e, ok := p.db.BuffEffectOf(b.ID)
		if !ok || !e.Gain {
			continue
		}
		s := b.Stack
		if s < 1 {
			s = 1
		}
		n += s
	}
	return n
}

// pvpBurnGrows 场上是否有煤渣草(燃薪虫):在场时所有灼烧的衰减改为增长。
func (p *Pipeline) pvpBurnGrows(st *pvpState) bool {
	if st == nil {
		return false
	}
	if p.pvpOwnTrait(pvpPetOf(st, st.meActive), "煤渣草", pvpCinderTraitBuffIDs) {
		return true
	}
	return p.pvpOwnTrait(pvpPetOf(st, st.foeActive), "煤渣草", pvpCinderTraitBuffIDs)
}

// pvpTraitElem 判断技能系别是否满足特性条件:基础系别,或「或本系」变体里属于自身系别。
func (p *Pipeline) pvpTraitElem(u *pvpPet, elem, base, ownVariant int32) bool {
	if elem == base {
		return true
	}
	if u == nil || ownVariant == 0 || !pvpHasBuffID(u.Buffs, ownVariant) {
		return false
	}
	pc, ok := p.db.PetCombatOf(u.Base)
	return ok && pvpTypeHas(pc.Types, elem)
}

// pvpStatusApplication 一次技能会给目标附加的负面状态层数,以及其中来自特性的部分。
type pvpStatusApplication struct {
	burn, poison, parasite                int32
	burnTrait, poisonTrait, parasTrait    string
	burnTraitN, poisonTraitN, parasTraitN int32
}

// pvpStatusApplications 汇总技能自身 + 特性附加的灼烧/中毒/寄生层数。
// 冻结仍由 pvpFreezeApply 单独结算(含加个雪球/大雪球)。
func (p *Pipeline) pvpStatusApplications(st *pvpState, u *pvpPet, id int32, tgt *pvpDmgTarget) pvpStatusApplication {
	var out pvpStatusApplication
	sb, ok := p.db.SkillBattleOf(id)
	if !ok || u == nil {
		return out
	}
	hits := sb.Hits
	if hits < 1 {
		hits = 1
	}
	out.burn = sb.Burn * hits
	out.poison = sb.Poison * hits
	out.parasite = sb.Parasite * hits
	elem := pvpEffectiveElem(st, id, sb.Elem)
	addBurn := func(name string, n int32) {
		if n <= 0 {
			return
		}
		out.burn += n
		if out.burnTrait == "" {
			out.burnTrait = name
		}
		out.burnTraitN += n
	}
	addPoison := func(name string, n int32) {
		if n <= 0 {
			return
		}
		out.poison += n
		if out.poisonTrait == "" {
			out.poisonTrait = name
		}
		out.poisonTraitN += n
	}
	addParasite := func(name string, n int32) {
		if n <= 0 {
			return
		}
		out.parasite += n
		if out.parasTrait == "" {
			out.parasTrait = name
		}
		out.parasTraitN += n
	}
	// 灵魂灼伤:冰系技能 +4 灼烧;火系技能 +2 冻结(在 pvpFreezeTrait 里)。
	if p.pvpOwnTrait(u, "灵魂灼伤", pvpSoulBurnTraitBuffIDs) && elem == 9 {
		addBurn("灵魂灼伤", 4)
	}
	// 爆裂玉米:草系 +4 灼烧,火系 +1 寄生。
	if p.pvpOwnTrait(u, "爆裂玉米", pvpCornTraitBuffIDs) {
		if elem == 3 {
			addBurn("爆裂玉米", 4)
		}
		if elem == 4 {
			addParasite("爆裂玉米", 1)
		}
	}
	// 生物碱/高浓生物碱:草系或本系技能 +2/+3 中毒。
	if p.pvpOwnTrait(u, "生物碱", pvpBioAlkaliTraitBuffIDs) &&
		p.pvpTraitElem(u, elem, 3, 28910001) {
		addPoison("生物碱", 2)
	}
	if p.pvpOwnTrait(u, "高浓生物碱", pvpHighBioAlkaliTraitBuffIDs) &&
		p.pvpTraitElem(u, elem, 3, 28910243) {
		addPoison("高浓生物碱", 3)
	}
	// 毒腺:能耗 ≤1 的技能 +4 中毒。
	if p.pvpOwnTrait(u, "毒腺", pvpPoisonGlandTraitBuffIDs) && p.pvpSkillCost(st, u, id) <= 1 {
		addPoison("毒腺", 4)
	}
	// 毒毒粉/毒毒爪会作用于全体敌方,这里按当前出战目标预估。
	if p.pvpOwnTrait(u, "毒毒粉", pvpPoisonPowderTraitIDs) && elem == 3 {
		addPoison("毒毒粉", 1)
	}
	if p.pvpOwnTrait(u, "毒毒爪", pvpPoisonClawTraitIDs) && sb.DamType == 3 {
		addPoison("毒毒爪", 1)
	}
	// 扩散侵蚀:水系或本系技能,按目标当前中毒印记层数 ×2 施加中毒。
	if p.pvpOwnTrait(u, "扩散侵蚀", pvpDiffusionErosionTraitIDs) &&
		p.pvpTraitElem(u, elem, 5, 28910015) && tgt != nil && tgt.mark > 0 {
		addPoison("扩散侵蚀", tgt.mark*2)
	}
	// 溶解扩散/溶解腐蚀:水系技能,按自己携带的毒系技能数量施加中毒。
	if (p.pvpOwnTrait(u, "溶解扩散", pvpDissolveTraitBuffIDs) ||
		p.pvpOwnTrait(u, "溶解腐蚀", pvpDissolveCorrodeTraitIDs)) && elem == 5 {
		n := pvpPoisonSkillCount(p.db, u.Skills)
		if p.pvpOwnTrait(u, "溶解腐蚀", pvpDissolveCorrodeTraitIDs) {
			addPoison("溶解腐蚀", n*2)
		} else {
			addPoison("溶解扩散", n)
		}
	}
	// 贪心算法:1 号位技能 +6 灼烧。
	if p.pvpOwnTrait(u, "贪心算法", pvpGreedyTraitBuffIDs) && pvpSkillPos(u, id) == 1 {
		addBurn("贪心算法", 6)
	}
	return out
}

func pvpPoisonSkillCount(db *gamedata.DB, skills []int32) int32 {
	var n int32
	for _, sid := range skills {
		if sb, ok := db.SkillBattleOf(sid); ok && sb.Elem == 12 {
			n++
		}
	}
	return n
}

// pvpMarkKinds 统计双方场上不同种类的印记(BuffEffect.Mark),用于和弦共振。
func (p *Pipeline) pvpMarkKinds(a, b []pvpBuff) int32 {
	seen := map[string]bool{}
	add := func(list []pvpBuff) {
		for _, x := range list {
			e, ok := p.db.BuffEffectOf(x.ID)
			if !ok || !e.Mark {
				continue
			}
			key := e.Name
			if key == "" {
				key = fmt.Sprintf("#%d", x.ID)
			}
			seen[key] = true
		}
	}
	add(a)
	add(b)
	return int32(len(seen))
}

func pvpStarStacks(buffs []pvpBuff) int32 {
	var n int32
	for _, b := range buffs {
		if pvpStarBuffIDs[b.ID] {
			s := b.Stack
			if s < 1 {
				s = 1
			}
			n += s
		}
	}
	if n > 99 {
		n = 99
	}
	return n
}

// 引电(20011586):累计 2 层后引爆,造成 25% 最大生命的电系伤害;电系精灵免疫。
const pvpShockBuffID int32 = 20011586

func pvpShockStacks(buffs []pvpBuff) int32 {
	for _, b := range buffs {
		if b.ID == pvpShockBuffID {
			if b.Stack < 1 {
				return 1
			}
			if b.Stack > 2 {
				return 2
			}
			return b.Stack
		}
	}
	return 0
}

// 中毒(20070010/28810018):回合结束受到「3% 最大生命 × 层数」的毒系伤害;毒系精灵免疫。
var pvpPoisonBuffIDs = map[int32]bool{20070010: true, 28810018: true}

// 中毒印记(20070011/20070012):印记形态的中毒效果,回合末同样按 3% 生命 × 层数结算;
// 「侵蚀」「每 2 层中毒转 1 层印记」等特性都把它算进中毒效果层数。
var pvpPoisonMarkBuffIDs = map[int32]bool{20070011: true, 20070012: true}

// 侵蚀(20910010/28910128):敌方每有 1 层中毒效果,自身连击数+1。
var pvpErosionTraitBuffIDs = map[int32]bool{20910010: true, 28910128: true}

func pvpPoisonStacks(buffs []pvpBuff) int32 {
	var n int32
	for _, b := range buffs {
		if !pvpPoisonBuffIDs[b.ID] {
			continue
		}
		s := b.Stack
		if s < 1 {
			s = 1
		}
		n += s
	}
	return n
}

func pvpPoisonMarkStacks(buffs []pvpBuff) int32 {
	var n int32
	for _, b := range buffs {
		if !pvpPoisonMarkBuffIDs[b.ID] {
			continue
		}
		s := b.Stack
		if s < 1 {
			s = 1
		}
		n += s
	}
	return n
}

// 灼烧(20070020):回合结束造成 2% 生命 × 层数的火系伤害,并衰减一半层数;火系免疫。
var pvpBurnBuffIDs = map[int32]bool{20070020: true}

// 寄生(20050010):回合结束造成 2% 生命 × 层数伤害,并给敌方回复等量生命;草系免疫。
var pvpParasiteBuffIDs = map[int32]bool{20050010: true}

func pvpBurnStacks(buffs []pvpBuff) int32 {
	var n int32
	for _, b := range buffs {
		if !pvpBurnBuffIDs[b.ID] {
			continue
		}
		s := b.Stack
		if s < 1 {
			s = 1
		}
		n += s
	}
	return n
}

func pvpParasiteStacks(buffs []pvpBuff) int32 {
	var n int32
	for _, b := range buffs {
		if !pvpParasiteBuffIDs[b.ID] {
			continue
		}
		s := b.Stack
		if s < 1 {
			s = 1
		}
		n += s
	}
	return n
}

// pvpBurnNextStacks 灼烧回合末的层数:常规减半;煤渣草在场时改为增长(增加一半,向上取整)。
func pvpBurnNextStacks(stacks int32, grow bool) int32 {
	if stacks <= 0 {
		return 0
	}
	var n int32
	if grow {
		n = stacks + (stacks+1)/2
	} else {
		n = stacks / 2
	}
	if n > 99 {
		n = 99
	}
	return n
}

func f32Round(x float32) float32 { return float32(math.Round(float64(x))) }
func f32Floor(x float32) float32 { return float32(math.Floor(float64(x))) }
func f32Abs(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

// pvpBurnDamage 灼烧回合末伤害:2% 生命 × 层数 × 火系对目标的克制倍率;火系免疫。
// 参照伤害模拟器,基数按 min(最大生命, 1000) 计算(PVP 生命低于 1000 时即最大生命)。
func (p *Pipeline) pvpBurnDamage(maxHp, stacks int32, types []int32) (int32, float32, bool) {
	immune := pvpTypeHas(types, 4)
	if immune || maxHp <= 0 || stacks <= 0 {
		return 0, 0, immune
	}
	mult := p.db.RestrainMulti(4, types)
	base := maxHp
	if base > 1000 {
		base = 1000
	}
	return int32(f32Floor(float32(base) * float32(stacks) * 0.02 * mult)), mult, false
}

// pvpParasiteDamage 寄生回合末伤害:2% 生命 × 层数;草系免疫。伤害同时给敌方回血。
func (p *Pipeline) pvpParasiteDamage(maxHp, stacks int32, types []int32) (int32, bool) {
	immune := pvpTypeHas(types, 3)
	if immune || maxHp <= 0 || stacks <= 0 {
		return 0, immune
	}
	return int32(f32Floor(float32(maxHp) * float32(stacks) * 0.02)), false
}

// pvpPoisonDamage 中毒+中毒印记的回合末伤害:3% 生命 × 层数 × 毒系克制倍率;
// 中毒对毒系免疫,印记照常结算;效果抗性 21660020 只减半中毒部分。
func (p *Pipeline) pvpPoisonDamage(maxHp, poison, mark int32, types []int32, resist bool) (int32, int32, bool) {
	immune := pvpTypeHas(types, 12)
	if maxHp <= 0 {
		return 0, 0, immune
	}
	mult := p.db.RestrainMulti(12, types)
	var pdmg, mdmg int32
	if !immune && poison > 0 {
		pdmg = int32(f32Floor(float32(maxHp) * float32(poison) * 0.03 * mult))
		if resist {
			pdmg /= 2
		}
	}
	if mark > 0 {
		mdmg = int32(f32Floor(float32(maxHp) * float32(mark) * 0.03 * mult))
	}
	return pdmg, mdmg, immune
}

func pvpTypeHas(types []int32, id int32) bool {
	for _, t := range types {
		if t == id {
			return true
		}
	}
	return false
}

var pvpChargeBuffIDs = map[int32]bool{20880010: true, 20880020: true}

func pvpChargeStacks(buffs []pvpBuff) int32 {
	var n int32
	for _, b := range buffs {
		if pvpChargeBuffIDs[b.ID] {
			s := b.Stack
			if s < 1 {
				s = 1
			}
			n += s
		}
	}
	return n
}

func pvpRecordCastSkill(st *pvpState, c pvpSkillCast, round int32) {
	if c.passive || c.skillID == 0 {
		return
	}
	if st.lastSkill == nil {
		st.lastSkill = map[int32]int32{}
	}
	if st.lastSkillRound == nil {
		st.lastSkillRound = map[int32]int32{}
	}
	st.lastSkill[c.caster] = c.skillID
	if round > 0 {
		st.lastSkillRound[c.caster] = round
	}
}

// pvpRecordBurst 记录一次「已生效的迸发」:入场后的首次行动,只要本次技能自身带迸发
// (电弧/双联脉冲/雷暴 等任意形态)或该宠身上有「攻击技能获得迸发」的被动(电流刺激/
// 蓄电印记/生物电 等),就算触发 1 次。雷暴(7110240)「获得所有生效过的迸发,每获得
// 1 种威力+10」按全队累计次数加威力,队友触发的迸发同样计入。
func (p *Pipeline) pvpRecordBurst(st *pvpState, pet, skill int32) {
	if p.db == nil || st == nil || pet == 0 {
		return
	}
	sb, ok := p.db.SkillBattleOf(skill)
	elem := int32(0)
	if ok {
		elem = sb.Elem
	}
	has := ok && sb.BurstCast
	if !has {
		u := findPvpPet(st.me, pet)
		if u == nil {
			u = findPvpPet(st.foe, pet)
		}
		has = p.pvpHasBurstBuff(u, elem)
	}
	if !has {
		return
	}
	if st.burstUses == nil {
		st.burstUses = map[int32]int32{}
	}
	st.burstUses[pet]++
}

// pvpHpAbove 判断该宠当前血量是否高于上限的 pct%(严格大于)。血量还没同步时按满血
// 兜底;用于筛管奔流/撒花「自己生命大于 80% 时本次威力+N」。
func pvpHpAbove(st *pvpState, pet, maxHp, pct int32) bool {
	if maxHp <= 0 || pct <= 0 {
		return false
	}
	cur := maxHp
	if st != nil && st.hp != nil {
		if v, ok := st.hp[pet]; ok {
			cur = v
		}
	}
	return int64(cur)*100 > int64(maxHp)*int64(pct)
}

// pvpChoiceRepeatBuffIDs 「一意孤行」特性本体 buff(黑加尔 200305/288198/298056)。
var pvpChoiceRepeatBuffIDs = map[int32]bool{20150089: true}

// pvpChoiceRepeat 判断下一次施法「选择」技能时是否会触发黑加尔「一意孤行」的
// 额外释放:特性触发后隔 1 回合才能再次触发。下一次行动所在回合 = 本回合
// (还没行动)或下一回合(本回合已行动)。
func (p *Pipeline) pvpChoiceRepeat(st *pvpState, u *pvpPet) bool {
	if st == nil || u == nil || p.db == nil {
		return false
	}
	if !p.pvpTraitActive(u, "一意孤行", pvpChoiceRepeatBuffIDs) {
		return false
	}
	next := st.round
	if st.lastSkillRound[u.PetID] == st.round {
		next++
	}
	if r := st.choiceRepeatRound[u.PetID]; r != 0 && next-r < 2 {
		return false
	}
	return true
}

// pvpChoiceRepeatCastReady 本次实际施法时特性是否已冷却完毕(0x1324 计触发回合用)。
func (p *Pipeline) pvpChoiceRepeatCastReady(st *pvpState, pet int32) bool {
	if st == nil {
		return false
	}
	if r := st.choiceRepeatRound[pet]; r != 0 && st.round-r < 2 {
		return false
	}
	return true
}

// pvpPetOf 在双方队伍里按 pet_id 找宠。
func pvpPetOf(st *pvpState, pet int32) *pvpPet {
	if u := findPvpPet(st.me, pet); u != nil {
		return u
	}
	return findPvpPet(st.foe, pet)
}

// pvpSkillIsAttack 该技能是否为攻击技能(物攻/魔攻直接伤害)。
func (p *Pipeline) pvpSkillIsAttack(id int32) bool {
	if p.db == nil || id == 0 {
		return false
	}
	sb, ok := p.db.SkillBattleOf(id)
	return ok && (sb.DamType == 2 || sb.DamType == 3)
}

// pvpNoAtkThisRound 本次施法对应的「上回合」是否未使用攻击技能(绵里藏针计次用)。
// 必须在 pvpRecordCastSkill 覆盖 lastSkill/lastSkillRound 之前调用。
func (p *Pipeline) pvpNoAtkThisRound(st *pvpState, pet int32) bool {
	if st == nil || p.db == nil {
		return false
	}
	if st.round <= 1 {
		return true
	}
	if st.lastSkillRound[pet] == st.round-1 && p.pvpSkillIsAttack(st.lastSkill[pet]) {
		return false
	}
	return true
}

// pvpHasBurstBuff 判断该宠身上是否有「攻击技能获得迸发」的被动 buff;
// 限定系别的(生物电 仅电系)需与本次技能系别一致。
func (p *Pipeline) pvpHasBurstBuff(u *pvpPet, elem int32) bool {
	if u == nil {
		return false
	}
	for _, b := range u.Buffs {
		e, ok := p.db.BuffEffectOf(b.ID)
		if !ok || !e.BurstOn {
			continue
		}
		if e.BurstElem != 0 && elem != 0 && e.BurstElem != elem {
			continue
		}
		return true
	}
	return false
}

func pvpTypeIsIce(types []int32) bool {
	for _, t := range types {
		if t == 9 {
			return true
		}
	}
	return false
}

func pvpFreezeThreshold(maxHp, stacks int32) int32 {
	if maxHp <= 0 || stacks <= 0 {
		return 0
	}
	pct := stacks * 5
	if pct > 100 {
		pct = 100
	}
	return maxHp * pct / 100
}

// pvpSnowball 判断是否拥有「加个雪球」特性。该特性只有圣代甜甜的 pet_feature
// (200122)拥有,不能按通用 buff 名判断,避免别的精灵同名效果误加冻结。
func (p *Pipeline) pvpSnowball(u *pvpPet) bool {
	if u == nil {
		return false
	}
	pc, ok := p.db.PetCombatOf(u.Base)
	return ok && pc.FeatureName == "加个雪球"
}

// pvpFreezeTrait 返回本次技能由特性额外附加的冻结层数及特性名(无则 0)。
func (p *Pipeline) pvpFreezeTrait(st *pvpState, u *pvpPet, id int32) (string, int32) {
	sb, ok := p.db.SkillBattleOf(id)
	if !ok {
		return "", 0
	}
	if p.pvpSnowmanTrigger(st, u, id) {
		return "大雪球", pvpSnowmanFreeze
	}
	if sb.Freeze > 0 && p.pvpSnowball(u) {
		hits := sb.Hits
		if hits < 1 {
			hits = 1
		}
		return "加个雪球", 2 * hits
	}
	// 灵魂灼伤:火系技能使目标额外获得 2 层冻结(冰系技能 +4 灼烧在状态附加里)。
	if pvpEffectiveElem(st, id, sb.Elem) == 4 &&
		p.pvpOwnTrait(u, "灵魂灼伤", pvpSoulBurnTraitBuffIDs) {
		return "灵魂灼伤", 2
	}
	return "", 0
}

// pvpFreezeApply 返回本次技能会给目标施加的冻结层数:技能自身 + 特性附加。
func (p *Pipeline) pvpFreezeApply(st *pvpState, u *pvpPet, id int32) int32 {
	sb, ok := p.db.SkillBattleOf(id)
	if !ok {
		return 0
	}
	hits := sb.Hits
	if hits < 1 {
		hits = 1
	}
	n := sb.Freeze * hits
	if _, add := p.pvpFreezeTrait(st, u, id); add > 0 {
		n += add
	}
	return n
}

// 大雪球(200291):小雪人/雪怪使用 2 次不同的冰系技能后,敌方获得 4 层冻结并重置。
const pvpSnowmanFreeze int32 = 4

func (p *Pipeline) pvpSnowman(u *pvpPet) bool {
	if u == nil {
		return false
	}
	pc, ok := p.db.PetCombatOf(u.Base)
	return ok && pc.FeatureName == "大雪球"
}

// pvpSnowmanTrigger 当前技能是否会触发大雪球(已有1个不同冰系技能,本次再补第2个)。
func (p *Pipeline) pvpSnowmanTrigger(st *pvpState, u *pvpPet, id int32) bool {
	if st == nil || !p.pvpSnowman(u) {
		return false
	}
	sb, ok := p.db.SkillBattleOf(id)
	if !ok || pvpEffectiveElem(st, id, sb.Elem) != 9 {
		return false
	}
	used := st.snowmanIce[u.PetID]
	return len(used) == 1 && !used[id]
}

// pvpRecordSnowman 记录主动使用的冰系技能;第 2 个不同冰系技能触发特性后清空,
// 下一轮重新从 0 开始计数。
func (p *Pipeline) pvpRecordSnowman(st *pvpState, caster, skill int32) {
	if st == nil || caster == 0 || skill == 0 {
		return
	}
	u := pvpPetOf(st, caster)
	if !p.pvpSnowman(u) {
		return
	}
	sb, ok := p.db.SkillBattleOf(skill)
	if !ok || pvpEffectiveElem(st, skill, sb.Elem) != 9 {
		return
	}
	if st.snowmanIce == nil {
		st.snowmanIce = map[int32]map[int32]bool{}
	}
	if st.snowmanIce[caster] == nil {
		st.snowmanIce[caster] = map[int32]bool{}
	}
	st.snowmanIce[caster][skill] = true
	if len(st.snowmanIce[caster]) >= 2 {
		if st.snowmanTrig == nil {
			st.snowmanTrig = map[int32]int32{}
		}
		st.snowmanTrig[caster]++
		delete(st.snowmanIce, caster) // 特性已触发,重新计数
	}
}

// pvpSnowmanLeave 清空一只宠的大雪球进度与触发计数(下场或阵亡)。
func pvpSnowmanLeave(st *pvpState, petID int32) {
	if st == nil || petID == 0 {
		return
	}
	delete(st.snowmanIce, petID)
	delete(st.snowmanTrig, petID)
}

// pvpSnowmanState 输出大雪球进度:已用多少个不同冰系技能、累计触发次数。
func (p *Pipeline) pvpSnowmanState(st *pvpState, u *pvpPet) map[string]any {
	if !p.pvpSnowman(u) {
		return nil
	}
	n := 0
	if st != nil {
		n = len(st.snowmanIce[u.PetID])
	}
	trig := int32(0)
	if st != nil {
		trig = st.snowmanTrig[u.PetID]
	}
	return map[string]any{"n": int32(n), "need": int32(2), "trig": trig}
}

// pvpKillThreshold 返回结算本次技能后的冻结斩杀线(含本次新施加的冻结层数)。
func pvpKillThreshold(tgt *pvpDmgTarget, freezeApply int32) int32 {
	if tgt == nil {
		return 0
	}
	th := tgt.freezeThreshold
	if freezeApply <= 0 || pvpTypeIsIce(tgt.types) {
		return th
	}
	if n := pvpFreezeThreshold(tgt.maxHp, tgt.freeze+freezeApply); n > th {
		return n
	}
	return th
}

// pvpWeatherName 天气中文名。PVP 只有落雨/沙涌/冬至/惊雷四种天气技能
// (雨天/沙暴/暴风雪/雷鸣);晴天是默认状态,其余世界天气不显示。
func pvpWeatherName(id int32) string {
	switch id {
	case 3, 4:
		return "雨天"
	case 5:
		return "暴风雪"
	case 6:
		return "沙暴"
	case 14:
		return "雷鸣"
	default:
		return ""
	}
}

// swapSides 把「我方/敌方」两个面板整体对调(同一场对局内换了被观战方时用):
// 已积累的双方精灵数据随之互换,pet_id 键的血量表不变(同一场对局通用)。
func (st *pvpState) swapSides() {
	st.me, st.foe = st.foe, st.me
	st.meActive, st.foeActive = st.foeActive, st.meActive
	st.meDown, st.foeDown = st.foeDown, st.meDown
	st.lastMeAct = st.meActive // 对调不算入场,避免入场数虚增
	st.lastFoeAct = st.foeActive
}

// pvpSwitchView 判断同一场对局内是否换了「我方」观测对象:player_team 的玩家 uin 与
// 当前面板我方 uin 不同即被观战方换了人(观战 a→b 时 player_team 由 a 变 b),此时应把
// 两侧面板整体对调。player_team uin 未知(0)时无法判定,返回 false(保留数据,前端可手动对调)。
func pvpSwitchView(st *pvpState, me pvpTeam, bid int32) bool {
	if me.Uin == 0 || st.me.Uin == 0 || me.Uin == st.me.Uin {
		return false
	}
	meteorLogLine("PVP RESWITCH bid=%d player_team %d→%d(两侧面板对调)", bid, st.me.Uin, st.me.Uin)
	return true
}

// onPvp 解析 PVP 战斗相关消息,并广播双方精灵数据(见 connState.pvp)。
func (p *Pipeline) onPvp(m capture.Message, acc string) {
	switch m.Opcode {
	case pet.OpBattleEnterNotify, pet.OpBattleRoundStartNotify,
		pet.OpBattlePerformStartNotify, pet.OpBattlePvpPerformNotify,
		pet.OpBattleFinishNotify, pet.OpBattlePrePlayNotify,
		pet.OpBattleRoundOpQueryRsp:
	default:
		return
	}
	cs := p.conn(m.Session)
	if cs.pvp == nil {
		cs.pvp = &pvpState{hp: map[int32]int32{}}
	}
	st := cs.pvp
	if st.hp == nil {
		st.hp = map[int32]int32{}
	}
	switch m.Opcode {
	case pet.OpBattleEnterNotify:
		p.pvpEnter(st, m, acc)
	case pet.OpBattleRoundStartNotify:
		p.pvpRound(st, m, acc)
	case pet.OpBattlePerformStartNotify, pet.OpBattlePvpPerformNotify:
		p.pvpPerform(st, m, acc)
	case pet.OpBattlePrePlayNotify:
		p.pvpPrePlay(st, m, acc)
	case pet.OpBattleRoundOpQueryRsp:
		p.pvpRoundOpRsp(st, m, acc)
	case pet.OpBattleFinishNotify:
		p.pvpFinish(st, m, acc)
	}
}

// pvpEnter 0x1316:解双方队伍并判 PVP(敌方 role_uin 非零且非己方)。
// 同一场对局(battle_id 未变)内再次收到 ENTER —— 观战 a→b、观战切视角、重连同一场
// —— 不重置已积累的双方精灵数据(技能/血量),只按 player_team 换人把两侧面板对调。
func (p *Pipeline) pvpEnter(st *pvpState, m capture.Message, acc string) {
	pd := p.parseBattle(m.Opcode, m.AppBody)
	if pd == nil {
		return
	}
	if detectEnemyBattleIn(pd) { // 陨星战归 meteor 管线
		st.reset(0)
		return
	}
	bid := firstInt(pd, "battle_id")
	// 同一场对局换视角:保留已积累数据,只对调/合并(换人不重置)。
	if bid != 0 && bid == st.battleID && (len(st.me.Pets) > 0 || len(st.foe.Pets) > 0) {
		me, okMe := collectPvpTeam(pd, "player_team")
		foe, okFoe := collectPvpTeam(pd, "enemy_team")
		if okFoe {
			pvpMergeOthers(pd, &foe) // 大师局敌方完整队伍(同换视角路径)
		}
		if pvpSwitchView(st, me, bid) {
			st.swapSides()
		}
		if okMe {
			mergePvpTeam(&st.me, me)
		}
		if okFoe {
			mergePvpTeam(&st.foe, foe)
		}
		st.inBattle, st.spectating = true, false
		st.mode = firstInt(pd, "battle_mode")
		st.round = firstInt(pd, "round")
		if w := firstInt(pd, "weather_id"); w != 0 {
			st.weather = w
		}
		p.pvpTrackEvilDragon(st)
		p.pushPvp(st, m.Time, acc, "inbattle")
		return
	}
	// 新对局(或首次进场):清空后按 PVP 判据建队。
	st.reset(bid)
	if !p.pvpDetect(st, pd, acc) {
		return
	}
	st.mode = firstInt(pd, "battle_mode")
	st.round = firstInt(pd, "round")
	if w := firstInt(pd, "weather_id"); w != 0 {
		st.weather = w
	}
	p.pvpTrackEvilDragon(st)
	p.pushPvp(st, m.Time, acc, "inbattle")
}

// pvpRound 0x131a:回合开始/选人/选招阶段。实际宠物增量在
// perform_cmd.perform_info.data_update.pet(单数,BattlePetInfo)里,
// 不是 battle_pet_info 或 pets;旧实现只扫描后两者,导致回合内变化的
// buff 层数(如「爆燃」21 层)一直停留在 0x1316 入场快照。
// data_update.uin 是归属玩家,可避免双方 pet_id 重号串队。
func (p *Pipeline) pvpRound(st *pvpState, m capture.Message, acc string) {
	pd := p.parseBattle(m.Opcode, m.AppBody)
	if pd == nil {
		return
	}
	typ := firstInt(pd, "state_type")
	meteor := detectEnemyBattleIn(pd)
	if meteor {
		return
	}
	bid := firstInt(pd, "battle_id")
	// 同一连接上 battle_id 变化即新的一场对局:旧数据(技能/血量)全部丢弃。
	if bid != 0 && st.battleID != 0 && bid != st.battleID &&
		(len(st.me.Pets) > 0 || len(st.foe.Pets) > 0) {
		meteorLogLine("PVP NEWBATTLE bid=%d→%d(换对局,重置)", st.battleID, bid)
		st.reset(bid)
	}
	if st.battleID == 0 {
		st.battleID = bid
	}
	// 技能位「新鲜」标记按回合清空:同一回合内 0x131a 会下发多次(选宠/选招),
	// 只在回合变化时清空,避免把已收到的技能位误判成断流后重复模拟。
	// 清空放在合并之前,转观战方向后另一侧不再下发 skill_round_data,保持 false,
	// 交给 pvpTrackPositions 用冻结布局继续模拟。
	if rd := firstInt(pd, "round"); rd != 0 && rd != st.round {
		pvpEvilDecay(st) // 上一回合结束的扣级
		for _, team := range []*pvpTeam{&st.me, &st.foe} {
			for i := range team.Pets {
				team.Pets[i].SkillPosFresh = false
			}
		}
	}
	switch {
	case st.inBattle:
		// 进场时敌方可能只带出战宠,其余队员随回合逐步下发,按 pet_id/gid 合并。
		me, okMe := collectPvpTeam(pd, "player_team")
		foe, okFoe := collectPvpTeam(pd, "enemy_team")
		// 同一场对局里 player_team 换了人(观战 a→b):两侧面板整体对调,保留各自数据。
		if pvpSwitchView(st, me, bid) {
			st.swapSides()
		}
		if okMe {
			mergePvpTeam(&st.me, me)
		}
		if okFoe {
			mergePvpTeam(&st.foe, foe)
		}
	case st.spectating:
		// 观战模式已在 pvpRound/pvpPerform 中建好敌方队,此处只继续累积。
	default:
		if p.pvpDetect(st, pd, acc) {
			p.pushPvp(st, m.Time, acc, "inbattle")
		} else if typ == 0 && p.pvpSpectateDU(st, pd) {
			p.pushPvp(st, m.Time, acc, "inbattle")
		} else {
			return
		}
	}
	// 0x131a 重发双方全部战场单位:battle_pet_info 里可能带敌方完整技能,
	// 给已入册宠补名字/四维/技能(未入册的不归队)。
	pvpMergePetInfos(st, pd, true)
	// perform_info.data_update.pet 是回合内真正的增量(技能/buff/属性),
	// 所有 state_type 都要处理;按 data_update.uin 归属,避免双方 pet_id 重号串队。
	pvpMergeDataUpdates(st, pd)
	// 传动换位(BPT_SKILL_POS_CHANGE)会下发完整技能位(含敌方未用技能与取念复制技):
	// 对尚未拿到 skill_round_data 的宠(主要是敌方)补齐 4 槽技能与精确号位。
	pvpMergeSkillPosChanges(st, pd)
	p.pvpTrackEvilDragon(st)
	st.round = firstInt(pd, "round")
	if w := firstInt(pd, "weather_id"); w != 0 {
		st.weather = w
	}
	// ROUND 也带 perform_cmd(上回合行动回放):只据施法记录标记行动方为出战宠,
	// 技能数据一律以服务器下发的 skill_round_data 为准。
	for _, c := range p.collectPvpSkillCasts(pd) {
		p.pvpMarkActor(st, c.caster, c.uin, c.target)
		pvpRecordCastSkill(st, c, st.round-1) // 0x131a 的 perform_cmd 是上回合回放
		// 迸发只给入场后的首次行动;被动触发不算行动,不消耗。
		if !c.passive && st.burstPending != nil && st.burstPending[c.caster] {
			p.pvpRecordBurst(st, c.caster, c.skillID) // 累计一次已生效的迸发(雷暴全队计数用)
			st.burstPending[c.caster] = false
		}
	}
	// 传动结算放在回放之后:先让 change_pet/施法把当前出战宠定下来,再按在场宠
	// 的号码变化计数(场下宠不结算)。
	p.pvpTrackPositions(st)
	p.pushPvp(st, m.Time, acc, "battle")
}

// pvpMergeDataUpdates 处理 0x131a 回合消息里的 perform_cmd.perform_info.data_update:
//   - pet/pets:单宠快照(我方当前宠/替补);
//   - other.pets:对方整队快照(只带对方已用过的 used_original_skill);
//   - pet_skill:我方宠物技能明细,damage_params.damage_param 是服务器伤害预览。
//
// data_update.uin 是归属玩家;所有 state_type 都要处理,否则 buff 层数/技能
// 只停留在 0x1316 入场快照。
func pvpMergeDataUpdates(st *pvpState, pd protoreflect.Message) {
	walkMessage(pd, 0, true, func(_ protoreflect.Name, du protoreflect.Message) bool {
		uin, _ := pvpInt32(du, "uin")
		mergePet := func(pm protoreflect.Message) {
			u := pvpPetFromLeaves(collectLeaves(pm, 0))
			enrichPvpPet(&u, pm)
			if u.PetID == 0 {
				return
			}
			switch {
			case uin != 0 && uin == st.me.Uin:
				mergePvpTeam(&st.me, pvpTeam{Pets: []pvpPet{u}})
			case uin != 0 && uin == st.foe.Uin:
				mergePvpTeam(&st.foe, pvpTeam{Pets: []pvpPet{u}})
			case pvpTeamHas(st.me, u.PetID):
				mergePvpTeam(&st.me, pvpTeam{Pets: []pvpPet{u}})
			case pvpTeamHas(st.foe, u.PetID):
				mergePvpTeam(&st.foe, pvpTeam{Pets: []pvpPet{u}})
			case st.spectating:
				mergePvpTeam(&st.foe, pvpTeam{Pets: []pvpPet{u}})
			default:
				meteorLogLine("PVP DU? uin=%d id=%d(%q) pos=%d(未入册)", uin, u.PetID, u.Name, u.Pos)
			}
		}
		if f := du.Descriptor().Fields().ByName("pet"); f != nil && du.Has(f) {
			mergePet(du.Get(f).Message())
		}
		if f := du.Descriptor().Fields().ByName("pets"); f != nil && du.Has(f) {
			l := du.Get(f).List()
			for i := 0; i < l.Len(); i++ {
				mergePet(l.Get(i).Message())
			}
		}
		// other.pets 是对方队伍快照;role_uin 可确认归属(观战换视角时也可能出现在 me 侧)。
		if f := du.Descriptor().Fields().ByName("other"); f != nil && du.Has(f) {
			other := du.Get(f).Message()
			dst := &st.foe
			if oUin, ok := pvpInt32(other, "role_uin"); ok && oUin != 0 && oUin == st.me.Uin && oUin != st.foe.Uin {
				dst = &st.me
			}
			if pf := other.Descriptor().Fields().ByName("pets"); pf != nil && other.Has(pf) {
				l := other.Get(pf).List()
				for i := 0; i < l.Len(); i++ {
					pm := l.Get(i).Message()
					u := pvpPetFromLeaves(collectLeaves(pm, 0))
					enrichPvpPet(&u, pm)
					if u.PetID == 0 {
						continue
					}
					mergePvpTeam(dst, pvpTeam{Pets: []pvpPet{u}})
				}
			}
		}
		// pet_skill 是我方宠物技能明细(含服务器 damage_param);按 data_update.uin 归属,
		// 避免双方 pet_id 重号时写错队伍。
		if f := du.Descriptor().Fields().ByName("pet_skill"); f != nil && du.Has(f) {
			ps := du.Get(f).Message()
			if pid, ok := pvpInt32(ps, "pet_id"); ok && pid != 0 {
				sdm := map[int32]int32{}
				if sf := ps.Descriptor().Fields().ByName("skills"); sf != nil && ps.Has(sf) {
					l := ps.Get(sf).List()
					for i := 0; i < l.Len(); i++ {
						sm := l.Get(i).Message()
						id := pvpSkillID(sm)
						if id == 0 {
							continue
						}
						if dmg := pvpSkillDamage(sm); dmg > 0 {
							sdm[id] = dmg
						}
					}
				}
				if len(sdm) > 0 {
					switch {
					case uin == st.me.Uin:
						mergePvpSkillDamage(&st.me, pid, sdm)
					case uin == st.foe.Uin:
						mergePvpSkillDamage(&st.foe, pid, sdm)
					case pvpTeamHas(st.me, pid):
						mergePvpSkillDamage(&st.me, pid, sdm)
					case pvpTeamHas(st.foe, pid):
						mergePvpSkillDamage(&st.foe, pid, sdm)
					}
				}
			}
		}
		return true
	}, "data_update")
}

// pvpMergeSkillPosChanges 处理 BPT_SKILL_POS_CHANGE(38) 里的 skill_pos_change:
// 机械系传动换位时,服务器会把该宠当前全部技能与 new_pos(1~4) 下发(包括敌方尚未释放的技能)。
// 若同一 new_pos 出现多条(如取念本体 + 取念本回合复制的技能),后者直接覆盖前者并记入
// SkillCopiedFrom,保持 4 槽不挤占界面,且每回合重新复制时自动刷新。
// 已拿到本回合权威 skill_round_data(SkillPosFresh=true,主要是我方)的宠直接跳过。
func pvpMergeSkillPosChanges(st *pvpState, pd protoreflect.Message) bool {
	updated := false
	walkMessage(pd, 0, true, func(_ protoreflect.Name, spc protoreflect.Message) bool {
		pid, ok := pvpInt32Value(spc, "pet_id")
		if !ok || pid == 0 {
			return true
		}
		d := findPvpPet(st.me, pid)
		if d == nil {
			d = findPvpPet(st.foe, pid)
		}
		if d == nil || d.SkillPosFresh {
			return true
		}
		f := spc.Descriptor().Fields().ByName("skill_pos_infos")
		if f == nil || !spc.Has(f) {
			return true
		}
		var slots [5]int32 // 1..4 号位
		var copiedFrom map[int32]int32
		l := spc.Get(f).List()
		for i := 0; i < l.Len(); i++ {
			em := l.Get(i).Message()
			rawID, ok1 := pvpInt32Value(em, "skill_id")
			newPos, ok2 := pvpInt32Value(em, "new_pos")
			if !ok1 || !ok2 || rawID <= 0 || newPos < 1 || newPos > 4 {
				continue
			}
			sid := rawID
			if sid >= 100_000_000 {
				sid /= 100
			}
			if prev := slots[newPos]; prev != 0 && prev != sid {
				if copiedFrom == nil {
					copiedFrom = map[int32]int32{}
				}
				copiedFrom[sid] = prev
			}
			slots[newPos] = sid
		}
		skills := make([]int32, 0, 4)
		posMap := make(map[int32]int32, 4)
		for pos := int32(1); pos <= 4; pos++ {
			if sid := slots[pos]; sid != 0 {
				skills = append(skills, sid)
				posMap[sid] = pos
			}
		}
		if len(skills) == 0 {
			return true
		}
		d.Skills = skills
		d.SkillsFull = true
		d.SkillCopiedFrom = copiedFrom
		d.SkillPos = posMap
		d.SkillPosFresh = true
		updated = true
		return true
	}, "skill_pos_change")
	return updated
}

// mergePvpSkillDamage 把服务器下发的伤害预览(damage_param)并入指定宠的技能表(非零覆盖)。
func mergePvpSkillDamage(team *pvpTeam, pid int32, sdm map[int32]int32) {
	for i := range team.Pets {
		if team.Pets[i].PetID != pid {
			continue
		}
		if team.Pets[i].SkillDamage == nil {
			team.Pets[i].SkillDamage = map[int32]int32{}
		}
		for k, v := range sdm {
			team.Pets[i].SkillDamage[k] = v
		}
		return
	}
}

// pvpSpectateDU 中途进观战收不到 0x1316 ENTER:首个回合末的 data_update.pets
// (服务器按被观战方视角即"other"=敌方)直接建敌方队伍,进入 spectating 模式。
func (p *Pipeline) pvpSpectateDU(st *pvpState, pd protoreflect.Message) bool {
	ok := false
	walkMessage(pd, 0, true, func(_ protoreflect.Name, pm protoreflect.Message) bool {
		u := pvpPetFromLeaves(collectLeaves(pm, 0))
		enrichPvpPet(&u, pm)
		if u.PetID == 0 || (u.Name == "" && u.Gid == 0) {
			return true
		}
		mergePvpTeam(&st.foe, pvpTeam{Pets: []pvpPet{u}})
		if u.HasPos && u.Pos >= 0 {
			st.foeActive = u.PetID
		}
		ok = true
		return true
	}, "pets")
	if ok {
		st.spectating = true
		meteorLogLine("PVP SPECTATE foe=%d只 active=%d", len(st.foe.Pets), st.foeActive)
	}
	return ok
}

// pvpPrePlay 0x13f3:战斗预播放(入场/换宠动画数据)。换宠时新宠的身份信息
// (pet_id/gid/名字/四维/技能)常只在此消息里下发(实测:部分换宠不发 change_pet,
// 新宠先以 caster 出现、无名字 → 显示"未知精灵"),扫 battle_pet_info 并入队伍。
func (p *Pipeline) pvpPrePlay(st *pvpState, m capture.Message, acc string) {
	if !st.inBattle {
		// 探针(临时):大师局加载界面能看到对面 6 只,疑似在 ENTER 之前的 0x13f3
		// 下发双方全队。dump 宠物节点数量与 id:名字,确认结构与归属字段。
		if !st.spectating {
			if pd := p.parseBattle(m.Opcode, m.AppBody); pd != nil {
				var pets []string
				seen := map[int32]bool{}
				walkMessage(pd, 0, true, func(_ protoreflect.Name, pm protoreflect.Message) bool {
					u := pvpPetFromLeaves(collectLeaves(pm, 0))
					if u.PetID != 0 && !seen[u.PetID] {
						seen[u.PetID] = true
						pets = append(pets, fmt.Sprintf("%d:%s", u.PetID, u.Name))
					}
					return true
				}, "")
				meteorLogLine("PVP PREPLAY-PRE len=%d pets=%d [%s]", len(m.AppBody), len(pets), strings.Join(pets, " "))
			}
		}
		return
	}
	pd := p.parseBattle(m.Opcode, m.AppBody)
	if pd == nil {
		meteorLogLine("PVP PREPLAY parse-nil len=%d", len(m.AppBody))
		return
	}
	if pvpMergePetInfos(st, pd, false) {
		p.pushPvp(st, m.Time, acc, "battle")
	}
}

// pvpRoundOpRsp 0x1336 战报回包:客户端打开战报(Tab)时服务器下发整场逐回合操作。
// 实时抓包仍是主数据源;这里只做校正——用 simple_pets 的 owner_uin/side 补全归属,
// 用 change_pet_op 的 down_pet/up_pet/round 重放漏掉的换宠,修正中途观战时
// 敌方已经换宠、实时包没有 change_pet/caster 线索导致面板停留在上一只的问题。
func (p *Pipeline) pvpRoundOpRsp(st *pvpState, m capture.Message, acc string) {
	if !st.inBattle && !st.spectating {
		return
	}
	pd := p.parseBattle(m.Opcode, m.AppBody)
	if pd == nil {
		return
	}
	pets, changes := parsePvpRoundReport(pd)
	meteorLogLine("PVP OPREPORT pets=%d changes=%d", len(pets), len(changes))
	if len(pets) == 0 && len(changes) == 0 {
		return
	}
	if pvpApplyRoundReport(st, pets, changes) {
		p.pushPvp(st, m.Time, acc, "battle")
	}
}

// pvpReportPet 是 0x1336 simple_pets 里的一只精灵身份(PetID 与战场 pet_id 一致)。
type pvpReportPet struct {
	PetID int32
	Owner int32 // owner_uin:归属玩家
	Base  int32 // pet_base_id(PETBASE_CONF)
	Side  int32 // 0=player_team,1=enemy_team
	Lv    int32
	Mut   int32
	Name  string
}

// pvpReportChange 是 0x1336 items 里的一条换宠记录(按 round 顺序重放)。
type pvpReportChange struct {
	Down  int32 // down_pet:换下的 pet_id
	Up    int32 // up_pet:换上的 pet_id
	Round int32
}

// parsePvpRoundReport 提取 0x1336 回包的 simple_pets 与 items(change_pet_op)。
func parsePvpRoundReport(pd protoreflect.Message) ([]pvpReportPet, []pvpReportChange) {
	var pets []pvpReportPet
	if f := pd.Descriptor().Fields().ByName("simple_pets"); f != nil && pd.Has(f) {
		l := pd.Get(f).List()
		for i := 0; i < l.Len(); i++ {
			pm := l.Get(i).Message()
			id, _ := pvpInt32Value(pm, "pet_id")
			if id == 0 {
				continue
			}
			owner, _ := pvpInt32Value(pm, "owner_uin")
			base, _ := pvpInt32Value(pm, "pet_base_id")
			if base == 0 {
				base, _ = pvpInt32Value(pm, "pet_conf_id")
			}
			side, _ := pvpInt32Value(pm, "side")
			lv, _ := pvpInt32Value(pm, "level")
			mut, _ := pvpInt32Value(pm, "mutation")
			name := ""
			if nf := pm.Descriptor().Fields().ByName("name"); nf != nil {
				name = pm.Get(nf).String()
			}
			pets = append(pets, pvpReportPet{
				PetID: id, Owner: owner, Base: base, Side: side, Lv: lv, Mut: mut, Name: name,
			})
		}
	}
	var changes []pvpReportChange
	if f := pd.Descriptor().Fields().ByName("items"); f != nil && pd.Has(f) {
		l := pd.Get(f).List()
		for i := 0; i < l.Len(); i++ {
			pm := l.Get(i).Message()
			cf := pm.Descriptor().Fields().ByName("change_pet_op")
			if cf == nil || !pm.Has(cf) {
				continue
			}
			op := pm.Get(cf).Message()
			down, _ := pvpInt32Value(op, "down_pet")
			up, _ := pvpInt32Value(op, "up_pet")
			round, _ := pvpInt32Value(op, "round")
			if up == 0 {
				continue
			}
			changes = append(changes, pvpReportChange{Down: down, Up: up, Round: round})
		}
	}
	return pets, changes
}

// pvpApplyRoundReport 用战报校正双方队伍与出战宠。归属优先级:
// 已入册 pet_id(不把宠挪到另一侧)> owner_uin 对应的队伍 uin > 战报 side(0=我方,1=敌方)。
func pvpApplyRoundReport(st *pvpState, pets []pvpReportPet, changes []pvpReportChange) bool {
	if st == nil || (len(pets) == 0 && len(changes) == 0) {
		return false
	}
	byID := make(map[int32]pvpReportPet, len(pets))
	for _, rp := range pets {
		byID[rp.PetID] = rp
	}
	// 战报 items 通常已按回合顺序排列;这里再按 round 稳定排序,保证最后一条
	// 一定是最近一次换宠(即使服务器顺序变化)。
	sort.SliceStable(changes, func(i, j int) bool { return changes[i].Round < changes[j].Round })
	changed := false
	// 中途观战可能没收到 ENTER,双方 Uin 为空;已入册的 pet_id 用战报 owner 反填,
	// 后面按 owner 判归属才成立。
	for _, rp := range pets {
		if rp.PetID == 0 || rp.Owner == 0 {
			continue
		}
		switch {
		case pvpTeamHas(st.me, rp.PetID) && st.me.Uin == 0:
			st.me.Uin = rp.Owner
			changed = true
		case pvpTeamHas(st.foe, rp.PetID) && st.foe.Uin == 0:
			st.foe.Uin = rp.Owner
			changed = true
		}
	}
	// 战报里的全队身份:补名字/基础ID/等级,未入册的按归属归队(观战中途缺的替补也能显示)。
	for _, rp := range pets {
		dst := pvpReportSide(st, rp.PetID, byID)
		if dst == nil {
			continue
		}
		before := len(dst.Pets)
		mergePvpTeam(dst, pvpTeam{Pets: []pvpPet{{
			PetID: rp.PetID, Name: rp.Name, Base: rp.Base, Lv: rp.Lv, Mut: rp.Mut,
		}}})
		if len(dst.Pets) != before {
			meteorLogLine("PVP OPREPORT pet id=%d(%q) owner=%d side=%d → %s",
				rp.PetID, rp.Name, rp.Owner, rp.Side, pvpReportSideName(st, dst))
			changed = true
		}
	}
	// 按战报顺序重放换宠:最后一条即当前出战。
	// 实时包已经给出该侧出战宠时不要回放:Tab 战报是历史快照,按 Tab 的时机会把
	// 面板切回上一只(表现为当前状态被清掉)。只有该侧还没有出战宠、或实时出战宠
	// 已经阵亡等待换新时,才采用战报的换宠结果。
	deadActive := func(id int32) bool {
		if id == 0 {
			return false
		}
		hp, ok := st.hp[id]
		return ok && hp == 0
	}
	allowMe := st.meActive == 0 || st.meDown || deadActive(st.meActive)
	allowFoe := st.foeActive == 0 || st.foeDown || deadActive(st.foeActive)
	for _, c := range changes {
		dst := pvpReportSide(st, c.Up, byID)
		if dst == nil {
			dst = pvpReportSide(st, c.Down, byID)
		}
		if dst == nil {
			meteorLogLine("PVP OPREPORT change? round=%d down=%d up=%d(归属未知,跳过)", c.Round, c.Down, c.Up)
			continue
		}
		if (dst == &st.me && !allowMe) || (dst == &st.foe && !allowFoe) {
			meteorLogLine("PVP OPREPORT change round=%d up=%d(实时已出战,跳过)", c.Round, c.Up)
			continue
		}
		if !pvpTeamHas(*dst, c.Up) {
			rp := byID[c.Up]
			mergePvpTeam(dst, pvpTeam{Pets: []pvpPet{{
				PetID: c.Up, Name: rp.Name, Base: rp.Base, Lv: rp.Lv, Mut: rp.Mut,
			}}})
		}
		if dst == &st.me {
			st.meActive = c.Up
			st.meDown = false
		} else {
			st.foeActive = c.Up
			st.foeDown = false
		}
		meteorLogLine("PVP OPREPORT change round=%d down=%d up=%d(%q) → %s 出战",
			c.Round, c.Down, c.Up, byID[c.Up].Name, pvpReportSideName(st, dst))
		changed = true
	}
	return changed
}

// pvpReportSide 判断战报 pet_id 属于哪一侧:已入册优先(不跨侧搬迁),
// 再看 owner_uin 是否等于某侧已知 uin,最后用 side(0=player_team→me,1→foe)。
func pvpReportSide(st *pvpState, petID int32, byID map[int32]pvpReportPet) *pvpTeam {
	if st == nil || petID == 0 {
		return nil
	}
	if pvpTeamHas(st.me, petID) {
		return &st.me
	}
	if pvpTeamHas(st.foe, petID) {
		return &st.foe
	}
	rp, ok := byID[petID]
	if !ok {
		return nil
	}
	if rp.Owner != 0 {
		switch {
		case st.me.Uin != 0 && rp.Owner == st.me.Uin:
			return &st.me
		case st.foe.Uin != 0 && rp.Owner == st.foe.Uin:
			return &st.foe
		}
	}
	if rp.Side == 0 {
		return &st.me
	}
	return &st.foe
}

// pvpReportSideName 日志用:返回队伍在面板上的名称(不打印完整队伍)。
func pvpReportSideName(st *pvpState, team *pvpTeam) string {
	if team == &st.me {
		return "me"
	}
	return "foe"
}

// pvpMergePetInfos 全树扫描消息里的 battle_pet_info 节点:已入册宠补四维/技能;
// 未入册的 pet_id 不猜号段(实测双方号段每局互换),仅当恰有一侧阵亡时
// (死亡换宠常不发 change_pet)把新宠归入该侧并设为出战。返回是否有变化。
// fullTeam=true 用于 0x131a 回合重发(含双方全部队员):只给已入册宠补数据,
// 未入册的不归队(否则整队替补会被误归到阵亡侧)。
func pvpMergePetInfos(st *pvpState, pd protoreflect.Message, fullTeam bool) bool {
	changed := false
	walkMessage(pd, 0, true, func(_ protoreflect.Name, pm protoreflect.Message) bool {
		u := pvpPetFromLeaves(collectLeaves(pm, 0))
		enrichPvpPet(&u, pm)
		if u.PetID == 0 {
			return true
		}
		// 敌我归属只认已入册的 pet_id;未入册的不猜号段(实测双方 pet_id
		// 号段每局互换),由 change_pet(player_id)/死亡标记/施法目标归队。
		switch {
		case pvpTeamHas(st.me, u.PetID):
			mergePvpTeam(&st.me, pvpTeam{Pets: []pvpPet{u}})
			changed = true
		case pvpTeamHas(st.foe, u.PetID):
			mergePvpTeam(&st.foe, pvpTeam{Pets: []pvpPet{u}})
			changed = true
		case fullTeam:
			// 回合重发里的未入册宠(可能是对方还没上场的队员):只记日志,不归队。
			meteorLogLine("PVP PET? id=%d(%q) pos=%d sk=%v(回合重发,未入册)", u.PetID, u.Name, u.Pos, u.Skills)
		case st.foeDown && !st.meDown:
			meteorLogLine("PVP FOEPET dead-swap id=%d(%q)(敌方阵亡换宠归队)", u.PetID, u.Name)
			mergePvpTeam(&st.foe, pvpTeam{Pets: []pvpPet{u}})
			st.foeActive = u.PetID
			st.foeDown = false
			changed = true
		case st.meDown && !st.foeDown:
			meteorLogLine("PVP MEPET dead-swap id=%d(%q)(我方阵亡换宠归队)", u.PetID, u.Name)
			mergePvpTeam(&st.me, pvpTeam{Pets: []pvpPet{u}})
			st.meActive = u.PetID
			st.meDown = false
			changed = true
		default:
			meteorLogLine("PVP PET? id=%d(%q) pos=%d attr=%d/%d/%d/%d sk=%v(未入册,待归队)",
				u.PetID, u.Name, u.Pos, u.Hp, u.Patk, u.Matk, u.Spd, u.Skills)
		}
		return true
	}, "battle_pet_info")
	return changed
}

// pvpPerform 0x1324:pet_sync_info 按 pet_id 同步血量;battle_skill_cast 标记行动方
// 为出战宠;change_pet 换上新入场的宠并入对应队伍。
func (p *Pipeline) pvpPerform(st *pvpState, m capture.Message, acc string) {
	if !st.inBattle && !st.spectating {
		return
	}
	pd := p.parseBattle(m.Opcode, m.AppBody)
	if pd == nil {
		return
	}
	if r := firstInt(pd, "round"); r != 0 && r != st.round {
		pvpEvilDecay(st) // 上一回合结束的扣级
		st.round = r     // PVP 回合数随 0x13fc 行动结算下发
		// 行动结算先于下一条 0x131a 推进回合时,上一回合的技能位新鲜标记作废,
		// 否则下一回合会误把断流侧当成服务器仍有技能位。
		for _, team := range []*pvpTeam{&st.me, &st.foe} {
			for i := range team.Pets {
				team.Pets[i].SkillPosFresh = false
			}
		}
	}
	changed := false
	deadNow := map[int32]bool{} // 本条消息内阵亡的宠,供 7100370 击杀+20 判定
	for _, s := range collectPvpHpSync(pd) {
		if st.hp[s.petID] != s.result {
			st.hp[s.petID] = s.result
			changed = true
		}
		if s.result == 0 {
			pvpMarkDead(st, s.petID) // 血量同步到 0 即阵亡
			deadNow[s.petID] = true
		}
	}
	for _, d := range collectPvpDeaths(pd) {
		pvpMarkDead(st, d.target)
		deadNow[d.target] = true
	}
	if pvpMergePetInfos(st, pd, false) {
		changed = true
	}
	if pvpMergeSkillPosChanges(st, pd) {
		changed = true
	}
	// CHANGE 先于 CAST:换宠消息带 owner+名字是权威归属,须先把新宠入到正确一侧;
	// 否则同消息里新宠的入场被动(caster=新宠)会按残留阵亡标记被误归到对面(串队)。
	for _, c := range collectPvpChangePets(pd) {
		meteorLogLine("PVP CHANGE owner=%d me=%d foe=%d pet=%d(%q) pos=%d sk=%v",
			c.Owner, st.me.Uin, st.foe.Uin, c.Pet.PetID, c.Pet.Name, c.Pet.Pos, c.Pet.Skills)
		if c.Owner == st.me.Uin {
			if st.meActive != 0 && st.meActive != c.Pet.PetID {
				pvpSnowmanLeave(st, st.meActive) // 下场清空大雪球进度
			}
			mergePvpTeam(&st.me, pvpTeam{Pets: []pvpPet{c.Pet}})
			if c.Pet.PetID != 0 {
				st.meActive = c.Pet.PetID // 换上新宠即当前出战
			}
			st.meDown = false
		} else if c.Owner == st.foe.Uin || c.Owner == 0 {
			if st.foeActive != 0 && st.foeActive != c.Pet.PetID {
				pvpSnowmanLeave(st, st.foeActive) // 下场清空大雪球进度
			}
			mergePvpTeam(&st.foe, pvpTeam{Pets: []pvpPet{c.Pet}})
			if c.Pet.PetID != 0 {
				st.foeActive = c.Pet.PetID
			}
			st.foeDown = false
		} else {
			continue
		}
		changed = true
	}
	for _, c := range p.collectPvpSkillCasts(pd) {
		meteorLogLine("PVP CAST caster=%d uin=%d target=%d skill=%d", c.caster, c.uin, c.target, c.skillID)
		p.pvpMarkActor(st, c.caster, c.uin, c.target)
		// 绵里藏针:上回合未用攻击技能时永久+20。条件必须在本次施法覆盖 lastSkill 前判断。
		noAtk := p.pvpNoAtkThisRound(st, c.caster)
		pvpRecordCastSkill(st, c, st.round) // 0x1324 实时行动
		// 恶龙的奢望配套技能 7100370:击败敌方自己等级+20(伪等级同步回补)。
		if c.skillID == pvpEvilDragonKillSkill && deadNow[c.target] {
			if _, ok := st.evilLv[c.caster]; ok {
				st.evilLv[c.caster] += 20
			}
		}
		if !c.passive && st.burstPending != nil && st.burstPending[c.caster] {
			p.pvpRecordBurst(st, c.caster, c.skillID) // 累计一次已生效的迸发(雷暴全队计数用)
			st.burstPending[c.caster] = false         // 首次行动已用掉,后续技能不再有迸发
		}
		// 永久成长类(绵里藏针 gm=9):本次施法满足条件即累计 1 次加大永久威力。
		if sb, ok := p.db.SkillBattleOf(c.skillID); ok && sb.GMode == 9 && !c.passive && noAtk {
			if st.noAtkGrow == nil {
				st.noAtkGrow = map[int32]map[int32]int32{}
			}
			if st.noAtkGrow[c.caster] == nil {
				st.noAtkGrow[c.caster] = map[int32]int32{}
			}
			st.noAtkGrow[c.caster][c.skillID]++
		}
		// 黑加尔「一意孤行」:本次用了「选择」技能且不在冷却中 → 额外释放一次,
		// 记录触发回合(下一回合不触发,隔一回合后才能再次触发)。
		if sb, ok := p.db.SkillBattleOf(c.skillID); ok && sb.ForkSkill && !c.passive &&
			p.pvpChoiceRepeatCastReady(st, c.caster) {
			if u := pvpPetOf(st, c.caster); u != nil &&
				p.pvpTraitActive(u, "一意孤行", pvpChoiceRepeatBuffIDs) {
				if st.choiceRepeatRound == nil {
					st.choiceRepeatRound = map[int32]int32{}
				}
				st.choiceRepeatRound[c.caster] = st.round
			}
		}
		// 双方施法计数(「每次使用后威力+N」「每用其他系技能+N」类预估用;
		// 0x131a 的回放不重复计,被动触发不算主动使用)。
		if c.skillID != 0 && !c.passive {
			p.pvpRecordSnowman(st, c.caster, c.skillID)
			if st.casts == nil {
				st.casts = map[int32]map[int32]int32{}
			}
			if st.casts[c.caster] == nil {
				st.casts[c.caster] = map[int32]int32{}
			}
			st.casts[c.caster][c.skillID]++
			if sb, ok := p.db.SkillBattleOf(c.skillID); ok {
				if el := pvpEffectiveElem(st, c.skillID, sb.Elem); el != 0 {
					if st.elemCasts == nil {
						st.elemCasts = map[int32]map[int32]int32{}
					}
					if st.elemCasts[c.caster] == nil {
						st.elemCasts[c.caster] = map[int32]int32{}
					}
					st.elemCasts[c.caster][el]++ // 分系计数(天光按当前天气系别)
				}
			}
		}
	}
	p.pvpTrackEvilDragon(st)
	if changed {
		p.pushPvp(st, m.Time, acc, "battle")
	}
}

// pvpFinish 0x132c:战斗结束,广播结算态。
func (p *Pipeline) pvpFinish(st *pvpState, m capture.Message, acc string) {
	if !st.inBattle && !st.spectating {
		return
	}
	st.inBattle, st.spectating = false, false
	p.pushPvp(st, m.Time, acc, "done")
}

// pvpDetect 解双方队伍并判 PVP:敌方有真实玩家 uin(非零且非己方)即成立,
// 同时把队伍数据写进 st。命中时打一行探针日志(battle_mode/uin/昵称/单位数)。
func (p *Pipeline) pvpDetect(st *pvpState, pd protoreflect.Message, acc string) bool {
	me, okMe := collectPvpTeam(pd, "player_team")
	foe, okFoe := collectPvpTeam(pd, "enemy_team")
	if !okMe || !okFoe {
		return false
	}
	if foe.Uin == 0 || foe.Uin == me.Uin {
		return false // PVE:敌方是怪物/NPC(role_uin=0)
	}
	if uid, ok := uidFromAcc(acc); ok && int32(uid) == foe.Uin {
		return false // 观战/异常:敌方竟是自己
	}
	// 大师局:敌方完整 6 只(含技能)在 init_info.others 下发,enemy_team 只带首发,
	// 校验归属(others 的 uin 为 0 或等于敌方 uin)后并入敌方队。
	pvpMergeOthers(pd, &foe)
	st.me, st.foe, st.inBattle = me, foe, true
	meteorLogLine("PVP ENTER mode=%d me=%d(%q,%d只) foe=%d(%q,%d只)",
		st.mode, me.Uin, me.Name, len(me.Pets), foe.Uin, foe.Name, len(foe.Pets))
	return true
}

// pvpMergeOthers 把 init_info.others(大师局敌方完整队伍,含 6 只宠与技能)并入敌方队。
// others 的 role_uin 为 0(未下发)或等于 foe.Uin 才并;对不上只打日志不动数据。
func pvpMergeOthers(pd protoreflect.Message, foe *pvpTeam) {
	oth, ok := collectPvpTeam(pd, "others")
	if !ok || len(oth.Pets) == 0 {
		return
	}
	if oth.Uin != 0 && oth.Uin != foe.Uin {
		meteorLogLine("PVP OTHERS uin=%d 与敌方(%d)不符,不并入(%d只)", oth.Uin, foe.Uin, len(oth.Pets))
		return
	}
	meteorLogLine("PVP OTHERS uin=%d %d只→并入敌方(foe=%d)", oth.Uin, len(oth.Pets), foe.Uin)
	mergePvpTeam(foe, oth)
}

// collectPvpTeam 在战斗消息树里找 want(player_team/enemy_team)子树并聚合队伍数据。
func collectPvpTeam(pd protoreflect.Message, want string) (pvpTeam, bool) {
	var team pvpTeam
	found := false
	walkMessage(pd, 0, true, func(_ protoreflect.Name, role protoreflect.Message) bool {
		leaves := collectLeaves(role, 0)
		var t pvpTeam
		for _, l := range leaves {
			switch l.name {
			case "role_uin":
				if t.Uin == 0 {
					t.Uin = l.ival
				}
			case "name":
				if t.Name == "" && l.text != "" {
					t.Name = l.text // base.name 在直属字段序最先,即玩家昵称
				}
			}
		}
		// 上阵精灵:pets(BattlePetInfo)同株聚合 inside.pet_id 与 common(PetData)属性,
		// 再直读 battle_inside_pet_info 补出战位/四维/4 技能。
		walkMessage(role, 0, true, func(_ protoreflect.Name, pm protoreflect.Message) bool {
			u := pvpPetFromLeaves(collectLeaves(pm, 0))
			enrichPvpPet(&u, pm)
			if u.Name != "" || u.Gid != 0 {
				t.Pets = append(t.Pets, u)
			}
			return true
		}, "pets")
		// 携带道具:items(BattleItemInfo)直读 item_conf_id/num/is_equipped。
		walkMessage(role, 0, true, func(_ protoreflect.Name, pm protoreflect.Message) bool {
			conf, ok := pvpInt32(pm, "item_conf_id")
			if !ok {
				return true
			}
			it := pvpItem{ConfID: conf}
			if n, ok := pvpInt32(pm, "num"); ok {
				it.Num = n
			}
			if f := pm.Descriptor().Fields().ByName("is_equipped"); f != nil && pm.Has(f) {
				it.Eq = pm.Get(f).Bool()
			}
			seen := false
			for _, o := range t.Items {
				if o.ConfID == it.ConfID {
					seen = true
					break
				}
			}
			if !seen {
				t.Items = append(t.Items, it)
			}
			return true
		}, "items")
		team, found = t, true
		return false // 每侧只有一个 team 节点,取到即停
	}, want)
	return team, found
}

// pvpPetFromLeaves 从 BattlePetInfo 展平的叶字段聚出一只精灵快照
// (pet_id 来自 battle_inside_pet_info,其余来自 battle_common_pet_info;同名叶首个非零值优先)。
func pvpPetFromLeaves(ls []leaf) pvpPet {
	var u pvpPet
	for _, l := range ls {
		switch l.name {
		case "pet_id":
			if u.PetID == 0 {
				u.PetID = l.ival
			}
		case "gid":
			if u.Gid == 0 {
				u.Gid = l.ival
			}
		case "name":
			if u.Name == "" && l.text != "" {
				u.Name = l.text
			}
		case "base_conf_id":
			if u.Base == 0 {
				u.Base = l.ival
			}
		case "mutation_type":
			if u.Mut == 0 {
				u.Mut = l.ival
			}
		case "blood_id":
			if u.Blood == 0 {
				u.Blood = l.ival
			}
		case "level":
			if u.Lv == 0 {
				u.Lv = l.ival
			}
		case "nature":
			if u.Nature == 0 {
				u.Nature = l.ival
			}
		case "speed_min":
			if u.SpdMin == 0 {
				u.SpdMin = l.ival
			}
		case "speed_max":
			if u.SpdMax == 0 {
				u.SpdMax = l.ival
			}
		case "energy":
			if !u.HasEnergy {
				u.Energy, u.HasEnergy = l.ival, true
			}
		}
	}
	return u
}

// enrichPvpPet 直读 BattlePetInfo.battle_inside_pet_info 的出战位(pos)、
// 四维(battle_attr 按属性下标:1 生命 2 物攻 3 魔攻 6 速度)与当前 4 技能
// (skill_round_data 中 type==1 者;id=技能id*100,优先取 skill_id 字段)。
func enrichPvpPet(u *pvpPet, pm protoreflect.Message) {
	fd := pm.Descriptor().Fields().ByName("battle_inside_pet_info")
	if fd == nil || !pm.Has(fd) {
		return
	}
	bi := pm.Get(fd).Message()
	if pf := bi.Descriptor().Fields().ByName("pos"); pf != nil && bi.Has(pf) {
		u.Pos, u.HasPos = int32(bi.Get(pf).Int()), true
	}
	if af := bi.Descriptor().Fields().ByName("battle_attr"); af != nil {
		al := bi.Get(af).List()
		at := func(i int) int32 {
			if i < al.Len() {
				return int32(al.Get(i).Int())
			}
			return 0
		}
		u.Hp, u.Patk, u.Matk, u.Spd = at(1), at(2), at(3), at(6)
		u.Pdef, u.Mdef = at(4), at(5)
	}
	// 敌方双防常被服务器在 battle_attr 里抹成 0,但 battle_common_pet_info
	// 的 attribute_info 仍带个体/努力后的实际面板(base_value+effort_add)。
	if cf := pm.Descriptor().Fields().ByName("battle_common_pet_info"); cf != nil && pm.Has(cf) {
		cm := pm.Get(cf).Message()
		if af := cm.Descriptor().Fields().ByName("attribute_info"); af != nil && cm.Has(af) {
			ai := cm.Get(af).Message()
			u.PdefAttr = pvpAttrActual(ai, "defense")
			u.MdefAttr = pvpAttrActual(ai, "special_defense")
		}
	}
	skills := []int32{}
	extras := []int32{}
	extraPos := map[int32]int32{}
	sdm := map[int32]int32{}
	scost := map[int32]int32{}
	scast := map[int32]int32{}
	srestraint := map[int32]int32{}
	spos := map[int32]int32{}
	// 取念/复写等会同时下发「原技能(禁用)+ 复制出的技能」,两者占同一个 pos;
	// 按 change_src_skill 找出被替换的原技能,技能栏显示复制后的技能。
	replaced := map[int32]int32{}
	copiedFrom := map[int32]int32{}
	if f := bi.Descriptor().Fields().ByName("skill_round_data"); f != nil && bi.Has(f) {
		l := bi.Get(f).List()
		for i := 0; i < l.Len(); i++ {
			sm := l.Get(i).Message()
			if tf := sm.Descriptor().Fields().ByName("type"); tf != nil && int32(sm.Get(tf).Uint()) != 1 {
				continue
			}
			src, _ := pvpInt32(sm, "change_src_skill")
			if src == 0 {
				continue
			}
			if src%100 == 0 {
				src /= 100 // change_src_skill 与 skill_id 一样可能带 ×100 后缀
			}
			dst := pvpSkillID(sm)
			if src != 0 && dst != 0 {
				replaced[src] = dst
				copiedFrom[dst] = src
			}
		}
	}
	hasID := func(list []int32, id int32) bool {
		for _, v := range list {
			if v == id {
				return true
			}
		}
		return false
	}
	addSkills := func(field protoreflect.Name, withPos bool) {
		f := bi.Descriptor().Fields().ByName(field)
		if f == nil || !bi.Has(f) {
			return
		}
		l := bi.Get(f).List()
		for i := 0; i < l.Len(); i++ {
			sm := l.Get(i).Message()
			tf := sm.Descriptor().Fields().ByName("type")
			if tf != nil && int32(sm.Get(tf).Uint()) != 1 {
				continue // 1=出战技能位;2/4/7 为愿力/聚能/普攻,不收
			}
			id := pvpSkillID(sm)
			if id == 0 {
				continue
			}
			if dst, ok := replaced[id]; ok && dst != id {
				continue // 原技能被复制技能替换,同 pos 的复制条目稍后加入
			}
			posVal, hasPos := int32(0), false
			if withPos {
				posVal, hasPos = pvpInt32(sm, "pos")
			}
			seen := hasID(skills, id)
			// 夺目等额外技能:当前快照里 pos 5~7(或无 pos 的第 5+ 个 type1),
			// 单独放 ExtraSkills,不占用 1~4 号位。
			if withPos && ((hasPos && posVal >= 5 && posVal <= 7) ||
				(!hasPos && len(skills) >= 4)) {
				if seen || hasID(extras, id) || len(extras) >= 3 {
					// 已在主技能/额外列表里,或额外技能已满;继续收集其元数据
				} else {
					extras = append(extras, id)
					if hasPos {
						extraPos[id] = posVal
					}
				}
			} else if !seen && len(skills) < 4 { // 同一技能可能占多条,去重防重复图标
				skills = append(skills, id)
				seen = true
			}
			if withPos && seen && hasPos && posVal >= 1 && posVal <= 4 {
				spos[id] = posVal
			}
			if dmg := pvpSkillDamage(sm); dmg > 0 {
				sdm[id] = dmg
			}
			// 当前技能列表里的能耗 0 也是有效值(被减到 0),不能因 proto3 缺省而丢掉;
			// 历史 used_original_skill 不作为当前能耗来源,只收显式非零值。
			if withPos {
				if v, ok := pvpInt32Value(sm, "cost_energy"); ok {
					scost[id] = v
				}
			} else if v, ok := pvpInt32(sm, "cost_energy"); ok {
				scost[id] = v
			}
			if v, ok := pvpInt32(sm, "cast_cnt"); ok {
				scast[id] = v
			}
			if rf := sm.Descriptor().Fields().ByName("restraint_types"); rf != nil && sm.Has(rf) {
				rl := sm.Get(rf).List()
				for i := 0; i < rl.Len(); i++ {
					if v, ok := pvpInt32(rl.Get(i).Message(), "restraint_type"); ok {
						srestraint[id] = v // 单目标 PVP 取最后一个结果
					}
				}
			}
		}
	}
	addSkills("skill_round_data", true)
	// 当前技能位是完整 4 技能快照时,后续合并按号位整体替换;历史技能只用于
	// 当前快照不完整(主要敌方的 used_original_skill)时补充。
	u.SkillsFull = len(skills) >= 4
	// 敌方 only 下发已用过的技能(used_original_skill),未用技能不会提前出现。
	addSkills("used_original_skill", false)
	// 额外技能按 pos 5~7 排序;无 pos 的保持下发顺序。
	if len(extras) > 1 {
		allPos := true
		for _, id := range extras {
			if extraPos[id] == 0 {
				allPos = false
				break
			}
		}
		if allPos {
			sort.SliceStable(extras, func(i, j int) bool {
				return extraPos[extras[i]] < extraPos[extras[j]]
			})
		}
	}
	if len(skills) > 0 {
		u.Skills = skills
	}
	if u.SkillsFull || len(extras) > 0 {
		u.ExtraSkills = extras
	}
	if len(sdm) > 0 {
		u.SkillDamage = sdm
	}
	if len(scost) > 0 {
		u.SkillCost = scost
	}
	if len(scast) > 0 {
		u.SkillCastCnt = scast
	}
	if len(srestraint) > 0 {
		u.SkillRestraint = srestraint
	}
	if len(spos) > 0 {
		u.SkillPos = spos
		u.SkillPosFresh = true
	}
	if len(copiedFrom) > 0 {
		u.SkillCopiedFrom = copiedFrom
	}
	// buffs:每层 BattleBuffInfo 带 buff_id(即 BUFF_CONF id)与 stack(层数),
	// 伤害预估的攻防等级/技能威力/减伤乘区据此结算。
	if bf := bi.Descriptor().Fields().ByName("buffs"); bf != nil {
		bl := bi.Get(bf).List()
		var bs []pvpBuff
		for i := 0; i < bl.Len(); i++ {
			bm := bl.Get(i).Message()
			var id, stack int32
			if f := bm.Descriptor().Fields().ByName("buff_id"); f != nil {
				id = int32(bm.Get(f).Uint())
			}
			if f := bm.Descriptor().Fields().ByName("stack"); f != nil {
				stack = int32(bm.Get(f).Uint())
			}
			if id != 0 {
				// 同一 buff_id 若被拆成多条下发,合并层数:保证每只宠每个 buff 只出一枚徽章。
				merged := false
				for j := range bs {
					if bs[j].ID == id {
						bs[j].Stack += stack
						merged = true
						break
					}
				}
				if !merged {
					bs = append(bs, pvpBuff{ID: id, Stack: stack})
				}
			}
		}
		if len(bs) > 0 {
			u.Buffs = bs
		}
	}
}

// pvpSkillID 从 skill_round_data / used_original_skill 条目取技能 id:
// 优先 skill_id,旧结构用 id/100。
func pvpSkillID(sm protoreflect.Message) int32 {
	var id int32
	if f := sm.Descriptor().Fields().ByName("skill_id"); f != nil {
		id = int32(sm.Get(f).Uint())
	}
	if id == 0 {
		if f := sm.Descriptor().Fields().ByName("id"); f != nil {
			id = int32(sm.Get(f).Uint()) / 100
		}
	}
	return id
}

// pvpSkillDamage 汇总一条技能记录的 damage_params(多目标求和);0=未造成伤害。
// 注意:这是服务器下发的伤害预览参数,不是实际扣血。
func pvpSkillDamage(sm protoreflect.Message) int32 {
	f := sm.Descriptor().Fields().ByName("damage_params")
	if f == nil || !sm.Has(f) {
		return 0
	}
	l := sm.Get(f).List()
	var total int32
	for i := 0; i < l.Len(); i++ {
		if v, ok := pvpInt32(l.Get(i).Message(), "damage_param"); ok && v > 0 {
			total += v
		}
	}
	return total
}

// mergePvpTeam 把 src 并入 dst:同宠(pet_id 或 gid 相同)逐字段补空,新宠追加
// (换上新入场的宠、回合里补发的队友都走这里)。pos/四维/技能以最新非空值覆盖。
func mergePvpTeam(dst *pvpTeam, src pvpTeam) {
	if dst.Uin == 0 {
		dst.Uin = src.Uin
	}
	if dst.Name == "" {
		dst.Name = src.Name
	}
	// 道具按 conf_id 合并:已有者以最新 num/装备态覆盖,新道具追加。
	for _, it := range src.Items {
		replaced := false
		for i := range dst.Items {
			if dst.Items[i].ConfID == it.ConfID {
				dst.Items[i] = it
				replaced = true
				break
			}
		}
		if !replaced {
			dst.Items = append(dst.Items, it)
		}
	}
	for _, u := range src.Pets {
		found := false
		for i := range dst.Pets {
			d := &dst.Pets[i]
			if (u.PetID != 0 && d.PetID == u.PetID) || (u.Gid != 0 && d.Gid == u.Gid) {
				if d.PetID == 0 {
					d.PetID = u.PetID
				}
				if d.Gid == 0 {
					d.Gid = u.Gid
				}
				if d.Name == "" {
					d.Name = u.Name
				}
				if d.Base == 0 {
					d.Base = u.Base
				}
				if d.Mut == 0 {
					d.Mut = u.Mut
				}
				if d.Blood == 0 {
					d.Blood = u.Blood
				}
				if d.Lv == 0 {
					d.Lv = u.Lv
				}
				if d.Nature == 0 {
					d.Nature = u.Nature
				}
				if u.HasPos {
					d.Pos, d.HasPos = u.Pos, true
				}
				if u.SkillPosFresh {
					d.SkillPosFresh = true
				}
				if u.Hp != 0 {
					d.Hp = u.Hp
				}
				if u.Patk != 0 {
					d.Patk = u.Patk
				}
				if u.Matk != 0 {
					d.Matk = u.Matk
				}
				if u.Pdef != 0 {
					d.Pdef = u.Pdef
				}
				if u.Mdef != 0 {
					d.Mdef = u.Mdef
				}
				if u.PdefAttr != 0 {
					d.PdefAttr = u.PdefAttr
				}
				if u.MdefAttr != 0 {
					d.MdefAttr = u.MdefAttr
				}
				if u.Spd != 0 {
					d.Spd = u.Spd
				}
				if u.SpdMin != 0 {
					d.SpdMin = u.SpdMin
				}
				if u.SpdMax != 0 {
					d.SpdMax = u.SpdMax
				}
				if u.HasEnergy {
					d.Energy, d.HasEnergy = u.Energy, true
				}
				if len(u.Skills) > 0 {
					if u.SkillsFull {
						// 完整当前技能位:借用/取念/隐藏条款换技能后按新列表整体替换,
						// 不能与旧列表做并集,否则旧技能会永远留在网页上。
						d.Skills = append([]int32{}, u.Skills...)
						d.SkillsFull = true
						// 取念/复写每回合可能换复制对象:随完整快照整体替换(无复制时清空旧映射)。
						d.SkillCopiedFrom = u.SkillCopiedFrom
						// 夺目额外技能同样以当前快照为准;没有额外技能时清空旧值。
						d.ExtraSkills = append([]int32{}, u.ExtraSkills...)
					} else {
						d.Skills = mergePvpSkills(d.Skills, u.Skills) // 增量下发,并集累积
						d.SkillsFull = false
						if len(u.SkillCopiedFrom) > 0 {
							if d.SkillCopiedFrom == nil {
								d.SkillCopiedFrom = map[int32]int32{}
							}
							for k, v := range u.SkillCopiedFrom {
								d.SkillCopiedFrom[k] = v
							}
						}
						if len(u.ExtraSkills) > 0 {
							d.ExtraSkills = mergePvpSkillList(d.ExtraSkills, u.ExtraSkills, 3)
						}
					}
				}
				// buffs 每回合随 battle_pet_info 全量重发:未下发即当前无 buff(换宠清空)。
				// 不能只在非空时覆盖,否则回场宠会残留换宠前已失效的力增/魔增。
				// 击鼓传花/天鹅洁癖继承场景服务器会为新宠下发 buffs,自然保留。
				d.Buffs = u.Buffs
				if len(u.SkillDamage) > 0 {
					if d.SkillDamage == nil {
						d.SkillDamage = map[int32]int32{}
					}
					for k, v := range u.SkillDamage {
						d.SkillDamage[k] = v
					}
				}
				if len(u.SkillCost) > 0 {
					if d.SkillCost == nil {
						d.SkillCost = map[int32]int32{}
					}
					for k, v := range u.SkillCost {
						d.SkillCost[k] = v
					}
				}
				if len(u.SkillPos) > 0 { // 技能位是当前 4 技能的完整快照,位置变化须整体替换
					d.SkillPos = u.SkillPos
				}
				if len(u.SkillRestraint) > 0 {
					if d.SkillRestraint == nil {
						d.SkillRestraint = map[int32]int32{}
					}
					for k, v := range u.SkillRestraint {
						d.SkillRestraint[k] = v
					}
				}
				if len(u.SkillCastCnt) > 0 {
					if d.SkillCastCnt == nil {
						d.SkillCastCnt = map[int32]int32{}
					}
					if d.SkillResponses == nil {
						d.SkillResponses = map[int32]int32{}
					}
					for k, v := range u.SkillCastCnt {
						old := d.SkillCastCnt[k]
						if v > old && u.SkillRestraint[k] == 1 {
							d.SkillResponses[k]++
						}
						d.SkillCastCnt[k] = v
					}
				}
				found = true
				break
			}
		}
		if !found {
			dst.Pets = append(dst.Pets, u)
		}
	}
}

// mergePvpSkills 技能并集合并(去重、上限 4):回合末 data_update 是增量下发,
// 同一宠的技能分多回合陆续到达,须累积而非覆盖。
func mergePvpSkills(old, add []int32) []int32 {
	return mergePvpSkillList(old, add, 4)
}

// mergePvpSkillList 是技能并集合并的通用版本(limit=4 主技能,3 额外技能)。
func mergePvpSkillList(old, add []int32, limit int) []int32 {
	if len(add) == 0 {
		return old
	}
	if len(old) == 0 {
		if len(add) > limit {
			return add[:limit]
		}
		return add
	}
	out := append([]int32{}, old...)
	for _, s := range add {
		if len(out) >= limit {
			break
		}
		seen := false
		for _, o := range out {
			if o == s {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, s)
		}
	}
	return out
}

type pvpChangePet struct {
	Owner int32 // change_pet.player_id(归属玩家 uin)
	Pet   pvpPet
}

// collectPvpChangePets 提取 sync_data.change_pet 换上新入场的宠(BattleChangePet)。
func collectPvpChangePets(m protoreflect.Message) []pvpChangePet {
	var out []pvpChangePet
	walkMessage(m, 0, true, func(_ protoreflect.Name, msg protoreflect.Message) bool {
		var owner int32
		ls := collectLeaves(msg, 0)
		for _, l := range ls {
			if l.name == "player_id" && owner == 0 {
				owner = l.ival
			}
		}
		pet := pvpPetFromLeaves(ls)
		if bf := msg.Descriptor().Fields().ByName("battle_pet_info"); bf != nil && msg.Has(bf) {
			enrichPvpPet(&pet, msg.Get(bf).Message()) // 换宠也带 inside 信息:补出战位/四维/技能
		}
		if pet.Name != "" || pet.Gid != 0 {
			out = append(out, pvpChangePet{Owner: owner, Pet: pet})
		}
		return true
	}, "change_pet")
	return out
}

type pvpHpSync struct {
	petID  int32
	result int32
}

type pvpSkillCast struct {
	caster  int32 // battle_skill_cast.caster_id,即上阵宠 pet_id
	uin     int32 // battle_skill_cast.caster_uin,施法者归属玩家 uin(实测服务器恒发 0,不可靠)
	target  int32 // battle_skill_cast.target_id,被攻击宠 pet_id(未知 caster 归队的反推依据)
	skillID int32
	passive bool // type=SPT_PASSIVE(2):被动触发,不消耗迸发的“首次行动”
}

// collectPvpSkillCasts 提取 perform_cmd.perform_info.skill_cast 的施法记录。
// 只读 BattleSkillCast 的直属字段:嵌套子树里还有技能实例 id(=技能id×100),
// 用 collectLeaves 会误取成 704020000 这类值,导致按技能id累计的成长次数失效。
func (p *Pipeline) collectPvpSkillCasts(m protoreflect.Message) []pvpSkillCast {
	var out []pvpSkillCast
	walkMessage(m, 0, true, func(_ protoreflect.Name, msg protoreflect.Message) bool {
		if msg.Descriptor().FullName() != "Next.BattleSkillCast" {
			return true
		}
		caster, ok := pvpInt32Any(msg, "caster_id")
		if !ok || caster == 0 {
			return true
		}
		target, _ := pvpInt32Any(msg, "target_id")
		uin, _ := pvpInt32Any(msg, "caster_uin")
		skill, _ := pvpInt32Any(msg, "skill_id")
		kind, _ := pvpInt32Any(msg, "type")
		// 实测 skill_id 常为技能id×100;能按原值查到就用原值,否则去掉两位。
		if skill != 0 {
			if _, found := p.db.SkillBattleOf(skill); !found && skill%100 == 0 {
				if _, found = p.db.SkillBattleOf(skill / 100); found {
					skill /= 100
				}
			}
		}
		out = append(out, pvpSkillCast{
			caster: caster, uin: uin, target: target, skillID: skill, passive: kind == 2,
		})
		return true
	}, "skill_cast")
	return out
}

type pvpDeath struct {
	target int32 // battle_dead_info.target_id,阵亡宠 pet_id
}

// collectPvpDeaths 提取 perform_info.dead_info 阵亡记录。
func collectPvpDeaths(m protoreflect.Message) []pvpDeath {
	var out []pvpDeath
	walkMessage(m, 0, true, func(_ protoreflect.Name, msg protoreflect.Message) bool {
		var target int32
		for _, l := range collectLeaves(msg, 0) {
			if l.name == "target_id" && target == 0 {
				target = l.ival
			}
		}
		if target != 0 {
			out = append(out, pvpDeath{target: target})
		}
		return true
	}, "dead_info")
	return out
}

// pvpMarkDead 标记阵亡宠所属侧为"等待换新宠"。死亡换宠常不发 change_pet,
// 新宠只以未知 pet_id 出现在 caster/battle_pet_info 里,靠此标记归队;
// 双方同时阵亡时无法唯一归队,需靠攻击目标反推。
func pvpMarkDead(st *pvpState, petID int32) {
	if petID == 0 {
		return
	}
	pvpSnowmanLeave(st, petID)
	if pvpTeamHas(st.me, petID) {
		if !st.meDown {
			meteorLogLine("PVP DEAD me pet=%d", petID)
			st.meDown = true
		}
	} else if pvpTeamHas(st.foe, petID) {
		if !st.foeDown {
			meteorLogLine("PVP DEAD foe pet=%d", petID)
			st.foeDown = true
		}
	}
}

// collectPvpHpSync 提取 pet_sync_info 里逐宠血量同步(pet_id + hp_result)。
func collectPvpHpSync(m protoreflect.Message) []pvpHpSync {
	var out []pvpHpSync
	walkMessage(m, 0, true, func(_ protoreflect.Name, msg protoreflect.Message) bool {
		var petID, result int32
		hasHp := false
		for _, l := range collectLeaves(msg, 0) {
			switch l.name {
			case "pet_id":
				petID = l.ival
			case "hp_result":
				hasHp = true
				result = l.ival
			}
		}
		if hasHp && petID != 0 {
			out = append(out, pvpHpSync{petID: petID, result: result})
		}
		return true
	}, "pet_sync_info")
	return out
}

// pushPvp 广播一条 PVP 实时状态(每侧仅输出当前出战宠)。
// 双方技能都附带对对方当前出战宠的预估伤害(公式见 gamedata/dmgcalc.go 头注)。
func (p *Pipeline) pushPvp(st *pvpState, t time.Time, acc, state string) {
	st.meActive = pickPvpActive(st.me, st.meActive)
	st.foeActive = pickPvpActive(st.foe, st.foeActive)
	// 出战宠的血量若还没收到同步,先按生命上限占位并写入 hp 表;这样它换下场后,
	// 场下仍能保留最后一次显示的血量,而不是变回未知。
	pvpFillActiveHp(st, &st.me, st.meActive)
	pvpFillActiveHp(st, &st.foe, st.foeActive)
	if st.burstPending == nil {
		st.burstPending = map[int32]bool{}
	}
	if st.entryRound == nil {
		st.entryRound = map[int32]int32{}
	}
	// 我方出战宠变化即记一次入场(落雷类「每次入场威力+N」预估用;首次出战计第 1 次)。
	if st.meActive != 0 && st.meActive != st.lastMeAct {
		st.entries[st.meActive]++
		st.entryRound[st.meActive] = st.round
		st.lastMeAct = st.meActive
		st.burstPending[st.meActive] = true // 新入场:迸发待首次行动触发
	}
	if st.foeActive != 0 && st.foeActive != st.lastFoeAct {
		st.entries[st.foeActive]++ // 双方都记入场次数:观战换视角后落雷等增长技能才接得上
		st.entryRound[st.foeActive] = st.round
		st.lastFoeAct = st.foeActive
		st.burstPending[st.foeActive] = true
	}
	// 敌方出战宠由存活转为阵亡即记一次击败(阳火增辉类「每次击败翻倍」预估用)。
	if st.foeDown && !st.lastFoeDn {
		st.kills++
	}
	st.lastFoeDn = st.foeDown
	// 双方都预估:观战换视角后另一侧的攻击/双防补齐,两边都能算出真实伤害。
	var meTgt, foeTgt *pvpDmgTarget
	if u := findPvpPet(st.foe, st.foeActive); u != nil {
		meTgt = p.pvpDmgTarget(u, st.hp[u.PetID])
	}
	if u := findPvpPet(st.me, st.meActive); u != nil {
		foeTgt = p.pvpDmgTarget(u, st.hp[u.PetID])
	}
	p.srv.Hub().Broadcast("pvp", acc, map[string]any{
		"ts":      t.Unix(),
		"state":   state, // inbattle | battle | done
		"in":      st.inBattle,
		"round":   st.round,
		"weather": pvpWeatherName(st.weather),
		"rain":    pvpIsRain(st.weather),
		"mode":    st.mode,
		"bid":     st.battleID, // 对局标识:前端据此判断是否新的一场
		"me":      p.pvpTeamPayload(st, st.me, st.hp, st.meActive, meTgt),
		"foe":     p.pvpTeamPayload(st, st.foe, st.hp, st.foeActive, foeTgt),
	})
}

// pvpDmgTarget 是伤害预估的防守方输入(含 buff 折算出的攻防等级与减伤乘区)。
type pvpDmgTarget struct {
	petID     int32   // 防守方 pet_id(恶龙的奢望等按宠判定的特性用)
	types     []int32 // 防守方系别(可双系)
	pdef      int32   // 物防(battle_attr 优先,其次 attribute_info 实际面板,最后按种族值估)
	mdef      int32   // 魔防(同上)
	pdefAlt   int32   // 第二档物防:双防完全未下发时按种族+个体0 基础面板估(主档为个体10);0=无第二档
	mdefAlt   int32   // 第二档魔防(同上)
	spd       int32   // 当前速度(先手条件判定用;0=未知)
	energy    int32   // 当前能量(敌方能量条件技能用)
	hasEnergy bool    // 能量是否已下发(未知时不套用敌方能量条件)
	// 冰钻(20340060)是服务器放在敌方身上的“对方技能总能耗”层数标记;
	// 布鲁斯的冰钻特性(20630190/28910052)按这些层数给自己攻击加威力。
	iceDrill        int32
	star            int32     // 星陨印记层数(20940010/20940011),非幻系攻击时引爆
	carnival        bool      // 狂欢开始:自身受到的克制伤害 +25%
	eye             bool      // 宇宙之眼:敌方每层星陨 → 自身物防 +10%
	freeze          int32     // 冻结层数(20580010/28910337)
	freezeThreshold int32     // 冻结斩杀线 HP;冰系免疫时为 0
	curHp           int32     // 当前血量(判斩杀)
	maxHp           int32     // 生命上限(燃尽等按敌方已损失生命算威力用)
	poison          int32     // 目标中毒层数(20070010/28810018)
	mark            int32     // 目标中毒印记层数(20070011/20070012;侵蚀、回合末毒伤都按中毒效果统计)
	burn            int32     // 目标灼烧层数(20070020)
	parasite        int32     // 目标寄生层数(20050010)
	buffs           []pvpBuff // 防守方当前 buff(拆礼物/极寒领域/星痕的条件判定用)
	mixed           bool      // 防守方是否混血精灵(色散+50%)
	// lightSkill 防守方(对位)当前携带光系技能;透镜实验(7060260)+50 的条件。
	// 只统计这一只精灵的技能(主 4 + 额外),不看敌方全队。
	lightSkill bool
	// skillKinds 防守方当前携带(主 4)技能的不同系别数;血型吸引每系 +10 威力。
	// 额外技能来自夺目等临时获得、不算「携带」,不参与此计数。
	skillKinds int32
	// 防守方 buff 折算(万分比,攻防等级分子/分母与最终乘区):
	pdefUp int32 // 物防提升(分母)
	mdefUp int32 // 魔防提升(分母)
	pdefDn int32 // 物防降低(分子)
	mdefDn int32 // 魔防降低(分子)
	reduce int32 // 受到伤害降低(最终乘区)
}

// pvpBuffStages 把一只宠的 buff 列表折算成伤害公式各乘区的贡献(万分比)。
// 属性等级/技能威力百分比/固定加威力按层数叠加;减伤同类取最大。
// first=false 时跳过「若先于敌方攻击」类 buff(它们是上回合残留,本轮未必生效)。
type pvpBuffStages struct {
	atkU, matkU            int32 // 攻击方物攻/魔攻提升
	atkDn, matkDn          int32 // 攻击方物攻/魔攻降低(跌落等自用 debuff,攻防等级分母)
	pdefU, mdefU           int32 // 防守方物防/魔防提升
	pdefDn, mdefDn         int32 // 防守方物防/魔防降低
	powPct, powAdd, reduce int32
	comboAdd               int32           // 攻击方连击数+每层合计
	comboPct               int32           // 攻击方连击数百分比合计(100=+100%)
	comboFix               int32           // 攻击方连击数固定值(>0 时优先生效)
	elemPowPct             map[int32]int32 // 限定系别的技能威力% (元素→万分比,按层)
	elemPowAdd             map[int32]int32 // 限定系别的固定加威力
	// 被动授予的迸发威力(order93;入场后的首次行动才生效)
	burstPower int32
	burstElem  map[int32]int32 // 元素→加威力(0 元素归入 burstPower)
}

func (p *Pipeline) pvpBuffStages(buffs []pvpBuff, first bool) pvpBuffStages {
	return p.pvpBuffStagesWeather(buffs, first, 0)
}

// pvpBuffStagesWeather 同 pvpBuffStages,并过滤天气条件 buff(天气未知时不排除)。
func (p *Pipeline) pvpBuffStagesWeather(buffs []pvpBuff, first bool, weather int32) pvpBuffStages {
	var s pvpBuffStages
	for _, b := range buffs {
		e, ok := p.db.BuffEffectOf(b.ID)
		if !ok {
			continue
		}
		if e.First && !first {
			continue // 顺风/破空等:未先手时不生效
		}
		if e.Weather != 0 && weather != 0 && !pvpWeatherMatch(e.Weather, weather) {
			continue // 冰雪魂魄等:天气不匹配时不生效
		}
		n := b.Stack
		if n < 1 {
			n = 1
		}
		s.atkU += e.AtkU * n
		s.matkU += e.MatkU * n
		s.atkDn += e.AtkD * n
		s.matkDn += e.MatkD * n
		s.pdefU += e.PdefU * n
		s.mdefU += e.MdefU * n
		s.pdefDn += e.PdefD * n
		s.mdefDn += e.MdefD * n
		s.powPct += e.PowPct * n
		s.powAdd += e.PowAdd * n // 固定加威力也按层(羽化加速 +10/层,两层 +20)
		if e.Reduce > s.reduce {
			s.reduce = e.Reduce
		}
		s.comboAdd += e.ComboAdd * n
		s.comboPct += e.ComboPct * n
		if e.ComboFix > s.comboFix {
			s.comboFix = e.ComboFix
		}
		if len(e.ElemPowPct) > 0 {
			if s.elemPowPct == nil {
				s.elemPowPct = map[int32]int32{}
			}
			for el, v := range e.ElemPowPct {
				s.elemPowPct[el] += v * n
			}
		}
		if len(e.ElemPowAdd) > 0 {
			if s.elemPowAdd == nil {
				s.elemPowAdd = map[int32]int32{}
			}
			for el, v := range e.ElemPowAdd {
				s.elemPowAdd[el] += v * n
			}
		}
		if e.BurstPower != 0 {
			if e.BurstElem == 0 {
				s.burstPower += e.BurstPower * n
			} else {
				if s.burstElem == nil {
					s.burstElem = map[int32]int32{}
				}
				s.burstElem[e.BurstElem] += e.BurstPower * n
			}
		}
	}
	return s
}

// pvpBurstCount 统计该宠所在全队「已生效过的迸发次数」:雷暴(7110240)「获得所有
// 生效过的迸发,每获得 1 种威力+10」按次数累加,队友触发的迸发同样计入。
func (p *Pipeline) pvpBurstCount(st *pvpState, u *pvpPet) int32 {
	if st == nil || u == nil || st.burstUses == nil {
		return 0
	}
	team := &st.foe
	if pvpTeamHas(st.me, u.PetID) {
		team = &st.me
	}
	var n int32
	if pvpTeamHas(*team, u.PetID) {
		for _, t := range team.Pets {
			n += st.burstUses[t.PetID]
		}
		return n
	}
	// 不在已登记的队伍里(单测/临时快照):只算它自己触发的次数。
	return st.burstUses[u.PetID]
}

// pvpTrackEvilDragon 给带「恶龙的奢望」标记的宠登记伪等级(真实等级+39),只登记一次;
// 换下再上场不重置(实测衰减跨换人保留)。
func (p *Pipeline) pvpTrackEvilDragon(st *pvpState) {
	if st.evilLv == nil {
		st.evilLv = map[int32]int32{}
	}
	for _, team := range []*pvpTeam{&st.me, &st.foe} {
		for i := range team.Pets {
			u := &team.Pets[i]
			if u.Lv <= 0 || !pvpHasBuffID(u.Buffs, pvpEvilDragonBuffID) {
				continue
			}
			if _, ok := st.evilLv[u.PetID]; !ok {
				st.evilLv[u.PetID] = u.Lv + 39
			}
		}
	}
}

// pvpEvilDecay 回合结束扣 10 级,一直扣不停(用户确认;2026-11-13 bid3071 录包里
// 第 4 回合后快照冻结在 79 是阵亡后不再刷新,不是停扣)。
func pvpEvilDecay(st *pvpState) {
	for id, lv := range st.evilLv {
		st.evilLv[id] = lv - 10
	}
}

// pvpDmgTarget 从防守宠构建预估输入。防御为 0 时用种族值公式兜底
// (面板防 = round(1.1x(种族+3x个体))+10+50,按个体 10、无性格修正估)。
func (p *Pipeline) pvpDmgTarget(u *pvpPet, curHp int32) *pvpDmgTarget {
	ds := p.pvpBuffStages(u.Buffs, true)
	t := &pvpDmgTarget{
		petID:  u.PetID,
		pdef: u.Pdef, mdef: u.Mdef, spd: p.pvpEffectiveSpeed(u), curHp: curHp, maxHp: u.Hp, buffs: u.Buffs,
		mixed:  p.pvpIsMixedBlood(u),
		energy: u.Energy, hasEnergy: u.HasEnergy,
		pdefUp: ds.pdefU, mdefUp: ds.mdefU,
		pdefDn: ds.pdefDn, mdefDn: ds.mdefDn, reduce: ds.reduce,
	}
	for _, b := range u.Buffs {
		if b.ID == 20340060 { // 敌方身上的冰钻层数=对方技能总能耗
			t.iceDrill += b.Stack
		}
	}
	// 透镜实验(7060260):只按对位这一只精灵当前携带的技能判断(主 4 + 额外 3),
	// 不看敌方全队。
	for _, sid := range u.Skills {
		if sb, ok := p.db.SkillBattleOf(sid); ok && sb.Elem == 6 {
			t.lightSkill = true
			break
		}
	}
	if !t.lightSkill {
		for _, sid := range u.ExtraSkills {
			if sb, ok := p.db.SkillBattleOf(sid); ok && sb.Elem == 6 {
				t.lightSkill = true
				break
			}
		}
	}
	// 血型吸引:统计主 4 技能的不同系别数(额外技能是夺目临时获得,不算携带)。
	seenElem := map[int32]bool{}
	for _, sid := range u.Skills {
		if sb, ok := p.db.SkillBattleOf(sid); ok && sb.Elem > 0 {
			seenElem[sb.Elem] = true
		}
	}
	t.skillKinds = int32(len(seenElem))
	// 敌方 battle_attr 常把双防抹成 0;优先用 attribute_info 的实际面板,
	// 没有时才退回种族值估算。
	if t.pdef == 0 && u.PdefAttr > 0 {
		t.pdef = u.PdefAttr
	}
	if t.mdef == 0 && u.MdefAttr > 0 {
		t.mdef = u.MdefAttr
	}
	pc, ok := p.db.PetCombatOf(u.Base)
	if ok {
		t.types = pc.Types
		if t.pdef == 0 && pc.Pd != 0 {
			t.pdef = racePanel(pc.Pd)
		}
		if t.mdef == 0 && pc.Sd != 0 {
			t.mdef = racePanel(pc.Sd)
		}
		// 双防完全没下发(battle_attr 与 attribute_info 都缺)时另给一档:主档维持当前
		// 算法(种族+个体10,恶魔狼 193),第二档按种族+个体0 的基础面板估(160)。
		if u.Pdef == 0 && u.PdefAttr == 0 && pc.Pd != 0 {
			t.pdefAlt = racePanelInd(pc.Pd, 0)
		}
		if u.Mdef == 0 && u.MdefAttr == 0 && pc.Sd != 0 {
			t.mdefAlt = racePanelInd(pc.Sd, 0)
		}
	}
	t.star = pvpStarStacks(u.Buffs)
	t.carnival = p.pvpTraitActive(u, "狂欢开始", pvpCarnivalTraitBuffIDs)
	t.eye = p.pvpTraitActive(u, "宇宙之眼", pvpEyeTraitBuffIDs)
	t.freeze = pvpFreezeStacks(u.Buffs)
	t.poison = pvpPoisonStacks(u.Buffs)
	t.mark = pvpPoisonMarkStacks(u.Buffs)
	t.burn = pvpBurnStacks(u.Buffs)
	t.parasite = pvpParasiteStacks(u.Buffs)
	if t.freeze > 0 && !pvpTypeIsIce(t.types) {
		t.freezeThreshold = pvpFreezeThreshold(u.Hp, t.freeze)
	}
	return t
}

// altTarget 返回「种族+个体0 基础面板」第二档防守输入;与主档相同或已有实际双防时返回 nil。
func (t *pvpDmgTarget) altTarget() *pvpDmgTarget {
	if t == nil {
		return nil
	}
	pd, md := t.pdef, t.mdef
	if t.pdefAlt > 0 {
		pd = t.pdefAlt
	}
	if t.mdefAlt > 0 {
		md = t.mdefAlt
	}
	if pd == t.pdef && md == t.mdef {
		return nil
	}
	c := *t
	c.pdef, c.mdef = pd, md
	return &c
}

// racePanel 种族值→实战面板(个体 10、中性性格):round(1.1x(种族+30))+10+50。
func racePanel(race int32) int32 {
	return racePanelInd(race, 10)
}

// racePanelInd 种族值+指定个体→实战面板(中性性格):round(1.1x(种族+3x个体))+10+50。
func racePanelInd(race, ind int32) int32 {
	return int32(f32Round(1.1*float32(race+3*ind))) + 60
}

// pvpActsFirst 判断本次出招是否先于敌方行动(skill_priority 5=常规):
// 高优先级必先、低优先级必后;同优先级比较当前速度,严格更快才算先手。
// 速度未知时返回 true,保留服务器已下发的先手 buff,避免缺数据时低估伤害。
func pvpActsFirst(atkSpd, defSpd, priority int32) bool {
	if priority == 0 {
		priority = 5
	}
	if priority != 5 {
		return priority > 5
	}
	if atkSpd > 0 && defSpd > 0 {
		return atkSpd > defSpd
	}
	return true
}

// pvpEnergyCond 敌方能量条件:1=<= 2===。
func pvpEnergyCond(energy, cmp, val int32) bool {
	switch cmp {
	case 1:
		return energy <= val
	case 2:
		return energy == val
	default:
		return false
	}
}

// pvpStatDiff 攻击方与防守方的属性差(4=物防 6=速度);任一未知返回 0。
// pvpIsMixedBlood 判断是否为混血精灵:有血脉且血脉名不是本系系别名(含首领/污染/奇异等)。
// 色散等对混血精灵的伤害加成用它。
func (p *Pipeline) pvpIsMixedBlood(u *pvpPet) bool {
	if u == nil || u.Blood == 0 {
		return false
	}
	name := p.db.BloodName(uint32(u.Blood))
	if name == "" || name == "普通" {
		return false
	}
	if pc, ok := p.db.PetCombatOf(u.Base); ok {
		for _, t := range pc.Types {
			if p.db.TypeName(t) == name {
				return false
			}
		}
	}
	return true
}

// pvpEffectiveSpeed 把面板速度与 buff 折算为实际速度:先加固定点数(sf),再乘百分比(su)。
// 服务器 battle_attr 下发的是面板速度,速度提升/减速 buff 是分开下发的,先手和闪击要看实际速度。
// 预警(20011529/28910341)的 +50 只在 buff 出现时叠加;精确速度未知(Spd=0)时返回 0,
// 由前端显示服务器速度范围,不凭范围硬加。
func (p *Pipeline) pvpEffectiveSpeed(u *pvpPet) int32 {
	if u == nil || u.Spd <= 0 {
		return 0
	}
	var add, pct int32
	for _, b := range u.Buffs {
		e, ok := p.db.BuffEffectOf(b.ID)
		if !ok {
			continue
		}
		n := b.Stack
		if n < 1 {
			n = 1
		}
		add += e.SpdAdd * n
		pct += e.SpdU * n
	}
	v := float32(u.Spd+add) * (1 + float32(pct)/10000)
	if v < 0 {
		return 0
	}
	return int32(f32Round(v))
}

// pvpActionSpeed 返回本次行动用于先手判定的速度:变形活画会按敌方当前增益层数临时加速。
func (p *Pipeline) pvpActionSpeed(u *pvpPet, tgt *pvpDmgTarget) int32 {
	spd := p.pvpEffectiveSpeed(u)
	if spd <= 0 || tgt == nil {
		return spd
	}
	if p.pvpOwnTrait(u, "变形活画", pvpMimicTraitBuffIDs) {
		if n := p.pvpGainStacks(tgt.buffs); n > 0 {
			spd += 5 * n
		}
	}
	return spd
}

func (p *Pipeline) pvpStatDiff(u *pvpPet, tgt *pvpDmgTarget, stat int32) int32 {
	var a, d int32
	switch stat {
	case 4:
		a, d = u.Pdef, tgt.pdef
	case 6:
		a, d = p.pvpActionSpeed(u, tgt), tgt.spd
	default:
		return 0
	}
	if a <= 0 || d <= 0 {
		return 0
	}
	return a - d
}

// pvpStatTierBonus 变威力技能的加威力档:差值 1-30 取第 1 档,31-60 第 2 档,
// 以此类推,271+ 封顶最后一档;不高于对手不加威力。
func pvpStatTierBonus(diff int32, table []int32) int32 {
	if diff <= 0 || len(table) == 0 {
		return 0
	}
	idx := int((diff - 1) / 30)
	if idx >= len(table) {
		idx = len(table) - 1
	}
	return table[idx]
}

// pvpHpStepPower 按已损失生命分档增减威力:每失去 stepPct/10000 生命计一档,
// 每档加 stepPower(彗星 -10/5%、垂死反击 +5/5%、燃尽按敌方、血契 +15/10%)。
func pvpHpStepPower(cur, max, stepPct, stepPower int32) int32 {
	if cur <= 0 || max <= 0 || stepPct <= 0 {
		return 0
	}
	if cur > max {
		cur = max
	}
	missing := (max - cur) * 10000 / max
	return (missing / stepPct) * stepPower
}

// pvpHasBuffID 判断 buffs 里是否有指定 BUFF_CONF id。
func pvpHasBuffID(buffs []pvpBuff, id int32) bool {
	for _, b := range buffs {
		if b.ID == id {
			return true
		}
	}
	return false
}

// pvpCondHolds 判断 damage_rule 29 的威力条件:cb 指定 buff(同 ID 或同名版本),
// ck=2 要求任一减益、ck=26 要求任一印记。
func (p *Pipeline) pvpCondHolds(buffs []pvpBuff, condBuff, condKind int32) bool {
	if condBuff != 0 {
		want := ""
		if e, ok := p.db.BuffEffectOf(condBuff); ok {
			want = e.Name
		}
		for _, b := range buffs {
			if b.ID == condBuff {
				return true
			}
			if want != "" {
				if e, ok := p.db.BuffEffectOf(b.ID); ok && e.Name == want {
					return true
				}
			}
		}
		return false
	}
	for _, b := range buffs {
		e, ok := p.db.BuffEffectOf(b.ID)
		if !ok {
			continue
		}
		if condKind == 2 && e.Debuff {
			return true
		}
		if condKind == 26 && e.Mark {
			return true
		}
	}
	return false
}

// pvpStatBuffEffect 判断 buff 是否为入场特性需要补入的属性/威力乘区;
// 仅迸发(order93)等不在入场静态补入范围,避免与 burstPending 重复。
func pvpStatBuffEffect(e gamedata.BuffEffect) bool {
	return e.AtkU != 0 || e.MatkU != 0 || e.AtkD != 0 || e.MatkD != 0 ||
		e.PdefU != 0 || e.MdefU != 0 || e.PdefD != 0 || e.MdefD != 0 ||
		e.SpdU != 0 || e.SpdAdd != 0 || e.PowPct != 0 || e.PowAdd != 0 ||
		len(e.ElemPowPct) > 0 || len(e.ElemPowAdd) > 0
}

// pvpHasSameBuff 判断 buffs 里是否已有该 buff:同 ID,或同为同名版本
// (如专注力 20010014 / 28910081 不同版本)。未收录的 buff 视为已有,不补占位。
func (p *Pipeline) pvpHasSameBuff(buffs []pvpBuff, id int32) bool {
	want, ok := p.db.BuffEffectOf(id)
	if !ok {
		return true
	}
	for _, b := range buffs {
		if b.ID == id {
			return true
		}
		if want.Name != "" {
			if e, ok := p.db.BuffEffectOf(b.ID); ok && e.Name == want.Name {
				return true
			}
		}
	}
	return false
}

// pvpEntryBuffPet 返回带「入场首回合」特性 buff 的出战宠副本(供卡片徽章展示);
// 仅入场回合、尚未行动时补出;服务器已下发同效果时不重复。
func (p *Pipeline) pvpEntryBuffPet(st *pvpState, u *pvpPet) *pvpPet {
	if st == nil || u == nil {
		return u
	}
	entryTurn := st.burstPending != nil && st.burstPending[u.PetID]
	if entryTurn && st.round > 0 && st.entryRound != nil && st.entryRound[u.PetID] != st.round {
		entryTurn = false // 入场回合已过,特性过期
	}
	if !entryTurn {
		return u
	}
	pc, ok := p.db.PetCombatOf(u.Base)
	if !ok || len(pc.FeatureEntry) == 0 {
		return u
	}
	var add []pvpBuff
	for _, fb := range pc.FeatureEntry {
		e, ok := p.db.BuffEffectOf(fb[0])
		if !ok || !pvpStatBuffEffect(e) || p.pvpHasSameBuff(u.Buffs, fb[0]) {
			continue
		}
		stack := fb[1]
		if stack < 1 {
			stack = 1
		}
		add = append(add, pvpBuff{ID: fb[0], Stack: stack})
	}
	if len(add) == 0 {
		return u
	}
	cp := *u
	cp.Buffs = append(append([]pvpBuff{}, u.Buffs...), add...)
	return &cp
}

// pvpHasBuffEffect 判断 buffs 里是否已有该先手效果:同 ID,或同为先手 buff 且中文名相同
// (兼容 20210050/28910057 这类不同版本的同名顺风)。未收录的 buff 视为已有,不补占位。
func (p *Pipeline) pvpHasBuffEffect(buffs []pvpBuff, id int32) bool {
	want, ok := p.db.BuffEffectOf(id)
	if !ok {
		return true
	}
	for _, b := range buffs {
		if b.ID == id {
			return true
		}
		if e, ok := p.db.BuffEffectOf(b.ID); ok && e.First && want.Name != "" && e.Name == want.Name {
			return true
		}
	}
	return false
}

// pvpSkillPos 取技能当前号位(1~4),只认服务器 skill_round_data.pos。
// 缺失时返回 0(不按列表顺序猜,避免槽位加成算错)。
func pvpSkillPos(u *pvpPet, id int32) int32 {
	if u == nil {
		return 0
	}
	if p, ok := u.SkillPos[id]; ok && p >= 1 && p <= 4 {
		return p
	}
	return 0
}

// pvpSlotVal 按 1~4 号位取槽位修正值,越界返回 0。
func pvpSlotVal(vals []int32, pos int32) int32 {
	if pos < 1 || int(pos) > len(vals) {
		return 0
	}
	return vals[pos-1]
}

// pvpSkillPriority 技能优先级 + 槽位先手修正;数据表未写优先级时按常规 5。
func pvpSkillPriority(sb gamedata.SkillBattle, pos int32) int32 {
	prio := sb.Priority
	if prio == 0 {
		prio = 5
	}
	return prio + pvpSlotVal(sb.SlotPrio, pos)
}

// copyPvpPos 复制 技能id→号位 快照(posSnap 不能与宠共用同一个 map)。
func copyPvpPos(pos map[int32]int32) map[int32]int32 {
	out := make(map[int32]int32, len(pos))
	for k, v := range pos {
		out[k] = v
	}
	return out
}

// pvpLayoutComplete 判断 1~4 号位是否都有技能且互不重复(传动结算需要完整布局)。
func pvpLayoutComplete(lay [4]int32) bool {
	seen := map[int32]bool{}
	for _, id := range lay {
		if id == 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// pvpLayoutFromMap 把 技能id→号位 的快照转成号位数组。
func pvpLayoutFromMap(pos map[int32]int32) ([4]int32, bool) {
	var lay [4]int32
	n := 0
	for id, p := range pos {
		if id == 0 || p < 1 || p > 4 || lay[p-1] != 0 {
			continue
		}
		lay[p-1] = id
		n++
	}
	return lay, n > 0
}

// pvpMapFromLayout 把号位数组转成 技能id→号位。
func pvpMapFromLayout(lay [4]int32) map[int32]int32 {
	out := map[int32]int32{}
	for i, id := range lay {
		if id != 0 {
			out[id] = int32(i + 1)
		}
	}
	return out
}

// pvpCountPosChanges 统计本次结算里每个技能自己的号位变化(每技能每回合最多 +1)。
// 服务器逐回合补入的新技能不计(旧快照里没有该技能)。
func pvpCountPosChanges(st *pvpState, petID int32, old, cur map[int32]int32) {
	for id, p := range cur {
		if p < 1 || p > 4 {
			continue
		}
		if before, ok := old[id]; ok && before != p {
			if st.skillPosChanges[petID] == nil {
				st.skillPosChanges[petID] = map[int32]int32{}
			}
			st.skillPosChanges[petID][id]++
		}
	}
}

// pvpTraitTransmit 特性按号位提供的额外传动:贪心算法/翼轴 1 号位 +1,
// 向心力 1、2 号位 +1;机械变式不提供传动(只降低位置变化后的能耗)。
func (p *Pipeline) pvpTraitTransmit(u *pvpPet, pos int32) int32 {
	if u == nil || pos < 1 || pos > 4 {
		return 0
	}
	pc, ok := p.db.PetCombatOf(u.Base)
	if !ok {
		return 0
	}
	switch pc.FeatureName {
	case "贪心算法":
		if pos == 1 {
			return 1
		}
	case "向心力":
		if pos <= 2 {
			return 1
		}
	case "翼轴":
		if pos == 1 {
			return 1
		}
	}
	return 0
}

// pvpEffectiveTransmit 技能当前传动层数 = 技能自身传动 + 特性按号位额外传动(可叠加)。
func (p *Pipeline) pvpEffectiveTransmit(u *pvpPet, id int32, pos int32) int32 {
	sb, ok := p.db.SkillBattleOf(id)
	if !ok {
		return 0
	}
	return sb.Transmit + p.pvpTraitTransmit(u, pos)
}

// pvpFixedSlots 标记位置固定的技能(主轴/锁芯:描述「此技能位置不会改变」)。
func (p *Pipeline) pvpFixedSlots(lay [4]int32) [4]bool {
	var fix [4]bool
	for i, id := range lay {
		if id == 0 {
			continue
		}
		if sb, ok := p.db.SkillBattleOf(id); ok && sb.FixedPos {
			fix[i] = true
		}
	}
	return fix
}

// pvpResolveTransmission 结算一次回合开始的传动(规则见 roco-showdown 传动指南):
//   - 层数 = 技能自身传动 + 特性传动,两者叠加;
//   - 每结算 1 层:单个有传动的技能与下一个技能交换,相邻有传动的技能视为整体交换
//     (4 号位的下一个是 1 号位);
//   - 主轴/锁芯固定,剩余号位按同样的循环规则单独结算。
//
// 层数跟着技能走(不是跟着号位),所以每层按结算前的布局确定哪些技能参与。
func (p *Pipeline) pvpResolveTransmission(lay [4]int32, layers map[int32]int32) [4]int32 {
	fix := p.pvpFixedSlots(lay)
	cycle := make([]int, 0, 4)
	for i := 0; i < 4; i++ {
		if !fix[i] {
			cycle = append(cycle, i)
		}
	}
	n := len(cycle)
	out := lay
	if n < 2 {
		return out
	}
	for {
		active := make([]bool, n)
		any := false
		for k, slot := range cycle {
			if id := out[slot]; id != 0 && layers[id] > 0 {
				active[k], any = true, true
			}
		}
		if !any {
			break
		}
		all := true
		for _, a := range active {
			if !a {
				all = false
				break
			}
		}
		if all { // 全部传动:整体右旋 1 格
			last := out[cycle[n-1]]
			for k := n - 1; k > 0; k-- {
				out[cycle[k]] = out[cycle[k-1]]
			}
			out[cycle[0]] = last
			for _, slot := range cycle {
				layers[out[slot]]--
			}
			continue
		}
		// 本层参与交换的连续块(按循环顺序,跨尾首相邻视为同一块)。
		blocks := make([][]int, 0, n)
		for k := 0; k < n; k++ {
			if !active[k] || active[(k-1+n)%n] {
				continue
			}
			blk := []int{k}
			for j := (k + 1) % n; j != k && active[j]; j = (j + 1) % n {
				blk = append(blk, j)
			}
			blocks = append(blocks, blk)
		}
		// 每个块与紧跟其后的下一个技能一起右旋 1 格:块内技能各后移一位,
		// 下一个技能移到块首;块内每个技能各消耗 1 层。
		for _, blk := range blocks {
			start, end := blk[0], blk[len(blk)-1]
			next := (end + 1) % n
			last := out[cycle[next]]
			for k := next; k != start; k = (k - 1 + n) % n {
				out[cycle[k]] = out[cycle[(k-1+n)%n]]
			}
			out[cycle[start]] = last
			for _, k := range blk {
				if id := out[cycle[(k+1)%n]]; id != 0 { // 右旋后该技能落在下一个号位
					layers[id]--
				}
			}
		}
	}
	return out
}

// pvpTrackPositions 在回合开始时结算传动并统计**每个技能自己**的号位变化
// (机械系「齿轮扭矩」只在自己的号位变化时 +15;别的技能传动不算)。
// 服务器只给当前观战方出战宠下发 skill_round_data(带 pos),换观战方向后另一侧
// 技能位断流;断流侧从最后已知布局出发,只有上场回合才按传动规则本地模拟。
// 同一回合同一只宠最多统计一次;服务器新补入的技能没有旧号位,不计变化。
func (p *Pipeline) pvpTrackPositions(st *pvpState) {
	if st == nil || st.round <= 0 {
		return
	}
	if st.posSnap == nil {
		st.posSnap = map[int32]map[int32]int32{}
	}
	if st.posRound == nil {
		st.posRound = map[int32]int32{}
	}
	if st.skillPosChanges == nil {
		st.skillPosChanges = map[int32]map[int32]int32{}
	}
	// 只有出战宠在回合开始时结算传动;场下宠技能位保持不变。
	active := map[int32]bool{}
	if id := pickPvpActive(st.me, st.meActive); id != 0 {
		active[id] = true
	}
	if id := pickPvpActive(st.foe, st.foeActive); id != 0 {
		active[id] = true
	}
	for _, team := range []*pvpTeam{&st.me, &st.foe} {
		for i := range team.Pets {
			u := &team.Pets[i]
			if u.PetID == 0 {
				continue
			}
			prev := st.posSnap[u.PetID]
			if u.SkillPosFresh {
				// 服务器新鲜下发:以服务器为准,按技能逐个比较号位变化并清除模拟标记。
				u.PosStale = false
				if prev != nil && st.posRound[u.PetID] != st.round {
					pvpCountPosChanges(st, u.PetID, prev, u.SkillPos)
					st.posRound[u.PetID] = st.round
				}
				if len(u.SkillPos) > 0 {
					st.posSnap[u.PetID] = copyPvpPos(u.SkillPos)
				}
				continue
			}
			// 断流侧:只有当前出战宠在回合开始时结算传动,且同一回合只结算一次。
			lay, hasLay := pvpLayoutFromMap(prev)
			if !active[u.PetID] || !hasLay || !pvpLayoutComplete(lay) ||
				st.posRound[u.PetID] == st.round {
				continue
			}
			layers := map[int32]int32{}
			for slot, id := range lay {
				if id == 0 {
					continue
				}
				if n := p.pvpEffectiveTransmit(u, id, int32(slot+1)); n > 0 {
					layers[id] = n
				}
			}
			if len(layers) == 0 {
				continue
			}
			next := p.pvpResolveTransmission(lay, layers)
			if next == lay {
				continue
			}
			pvpCountPosChanges(st, u.PetID, pvpMapFromLayout(lay), pvpMapFromLayout(next))
			st.posRound[u.PetID] = st.round
			u.SkillPos = pvpMapFromLayout(next)
			u.PosStale = true
			st.posSnap[u.PetID] = pvpMapFromLayout(next)
		}
	}
}

// pvpSkillAtPos 取某号位上的技能 id;位置未下发时返回 0。
func pvpSkillAtPos(u *pvpPet, pos int32) int32 {
	if u == nil || pos < 1 || pos > 4 {
		return 0
	}
	for id, p := range u.SkillPos {
		if p == pos {
			return id
		}
	}
	return 0
}

// pvpNearBonus 累加当前技能左右相邻技能上的某个被动值
// (减压阀 NearPower / 轴承支撑 NearCost)。位置在 1/4 号位时只有一侧。
func (p *Pipeline) pvpNearBonus(u *pvpPet, pos int32, get func(gamedata.SkillBattle) int32) int32 {
	if u == nil || pos < 1 || pos > 4 {
		return 0
	}
	var sum int32
	for _, np := range []int32{pvpAdjacentPos(pos, -1), pvpAdjacentPos(pos, 1)} {
		nid := pvpSkillAtPos(u, np)
		if nid == 0 {
			continue
		}
		if sb, ok := p.db.SkillBattleOf(nid); ok {
			sum += get(sb)
		}
	}
	return sum
}

// pvpGrowthPower 技能基础威力 + 永久增长类效果(入场/使用/回合/系别/击败/应对)。
// 两侧技能威力(钢钻/六自由度)取相邻技能的“面板威力”时也用它。
func (p *Pipeline) pvpGrowthPower(st *pvpState, u *pvpPet, id int32, sb gamedata.SkillBattle) int32 {
	if st == nil {
		st = &pvpState{}
	}
	power := sb.Power
	switch sb.GMode {
	case 1: // 每次入场 +N(首次入场按基础威力)
		if n := st.entries[u.PetID]; n > 1 {
			power += (n - 1) * sb.GAdd
		}
	case 2: // 每次使用后 +N(已用次数即累计增长)
		power += st.casts[u.PetID][id] * sb.GAdd
	case 3: // 每回合结束 +N(第 R 回合按 R-1 次增长)
		if r := st.round; r > 1 {
			power += (r - 1) * sb.GAdd
		}
	case 4, 6: // 每用 1 次其他 GElem 系技能:4=翻倍 6=+N(计数扣除本技能自身使用)
		n := st.elemCasts[u.PetID][sb.GElem] - st.casts[u.PetID][id]
		if n < 0 {
			n = 0
		}
		if sb.GMode == 4 {
			if n > 12 { // 翻倍上限,防溢出也避免离谱估值
				n = 12
			}
			power <<= uint(n)
		} else {
			power += n * sb.GAdd
		}
	case 7: // 每使用过 1 个其他系别技能 +N(过曝等,不限具体系别)
		var n int32
		for el, cnt := range st.elemCasts[u.PetID] {
			if el != 0 && el != sb.Elem {
				n += cnt
			}
		}
		power += n * sb.GAdd
	case 5: // 每击败敌方 1 次翻倍
		n := st.kills
		if n > 12 {
			n = 12
		}
		power <<= uint(n)
	case 8: // 每应对成功 1 次 +N(能量刃)
		power += u.SkillResponses[id] * sb.GAdd
	case 9: // 上回合未使用攻击技能时永久 +N(绵里藏针;本次施法结束后才加,下一次起生效)
		power += st.noAtkGrow[u.PetID][id] * sb.GAdd
	}
	return power
}

// pvpAdjacentPos 技能位的左右邻位(1↔4 环形):1 号位两侧是 4/2,4 号位两侧是 3/1。
func pvpAdjacentPos(pos, offset int32) int32 {
	return (pos-1+offset+4)%4 + 1
}

// pvpRule24Extra 钢钻/六自由度:读取两侧技能“界面显示威力”(含本系/克制/攻防等级),
// 按规则折算。返回 value(钢钻=最终威力,六自由度=额外威力)、是否替换基础威力、左右显示威力。
// 相邻技能自身也是钢钻/六自由度时按一层计算,避免递归。
func (p *Pipeline) pvpRule24Extra(st *pvpState, u *pvpPet, id, pos int32, tgt *pvpDmgTarget) (value float32, replaceBase bool, left, right int32, ok bool) {
	sb, ok2 := p.db.SkillBattleOf(id)
	if !ok2 || sb.AdjMode == 0 || pos < 1 || pos > 4 || tgt == nil {
		return 0, false, 0, 0, false
	}
	side := func(np int32) int32 {
		nid := pvpSkillAtPos(u, np)
		if nid == 0 {
			return 0
		}
		return p.pvpDisplayPower(st, u, nid, tgt)
	}
	left = side(pvpAdjacentPos(pos, -1))
	right = side(pvpAdjacentPos(pos, 1))
	div := sb.AdjDiv
	if div <= 0 {
		div = 3
		if sb.AdjMode == 2 {
			div = 4
		}
	}
	if sb.AdjMode == 1 { // 钢钻:两侧显示威力之和 ÷ 3,替换基础威力
		return (float32(left) + float32(right)) / float32(div), true, left, right, true
	}
	return f32Abs(float32(left-right)) / float32(div), false, left, right, true // 六自由度:差 ÷ 4
}

// pvpSkillCost 技能当前能耗:服务器 cost_energy 优先;缺失时用
// 基础能耗 + 槽位能耗 + 相邻轴承支撑 兜底。
// 轴承支撑的「主动自身 -1」在首次使用后才计入(实战 round1 服务器仍下发 6)。
func (p *Pipeline) pvpSkillCost(st *pvpState, u *pvpPet, id int32) int32 {
	if u == nil {
		return 0
	}
	if v, ok := u.SkillCost[id]; ok {
		return v
	}
	sb, ok := p.db.SkillBattleOf(id)
	if !ok {
		return 0
	}
	pos := pvpSkillPos(u, id)
	cost := sb.EnergyCost + pvpSlotVal(sb.SlotCost, pos)
	if u.SkillCastCnt[id] > 0 {
		cost += sb.OwnCost // 轴承支撑:主动使用后自身能耗永久-1
	}
	cost += p.pvpNearBonus(u, pos, func(x gamedata.SkillBattle) int32 { return x.NearCost })
	if cost < 0 {
		cost = 0
	}
	return cost
}

// pvpDamageParts 是伤害公式中间结果:disp=界面显示威力,per=单段伤害,hits=段数。
type pvpDamageParts struct {
	disp        float32
	per         float32
	hits        int32
	hitsExtra   int32   // 侵蚀等按目标中毒效果层数追加的连击段数
	starHits    int32   // 多维击打等按目标星陨印记层数追加的连击段数
	freezeApply int32   // 本次技能新施加的冻结层数(含加个雪球)
	star        float32 // 星陨引爆的额外伤害(单次,已含减伤)
	starPower   int32
	starStacks  int32 // 实际引爆层数(含月牙雪糕按冻结层数补的印记)
	starCake    int32 // 其中由月牙雪糕按目标冻结层数补入的层数
	// 星陨斩杀线反算所需系数:星陨伤害 = f(层数),由这些字段固定。
	starAllowed bool
	starAtk     int32
	starDef     int32
	starLf      float32
	starMul     float32
	starRestr   float32
	starStage   float32
	starBoost   float32 // 狂欢开始等对克制星陨伤害的最终乘区
}

// pvpEstDamage 按 rocopvp.tzrain.wiki/battle-use-guide 完整公式预估攻击宠 u 用技能
// id 打 tgt 的伤害:
//
//	有效威力 = (基础威力 + 固定加威力) x (1 + 本次技能威力%合计)
//	显示威力 = round(有效威力 x 本系1.25 x 克制 x 攻防等级)
//	预计伤害 = floor(round(攻击 x 显示威力 x 等级系数) / 防御) x 最终乘区
//	等级系数 = (等级x45/100+10)/41;攻防等级 = (1+攻↑+防↓)/(1+防↑+攻↓)
//
// 先手条件由 pvpActsFirst 判定:优先级 >5 先制、<5 后制,同优先级严格比速度;
// 未先手时跳过顺风/破空等带 First 标记的 buff,以及技能自身的扇风/疾风刺先手加成。
// 能量类:触底强击/甜蜜陷阱/魔能爆用自身当前能量;穿膛/背袭/坟场搏击用敌方当前能量。
// 各乘区贡献来自双方出战宠身上的 buff(见 pvpBuffStages);
// 属性技能(非物攻/魔攻)、缺威力或攻防面板时返回 0(不显示)。
func (p *Pipeline) pvpEstDamage(st *pvpState, u *pvpPet, id int32, tgt *pvpDmgTarget) (int32, int32, bool) {
	c, ok := p.pvpCalcDamage(st, u, id, tgt, 0)
	if !ok {
		return 0, 0, false
	}
	return pvpDamageOut(c, tgt)
}

// pvpDamageOut 把中间结果合成最终扣血/段数/斩杀,星陨引爆只计一次,不乘连击段数。
func pvpDamageOut(c pvpDamageParts, tgt *pvpDmgTarget) (int32, int32, bool) {
	out := int32(f32Floor(c.per*float32(c.hits) + c.star))
	if tgt.curHp <= 0 {
		return out, c.hits, false
	}
	// 冻结不是直接伤害:技能结算后若剩余生命落到冻结斩杀线(每层5%,冰系免疫),同样判力竭。
	// 阈值要把本技能即将施加的冻结层数算进去(打喷嚏+加个雪球一次可叠多层)。
	th := pvpKillThreshold(tgt, c.freezeApply)
	if out >= tgt.curHp || (th > 0 && tgt.curHp-out <= th) {
		return out, c.hits, true
	}
	return out, c.hits, false
}

// pvpStarDamageFor 计算 n 层星陨引爆的额外伤害(与 pvpCalcDamage 内同一套取整)。
func pvpStarDamageFor(c pvpDamageParts, n int32) float32 {
	if n <= 0 || !c.starAllowed || c.starDef <= 0 {
		return 0
	}
	power := n*n + 24*n - 24
	disp := f32Round(float32(power) * c.starRestr * c.starStage)
	boost := c.starBoost
	if boost == 0 {
		boost = 1
	}
	return f32Floor(f32Floor(f32Round(float32(c.starAtk)*disp*c.starLf)/float32(c.starDef)*c.starMul) * boost)
}

// pvpMinStarForKill 反算斩杀所需最低星陨层数:0=技能本身已够,99+false=99 层仍不够。
// 与 pvpDamageOut 使用相同的整数伤害和冻结阈值判断。
func pvpMinStarForKill(c pvpDamageParts, tgt *pvpDmgTarget) (int32, bool) {
	if !c.starAllowed || tgt == nil || tgt.curHp <= 0 {
		return 0, false
	}
	skillTotal := c.per * float32(c.hits)
	th := pvpKillThreshold(tgt, c.freezeApply)
	for n := int32(0); n <= 99; n++ {
		out := int32(f32Floor(skillTotal + pvpStarDamageFor(c, n)))
		if out >= tgt.curHp || (th > 0 && tgt.curHp-out <= th) {
			return n, true
		}
	}
	return 99, false
}

// pvpDisplayPower 返回技能对 tgt 的“界面显示威力”(本系/克制/攻防等级后的结果),
// 供钢钻/六自由度读取相邻技能威力。depth=1 时不再展开相邻规则,避免递归。
func (p *Pipeline) pvpDisplayPower(st *pvpState, u *pvpPet, id int32, tgt *pvpDmgTarget) int32 {
	c, ok := p.pvpCalcDamage(st, u, id, tgt, 1)
	if !ok {
		return 0
	}
	return int32(f32Round(c.disp))
}

// pvpCalcDamage 伤害公式中间计算;depth=0 为当前技能,1 为相邻技能(不展开相邻规则)。
func (p *Pipeline) pvpCalcDamage(st *pvpState, u *pvpPet, id int32, tgt *pvpDmgTarget, depth int) (pvpDamageParts, bool) {
	sb, ok := p.db.SkillBattleOf(id)
	// 钢钻基础威力为 0,靠两侧技能威力计算,不能按普通 0 威力技能跳过。
	if !ok || (sb.DamType != 2 && sb.DamType != 3) || (sb.Power <= 0 && sb.AdjMode == 0) {
		return pvpDamageParts{}, false
	}
	// 威力永久增长类技能(落雷/迫近攻击/山火/光能聚集等):按本局可数的触发次数折算当前威力。
	power := p.pvpGrowthPower(st, u, id, sb)
	// 透镜实验(7060260):对位当前携带光系技能时本次固定 +N(只看对位那一只的技能)。
	if sb.LightCarryPower != 0 && tgt != nil && tgt.lightSkill {
		power += sb.LightCarryPower
	}
	// 自己生命大于 X% 时威力+N(筛管奔流/撒花):按当前血量,未同步时按满血兜底。
	if sb.HpAbovePower != 0 && pvpHpAbove(st, u.PetID, u.Hp, sb.HpAbovePct) {
		power += sb.HpAbovePower
	}
	pos := pvpSkillPos(u, id)
	// 机械系槽位加成(BUFFBASE order117):当前技能位对应的固定威力修正。
	power += pvpSlotVal(sb.SlotPower, pos)
	// 齿轮扭矩(BUFFBASE order106):每回合技能位发生变化,本技能威力永久 +N。
	if sb.PosChangePower != 0 && st != nil {
		power += st.skillPosChanges[u.PetID][id] * sb.PosChangePower
	}
	// 减压阀自身 +20;相邻减压阀给两侧技能 +10。
	power += sb.OwnPower
	power += p.pvpNearBonus(u, pos, func(x gamedata.SkillBattle) int32 { return x.NearPower })
	// 钢钻/六自由度:读取两侧技能的界面显示威力(含本系/克制/攻防等级)。
	// 钢钻用“和÷3”替换自身基础威力;六自由度在基础威力上追加“差÷4”。
	var powerExtra float32
	if depth == 0 {
		if v, replace, _, _, ok := p.pvpRule24Extra(st, u, id, pos, tgt); ok {
			if replace {
				power -= sb.Power
			}
			powerExtra = v
		}
	}
	// 魔能爆等能量威力技能:按当前能量查 0~10 威力表(超过 10 按 10)。
	if len(sb.EnergyPower) > 0 {
		e := u.Energy
		if e < 0 {
			e = 0
		}
		if int(e) >= len(sb.EnergyPower) {
			e = int32(len(sb.EnergyPower) - 1)
		}
		power = sb.EnergyPower[e]
	}
	// 触底强击:使用后能量耗尽(当前能量 <= 能耗)时 +120 威力。
	if sb.ExhaustPower != 0 && u.HasEnergy && u.Energy <= sb.EnergyCost {
		power += sb.ExhaustPower
	}
	// 甜蜜陷阱等:每有 1 点当前能量 +N 威力。
	if sb.PerEnergyPower != 0 && u.HasEnergy {
		e := u.Energy
		if e < 0 {
			e = 0
		}
		power += e * sb.PerEnergyPower
	}
	// 涌泉等:本技能实际能耗低于基础能耗时,每 -1 加威力(服务器能耗优先,
	// 缺失时按槽位/相邻轴承支撑等静态修正兜底)。
	if sb.PerCostPower != 0 && sb.EnergyCost > 0 {
		if cur := p.pvpSkillCost(st, u, id); cur < sb.EnergyCost {
			power += (sb.EnergyCost - cur) * sb.PerCostPower
		}
	}
	// 闪击/鸣沙陷阱:按速度/物防差,每 30 点一档加威力(不高于对手不加)。
	if sb.StatTierStat != 0 && len(sb.StatTierPower) > 0 {
		power += pvpStatTierBonus(p.pvpStatDiff(u, tgt, sb.StatTierStat), sb.StatTierPower)
	}
	// 彗星/垂死反击/血契(自己)与燃尽(敌方):每失去 N% 生命,威力按档增减。
	if sb.HpStepPct > 0 && sb.HpStepPower != 0 {
		cur, max := int32(0), int32(0)
		if sb.HpTarget == 1 {
			cur, max = tgt.curHp, tgt.maxHp
		} else {
			cur, max = st.hp[u.PetID], u.Hp
		}
		power += pvpHpStepPower(cur, max, sb.HpStepPct, sb.HpStepPower)
		if power < 0 {
			power = 0
		}
	}
	// 条件加威力(damage_rule 29):破罐破摔/急中生智看自己减益,拆礼物/极寒领域/星痕看敌方状态。
	if sb.CondPower != 0 {
		condBuffs := tgt.buffs
		if sb.CondTarget == 0 {
			condBuffs = u.Buffs
		}
		if p.pvpCondHolds(condBuffs, sb.CondBuff, sb.CondKind) {
			power += sb.CondPower
		}
	}
	weatherPower, weatherPct := int32(0), int32(0)
	if sb.Weather != 0 && pvpWeatherMatch(sb.Weather, pvpWeatherOf(st)) {
		weatherPower = sb.WeatherPower
		weatherPct = sb.WeatherPct * 100 // 存的是百分数(50=+50%),折算成万分比
	}
	// 见招拆招:上回合使用状态技能时本次固定加威力;只认紧邻的上一回合。
	if sb.LastStatusPower != 0 && st != nil && st.round > 0 &&
		st.lastSkillRound[u.PetID] == st.round-1 {
		if prev, ok := p.db.SkillBattleOf(st.lastSkill[u.PetID]); ok &&
			prev.DamType != 2 && prev.DamType != 3 {
			weatherPower += sb.LastStatusPower
		}
	}
	phys := sb.DamType == 2
	atk, def := u.Patk, tgt.pdef
	if !phys {
		atk, def = u.Matk, tgt.mdef
	}
	if atk <= 0 || def <= 0 || u.Lv <= 0 {
		return pvpDamageParts{}, false
	}
	// 槽位先手修正(拖拉机 1 号位 +1)与技能优先级同表比较。
	first := pvpActsFirst(p.pvpActionSpeed(u, tgt), tgt.spd, pvpSkillPriority(sb, pos))
	// 「入场首回合」特性(音速犬专注力等):只在入场回合、且该宠尚未行动时补入
	// (burstPending 在首次非被动行动后清除),服务器快照里还没带同效果 buff 时也能算对;
	// 用一次即失效,换下再上场才重新触发。
	entryTurn := false
	if st != nil && st.burstPending != nil && st.burstPending[u.PetID] {
		entryTurn = true
		// 入场回合结束仍未行动则特性过期;入场回合内首次行动后由 burstPending 清除。
		if st.round > 0 && st.entryRound != nil && st.entryRound[u.PetID] != st.round {
			entryTurn = false
		}
	}
	pc, hasPC := p.db.PetCombatOf(u.Base)
	buffs := u.Buffs
	if first || entryTurn {
		n := len(u.Buffs)
		if hasPC {
			if first {
				n += len(pc.FeatureFirst)
			}
			if entryTurn {
				n += len(pc.FeatureEntry)
			}
		}
		buffs = make([]pvpBuff, len(u.Buffs), n)
		copy(buffs, u.Buffs)
	}
	if first && hasPC {
		// 特性固有的先手 buff(顺风/破空)在服务器尚未下发时也计入;已观测到同效果则跳过。
		for _, bid := range pc.FeatureFirst {
			if !p.pvpHasBuffEffect(buffs, bid) {
				buffs = append(buffs, pvpBuff{ID: bid, Stack: 1})
			}
		}
	}
	if entryTurn && hasPC {
		for _, fb := range pc.FeatureEntry {
			e, ok := p.db.BuffEffectOf(fb[0])
			if !ok || !pvpStatBuffEffect(e) || p.pvpHasSameBuff(buffs, fb[0]) {
				continue
			}
			stack := fb[1]
			if stack < 1 {
				stack = 1
			}
			buffs = append(buffs, pvpBuff{ID: fb[0], Stack: stack})
		}
	}
	// 和弦共振:双方场上每有 1 种不同印记 → 魔攻+50%。服务器已下发
	// 20011588 时以服务器为准;未下发时按当前双方印记种类补一层。
	if p.pvpTraitActive(u, "和弦共振", pvpChordTraitBuffIDs) && !pvpHasBuffID(u.Buffs, 20011588) {
		if n := p.pvpMarkKinds(u.Buffs, tgt.buffs); n > 0 {
			cp := make([]pvpBuff, len(buffs), len(buffs)+1)
			copy(cp, buffs)
			buffs = append(cp, pvpBuff{ID: 20011588, Stack: n})
		}
	}
	as := p.pvpBuffStagesWeather(buffs, first, pvpWeatherOf(st))
	// 天光(7060220):系别与当前天气相同,影响本系加成、克制、系别威力 buff 与雨天水系加成。
	elem := pvpEffectiveElem(st, id, sb.Elem)
	// 迸发(order93):入场后的首次行动加威力;技能自带 + 被动授予的两部分都只在 pending 时计。
	if st.burstPending[u.PetID] {
		power += sb.BurstPower + as.burstPower
		if as.burstElem != nil {
			power += as.burstElem[elem]
		}
		// 雷暴(7110240):获得所有已生效过的迸发,每触发 1 次威力+10(能耗+1 不建模);
		// 计数是全队累计的,队友触发的迸发也算(双联脉冲 7110350 等)。
		if sb.BurstCopy > 0 {
			power += sb.BurstCopy * p.pvpBurstCount(st, u)
		}
	}
	elemPct, elemAdd := as.elemPowPct[elem], as.elemPowAdd[elem]
	powPct := as.powPct + elemPct
	// 雨天(小雨/大雨):水系技能威力 +75%,与其它威力百分比先相加,再乘本系/克制/等级。
	if st != nil && elem == 5 && pvpIsRain(st.weather) {
		powPct += 7500
	}
	if first {
		powPct += sb.FirstPower * 100 // 扇风/破空类「先于敌方攻击，本次技能威力+N%」(万分比)
	}
	if tgt.hasEnergy && sb.EnemyEnergyPow != 0 {
		powPct += tgt.energy * sb.EnemyEnergyPow // 坟场搏击:敌方每 1 能量,威力 -10%
	}
	// 冰钻特性:自己攻击时,按敌方身上的冰钻层数(对方技能总能耗)每层威力+10%。
	if tgt.iceDrill > 0 && (pvpHasBuffID(u.Buffs, 20630190) || pvpHasBuffID(u.Buffs, 28910052)) {
		powPct += tgt.iceDrill * 1000
	}
	// 变形活画:敌方每有 1 层增益,本次行动技能威力 +10%(速度加成在 pvpActionSpeed 里)。
	if p.pvpOwnTrait(u, "变形活画", pvpMimicTraitBuffIDs) {
		if n := p.pvpGainStacks(tgt.buffs); n > 0 {
			powPct += n * 1000
		}
	}
	// 血型吸引:敌方每携带 1 种系别的技能,本次固定威力 +10。
	if p.pvpOwnTrait(u, "血型吸引", pvpBloodTraitBuffIDs) {
		power += tgt.skillKinds * 10
	}
	// 指定技能固定加威力(BUFFBASE order64,如超级糖果隐藏 +60;服务器下发该 buff 才生效)。
	for _, b := range buffs {
		e, ok := p.db.BuffEffectOf(b.ID)
		if !ok {
			continue
		}
		if v := e.SkillPowAdd[id]; v != 0 {
			n := b.Stack
			if n < 1 {
				n = 1
			}
			power += v * n // 层数型(毒液渗透每层中毒 +20)按层累加
		}
	}
	eff := (float32(power+as.powAdd+elemAdd+weatherPower) + powerExtra) * (1 + float32(powPct+weatherPct)/10000)
	if eff < 0 {
		eff = 0
	}
	var stab float32 = 1.0
	if pc, ok := p.db.PetCombatOf(u.Base); ok {
		for _, t := range pc.Types {
			if t == elem {
				stab = 1.25 // 本系加成
				break
			}
		}
	}
	restr := p.db.RestrainMulti(elem, tgt.types)
	var atkUp, atkDn, defUp, defDn int32
	if phys {
		atkUp, atkDn, defUp, defDn = as.atkU, as.atkDn, tgt.pdefUp, tgt.pdefDn
	} else {
		atkUp, atkDn, defUp, defDn = as.matkU, as.matkDn, tgt.mdefUp, tgt.mdefDn
	}
	// 宇宙之眼:敌方(攻击方)每有 1 层星陨印记,防守方物防+10%;服务器已下发
	// 20011609 时由其层数结算,避免重复。
	if phys && tgt.eye && !pvpHasBuffID(tgt.buffs, 20011609) {
		if n := pvpStarStacks(u.Buffs); n > 0 {
			defUp += n * 1000
		}
	}
	stage := (1 + float32(atkUp+defDn)/10000) / (1 + float32(defUp+atkDn)/10000)
	if stage < 0 {
		stage = 0
	}
	disp := f32Round(eff * stab * restr * stage)
	// 恶龙的奢望:等级系数按伪等级算(服务器下发的六维已按伪等级重算,level 字段仍是真实等级)。
	lv := u.Lv
	if v, ok := st.evilLv[u.PetID]; ok {
		lv = v
	}
	var evilTaken float32 = 1.0
	if v, ok := st.evilLv[tgt.petID]; ok && v < 80 {
		evilTaken = 1.4 // 伪等级低于 80:受到伤害+40%
	}
	lf := (float32(lv)*45/100 + 10) / 41
	dmg := f32Floor(f32Round(float32(atk)*disp*lf) / float32(def))
	mul := 1 - float32(tgt.reduce)/10000
	if mul < 0.1 { // 减伤兜底,最多打到 10%
		mul = 0.1
	}
	// 星陨印记:非幻系技能命中时引爆全部层数,额外结算一次幻系伤害。
	// 公式参考 roco-star-dmg:n²+24n-24,攻防沿用本次技能的物/魔类型与攻防等级。
	starAllowed := elem != 20
	var starRestr float32
	if starAllowed {
		starRestr = p.db.RestrainMulti(20, tgt.types)
	}
	var starBoost float32 = 1.0
	if tgt.carnival && starRestr > 1 {
		starBoost = 1.25
	}
	var starDmg float32
	starPower, starCake := int32(0), int32(0)
	starStacks := tgt.star
	// 月牙雪糕:攻击前按敌方冻结层数补等量星陨印记,和已有印记一起在本次非幻系攻击引爆。
	// 2026-10-25 bid 6899 实测:冻结x6 → 印记+6,同一击 71+202(156 威力),层数与伤害均对上。
	if starAllowed && tgt.freeze > 0 && p.pvpTraitActive(u, "月牙雪糕", pvpCakeTraitBuffIDs) {
		starCake = tgt.freeze
		starStacks += starCake
	}
	if starStacks > 0 && starAllowed {
		starPower = starStacks*starStacks + 24*starStacks - 24
		starDisp := f32Round(float32(starPower) * starRestr * stage)
		starDmg = f32Floor(f32Floor(f32Round(float32(atk)*starDisp*lf)/float32(def)*mul) * starBoost * evilTaken)
	}
	// 连击:基础段数(EFFECT_CONF order32,乱打=5/音波弹=1)受攻击方连击 buff 修正,
	// 固定值优先(过滤类),否则加值(连击+1 按层)再乘百分比(暴风眼+100%)。
	// 敌方能量条件:穿膛(<=2 造成5倍)、背袭(=0 造成20倍),最终伤害乘区。
	condDmg := int32(100)
	if tgt.hasEnergy && sb.CondDamagePct > 0 &&
		pvpEnergyCond(tgt.energy, sb.EnemyEnergyCmp, sb.EnemyEnergyVal) {
		condDmg = sb.CondDamagePct
	}
	per := f32Floor(dmg * mul)
	if condDmg != 100 {
		per = f32Floor(per * float32(condDmg) / 100)
	}
	if sb.MixedPct > 0 && tgt.mixed {
		per = f32Floor(per * (1 + float32(sb.MixedPct)/100))
	}
	// 狂欢开始:本精灵受到的克制伤害 +25%(只对克制倍率 >1 的技能生效)。
	if tgt.carnival && restr > 1 {
		per = f32Floor(per * 1.25)
	}
	if evilTaken != 1 {
		per = f32Floor(per * evilTaken)
	}
	hits := sb.Hits
	if hits < 1 {
		hits = 1
	}
	if first && sb.FirstHits > 0 {
		hits = sb.FirstHits // 疾风刺:先手时 1 连击改为 3 连击
	}
	hits += pvpSlotVal(sb.SlotHits, pos) // 传感器:1/3 号位连击 +1
	if as.comboFix > 0 {
		hits = as.comboFix
	} else {
		hits += as.comboAdd
		if as.comboPct != 0 {
			hits = int32(f32Round(float32(hits) * (1 + float32(as.comboPct)/100)))
		}
	}
	// 侵蚀:敌方每 1 层中毒效果(中毒+中毒印记),自身连击数+1。
	hitsExtra := int32(0)
	if tgt.poison+tgt.mark > 0 && p.pvpTraitActive(u, "侵蚀", pvpErosionTraitBuffIDs) {
		hitsExtra = tgt.poison + tgt.mark
		hits += hitsExtra
	}
	if hits < 1 {
		hits = 1
	}
	if hits > 20 { // 异常叠层兜底
		hits = 20
	}
	// 多维击打:敌方每有 1 层星陨印记,本次连击 +1。技能本身是幻系,不引爆印记(星陨伤害仍为 0)。
	starHits := int32(0)
	if sb.StarHits && tgt.star > 0 {
		starHits = tgt.star
		hits += starHits
	}
	// 黑加尔「一意孤行」:使用选择技能后额外释放1次相同效果,伤害按完整两次结算;
	// 触发后隔 1 回合才能再次触发。星陨引爆等命中后附加只算一次,不随第二次释放重复。
	if sb.ForkSkill && p.pvpChoiceRepeat(st, u) {
		per *= 2
	}
	return pvpDamageParts{
		disp: disp, per: per, hits: hits, hitsExtra: hitsExtra, starHits: starHits,
		freezeApply: p.pvpFreezeApply(st, u, id),
		star:        starDmg, starPower: starPower, starStacks: starStacks, starCake: starCake,
		starAllowed: starAllowed, starAtk: atk, starDef: def,
		starLf: lf, starMul: mul, starRestr: starRestr, starStage: stage, starBoost: starBoost,
	}, true
}

// findPvpPet 按 pet_id 在队伍里找宠。
func findPvpPet(team pvpTeam, petID int32) *pvpPet {
	if petID == 0 {
		return nil
	}
	for i := range team.Pets {
		if team.Pets[i].PetID == petID {
			return &team.Pets[i]
		}
	}
	return nil
}

// pvpMarkActor 把施法者标记为其所在侧的出战宠。归属判据:
// caster_uin(实测服务器恒发 0,常不可用)> 已入册 pet_id > 攻击目标反推 > 唯一阵亡侧。
// pet_id 号段不固定(实测有局我方 401-406、敌方 1-6,与另一局正好相反),不能按号段猜。
// 施法者尚未入册时(死亡换宠常不发 change_pet,新宠只出现在 caster_id 里)按后两级归队。
func (p *Pipeline) pvpMarkActor(st *pvpState, caster, uin, target int32) {
	if caster == 0 {
		return
	}
	if uin != 0 { // 观战模式下 me/foe 的 Uin 均为 0,uin=0 不能当归属判据
		switch uin {
		case st.me.Uin:
			if !pvpTeamHas(st.me, caster) {
				mergePvpTeam(&st.me, pvpTeam{Pets: []pvpPet{{PetID: caster}}})
			}
			st.meActive = caster
			st.meDown = false
			return
		case st.foe.Uin:
			if !pvpTeamHas(st.foe, caster) {
				meteorLogLine("PVP FOEPET cast-unknown caster=%d uin=%d(占位入册)", caster, uin)
				mergePvpTeam(&st.foe, pvpTeam{Pets: []pvpPet{{PetID: caster}}})
			}
			st.foeActive = caster
			st.foeDown = false
			return
		}
	}
	// caster_uin 缺失:pet_id 已在某侧则直接更新出战位,并清该侧阵亡标记
	// (该侧已有新宠在场上施法,残留的 down 会把对面换上的新宠误归到本侧)。
	if pvpTeamHas(st.me, caster) {
		st.meActive = caster
		st.meDown = false
		return
	}
	if pvpTeamHas(st.foe, caster) {
		st.foeActive = caster
		st.foeDown = false
		return
	}
	// 未知 caster(疑似死亡换宠的新宠):攻击我方宠→敌方;攻击敌方宠→我方;
	// 无目标线索时归入唯一阵亡的一侧。
	switch {
	case target != 0 && target != caster && pvpTeamHas(st.me, target):
		meteorLogLine("PVP FOEPET dead-swap caster=%d target=%d(攻击我方→敌方新宠)", caster, target)
		mergePvpTeam(&st.foe, pvpTeam{Pets: []pvpPet{{PetID: caster}}})
		st.foeActive = caster
		st.foeDown = false
	case target != 0 && target != caster && pvpTeamHas(st.foe, target):
		meteorLogLine("PVP MEPET dead-swap caster=%d target=%d(攻击敌方→我方新宠)", caster, target)
		mergePvpTeam(&st.me, pvpTeam{Pets: []pvpPet{{PetID: caster}}})
		st.meActive = caster
		st.meDown = false
	case st.foeDown && !st.meDown:
		meteorLogLine("PVP FOEPET dead-swap caster=%d(仅敌方阵亡)", caster)
		mergePvpTeam(&st.foe, pvpTeam{Pets: []pvpPet{{PetID: caster}}})
		st.foeActive = caster
		st.foeDown = false
	case st.meDown && !st.foeDown:
		meteorLogLine("PVP MEPET dead-swap caster=%d(仅我方阵亡)", caster)
		mergePvpTeam(&st.me, pvpTeam{Pets: []pvpPet{{PetID: caster}}})
		st.meActive = caster
		st.meDown = false
	}
}

// pvpTeamSkillSig 探针用:把一侧每只宠的 pet_id/名字/已归集技能数列成一行。
func pvpTeamSkillSig(team pvpTeam) string {
	var sb strings.Builder
	for i := range team.Pets {
		if i > 0 {
			sb.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%d(%s):%v", team.Pets[i].PetID, team.Pets[i].Name, team.Pets[i].Skills)
	}
	return sb.String()
}

// pvpTeamHas 队伍里是否有该 pet_id 的宠。
func pvpTeamHas(team pvpTeam, petID int32) bool {
	for _, u := range team.Pets {
		if u.PetID == petID {
			return true
		}
	}
	return false
}

// pickPvpActive 选出战宠:优先 cur(change_pet/skill_cast 维护的当前出战位;
// pos 可能只在 ENTER 下发、换宠后不刷新,不能反过来覆盖 cur),cur 无效时才用
// pos>=0 兜底,再兜底第一只。
func pickPvpActive(team pvpTeam, cur int32) int32 {
	if cur != 0 && pvpTeamHas(team, cur) {
		return cur
	}
	for _, u := range team.Pets {
		if u.HasPos && u.Pos >= 0 && u.PetID != 0 {
			return u.PetID
		}
	}
	if len(team.Pets) > 0 {
		return team.Pets[0].PetID
	}
	return 0
}

// pvpFillActiveHp 在出战宠当前血量尚未同步时按生命上限占位。
// 只对出战宠生效(场下未知血量仍保持未知);写入 hp 表后,换下场时自然保留。
func pvpFillActiveHp(st *pvpState, team *pvpTeam, activeID int32) {
	if st == nil || team == nil || activeID == 0 {
		return
	}
	if st.hp == nil {
		st.hp = map[int32]int32{}
	}
	if _, ok := st.hp[activeID]; ok {
		return
	}
	if u := findPvpPet(*team, activeID); u != nil && u.Hp > 0 {
		st.hp[activeID] = u.Hp
	}
}

// pvpTeamPayload 输出该侧玩家、当前出战宠与其余精灵的完整快照(无宠时仅玩家信息)。
// 技能一律取服务器下发的 skill_round_data(双方回合末均带)。
// tgt 非空时(双方出战卡各自传入对方出战宠)为每个直接伤害技能预估伤害。
func (p *Pipeline) pvpTeamPayload(st *pvpState, team pvpTeam, hp map[int32]int32, active int32, tgt *pvpDmgTarget) map[string]any {
	out := map[string]any{"uin": team.Uin, "name": team.Name}
	if len(team.Items) > 0 { // 只显示 PVP 战斗道具(白名单三类);is_equipped 无区分度(背包普通道具也标 true)不用
		items := make([]map[string]any, 0, len(team.Items))
		for _, it := range team.Items {
			if !pvpBattleItem[it.ConfID] {
				continue
			}
			nm := p.db.ItemName(it.ConfID)
			if nm == "" {
				nm = fmt.Sprintf("道具%d", it.ConfID)
			}
			items = append(items, map[string]any{"id": it.ConfID, "name": nm, "num": it.Num, "eq": it.Eq})
		}
		if len(items) > 0 {
			out["items"] = items
		}
	}
	var u *pvpPet
	for i := range team.Pets {
		if active != 0 && team.Pets[i].PetID == active {
			u = &team.Pets[i]
			break
		}
	}
	if u == nil && len(team.Pets) > 0 {
		u = &team.Pets[0]
	}
	if u == nil {
		return out
	}
	skills := p.pvpPetSkills(st, u, tgt)
	extraSkills := p.pvpExtraSkills(st, u, tgt)
	if tgt != nil {
		for _, list := range [][]map[string]any{skills, extraSkills} {
			for _, s := range list {
				c, ok := p.pvpCalcDamage(st, u, s["id"].(int32), tgt, 0)
				dmg, hits, kill := int32(0), int32(0), false
				if ok {
					dmg, hits, kill = pvpDamageOut(c, tgt)
				}
				if dmg > 0 {
					s["dmg"] = dmg
					s["hits"] = hits
					if c.hitsExtra > 0 {
						s["hitsExtra"] = c.hitsExtra
					}
					if c.starHits > 0 {
						s["starHits"] = c.starHits // 多维击打:按目标星陨层数追加的连击段数
					}
					s["kill"] = kill
					if c.star > 0 {
						star := int32(f32Floor(c.star))
						s["star"] = star
						s["starStacks"] = c.starStacks
						s["starPower"] = c.starPower
						if c.starCake > 0 {
							s["starCake"] = c.starCake // 其中月牙雪糕按冻结层数补的层数
						}
						s["skillDmg"] = dmg - star // 保证 tooltip 的技能+引爆正好等于总伤害
					}
					if c.starStacks > 0 && c.starAllowed {
						need, ok := pvpMinStarForKill(c, tgt)
						s["starNeed"] = need
						s["starNeedOK"] = ok
					}
					// 双防未下发时的第二档预估(种族+个体10,不采信极限个体面板)。
					if at := tgt.altTarget(); at != nil {
						if c2, ok2 := p.pvpCalcDamage(st, u, s["id"].(int32), at, 0); ok2 {
							d2, _, kill2 := pvpDamageOut(c2, at)
							if d2 > 0 && d2 != dmg {
								s["dmgAlt"] = d2
								s["killAlt"] = kill2
								if c2.star > 0 {
									s["skillDmgAlt"] = d2 - int32(f32Floor(c2.star))
								}
							}
						}
					}
				}
				// 回合末状态伤害:技能直接伤害之后若被灼烧/中毒/寄生补刀,单独标出。
				if dot, _ := s["dotDmg"].(int32); dot > 0 && tgt.curHp > 0 {
					s["dotKill"] = dmg+dot >= tgt.curHp
					s["dotTotal"] = dmg + dot
				}
			}
		}
	}
	pet := p.pvpPetBriefWith(st, p.pvpEntryBuffPet(st, u), hp)
	if sm := p.pvpSnowmanState(st, u); sm != nil {
		pet["snowman"] = sm
	}
	pet["skills"] = skills
	if len(extraSkills) > 0 {
		pet["extraSkills"] = extraSkills
	}
	if pvpChargeStacks(u.Buffs) > 0 {
		pet["charge"] = true
		if st != nil {
			if sid := st.lastSkill[u.PetID]; sid != 0 {
				if sb, ok := p.db.SkillBattleOf(sid); ok && sb.Charge {
					if nm := p.db.SkillName(sid); nm != "" {
						pet["chargeSkill"] = nm
					}
				}
			}
		}
	}
	out["pet"] = pet
	// 其余精灵(双方都输出):出战宠除外,仅占位未补到名字的未知宠跳过。
	others := make([]map[string]any, 0, len(team.Pets))
	for i := range team.Pets {
		o := &team.Pets[i]
		if o.PetID == u.PetID || (o.Name == "" && o.Gid == 0) {
			continue
		}
		b := p.pvpPetBriefWith(st, o, hp)
		b["skills"] = p.pvpPetSkills(st, o, tgt)
		if len(o.ExtraSkills) > 0 {
			b["extraSkills"] = p.pvpExtraSkills(st, o, tgt)
		}
		others = append(others, b)
	}
	if len(others) > 0 {
		out["others"] = others
	}
	return out
}

// pvpPetSkills 输出一只宠的 4 个主技能条目(服务器下发的 skill_round_data),
// 前端据此拼图标 + 中文名悬浮提示。有 pos 时按 1~4 号位排序,机械系传动后
// 图标顺序与游戏内技能位一致。
func (p *Pipeline) pvpPetSkills(st *pvpState, u *pvpPet, tgt *pvpDmgTarget) []map[string]any {
	return p.pvpSkillEntries(st, u, u.Skills, tgt, false)
}

// pvpExtraSkills 输出夺目等额外技能(pos 5~7);它们不参与号位/传动/相邻机制。
func (p *Pipeline) pvpExtraSkills(st *pvpState, u *pvpPet, tgt *pvpDmgTarget) []map[string]any {
	if len(u.ExtraSkills) == 0 {
		return nil
	}
	return p.pvpSkillEntries(st, u, u.ExtraSkills, tgt, true)
}

func (p *Pipeline) pvpSkillEntries(st *pvpState, u *pvpPet, ids []int32, tgt *pvpDmgTarget, extra bool) []map[string]any {
	ids = append([]int32{}, ids...)
	if !extra {
		allPos := len(ids) > 0
		for _, id := range ids {
			if pvpSkillPos(u, id) == 0 {
				allPos = false
				break
			}
		}
		if allPos {
			sort.SliceStable(ids, func(i, j int) bool {
				return pvpSkillPos(u, ids[i]) < pvpSkillPos(u, ids[j])
			})
		}
	}
	out := make([]map[string]any, 0, len(ids))
	burnGrows := p.pvpBurnGrows(st)
	for _, id := range ids {
		s := map[string]any{
			"id":   id,
			"name": p.db.SkillName(id),
			"icon": p.db.SkillIcon(id),
			"desc": p.db.SkillDesc(id),
		}
		if !extra {
			if src := u.SkillCopiedFrom[id]; src != 0 {
				s["copiedFrom"] = src
				if nm := p.db.SkillName(src); nm != "" {
					s["copiedName"] = nm
				}
			}
		}
		pos := int32(0)
		if extra {
			s["extra"] = true // 额外技能:不显示号位,不参与传动/相邻
		} else {
			pos = pvpSkillPos(u, id)
			if pos > 0 {
				s["pos"] = pos
			}
		}
		if dmg := u.SkillDamage[id]; dmg > 0 {
			s["srv"] = dmg // 服务器下发的 damage_param(技能伤害预览,非实际扣血)
		}
		direct := false
		if sb, ok := p.db.SkillBattleOf(id); ok {
			direct = sb.DamType == 2 || sb.DamType == 3
			// 服务器下发的 cost_energy 是当前实际能耗(可能被双方特性加减);
			// 与基础能耗不同时一并给出,前端标红「+N」。
			cost := p.pvpSkillCost(st, u, id)
			s["cost"] = cost
			if cost != sb.EnergyCost {
				s["costBase"] = sb.EnergyCost
			}
			if v := p.pvpNearBonus(u, pos, func(x gamedata.SkillBattle) int32 { return x.NearPower }); v != 0 {
				s["nearPow"] = v // 相邻减压阀:本技能威力修正
			}
			if v := p.pvpNearBonus(u, pos, func(x gamedata.SkillBattle) int32 { return x.NearCost }); v != 0 {
				s["nearCost"] = v // 相邻轴承支撑:本技能能耗修正
			}
			if sb.AdjMode != 0 && tgt != nil {
				if value, replace, left, right, ok := p.pvpRule24Extra(st, u, id, pos, tgt); ok {
					s["adjMode"] = sb.AdjMode
					s["adjDiv"] = sb.AdjDiv
					s["adjL"] = left
					s["adjR"] = right
					s["adjVal"] = int32(f32Round(value))
					s["adjReplace"] = replace
				}
			}
			if sb.Charge {
				s["charge"] = true // 需蓄力:下回合释放,伤害为释放时预估
			}
			if !extra {
				if tr := p.pvpEffectiveTransmit(u, id, pos); tr > 0 {
					s["tr"] = tr // 回合开始传动层数(技能自身 + 特性叠加)
					if tb := p.pvpTraitTransmit(u, pos); tb > 0 {
						s["trTrait"] = tb
						if sb.Transmit > 0 {
							s["trSkill"] = sb.Transmit
						}
					}
				}
				if sb.Choice {
					s["choice"] = true // 二选一:威力加成(估算采用)或额外传动
				}
				if sb.PosChangePower != 0 {
					s["gp"] = sb.PosChangePower
					if st != nil {
						s["gpN"] = st.skillPosChanges[u.PetID][id] // 本技能自身已观测到的号位变化次数
					}
				}
				if v := pvpSlotVal(sb.SlotPower, pos); v != 0 {
					s["slotPow"] = v
				}
				if v := pvpSlotVal(sb.SlotHits, pos); v != 0 {
					s["slotHits"] = v
				}
				if v := pvpSlotVal(sb.SlotCost, pos); v != 0 {
					s["slotCost"] = v
				}
				if v := pvpSlotVal(sb.SlotPrio, pos); v != 0 {
					s["slotPrio"] = v
				}
			}
		}
		// 本次技能会施加冻结时,预算结算后的斩杀线(打喷嚏 3 连击 + 加个雪球 = 9 层)。
		if apply := p.pvpFreezeApply(st, u, id); apply > 0 && tgt != nil {
			if pvpTypeIsIce(tgt.types) {
				s["freezeImmune"] = true
			} else {
				total := tgt.freeze + apply
				pct := total * 5
				if pct > 100 {
					pct = 100
				}
				th := pvpFreezeThreshold(tgt.maxHp, total)
				s["freeze"] = apply
				s["freezePct"] = pct
				s["freezeHp"] = th
				if name, add := p.pvpFreezeTrait(st, u, id); add > 0 {
					s["freezeTrait"] = name
					s["freezeTraitN"] = add
				}
				if tgt.curHp > 0 && th > 0 && tgt.curHp <= th {
					s["freezeKill"] = true
				}
			}
		}
		// 技能自身 + 特性附加的灼烧/中毒/寄生,以及结算后的回合末伤害。
		if tgt != nil {
			app := p.pvpStatusApplications(st, u, id, tgt)
			burnAfter := tgt.burn + app.burn
			if burnAfter > 99 {
				burnAfter = 99
			}
			poisonAfter := tgt.poison + app.poison
			if poisonAfter > 99 {
				poisonAfter = 99
			}
			parasiteAfter := tgt.parasite + app.parasite
			if parasiteAfter > 99 {
				parasiteAfter = 99
			}
			burnDmg, burnMult, burnImmune := p.pvpBurnDamage(tgt.maxHp, burnAfter, tgt.types)
			resist := pvpHasBuffID(tgt.buffs, 21660020)
			pdmg, mdmg, poisonImmune := p.pvpPoisonDamage(tgt.maxHp, poisonAfter, tgt.mark, tgt.types, resist)
			parasiteDmg, parasiteImmune := p.pvpParasiteDamage(tgt.maxHp, parasiteAfter, tgt.types)
			if app.burn > 0 {
				s["burn"] = app.burn
				s["burnAfter"] = burnAfter
				s["burnDmg"] = burnDmg
				s["burnMult"] = burnMult
				s["burnGrow"] = burnGrows
				s["burnNext"] = pvpBurnNextStacks(burnAfter, burnGrows)
				if app.burnTrait != "" {
					s["burnTrait"] = app.burnTrait
					s["burnTraitN"] = app.burnTraitN
				}
				if burnImmune {
					s["burnImmune"] = true
				}
			}
			if app.poison > 0 {
				s["poison"] = app.poison
				s["poisonAfter"] = poisonAfter
				s["poisonDmg"] = pdmg + mdmg
				s["poisonMarkDmg"] = mdmg
				s["poisonImmune"] = poisonImmune
				if app.poisonTrait != "" {
					s["poisonTrait"] = app.poisonTrait
					s["poisonTraitN"] = app.poisonTraitN
				}
			}
			if app.parasite > 0 {
				s["parasite"] = app.parasite
				s["parasiteAfter"] = parasiteAfter
				s["parasiteDmg"] = parasiteDmg
				s["parasiteImmune"] = parasiteImmune
				if app.parasTrait != "" {
					s["parasiteTrait"] = app.parasTrait
					s["parasiteTraitN"] = app.parasTraitN
				}
			}
			dot := burnDmg + pdmg + mdmg + parasiteDmg
			if dot > 0 && (direct || app.burn > 0 || app.poison > 0 || app.parasite > 0) {
				s["dotDmg"] = dot
			}
		}
		out = append(out, s)
	}
	return out
}

// pvpPetBrief 一只精灵的基础信息(名字/等级/类型/当前与上限血量/四维),不含技能。
// 类型标签:PVP 不显示异色(mutation_type),只显示血脉/首领(blood_id)。
func (p *Pipeline) pvpPetBrief(u *pvpPet, hp map[int32]int32) map[string]any {
	return p.pvpPetBriefWith(nil, u, hp)
}

// pvpPetBriefWith 同 pvpPetBrief,额外带对局状态:煤渣草在场时灼烧层数改为增长。
func (p *Pipeline) pvpPetBriefWith(st *pvpState, u *pvpPet, hp map[int32]int32) map[string]any {
	burnGrows := p.pvpBurnGrows(st)
	typeName := p.db.BloodName(uint32(u.Blood))
	if typeName == "" && u.Blood == 0 {
		typeName = "普通"
	}
	curHp, hpKnown := hp[u.PetID]
	// name_src=PNS_MONSTER_CONF 的单位服务器不发 name(客户端自己按 monster conf 显示),
	// 这里按 base 回退查名,否则卡片只能显示「未知」。
	petName := u.Name
	if petName == "" && u.Base > 0 {
		if info, ok := p.db.PetBase(uint32(u.Base)); ok {
			petName = info.Name
		}
	}
	pdef, mdef := u.Pdef, u.Mdef
	if pdef == 0 {
		pdef = u.PdefAttr
	}
	if mdef == 0 {
		mdef = u.MdefAttr
	}
	out := map[string]any{
		"petId":     u.PetID,
		"gid":       u.Gid,
		"name":      petName,
		"base":      u.Base,
		"lv":        u.Lv,
		"typeName":  typeName,
		"hp":        curHp,   // 当前血量(pet_sync_info)
		"hpKnown":   hpKnown, // 是否已收到当前血量:0 血与「未下发」要区分
		"maxHp":     u.Hp,    // 生命上限(battle_attr)
		"spd":       p.pvpEffectiveSpeed(u),
		"spdBase":   u.Spd,
		"patk":      u.Patk,
		"matk":      u.Matk,
		"pdef":      pdef,
		"mdef":      mdef,
		"energy":    u.Energy,
		"hasEnergy": u.HasEnergy,
	}
	if u.Nature > 0 {
		// 性格只作展示:面板四维是性格加成后的 battle_attr,伤害公式不需要再乘性格系数。
		out["nature"] = u.Nature
		out["natureName"] = p.db.Nature(uint32(u.Nature))
	}
	pc, hasPC := p.db.PetCombatOf(u.Base)
	if hasPC && pc.MaxEnergy > 0 {
		out["maxEnergy"] = pc.MaxEnergy
	}
	// 换观战方向后该侧技能位断流:当前顺序是按传动规则本地模拟的(非服务器数据)。
	if u.PosStale {
		out["posStale"] = true
	}
	// 自身特性名:服务器下发的同名 buff 即使数据表里没标 t(例如该 buff_id 也被敌方效果引用),
	// 也按特性展示,避免「悼亡」被拆成力增/魔增。
	featureName := ""
	if hasPC {
		featureName = pc.FeatureName
	}
	if n := pvpFreezeStacks(u.Buffs); n > 0 {
		immune := hasPC && pvpTypeIsIce(pc.Types)
		threshold := int32(0)
		if !immune {
			threshold = pvpFreezeThreshold(u.Hp, n)
		}
		cur := hp[u.PetID]
		pct := n * 5
		if pct > 100 {
			pct = 100
		}
		out["freeze"] = map[string]any{
			"s": n, "pct": pct, "hp": threshold, "immune": immune,
			"lethal": !immune && threshold > 0 && cur > 0 && cur <= threshold,
		}
	}
	// 蓄力状态统一输出为卡片胶囊(替补没有 lastSkill 时显示通用「蓄力中」),
	// 不再额外生成 buff 徽章,避免重复。
	if pvpChargeStacks(u.Buffs) > 0 {
		out["charge"] = true
	}
	// 中毒/中毒印记是两种效果:中毒(20070010/28810018)对毒系无效;印记(20070011/20070012)
	// 是印记伤害,毒系照常结算。两者都按 3% 最大生命 × 层数 × 毒系对目标系别的克制倍率,
	// 但免疫/抗性只作用于中毒。
	pn, mn := pvpPoisonStacks(u.Buffs), pvpPoisonMarkStacks(u.Buffs)
	if pn+mn > 0 {
		types := []int32{}
		if hasPC {
			types = pc.Types
		}
		poisonImmune := pvpTypeHas(types, 12)
		resist := pvpHasBuffID(u.Buffs, 21660020)
		poisonMul := p.db.RestrainMulti(12, types)
		pdmg, mdmg := int32(0), int32(0)
		if u.Hp > 0 {
			if !poisonImmune && pn > 0 {
				pdmg = int32(f32Floor(float32(u.Hp) * float32(pn) * 0.03 * poisonMul))
				if resist {
					pdmg /= 2
				}
			}
			mdmg = int32(f32Floor(float32(u.Hp) * float32(mn) * 0.03 * poisonMul))
		}
		pct := (pn + mn) * 3
		if pct > 100 {
			pct = 100
		}
		out["poison"] = map[string]any{
			"s": pn, "m": mn, "pct": pct, "dmg": pdmg + mdmg,
			"pdmg": pdmg, "mdmg": mdmg,
			"immune": poisonImmune, "resist": resist,
		}
	}
	// 灼烧:回合末 2% 生命 × 层数,火系免疫;常规层数减半,煤渣草在场时改为增长。
	// 伤害吃火系对目标系别的克制倍率(与中毒一致),按 min(最大生命,1000) 计基数。
	if n := pvpBurnStacks(u.Buffs); n > 0 {
		types := []int32{}
		if hasPC {
			types = pc.Types
		}
		dmg, mult, immune := p.pvpBurnDamage(u.Hp, n, types)
		nextS := pvpBurnNextStacks(n, burnGrows)
		nextDmg, _, _ := p.pvpBurnDamage(u.Hp, nextS, types)
		pct := n * 2
		if pct > 100 {
			pct = 100
		}
		cur := hp[u.PetID]
		out["burn"] = map[string]any{
			"s": n, "pct": pct, "dmg": dmg, "mult": mult, "immune": immune,
			"nextS": nextS, "nextDmg": nextDmg, "grow": burnGrows,
			"lethal": !immune && dmg > 0 && cur > 0 && dmg >= cur,
		}
	}
	// 寄生:回合末 2% 生命 × 层数并给敌方回等量生命,草系免疫;层数不衰减。
	if n := pvpParasiteStacks(u.Buffs); n > 0 {
		types := []int32{}
		if hasPC {
			types = pc.Types
		}
		dmg, immune := p.pvpParasiteDamage(u.Hp, n, types)
		pct := n * 2
		if pct > 100 {
			pct = 100
		}
		cur := hp[u.PetID]
		out["parasite"] = map[string]any{
			"s": n, "pct": pct, "dmg": dmg, "heal": dmg, "immune": immune,
			"lethal": !immune && dmg > 0 && cur > 0 && dmg >= cur,
		}
	}
	// 引电:2 层自动引爆,25% 最大生命的电系伤害;电系精灵免疫。
	// 伤害只吃电系克制/抵抗,不吃攻防面板。
	if n := pvpShockStacks(u.Buffs); n > 0 {
		types := []int32{}
		if hasPC {
			types = pc.Types
		}
		immune := pvpTypeHas(types, 11)
		var mult float32
		if !immune {
			mult = p.db.RestrainMulti(11, types)
			if mult <= 0 {
				immune, mult = true, 0
			}
		}
		per := int32(0)
		if !immune && u.Hp > 0 {
			per = int32(f32Floor(float32(u.Hp) * 0.25 * mult))
		}
		triggers := n / 2
		dmg := per * triggers
		next := int32(0)
		if n%2 == 1 {
			next = per
		}
		cur := hp[u.PetID]
		out["shock"] = map[string]any{
			"s": n, "per": per, "dmg": dmg, "next": next,
			"mult": mult, "immune": immune,
			"lethal": triggers > 0 && dmg > 0 && cur > 0 && dmg >= cur,
		}
	}
	// 服务器有时不下发敌方实际速度(battle_attr[6]=0),只带 battle_common_pet_info
	// 的 speed_min/speed_max;此时卡片显示可能范围,不要空成 —。
	if u.Spd <= 0 {
		switch {
		case u.SpdMin > 0 && u.SpdMax > 0:
			out["spdRange"] = fmt.Sprintf("%d~%d", u.SpdMin, u.SpdMax)
		case u.SpdMin > 0:
			out["spdRange"] = fmt.Sprintf("%d+", u.SpdMin)
		case u.SpdMax > 0:
			out["spdRange"] = fmt.Sprintf("≤%d", u.SpdMax)
		}
	}
	// 属性 buff 徽章:物攻/魔攻/物防/魔防/速度 增减(a/m/pu/mu/pd/md/su 万分比,正=增 负=减)。
	// 一只宠可叠多个 buff(如「叠加态」同时给力增+魔增),每个受影响属性各出一枚徽章。
	var bf []map[string]any
	for _, b := range u.Buffs {
		if b.ID == pvpShockBuffID {
			continue // 引电由专用胶囊展示层数与预估引爆伤害
		}
		if pvpPoisonBuffIDs[b.ID] {
			continue // 中毒由专用胶囊展示层数与回合末预计毒伤
		}
		if pvpPoisonMarkBuffIDs[b.ID] {
			continue // 中毒印记并入中毒胶囊,避免重复徽章
		}
		if pvpBurnBuffIDs[b.ID] {
			continue // 灼烧由专用胶囊展示层数与回合末伤害
		}
		if pvpParasiteBuffIDs[b.ID] {
			continue // 寄生由专用胶囊展示层数与回合末伤害
		}
		e, ok := p.db.BuffEffectOf(b.ID)
		if !ok {
			continue
		}
		stack := b.Stack
		if stack < 1 {
			stack = 1
		}
		before := len(bf)
		// 特性/被动技能 buff(爆燃/图书守卫者/淬炼火等)按名字单独出一枚徽章,
		// 不再拆成力增/魔增;具体效果看 desc,伤害预估仍按各乘区字段照常结算。
		// 服务器会把对手特性的标记 buff 挂到本侧精灵身上(如沉铁兽「变形活画」
		// 出现在闪电鳗鱼)。本宠特性名已知时,同名的别家特性不再当成本宠特性。
		ownTrait := featureName != "" && e.Name == featureName
		if e.Trait || ownTrait {
			if !ownTrait && featureName != "" && p.db.IsPetFeatureName(e.Name) {
				continue
			}
			// 同一特性可能由本体 buff + 效果占位 buff 重复下发(如灵魂灼伤
			// 20230840/20230850),按特性名只展示一次。
			dup := false
			for _, b := range bf {
				if b["k"] == "t" && b["n"] == e.Name {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			tb := map[string]any{"n": e.Name, "k": "t", "s": stack}
			if e.Desc != "" {
				tb["d"] = e.Desc
			}
			bf = append(bf, tb)
			continue
		}
		// 蓄力状态(order88)不在这里出徽章:统一由卡片上的「蓄力中」胶囊展示,
		// 避免同一只宠同时出现「蓄力」徽章 + 「蓄力中」胶囊。
		if e.Charge {
			continue
		}
		// 技能威力修正(如放晴「光系技能威力+10%/层」):没有四维变化,单独出徽章。
		// 数据里有些特性占位 buff 会带某系威力 0%(如月牙雪糕 20231130),没有实际效果,过滤掉。
		elemPct := make(map[int32]int32, len(e.ElemPowPct))
		for el, v := range e.ElemPowPct {
			if v != 0 {
				elemPct[el] = v
			}
		}
		elemAdd := make(map[int32]int32, len(e.ElemPowAdd))
		for el, v := range e.ElemPowAdd {
			if v != 0 {
				elemAdd[el] = v
			}
		}
		if len(elemPct) > 0 || len(elemAdd) > 0 || e.PowPct != 0 || e.PowAdd != 0 {
			pb := map[string]any{"n": e.Name, "k": "e", "s": stack}
			if e.Desc != "" {
				pb["d"] = e.Desc
			}
			switch {
			case len(elemPct) == 1 && len(elemAdd) == 0 && e.PowPct == 0 && e.PowAdd == 0:
				for el, v := range elemPct {
					pb["l"] = fmt.Sprintf("%s系威力+%g%%", p.db.TypeName(el), float64(v*stack)/100)
				}
			case len(elemAdd) == 1 && len(elemPct) == 0 && e.PowPct == 0 && e.PowAdd == 0:
				for el, v := range elemAdd {
					pb["l"] = fmt.Sprintf("%s系威力+%d", p.db.TypeName(el), v*stack)
				}
			case e.PowPct != 0 && len(elemPct) == 0 && len(elemAdd) == 0 && e.PowAdd == 0:
				pb["l"] = fmt.Sprintf("威力+%g%%", float64(e.PowPct*stack)/100)
			case e.PowAdd != 0 && len(elemPct) == 0 && len(elemAdd) == 0 && e.PowPct == 0:
				pb["l"] = fmt.Sprintf("威力+%d", e.PowAdd*stack)
			}
			// 无名且没有可读标签时是内部标记 buff,不要显示成空白徽章。
			if pb["l"] != nil || e.Name != "" {
				bf = append(bf, pb)
			}
		}
		if e.AtkU != 0 {
			bf = append(bf, map[string]any{"n": e.Name, "k": badgeKind("p", e.AtkU), "s": stack})
		}
		if e.MatkU != 0 {
			bf = append(bf, map[string]any{"n": e.Name, "k": badgeKind("m", e.MatkU), "s": stack})
		}
		if e.AtkD != 0 {
			bf = append(bf, map[string]any{"n": e.Name, "k": badgeKind("p", -e.AtkD), "s": stack})
		}
		if e.MatkD != 0 {
			bf = append(bf, map[string]any{"n": e.Name, "k": badgeKind("m", -e.MatkD), "s": stack})
		}
		if e.PdefU != 0 {
			bf = append(bf, map[string]any{"n": e.Name, "k": badgeKind("d", e.PdefU), "s": stack})
		}
		if e.PdefD != 0 {
			bf = append(bf, map[string]any{"n": e.Name, "k": badgeKind("d", -e.PdefD), "s": stack})
		}
		if e.MdefU != 0 {
			bf = append(bf, map[string]any{"n": e.Name, "k": badgeKind("f", e.MdefU), "s": stack})
		}
		if e.MdefD != 0 {
			bf = append(bf, map[string]any{"n": e.Name, "k": badgeKind("f", -e.MdefD), "s": stack})
		}
		if e.SpdU != 0 || e.SpdAdd != 0 {
			v := e.SpdU
			if v == 0 {
				v = e.SpdAdd
			}
			bf = append(bf, map[string]any{"n": e.Name, "k": badgeKind("s", v), "s": stack})
		}
		// 连击次数修正(如「连击」debuff 每层连击次数-1):徽章展示每层修正值,
		// v 供前端拼「连击-1」;该修正本身在 pvpBuffStages.comboAdd 中已计入伤害预估。
		if e.ComboAdd != 0 {
			k := "c+"
			if e.ComboAdd < 0 {
				k = "c-"
			}
			bf = append(bf, map[string]any{"n": e.Name, "k": k, "s": stack, "v": e.ComboAdd})
		}
		// 没有数值乘区可展示的减益/印记(如萌化、冻结、某些印记)也出一枚状态徽章;
		// 已有力增/威力/连击等徽章时不重复。
		if len(bf) == before && (e.Debuff || e.Mark) && e.Name != "" {
			k := "db"
			if e.Mark {
				k = "mk"
			}
			b := map[string]any{"n": e.Name, "k": k, "s": stack}
			if e.Desc != "" {
				b["d"] = e.Desc
			}
			bf = append(bf, b)
		}
	}
	if len(bf) > 0 {
		out["buffs"] = bf
	}
	return out
}

// badgeKind 攻击类 buff 的展示标记:p/m 通道 + 增减方向(+/-)。
func badgeKind(ch string, v int32) string {
	if v < 0 {
		return ch + "-"
	}
	return ch + "+"
}
