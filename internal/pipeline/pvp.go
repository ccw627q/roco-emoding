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
	PetID       int32
	Gid         int32
	Name        string
	Base        int32
	Mut         int32
	Blood       int32
	Lv          int32
	Pos         int32           // 出战站位:>=0 出战位,-1 替补席
	HasPos      bool            // 是否已收到 pos 字段
	Hp          int32           // battle_attr[1] 生命上限
	Patk        int32           // battle_attr[2] 物攻
	Matk        int32           // battle_attr[3] 魔攻
	Pdef        int32           // battle_attr[4] 物防(伤害预估用)
	Mdef        int32           // battle_attr[5] 魔防(伤害预估用)
	Spd         int32           // battle_attr[6] 速度
	SpdMin      int32           // battle_common_pet_info.speed_min(实际速度未下发时的可能范围)
	SpdMax      int32           // battle_common_pet_info.speed_max
	Energy      int32           // 当前能量(battle_common_pet_info.energy)
	HasEnergy   bool            // 是否收到 energy 字段
	Skills      []int32         // 当前 4 个技能 id(skill_round_data type==1)
	SkillDamage map[int32]int32 // 技能 id → 服务器 damage_param(伤害预览,非实际扣血)
	Buffs       []pvpBuff       // 当前身上 buff(battle_inside_pet_info.buffs,伤害预估用)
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
	mode       int32 // battle_mode 原值(日志与前端透传,判据未依赖)
	me         pvpTeam
	foe        pvpTeam
	meActive   int32           // 我方当前出战宠 pet_id
	foeActive  int32           // 敌方当前出战宠 pet_id
	hp         map[int32]int32 // pet_id → 最新血量(pet_sync_info.hp_result)
	entries    map[int32]int32 // 双方 pet_id → 入场次数(落雷等威力增长类技能预估)
	entryRound map[int32]int32 // 双方 pet_id → 最近一次入场所属回合(专注力等「入场首回合」特性)
	casts      map[int32]int32 // 我方 skill_id → 已使用次数(威力增长类技能预估)
	elemCasts  map[int32]int32 // 我方 系别id → 该系技能已使用次数(其他系触发类)
	// 迸发(order93):入场后的首次行动有效;active 变化标记,非被动技能施法后清除。
	burstPending map[int32]bool
	lastFoeAct   int32 // 上一次敌方出战宠:变化即视为新入场一次
	kills        int32 // 我方击败敌方宠次数(翻倍类预估)
	lastFoeDn    bool  // 上一拍敌方出战宠阵亡态:变为 true 即记一次击败
	lastMeAct    int32 // 上一次我方出战宠:变化即视为新入场一次
	meDown       bool  // 我方出战宠已阵亡,等待换新宠(死亡换宠常不发 change_pet,用于归队未知宠)
	foeDown      bool  // 敌方同上
}

