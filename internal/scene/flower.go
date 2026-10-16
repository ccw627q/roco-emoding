package scene

// 花种稀兽植物的「战斗 NPC」消息解析(2026-08-22 用 flower3.pcap 逐字段核对,字段名经
// internal/pbdesc 的游戏描述符 all.pb 坐实):
//
//   - 0x0375(885) ZONE_SCENE_QUERY_BOSS_NPC_INFO_RSP:进场景/查询时服务器下发的**全场景
//     Boss NPC 目录**——field 2 就叫 flower_npcs(花种),field 3 world_leader_npcs(首领)、
//     field 4 legendary_npcs(传说)。每条 BossNpcInfo 带 npc_cfg_id/star/blood/
//     battle_petbase_id/npc_logic_id/npc_obj_id/end_timestamp 等,是花种卡片页的主数据源。
//   - 0x0338(824) ZONE_SCENE_TEAM_BATTLE_INFO_QUERY_RSP:走近/交互某只花种时客户端先发
//     823 查询,服务器回这包。TeamBattleInfo 里带 battle_npc_lv(等级)、battle_npc_shiny
//     (炫彩)、battle_npc_glass(异色玻璃)、catch_vitem_quantity(可丢球数)等**个体详情**,
//     按 npc_obj_id 与目录/地图实体对上号。
//
// 两包互补:885 给「这一场景都有哪些花种」(全量、无位置),824 给「这只花种什么个体」。
// 字段号见各解析函数注释;解析风格与 parse.go 一致(wire 层手写,容忍尾部 tsf4g 残留)。

import (
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/whoisnian/rocom-capture/internal/wire"
)

// 花种/Boss NPC 相关 opcode(来自 ZoneSvrCmd,见 names.json opcodes)。
const (
	OpQueryBossNpcInfoRsp    = 0x0375 // ZONE_SCENE_QUERY_BOSS_NPC_INFO_RSP(885), s2c,全场景花种/首领/传说目录
	OpTeamBattleInfoQueryRsp = 0x0338 // ZONE_SCENE_TEAM_BATTLE_INFO_QUERY_RSP(824), s2c,单只花种战斗详情
)

// BossNpcInfo 是 BossNpcInfos.boss_npcs(重复 field 1)里的一条:一只花种稀兽植物
// (或首领/传说,由外层字段区分)。字段号对应 .Next.BossNpcInfos.BossNpcInfo:
//
//	1 npc_cfg_id  2 star  3 blood  5 battle_petbase_id  6 npc_logic_id  7 npc_obj_id
//	8 content_cfg_id  9 mutation_type  10 end_timestamp  11 spec_flower_seed_id
//	12 activity_id  13 camp_cfg_id  14 pos  15 level  16 status  17 next_refresh_time
//	19 is_camp_unlock  24 select_flower_owner_id
type BossNpcInfo struct {
	NpcCfgID        uint32 // 花种 NPC 配置 id(如 20139;700004 是活动 Boss 花种)
	Star            uint32 // 星级
	Blood           uint32 // 血量/挑战次数
	BattlePetBaseID uint32 // 该花种的精灵 petbase id(名字/头像按它取,比 cfg_id 更准)
	NpcLogicID      uint64 // 逻辑 id
	NpcObjID        uint64 // **场景实体 obj id**——与 AOI 实体通知的 actor id 同一空间,作目录主键
	ContentCfgID    uint32
	MutationType    int32  // 变异位(实测花种条目未下发)
	EndTimestamp    uint32 // 结束/过期时间戳(unix 秒);已过期条目为过去时刻
	SpecFlowerSeed  uint32 // 特殊(活动)花种 id;普通花种为 0
	ActivityID      uint32 // 活动 id;普通花种为 0
	CampCfgID       uint32
	Level           int32
	NextRefreshTime uint32 // 下次刷新时间戳
	SelectOwnerID   uint32 // 选中该花种的主人 id(组队共享)
}

// ParseFlowerNpcs 从 0x0375 的 AppBody 解析花种目录(flower_npcs, field 2)。
// world_leader_npcs(3)/legendary_npcs(4) 的条目结构相同,但语义是首领/传说,不在这里取。
func ParseFlowerNpcs(body []byte) []BossNpcInfo {
	fn := subMsg(body, 2) // flower_npcs
	if fn == nil {
		return nil
	}
	var out []BossNpcInfo
	for _, b := range wire.Subs(fn, 1) { // boss_npcs(重复)
		if info, ok := parseBossNpcInfo(b); ok {
			out = append(out, info)
		}
	}
	return out
}

