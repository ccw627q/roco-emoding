package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestPvpEnergySkills(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	state := &pvpState{}
	tgt := &pvpDmgTarget{mdef: 200, pdef: 200, curHp: 100000}

	// 触底强击:能耗 4,使用后能量耗尽(当前能量<=4)时威力+120。
	sb, ok := db.SkillBattleOf(7020440)
	if !ok || sb.EnergyCost != 4 || sb.ExhaustPower != 120 {
		t.Fatalf("触底强击 energy params = %+v, ok=%v", sb, ok)
	}
	empty := &pvpPet{PetID: 1, Lv: 60, Matk: 300, Energy: 4, HasEnergy: true}
	full := &pvpPet{PetID: 1, Lv: 60, Matk: 300, Energy: 8, HasEnergy: true}
	lowDmg, _, _ := p.pvpEstDamage(state, empty, 7020440, tgt)
	highDmg, _, _ := p.pvpEstDamage(state, full, 7020440, tgt)
	if lowDmg <= highDmg {
		t.Fatalf("触底强击 should be stronger when energy exhausted: low=%d high=%d", lowDmg, highDmg)
	}

	// 甜蜜陷阱:每有 1 点当前能量,威力+10。
	sb2, ok := db.SkillBattleOf(7030570)
	if !ok || sb2.PerEnergyPower != 10 {
		t.Fatalf("甜蜜陷阱 energy params = %+v, ok=%v", sb2, ok)
	}
	e0 := &pvpPet{PetID: 2, Lv: 60, Matk: 300, Energy: 0, HasEnergy: true}
	e8 := &pvpPet{PetID: 2, Lv: 60, Matk: 300, Energy: 8, HasEnergy: true}
	d0, _, _ := p.pvpEstDamage(state, e0, 7030570, tgt)
	d8, _, _ := p.pvpEstDamage(state, e8, 7030570, tgt)
	if d8 <= d0 {
		t.Fatalf("甜蜜陷阱 should scale with energy: e0=%d e8=%d", d0, d8)
	}

	// 穿膛:敌方能量<=2 时 5 倍伤害;敌人能量未知时不套用。
	cross, ok := db.SkillBattleOf(7020530)
	if !ok || cross.EnemyEnergyCmp != 1 || cross.EnemyEnergyVal != 2 || cross.CondDamagePct != 500 {
		t.Fatalf("穿膛 energy params = %+v, ok=%v", cross, ok)
	}
	atkP := &pvpPet{PetID: 3, Lv: 60, Patk: 300}
	tE2 := &pvpDmgTarget{pdef: 200, energy: 2, hasEnergy: true, curHp: 100000}
	tE3 := &pvpDmgTarget{pdef: 200, energy: 3, hasEnergy: true, curHp: 100000}
	tNo := &pvpDmgTarget{pdef: 200, curHp: 100000}
	dE2, _, _ := p.pvpEstDamage(state, atkP, 7020530, tE2)
	dE3, _, _ := p.pvpEstDamage(state, atkP, 7020530, tE3)
	dNo, _, _ := p.pvpEstDamage(state, atkP, 7020530, tNo)
	if dE2 != dE3*5 || dNo != dE3 {
		t.Fatalf("穿膛 5x mismatch: e2=%d e3=%d unknown=%d", dE2, dE3, dNo)
	}

	// 背袭:敌方能量=0 时 20 倍伤害。
	ambush, ok := db.SkillBattleOf(7170110)
	if !ok || ambush.EnemyEnergyCmp != 2 || ambush.EnemyEnergyVal != 0 || ambush.CondDamagePct != 2000 {
		t.Fatalf("背袭 energy params = %+v, ok=%v", ambush, ok)
	}
	atkM := &pvpPet{PetID: 4, Lv: 60, Matk: 300}
	d0e, _, _ := p.pvpEstDamage(state, atkM, 7170110, &pvpDmgTarget{mdef: 200, energy: 0, hasEnergy: true, curHp: 100000})
	d1e, _, _ := p.pvpEstDamage(state, atkM, 7170110, &pvpDmgTarget{mdef: 200, energy: 1, hasEnergy: true, curHp: 100000})
	if d0e != d1e*20 {
		t.Fatalf("背袭 20x mismatch: e0=%d e1=%d", d0e, d1e)
	}

	// 坟场搏击:敌方每 1 能量,技能威力 -10%;5 能量时约为基础伤害一半。
	grave, ok := db.SkillBattleOf(7170120)
	if !ok || grave.EnemyEnergyPow != -1000 {
		t.Fatalf("坟场搏击 energy params = %+v, ok=%v", grave, ok)
	}
	dG0, _, _ := p.pvpEstDamage(state, atkP, 7170120, &pvpDmgTarget{pdef: 200, energy: 0, hasEnergy: true, curHp: 100000})
	dG5, _, _ := p.pvpEstDamage(state, atkP, 7170120, &pvpDmgTarget{pdef: 200, energy: 5, hasEnergy: true, curHp: 100000})
	if dG5 <= 0 || dG5*2 < dG0-1 || dG5*2 > dG0+1 {
		t.Fatalf("坟场搏击 power drop mismatch: e0=%d e5=%d", dG0, dG5)
	}

	// 卡片 payload:当前能量/上限/是否已同步,供前端显示「能量 8 / 10」。
	brief := p.pvpPetBrief(&pvpPet{Base: 3285, Energy: 8, HasEnergy: true, Pdef: 187, Mdef: 239}, nil)
	if brief["energy"] != int32(8) || brief["hasEnergy"] != true || brief["maxEnergy"] != int32(10) {
		t.Fatalf("energy payload = %#v", brief)
	}
	if brief["pdef"] != int32(187) || brief["mdef"] != int32(239) {
		t.Fatalf("defense payload = %#v", brief)
	}
	// 羽化加速 buff(20230440)每层 +10:两层固定威力徽章应显示 +20。
	fixed := p.pvpPetBrief(&pvpPet{Buffs: []pvpBuff{{ID: 20230440, Stack: 2}}}, nil)
	badges, _ := fixed["buffs"].([]map[string]any)
	if len(badges) != 1 || badges[0]["k"] != "e" || badges[0]["l"] != "威力+20" {
		t.Fatalf("羽化加速 badge = %#v", fixed["buffs"])
	}
}

