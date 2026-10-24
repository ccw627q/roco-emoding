package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 机械系技能位(BUFFBASE order117):1/3 号位的威力、连击、先手修正与传动;
// 齿轮扭矩(order106):每回合技能位变化永久 +15 威力。
func TestPvpMechanicalSlots(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	sb, ok := db.SkillBattleOf(7070010) // 械斗:1 号位威力+60,传动1
	if !ok || pvpSlotVal(sb.SlotPower, 1) != 60 || pvpSlotVal(sb.SlotPower, 2) != 0 || sb.Transmit != 1 {
		t.Fatalf("械斗 slot = %+v, ok=%v", sb, ok)
	}
	if sb, ok := db.SkillBattleOf(7070110); !ok || pvpSlotVal(sb.SlotPower, 3) != 40 {
		t.Fatalf("离子震荡 slot = %+v, ok=%v", sb, ok)
	}
	if sb, ok := db.SkillBattleOf(7070120); !ok || pvpSlotVal(sb.SlotHits, 1) != 1 || pvpSlotVal(sb.SlotHits, 3) != 1 {
		t.Fatalf("传感器 slot = %+v, ok=%v", sb, ok)
	}
	if sb, ok := db.SkillBattleOf(7070180); !ok || pvpSlotVal(sb.SlotPower, 1) != 10 ||
		pvpSlotVal(sb.SlotPower, 2) != 20 || pvpSlotVal(sb.SlotPower, 3) != 30 || pvpSlotVal(sb.SlotPower, 4) != 40 {
		t.Fatalf("机械1 slot = %+v, ok=%v", sb, ok)
	}
	if sb, ok := db.SkillBattleOf(7070340); !ok || pvpSlotVal(sb.SlotPrio, 1) != 1 {
		t.Fatalf("拖拉机 slot = %+v, ok=%v", sb, ok)
	} else if pvpSkillPriority(sb, 1) != 6 || pvpSkillPriority(sb, 2) != 5 ||
		!pvpActsFirst(50, 500, pvpSkillPriority(sb, 1)) || pvpActsFirst(50, 500, pvpSkillPriority(sb, 2)) {
		t.Fatalf("拖拉机 1号位先手: pos1=%d pos2=%d", pvpSkillPriority(sb, 1), pvpSkillPriority(sb, 2))
	}
	if sb, ok := db.SkillBattleOf(7070020); !ok || sb.PosChangePower != 15 {
		t.Fatalf("齿轮扭矩 = %+v, ok=%v", sb, ok)
	}

	base := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Patk: 300, Matk: 300, Spd: 100}
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, 500)

	// 械斗 1 号位 +60 威力(45→105),2 号位不加。
	slot1 := *base
	slot1.SkillPos = map[int32]int32{7070010: 1}
	slot2 := *base
	slot2.SkillPos = map[int32]int32{7070010: 2}
	d1, _, _ := p.pvpEstDamage(&pvpState{}, &slot1, 7070010, tgt)
	d2, _, _ := p.pvpEstDamage(&pvpState{}, &slot2, 7070010, tgt)
	if d1 <= d2*2 || d1 >= d2*5/2 {
		t.Fatalf("械斗 slot1=%d slot2=%d", d1, d2)
	}

	// 传感器 2 连击,1/3 号位连击+1;2 号位保持 2 段。
	for _, tc := range []struct {
		pos  int32
		hits int32
	}{{1, 3}, {2, 2}, {3, 3}} {
		u := *base
		u.SkillPos = map[int32]int32{7070120: tc.pos}
		dmg, hits, _ := p.pvpEstDamage(&pvpState{}, &u, 7070120, tgt)
		if hits != tc.hits || dmg <= 0 {
			t.Fatalf("传感器 pos%d hits=%d dmg=%d, want hits=%d", tc.pos, hits, dmg, tc.hits)
		}
	}

	// 齿轮扭矩:位置变化 2 次 → 威力 70+2×15。
	torque := *base
	torque.SkillPos = map[int32]int32{7070020: 1}
	t0, _, _ := p.pvpEstDamage(&pvpState{}, &torque, 7070020, tgt)
	t2, _, _ := p.pvpEstDamage(&pvpState{skillPosChanges: map[int32]map[int32]int32{
		1: {7070020: 2},
	}}, &torque, 7070020, tgt)
	if t2 <= t0*13/10 || t2 >= t0*15/10 {
		t.Fatalf("齿轮扭矩 no-change=%d two-changes=%d", t0, t2)
	}
}

