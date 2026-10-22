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
