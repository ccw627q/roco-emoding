package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 冻结:每层 5% 最大生命的斩杀线,不是直接扣血;冰系精灵免疫。
func TestPvpFreezeThreshold(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	if pvpFreezeStacks([]pvpBuff{{ID: 20580010, Stack: 4}, {ID: 28910337, Stack: 1}}) != 5 {
		t.Fatal("freeze stacks mismatch")
	}
	if got := pvpFreezeThreshold(400, 4); got != 80 {
		t.Fatalf("freeze threshold 4 = %d, want 80", got)
	}
	if got := pvpFreezeThreshold(400, 30); got != 400 {
		t.Fatalf("freeze threshold cap = %d, want 400", got)
	}
	if !pvpTypeIsIce([]int32{5, 9}) || pvpTypeIsIce([]int32{5, 17}) {
		t.Fatal("ice type check mismatch")
	}

	u := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Patk: 50, Matk: 50, Spd: 200}
	tgtPet := &pvpPet{PetID: 2, Base: 3003, Hp: 400, Pdef: 100, Mdef: 100, Spd: 100,
		Buffs: []pvpBuff{{ID: 20580010, Stack: 4}}}
	tgt := p.pvpDmgTarget(tgtPet, 81)
	if tgt.freeze != 4 || tgt.freezeThreshold != 80 {
		t.Fatalf("target freeze = %d/%d, want 4/80", tgt.freeze, tgt.freezeThreshold)
	}
	dmg, _, kill := p.pvpEstDamage(&pvpState{}, u, 7120060, tgt) // 毒针 20
	if dmg <= 0 || dmg >= 81 {
		t.Fatalf("test damage = %d, want 0<dmg<81", dmg)
	}
	if !kill {
		t.Fatalf("freeze lethal not marked: cur=81 threshold=80 dmg=%d", dmg)
	}

	// 冰系目标免疫冻结,只剩直接击杀。
	icePet := &pvpPet{PetID: 3, Base: 3343, Hp: 400, Pdef: 100, Mdef: 100, Spd: 100,
		Buffs: []pvpBuff{{ID: 20580010, Stack: 4}}}
	iceTgt := p.pvpDmgTarget(icePet, 81)
	if iceTgt.freezeThreshold != 0 {
		t.Fatalf("ice target freeze threshold = %d, want 0", iceTgt.freezeThreshold)
	}
	if _, _, iceKill := p.pvpEstDamage(&pvpState{}, u, 7120060, iceTgt); iceKill {
		t.Fatal("ice target should not die to freeze threshold")
	}

	brief := p.pvpPetBrief(tgtPet, map[int32]int32{2: 75})
	f, ok := brief["freeze"].(map[string]any)
	if !ok || f["s"] != int32(4) || f["pct"] != int32(20) || f["hp"] != int32(80) || f["lethal"] != true || f["immune"] != false {
		t.Fatalf("freeze payload = %+v", f)
	}
	iceBrief := p.pvpPetBrief(icePet, map[int32]int32{3: 75})
	if f := iceBrief["freeze"].(map[string]any); f["immune"] != true || f["hp"] != int32(0) {
		t.Fatalf("ice freeze payload = %+v", f)
	}
}

// 加个雪球只有圣代甜甜拥有:打喷嚏 3 连击 × (1+2) = 9 层;其他精灵不享受 +2。
func TestPvpSnowballFreezeKill(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	attacker := &pvpPet{PetID: 1, Base: 3126, Name: "圣代甜甜", Lv: 60}
	if !p.pvpSnowball(attacker) {
		t.Fatal("圣代甜甜 should have 加个雪球")
	}
	if p.pvpSnowball(&pvpPet{Base: 3267}) { // 闪电鳗鱼
		t.Fatal("加个雪球 must not apply to 闪电鳗鱼")
	}
	if p.pvpSnowball(&pvpPet{Base: 3609}) { // 画间沉铁兽
		t.Fatal("加个雪球 must not apply to 画间沉铁兽")
	}
	if got := p.pvpFreezeApply(&pvpState{}, attacker, 7090470); got != 9 {
		t.Fatalf("打喷嚏 7090470 freeze apply = %d, want 9", got)
	}
	if got := p.pvpFreezeApply(&pvpState{}, attacker, 7200025); got != 6 {
		t.Fatalf("打喷嚏 7200025 freeze apply = %d, want 6", got)
	}
	if got := p.pvpFreezeApply(&pvpState{}, &pvpPet{Base: 3267}, 7090470); got != 3 {
		t.Fatalf("non-圣代甜甜 freeze apply = %d, want 3", got)
	}

	tgtPet := &pvpPet{PetID: 2, Base: 3003, Hp: 400, Pdef: 100, Mdef: 100, Spd: 100}
	tgt := p.pvpDmgTarget(tgtPet, 170)
	if got := pvpKillThreshold(tgt, 9); got != 180 {
		t.Fatalf("freeze kill threshold = %d, want 180", got)
	}
	skills := p.pvpSkillEntries(&pvpState{}, attacker, []int32{7090470}, tgt, false)
	if len(skills) != 1 || skills[0]["freeze"] != int32(9) || skills[0]["freezePct"] != int32(45) ||
		skills[0]["freezeHp"] != int32(180) || skills[0]["freezeKill"] != true ||
		skills[0]["freezeTrait"] != "加个雪球" || skills[0]["freezeTraitN"] != int32(6) {
		t.Fatalf("打喷嚏 freeze skill payload = %+v", skills)
	}

	ice := p.pvpDmgTarget(&pvpPet{PetID: 3, Base: 3343, Hp: 400, Pdef: 100, Mdef: 100, Spd: 100}, 170)
	iceSkills := p.pvpSkillEntries(&pvpState{}, attacker, []int32{7090470}, ice, false)
	if len(iceSkills) != 1 || iceSkills[0]["freezeImmune"] != true || iceSkills[0]["freezeKill"] != nil {
		t.Fatalf("ice target freeze payload = %+v", iceSkills)
	}
}