func TestPvpPovSwapDefense(t *testing.T) {
	// 观战换视角:同一只宠先以敌方视角(双防 0)记录,再以被观战方视角(完整属性)补入。
	team := pvpTeam{Pets: []pvpPet{{PetID: 1, Name: "A"}}}
	mergePvpTeam(&team, pvpTeam{Pets: []pvpPet{{PetID: 1, Pdef: 187, Mdef: 239, Patk: 135, Matk: 236}}})
	if team.Pets[0].Pdef != 187 || team.Pets[0].Mdef != 239 {
		t.Fatalf("merge full stats failed: %+v", team.Pets[0])
	}
	// 之后再收到敌方视角的 0 值不能把已有的双防清掉。
	mergePvpTeam(&team, pvpTeam{Pets: []pvpPet{{PetID: 1}}})
	if team.Pets[0].Pdef != 187 || team.Pets[0].Mdef != 239 {
		t.Fatalf("merge zero stats overwrote defense: %+v", team.Pets[0])
	}

	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	st := &pvpState{
		me:        pvpTeam{Pets: []pvpPet{{PetID: 1, Name: "A", Lv: 60, Patk: 300, Pdef: 187, Mdef: 239, Hp: 1000, Skills: []int32{7000220}}}},
		foe:       pvpTeam{Pets: []pvpPet{{PetID: 2, Name: "B", Lv: 60, Patk: 300, Pdef: 200, Mdef: 200, Hp: 1000, Skills: []int32{7000220}}}},
		meActive:  1,
		foeActive: 2,
		hp:        map[int32]int32{1: 1000, 2: 1000},
	}
	// 双方都应有对对方出战宠的公式预估,而不是只有“我方”有。
	meOut := p.pvpTeamPayload(st, st.me, st.hp, 1, p.pvpDmgTarget(&st.foe.Pets[0], 1000))
	foeOut := p.pvpTeamPayload(st, st.foe, st.hp, 2, p.pvpDmgTarget(&st.me.Pets[0], 1000))
	for side, out := range map[string]map[string]any{"me": meOut, "foe": foeOut} {
		pet, _ := out["pet"].(map[string]any)
		skills, _ := pet["skills"].([]map[string]any)
		if len(skills) == 0 || skills[0]["dmg"] == nil || skills[0]["dmg"].(int32) <= 0 {
			t.Fatalf("%s side skill damage missing: %#v", side, out["pet"])
		}
	}
}