// 位置变化按回合计:同一回合最多一次,位置未变不计;payload 输出技能位/传动/槽位加成。
func TestPvpTrackSkillPositions(t *testing.T) {
	p := &Pipeline{}
	st := &pvpState{round: 1, me: pvpTeam{Pets: []pvpPet{{PetID: 1, SkillPosFresh: true,
		Skills:   []int32{7070010, 7070120},
		SkillPos: map[int32]int32{7070010: 1, 7070120: 2},
	}}}}
	p.pvpTrackPositions(st)
	if got := st.skillPosChanges[1][7070010]; got != 0 {
		t.Fatalf("first snapshot changes = %d, want 0", got)
	}
	st.round = 2
	st.me.Pets[0].SkillPos = map[int32]int32{7070010: 2, 7070120: 3}
	p.pvpTrackPositions(st)
	p.pvpTrackPositions(st) // 同一回合重复消息不重复计
	if got := st.skillPosChanges[1][7070010]; got != 1 {
		t.Fatalf("round2 changes = %d, want 1", got)
	}
	st.round = 3
	p.pvpTrackPositions(st) // 位置未变
	if got := st.skillPosChanges[1][7070010]; got != 1 {
		t.Fatalf("round3 changes = %d, want 1", got)
	}
	st.round = 4
	st.me.Pets[0].SkillPos = map[int32]int32{7070010: 3, 7070120: 4}
	p.pvpTrackPositions(st)
	if got := st.skillPosChanges[1][7070010]; got != 2 {
		t.Fatalf("round4 changes = %d, want 2", got)
	}
	// 服务器补入新技能:新技能不计变化,已有技能位置未动也不计。
	st.round = 5
	st.me.Pets[0].SkillPos = map[int32]int32{7070010: 3, 7070120: 4, 7070040: 2}
	p.pvpTrackPositions(st)
	if got := st.skillPosChanges[1][7070010]; got != 2 {
		t.Fatalf("skill-set growth counted as position change: %d", got)
	}
	if got := st.skillPosChanges[1][7070040]; got != 0 {
		t.Fatalf("new skill counted as position change: %d", got)
	}
	st.round = 6
	st.me.Pets[0].SkillPos = map[int32]int32{7070010: 2, 7070120: 3, 7070040: 4}
	p.pvpTrackPositions(st)
	if got := st.skillPosChanges[1][7070010]; got != 3 {
		t.Fatalf("round6 changes = %d, want 3", got)
	}
	// 齿轮扭矩只看自己:其他技能换位、自己还在 1 号位时不计。
	st2 := &pvpState{round: 1, me: pvpTeam{Pets: []pvpPet{{PetID: 2, SkillPosFresh: true,
		Skills:   []int32{7070020, 7070010, 7070150, 7070040},
		SkillPos: map[int32]int32{7070020: 1, 7070010: 2, 7070150: 3, 7070040: 4},
	}}}}
	p.pvpTrackPositions(st2)
	st2.round = 2
	st2.me.Pets[0].SkillPos = map[int32]int32{7070020: 1, 7070010: 3, 7070150: 4, 7070040: 2}
	p.pvpTrackPositions(st2)
	if got := st2.skillPosChanges[2][7070020]; got != 0 {
		t.Fatalf("齿轮扭矩在其他技能换位时被计为变化: %d", got)
	}
	st2.round = 3
	st2.me.Pets[0].SkillPos = map[int32]int32{7070020: 2, 7070010: 1, 7070150: 3, 7070040: 4}
	p.pvpTrackPositions(st2)
	if got := st2.skillPosChanges[2][7070020]; got != 1 {
		t.Fatalf("齿轮扭矩自身换位计数 = %d, want 1", got)
	}

	st.me.Pets[0].SkillPos = map[int32]int32{7070120: 2, 7070010: 1}
	p.db = mustDB(t)
	team := pvpTeam{Uin: 1, Pets: []pvpPet{st.me.Pets[0]}}
	payload := p.pvpTeamPayload(st, team, map[int32]int32{1: 500}, 1, nil)
	skills := payload["pet"].(map[string]any)["skills"].([]map[string]any)
	if len(skills) != 2 || skills[0]["id"] != int32(7070010) || skills[0]["pos"] != int32(1) {
		t.Fatalf("payload skills order = %+v", skills)
	}
	if skills[0]["tr"] != int32(1) || skills[0]["slotPow"] != int32(60) {
		t.Fatalf("械斗 payload = %+v", skills[0])
	}
}

// 悬浮提示的能耗:基础能耗来自数据表,当前能耗取服务器 cost_energy;
// 被对手增减时同时给出基础值,前端标红/绿。
func TestPvpSkillCostDisplay(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}
	u := &pvpPet{PetID: 1, Skills: []int32{7180290}} // 色散,基础能耗 3
	skills := p.pvpPetSkills(nil, u, nil)
	if len(skills) != 1 || skills[0]["cost"] != int32(3) || skills[0]["costBase"] != nil {
		t.Fatalf("base cost = %+v", skills)
	}
	u.SkillCost = map[int32]int32{7180290: 5} // 对手特性/印记增加能耗
	if skills = p.pvpPetSkills(nil, u, nil); skills[0]["cost"] != int32(5) || skills[0]["costBase"] != int32(3) {
		t.Fatalf("increased cost = %+v", skills[0])
	}
	u.SkillCost = map[int32]int32{7180290: 0} // 被减到 0 也要显示 0,不能退回基础值
	if skills = p.pvpPetSkills(nil, u, nil); skills[0]["cost"] != int32(0) || skills[0]["costBase"] != int32(3) {
		t.Fatalf("zero cost = %+v", skills[0])
	}
}

func mustDB(t *testing.T) *gamedata.DB {
	t.Helper()
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	return db
}