// 大雪球只有小雪人/雪怪拥有:使用 2 次不同冰系技能后,敌方获得 4 层冻结。
func TestPvpSnowmanFreezeKill(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	snowman := &pvpPet{PetID: 10, Base: 3531, Name: "小雪人", Lv: 60}
	if !p.pvpSnowman(snowman) {
		t.Fatal("小雪人 should have 大雪球")
	}
	for _, base := range []int32{3126, 3267, 3609} {
		if p.pvpSnowman(&pvpPet{Base: base}) {
			t.Fatalf("大雪球 must not apply to base %d", base)
		}
	}
	st := &pvpState{
		me:         pvpTeam{Pets: []pvpPet{*snowman}},
		snowmanIce: map[int32]map[int32]bool{},
	}
	p.pvpRecordSnowman(st, 10, 7090110) // 暴风雪(冰)
	sm := p.pvpSnowmanState(st, snowman)
	if sm == nil || sm["n"] != int32(1) || sm["need"] != int32(2) || sm["trig"] != int32(0) {
		t.Fatalf("snowman progress = %+v", sm)
	}
	if !p.pvpSnowmanTrigger(st, snowman, 7090440) { // 寒潮(另一个冰系技能)
		t.Fatal("second distinct ice skill should trigger 大雪球")
	}
	if p.pvpSnowmanTrigger(st, snowman, 7090110) {
		t.Fatal("reusing the same ice skill must not trigger 大雪球")
	}
	if got := p.pvpFreezeApply(st, snowman, 7090440); got != 5 {
		t.Fatalf("snowman freeze apply = %d, want 5", got)
	}
	tgtPet := &pvpPet{PetID: 2, Base: 3003, Hp: 400, Pdef: 100, Mdef: 100, Spd: 100}
	tgt := p.pvpDmgTarget(tgtPet, 70)
	skills := p.pvpSkillEntries(st, snowman, []int32{7090440}, tgt, false)
	if len(skills) != 1 || skills[0]["freeze"] != int32(5) || skills[0]["freezePct"] != int32(25) ||
		skills[0]["freezeHp"] != int32(100) || skills[0]["freezeKill"] != true ||
		skills[0]["freezeTrait"] != "大雪球" || skills[0]["freezeTraitN"] != int32(4) {
		t.Fatalf("大雪球 freeze skill payload = %+v", skills)
	}
	p.pvpRecordSnowman(st, 10, 7090440) // 第 2 个冰系技能,触发后清空
	if len(st.snowmanIce[10]) != 0 {
		t.Fatalf("snowman ice set not reset: %+v", st.snowmanIce[10])
	}
	sm = p.pvpSnowmanState(st, snowman)
	if sm == nil || sm["n"] != int32(0) || sm["trig"] != int32(1) {
		t.Fatalf("snowman trigger count = %+v", sm)
	}

	// 下场(主动换下或阵亡)清空进度和累计次数。
	p.pvpRecordSnowman(st, 10, 7090110)
	pvpSnowmanLeave(st, 10)
	if len(st.snowmanIce[10]) != 0 || st.snowmanTrig[10] != 0 {
		t.Fatalf("snowman state not cleared on leave: ice=%+v trig=%d", st.snowmanIce[10], st.snowmanTrig[10])
	}
	p.pvpRecordSnowman(st, 10, 7090110)
	pvpMarkDead(st, 10)
	if len(st.snowmanIce[10]) != 0 || st.snowmanTrig[10] != 0 {
		t.Fatalf("snowman state not cleared on death: ice=%+v trig=%d", st.snowmanIce[10], st.snowmanTrig[10])
	}
}
