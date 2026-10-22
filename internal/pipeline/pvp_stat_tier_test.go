package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestPvpStatTierSkills(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	state := &pvpState{}

	flash, ok := db.SkillBattleOf(7150250)
	if !ok || flash.StatTierStat != 6 || len(flash.StatTierPower) != 10 ||
		flash.StatTierPower[0] != 20 || flash.StatTierPower[9] != 140 {
		t.Fatalf("闪击 stat tier = %+v, ok=%v", flash, ok)
	}
	sand, ok := db.SkillBattleOf(7080320)
	if !ok || sand.StatTierStat != 4 || len(sand.StatTierPower) != 10 ||
		sand.StatTierPower[0] != 20 || sand.StatTierPower[9] != 140 {
		t.Fatalf("鸣沙陷阱 stat tier = %+v, ok=%v", sand, ok)
	}

	table := []int32{20, 40, 60, 80, 90, 100, 110, 120, 130, 140}
	for _, c := range []struct {
		diff, want int32
	}{
		{0, 0}, {1, 20}, {30, 20}, {31, 40}, {60, 40}, {61, 60},
		{270, 130}, {271, 140}, {999, 140},
	} {
		if got := pvpStatTierBonus(c.diff, table); got != c.want {
			t.Errorf("tier diff=%d got=%d want=%d", c.diff, got, c.want)
		}
	}

	// 闪击:速度差 50 → +40 威力;同速/速度未知时不加。
	flashU := &pvpPet{PetID: 1, Lv: 60, Patk: 300, Spd: 300}
	base, _, _ := p.pvpEstDamage(state, flashU, 7150250, &pvpDmgTarget{pdef: 200, spd: 300, curHp: 100000})
	boost, _, _ := p.pvpEstDamage(state, flashU, 7150250, &pvpDmgTarget{pdef: 200, spd: 250, curHp: 100000})
	unknown, _, _ := p.pvpEstDamage(state, flashU, 7150250, &pvpDmgTarget{pdef: 200, curHp: 100000})
	if boost < base*3/2 || boost > base*5/3+2 {
		t.Fatalf("闪击 speed tier mismatch: base=%d boost=%d", base, boost)
	}
	if unknown != base {
		t.Fatalf("闪击 unknown speed should fall back: base=%d unknown=%d", base, unknown)
	}

	// 鸣沙陷阱:物防差 50 → +40 威力;物防未知时不加。
	sandU := &pvpPet{PetID: 2, Lv: 60, Patk: 300, Pdef: 200}
	sandTgt := &pvpDmgTarget{pdef: 200, curHp: 100000}
	sandBase, _, _ := p.pvpEstDamage(state, sandU, 7080320, sandTgt)
	sandU.Pdef = 250
	sandBoost, _, _ := p.pvpEstDamage(state, sandU, 7080320, sandTgt)
	if sandBoost < sandBase*3/2 || sandBoost > sandBase*5/3+2 {
		t.Fatalf("鸣沙陷阱 pdef tier mismatch: base=%d boost=%d", sandBase, sandBoost)
	}
	sandU.Pdef = 0
	sandUnknown, _, _ := p.pvpEstDamage(state, sandU, 7080320, sandTgt)
	if sandUnknown != sandBase {
		t.Fatalf("鸣沙陷阱 unknown pdef should fall back: base=%d unknown=%d", sandBase, sandUnknown)
	}
}