// reset 清空观测态并按对局标识重置(battleID=0 表示对局未知或已退出)。
func (st *pvpState) reset(battleID int32) {
	st.inBattle, st.spectating = false, false
	st.battleID = battleID
	st.round, st.mode = 0, 0
	st.me, st.foe = pvpTeam{}, pvpTeam{}
	st.meActive, st.foeActive = 0, 0
	st.hp = map[int32]int32{}
	st.entries = map[int32]int32{}
	st.entryRound = map[int32]int32{}
	st.casts = map[int32]int32{}
	st.elemCasts = map[int32]int32{}
	st.burstPending = map[int32]bool{}
	st.kills, st.lastFoeDn, st.lastMeAct, st.lastFoeAct = 0, false, 0, 0
	st.meDown, st.foeDown = false, false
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
		pet.OpBattleFinishNotify, pet.OpBattlePrePlayNotify:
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
	st.round = firstInt(pd, "round")
	// ROUND 也带 perform_cmd(上回合行动回放):只据施法记录标记行动方为出战宠,
	// 技能数据一律以服务器下发的 skill_round_data 为准。
	for _, c := range collectPvpSkillCasts(pd) {
		p.pvpMarkActor(st, c.caster, c.uin, c.target)
		// 迸发只给入场后的首次行动;被动触发不算行动,不消耗。
		if !c.passive && st.burstPending != nil {
			st.burstPending[c.caster] = false
		}
	}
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
	if r := firstInt(pd, "round"); r != 0 {
		st.round = r // PVP 回合数随 0x13fc 行动结算下发
	}
	changed := false
	for _, s := range collectPvpHpSync(pd) {
		if st.hp[s.petID] != s.result {
			st.hp[s.petID] = s.result
			changed = true
		}
		if s.result == 0 {
			pvpMarkDead(st, s.petID) // 血量同步到 0 即阵亡
		}
	}
	for _, d := range collectPvpDeaths(pd) {
		pvpMarkDead(st, d.target)
	}
	if pvpMergePetInfos(st, pd, false) {
		changed = true
	}
	// CHANGE 先于 CAST:换宠消息带 owner+名字是权威归属,须先把新宠入到正确一侧;
	// 否则同消息里新宠的入场被动(caster=新宠)会按残留阵亡标记被误归到对面(串队)。
	for _, c := range collectPvpChangePets(pd) {
		meteorLogLine("PVP CHANGE owner=%d me=%d foe=%d pet=%d(%q) pos=%d sk=%v",
			c.Owner, st.me.Uin, st.foe.Uin, c.Pet.PetID, c.Pet.Name, c.Pet.Pos, c.Pet.Skills)
		if c.Owner == st.me.Uin {
			mergePvpTeam(&st.me, pvpTeam{Pets: []pvpPet{c.Pet}})
			if c.Pet.PetID != 0 {
				st.meActive = c.Pet.PetID // 换上新宠即当前出战
			}
			st.meDown = false
		} else if c.Owner == st.foe.Uin || c.Owner == 0 {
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
	for _, c := range collectPvpSkillCasts(pd) {
		meteorLogLine("PVP CAST caster=%d uin=%d target=%d skill=%d", c.caster, c.uin, c.target, c.skillID)
		p.pvpMarkActor(st, c.caster, c.uin, c.target)
		if !c.passive && st.burstPending != nil {
			st.burstPending[c.caster] = false // 首次行动已用掉,后续技能不再有迸发
		}
		// 我方施法计数(「每次使用后威力+N」类预估用;0x131a 的回放不重复计)。
		if c.skillID != 0 && c.caster == st.meActive {
			st.casts[c.skillID]++
			if sb, ok := p.db.SkillBattleOf(c.skillID); ok && sb.Elem != 0 {
				st.elemCasts[sb.Elem]++ // 分系计数(山火/光能聚集类「其他X系技能」触发)
			}
		}
	}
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
	skills := []int32{}
	sdm := map[int32]int32{}
	addSkills := func(field protoreflect.Name) {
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
			seen := false
			for _, s := range skills {
				if s == id {
					seen = true
					break
				}
			}
			if !seen && len(skills) < 4 { // 同一技能可能占多条,去重防重复图标
				skills = append(skills, id)
			}
			if dmg := pvpSkillDamage(sm); dmg > 0 {
				sdm[id] = dmg
			}
		}
	}
	addSkills("skill_round_data")
	// 敌方 only 下发已用过的技能(used_original_skill),未用技能不会提前出现。
	addSkills("used_original_skill")
	if len(skills) > 0 {
		u.Skills = skills
	}
	if len(sdm) > 0 {
		u.SkillDamage = sdm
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
				if u.HasPos {
					d.Pos, d.HasPos = u.Pos, true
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
					d.Skills = mergePvpSkills(d.Skills, u.Skills) // 增量下发,并集累积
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
	if len(add) == 0 {
		return old
	}
	if len(old) == 0 {
		return add
	}
	out := append([]int32{}, old...)
	for _, s := range add {
		if len(out) >= 4 {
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
func collectPvpSkillCasts(m protoreflect.Message) []pvpSkillCast {
	var out []pvpSkillCast
	walkMessage(m, 0, true, func(_ protoreflect.Name, msg protoreflect.Message) bool {
		var caster, uin, target, skill, kind int32
		for _, l := range collectLeaves(msg, 0) {
			switch l.name {
			case "caster_id":
				caster = l.ival
			case "caster_uin":
				uin = l.ival
			case "target_id":
				target = l.ival
			case "skill_id":
				if skill == 0 {
					skill = l.ival
				}
			case "type":
				if kind == 0 {
					kind = l.ival
				}
			}
		}
		if caster != 0 && skill != 0 {
			out = append(out, pvpSkillCast{caster: caster, uin: uin, target: target, skillID: skill, passive: kind == 2})
		}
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
		"ts":    t.Unix(),
		"state": state, // inbattle | battle | done
		"in":    st.inBattle,
		"round": st.round,
		"mode":  st.mode,
		"bid":   st.battleID, // 对局标识:前端据此判断是否新的一场
		"me":    p.pvpTeamPayload(st, st.me, st.hp, st.meActive, meTgt),
		"foe":   p.pvpTeamPayload(st, st.foe, st.hp, st.foeActive, foeTgt),
	})
}

// pvpDmgTarget 是伤害预估的防守方输入(含 buff 折算出的攻防等级与减伤乘区)。
type pvpDmgTarget struct {
	types     []int32 // 防守方系别(可双系)
	pdef      int32   // 物防(battle_attr 优先;敌方不下发时按种族值估)
	mdef      int32   // 魔防
	spd       int32   // 当前速度(先手条件判定用;0=未知)
	energy    int32   // 当前能量(敌方能量条件技能用)
	hasEnergy bool    // 能量是否已下发(未知时不套用敌方能量条件)
	// 冰钻(20340060)是服务器放在敌方身上的“对方技能总能耗”层数标记;
	// 布鲁斯的冰钻特性(20630190/28910052)按这些层数给自己攻击加威力。
	iceDrill int32
	curHp    int32     // 当前血量(判斩杀)
	maxHp    int32     // 生命上限(燃尽等按敌方已损失生命算威力用)
	buffs    []pvpBuff // 防守方当前 buff(拆礼物/极寒领域/星痕的条件判定用)
	mixed    bool      // 防守方是否混血精灵(色散+50%)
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
	var s pvpBuffStages
	for _, b := range buffs {
		e, ok := p.db.BuffEffectOf(b.ID)
		if !ok {
			continue
		}
		if e.First && !first {
			continue // 顺风/破空等:未先手时不生效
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

// pvpDmgTarget 从防守宠构建预估输入。防御为 0 时用种族值公式兜底
// (面板防 = round(1.1x(种族+3x个体))+10+50,按个体 10、无性格修正估)。
func (p *Pipeline) pvpDmgTarget(u *pvpPet, curHp int32) *pvpDmgTarget {
	ds := p.pvpBuffStages(u.Buffs, true)
	t := &pvpDmgTarget{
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
	pc, ok := p.db.PetCombatOf(u.Base)
	if ok {
		t.types = pc.Types
		if t.pdef == 0 && pc.Pd != 0 {
			t.pdef = racePanel(pc.Pd)
		}
		if t.mdef == 0 && pc.Sd != 0 {
			t.mdef = racePanel(pc.Sd)
		}
	}
	return t
}

// racePanel 种族值→实战面板(个体 10、中性性格):round(1.1x(种族+30))+10+50。
func racePanel(race int32) int32 {
	return int32(math.Round(1.1*float64(race+30))) + 60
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
	v := float64(u.Spd+add) * (1 + float64(pct)/10000)
	if v < 0 {
		return 0
	}
	return int32(math.Round(v))
}

func (p *Pipeline) pvpStatDiff(u *pvpPet, tgt *pvpDmgTarget, stat int32) int32 {
	var a, d int32
	switch stat {
	case 4:
		a, d = u.Pdef, tgt.pdef
	case 6:
		a, d = p.pvpEffectiveSpeed(u), tgt.spd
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
	sb, ok := p.db.SkillBattleOf(id)
	if !ok || (sb.DamType != 2 && sb.DamType != 3) || sb.Power <= 0 {
		return 0, 0, false
	}
	// 威力永久增长类技能(落雷/迫近攻击/山火/光能聚集等):按本局可数的触发次数折算当前威力。
	power := sb.Power
	switch sb.GMode {
	case 1: // 每次入场 +N(首次入场按基础威力)
		if n := st.entries[u.PetID]; n > 1 {
			power += (n - 1) * sb.GAdd
		}
	case 2: // 每次使用后 +N(已用次数即累计增长)
		power += st.casts[id] * sb.GAdd
	case 3: // 每回合结束 +N(第 R 回合按 R-1 次增长)
		if r := st.round; r > 1 {
			power += (r - 1) * sb.GAdd
		}
	case 4, 6: // 每用 1 次其他 GElem 系技能:4=翻倍 6=+N(计数扣除本技能自身使用)
		n := st.elemCasts[sb.GElem] - st.casts[id]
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
	case 5: // 每击败敌方 1 次翻倍
		n := st.kills
		if n > 12 {
			n = 12
		}
		power <<= uint(n)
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
	phys := sb.DamType == 2
	atk, def := u.Patk, tgt.pdef
	if !phys {
		atk, def = u.Matk, tgt.mdef
	}
	if atk <= 0 || def <= 0 || u.Lv <= 0 {
		return 0, 0, false
	}
	first := pvpActsFirst(p.pvpEffectiveSpeed(u), tgt.spd, sb.Priority)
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
	as := p.pvpBuffStages(buffs, first)
	// 迸发(order93):入场后的首次行动加威力;技能自带 + 被动授予的两部分都只在 pending 时计。
	if st.burstPending[u.PetID] {
		power += sb.BurstPower + as.burstPower
		if as.burstElem != nil {
			power += as.burstElem[sb.Elem]
		}
	}
	elemPct, elemAdd := as.elemPowPct[sb.Elem], as.elemPowAdd[sb.Elem]
	powPct := as.powPct + elemPct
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
	eff := float64(power+as.powAdd+elemAdd) * (1 + float64(powPct)/10000)
	if eff < 0 {
		eff = 0
	}
	stab := 1.0
	if pc, ok := p.db.PetCombatOf(u.Base); ok {
		for _, t := range pc.Types {
			if t == sb.Elem {
				stab = 1.25 // 本系加成
				break
			}
		}
	}
	restr := p.db.RestrainMulti(sb.Elem, tgt.types)
	var atkUp, atkDn, defUp, defDn int32
	if phys {
		atkUp, atkDn, defUp, defDn = as.atkU, as.atkDn, tgt.pdefUp, tgt.pdefDn
	} else {
		atkUp, atkDn, defUp, defDn = as.matkU, as.matkDn, tgt.mdefUp, tgt.mdefDn
	}
	stage := (1 + float64(atkUp+defDn)/10000) / (1 + float64(defUp+atkDn)/10000)
	if stage < 0 {
		stage = 0
	}
	disp := math.Round(eff * stab * restr * stage)
	lf := (float64(u.Lv)*45/100 + 10) / 41
	dmg := math.Floor(math.Round(float64(atk)*disp*lf) / float64(def))
	mul := 1 - float64(tgt.reduce)/10000
	if mul < 0.1 { // 减伤兜底,最多打到 10%
		mul = 0.1
	}
	// 连击:基础段数(EFFECT_CONF order32,乱打=5/音波弹=1)受攻击方连击 buff 修正,
	// 固定值优先(过滤类),否则加值(连击+1 按层)再乘百分比(暴风眼+100%)。
	// 敌方能量条件:穿膛(<=2 造成5倍)、背袭(=0 造成20倍),最终伤害乘区。
	condDmg := int32(100)
	if tgt.hasEnergy && sb.CondDamagePct > 0 &&
		pvpEnergyCond(tgt.energy, sb.EnemyEnergyCmp, sb.EnemyEnergyVal) {
		condDmg = sb.CondDamagePct
	}
	per := math.Floor(dmg * mul)
	if condDmg != 100 {
		per = math.Floor(per * float64(condDmg) / 100)
	}
	if sb.MixedPct > 0 && tgt.mixed {
		per = math.Floor(per * (1 + float64(sb.MixedPct)/100))
	}
	hits := sb.Hits
	if hits < 1 {
		hits = 1
	}
	if first && sb.FirstHits > 0 {
		hits = sb.FirstHits // 疾风刺:先手时 1 连击改为 3 连击
	}
	if as.comboFix > 0 {
		hits = as.comboFix
	} else {
		hits += as.comboAdd
		if as.comboPct != 0 {
			hits = int32(math.Round(float64(hits) * (1 + float64(as.comboPct)/100)))
		}
	}
	if hits < 1 {
		hits = 1
	}
	if hits > 20 { // 异常叠层兜底
		hits = 20
	}
	out := int32(math.Floor(per * float64(hits)))
	return out, hits, tgt.curHp > 0 && out >= tgt.curHp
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
	skills := p.pvpPetSkills(u)
	if tgt != nil {
		for _, s := range skills {
			if dmg, hits, kill := p.pvpEstDamage(st, u, s["id"].(int32), tgt); dmg > 0 {
				s["dmg"] = dmg
				s["hits"] = hits
				s["kill"] = kill
			}
		}
	}
	pet := p.pvpPetBrief(p.pvpEntryBuffPet(st, u), hp)
	pet["skills"] = skills
	out["pet"] = pet
	// 其余精灵(双方都输出):出战宠除外,仅占位未补到名字的未知宠跳过。
	others := make([]map[string]any, 0, len(team.Pets))
	for i := range team.Pets {
		o := &team.Pets[i]
		if o.PetID == u.PetID || (o.Name == "" && o.Gid == 0) {
			continue
		}
		b := p.pvpPetBrief(o, hp)
		b["skills"] = p.pvpPetSkills(o)
		others = append(others, b)
	}
	if len(others) > 0 {
		out["others"] = others
	}
	return out
}

// pvpPetSkills 输出一只宠的技能条目(服务器下发的 skill_round_data 4 技能),
// 前端据此拼图标 + 中文名悬浮提示。
func (p *Pipeline) pvpPetSkills(u *pvpPet) []map[string]any {
	out := make([]map[string]any, 0, len(u.Skills))
	for _, id := range u.Skills {
		s := map[string]any{
			"id":   id,
			"name": p.db.SkillName(id),
			"icon": p.db.SkillIcon(id),
			"desc": p.db.SkillDesc(id),
		}
		if u.HasEnergy {
			s["energy"] = u.Energy // 当前能量(魔能爆等按能量查威力)
		}
		if dmg := u.SkillDamage[id]; dmg > 0 {
			s["srv"] = dmg // 服务器下发的 damage_param(技能伤害预览,非实际扣血)
		}
		out = append(out, s)
	}
	return out
}

// pvpPetBrief 一只精灵的基础信息(名字/等级/类型/当前与上限血量/四维),不含技能。
// 类型标签:PVP 不显示异色(mutation_type),只显示血脉/首领(blood_id)。
func (p *Pipeline) pvpPetBrief(u *pvpPet, hp map[int32]int32) map[string]any {
	typeName := p.db.BloodName(uint32(u.Blood))
	if typeName == "" && u.Blood == 0 {
		typeName = "普通"
	}
	out := map[string]any{
		"petId":     u.PetID,
		"gid":       u.Gid,
		"name":      u.Name,
		"base":      u.Base,
		"lv":        u.Lv,
		"typeName":  typeName,
		"hp":        hp[u.PetID], // 当前血量(pet_sync_info)
		"maxHp":     u.Hp,        // 生命上限(battle_attr)
		"spd":       p.pvpEffectiveSpeed(u),
		"spdBase":   u.Spd,
		"patk":      u.Patk,
		"matk":      u.Matk,
		"pdef":      u.Pdef,
		"mdef":      u.Mdef,
		"energy":    u.Energy,
		"hasEnergy": u.HasEnergy,
	}
	if pc, ok := p.db.PetCombatOf(u.Base); ok && pc.MaxEnergy > 0 {
		out["maxEnergy"] = pc.MaxEnergy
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
		if e.Trait {
			tb := map[string]any{"n": e.Name, "k": "t", "s": stack}
			if e.Desc != "" {
				tb["d"] = e.Desc
			}
			bf = append(bf, tb)
			continue
		}
		// 技能威力修正(如放晴「光系技能威力+10%/层」):没有四维变化,单独出徽章。
		if len(e.ElemPowPct) > 0 || len(e.ElemPowAdd) > 0 || e.PowPct != 0 || e.PowAdd != 0 {
			pb := map[string]any{"n": e.Name, "k": "e", "s": stack}
			if e.Desc != "" {
				pb["d"] = e.Desc
			}
			switch {
			case len(e.ElemPowPct) == 1 && len(e.ElemPowAdd) == 0 && e.PowPct == 0 && e.PowAdd == 0:
				for el, v := range e.ElemPowPct {
					pb["l"] = fmt.Sprintf("%s系威力+%g%%", p.db.TypeName(el), float64(v*stack)/100)
				}
			case len(e.ElemPowAdd) == 1 && len(e.ElemPowPct) == 0 && e.PowPct == 0 && e.PowAdd == 0:
				for el, v := range e.ElemPowAdd {
					pb["l"] = fmt.Sprintf("%s系威力+%d", p.db.TypeName(el), v*stack)
				}
			case e.PowPct != 0 && len(e.ElemPowPct) == 0 && len(e.ElemPowAdd) == 0 && e.PowAdd == 0:
				pb["l"] = fmt.Sprintf("威力+%g%%", float64(e.PowPct*stack)/100)
			case e.PowAdd != 0 && len(e.ElemPowPct) == 0 && len(e.ElemPowAdd) == 0 && e.PowPct == 0:
				pb["l"] = fmt.Sprintf("威力+%d", e.PowAdd*stack)
			}
			bf = append(bf, pb)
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