// parseBossNpcInfo 解一条 BossNpcInfo;缺 npc_obj_id 视为无效(没法与实体对号)。
func parseBossNpcInfo(b []byte) (BossNpcInfo, bool) {
	var info BossNpcInfo
	gotObj := false
	scanFields(b, func(num protowire.Number, typ protowire.Type, _ []byte, v uint64) {
		if typ != protowire.VarintType {
			return
		}
		switch num {
		case 1:
			info.NpcCfgID = uint32(v)
		case 2:
			info.Star = uint32(v)
		case 3:
			info.Blood = uint32(v)
		case 5:
			info.BattlePetBaseID = uint32(v)
		case 6:
			info.NpcLogicID = v
		case 7:
			info.NpcObjID, gotObj = v, true
		case 8:
			info.ContentCfgID = uint32(v)
		case 9:
			info.MutationType = int32(v)
		case 10:
			info.EndTimestamp = uint32(v)
		case 11:
			info.SpecFlowerSeed = uint32(v)
		case 12:
			info.ActivityID = uint32(v)
		case 13:
			info.CampCfgID = uint32(v)
		case 15:
			info.Level = int32(v)
		case 17:
			info.NextRefreshTime = uint32(v)
		case 24:
			info.SelectOwnerID = uint32(v)
		}
	})
	return info, gotObj
}

// TeamBattleInfo 是 0x0338 的 team_battle_info(field 2):走近某只花种后查到的个体详情。
// 字段号对应 .Next.TeamBattleInfo(与 BossNpcInfo 同名同义的字段号不同,注意区分):
//
//	1 npc_cfg_id  2 star  3 blood  4 randed_battle_npc_glass  5 battle_petbase_id
//	6 npc_logic_id  7 npc_obj_id  8 battle_npc_glass  9 camp_cfg_id  10 battle_npc_lv
//	24 catch_vitem_quantity  25 spec_flower_seed_id  26 activity_id  27 end_timestamp
//	28 battle_npc_shiny  32 battle_npc_glass_info(GlassInfo{glass_type=1, glass_value=2})
//	30 bind_pet_gid  33 bind_petbase_id  34 bind_evolution_id  37 medal_id
type TeamBattleInfo struct {
	NpcCfgID        uint32
	Star            uint32
	Blood           uint32
	BattlePetBaseID uint32
	NpcLogicID      uint64
	NpcObjID        uint64 // 场景实体 obj id,作合并主键
	Glass           bool   // battle_npc_glass:是否异色玻璃
	Lv              uint32 // battle_npc_lv:等级
	CatchVitemQty   uint32 // catch_vitem_quantity:可丢球数量
	SpecFlowerSeed  uint32
	ActivityID      uint32
	EndTimestamp    uint32 // 结束时间戳(unix 秒)
	Shiny           bool   // battle_npc_shiny:是否炫彩
	GlassType       int32  // GlassInfo.glass_type(0=无)
	GlassValue      int32  // GlassInfo.glass_value
}

// ParseTeamBattleInfo 从 0x0338 的 AppBody 解析单只花种的战斗详情;缺 team_battle_info
// 或 npc_obj_id 时返回 false。
func ParseTeamBattleInfo(body []byte) (TeamBattleInfo, bool) {
	tb := subMsg(body, 2) // team_battle_info
	if tb == nil {
		return TeamBattleInfo{}, false
	}
	var info TeamBattleInfo
	gotObj := false
	scanFields(tb, func(num protowire.Number, typ protowire.Type, val []byte, v uint64) {
		switch {
		case typ == protowire.VarintType:
			switch num {
			case 1:
				info.NpcCfgID = uint32(v)
			case 2:
				info.Star = uint32(v)
			case 3:
				info.Blood = uint32(v)
			case 5:
				info.BattlePetBaseID = uint32(v)
			case 6:
				info.NpcLogicID = v
			case 7:
				info.NpcObjID, gotObj = v, true
			case 8:
				info.Glass = v != 0
			case 10:
				info.Lv = uint32(v)
			case 24:
				info.CatchVitemQty = uint32(v)
			case 25:
				info.SpecFlowerSeed = uint32(v)
			case 26:
				info.ActivityID = uint32(v)
			case 27:
				info.EndTimestamp = uint32(v)
			case 28:
				info.Shiny = v != 0
			}
		case num == 32 && typ == protowire.BytesType: // battle_npc_glass_info
			scanFields(val, func(n protowire.Number, t protowire.Type, _ []byte, gv uint64) {
				if t != protowire.VarintType {
					return
				}
				switch n {
				case 1:
					info.GlassType = int32(gv)
				case 2:
					info.GlassValue = int32(gv)
				}
			})
		}
	})
	return info, gotObj
}
