package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestZeroElemPowerBadgeHidden(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	// 月牙雪糕的特性占位 buff:ep 普通系威力 0%,没有实际效果,不应出「威力」徽章;
	// 数据修正后它带上了真实特性名,按特性展示即可。
	brief := p.pvpPetBrief(&pvpPet{Buffs: []pvpBuff{{ID: 20231130, Stack: 1}}}, nil)
	if badges, ok := brief["buffs"].([]map[string]any); ok {
		for _, b := range badges {
			if b["k"] == "e" {
				t.Fatalf("zero power element badge leaked: %#v", badges)
			}
		}
	}
	// 特性本体(20011577)仍按特性名显示,不受影响。
	trait := p.pvpPetBrief(&pvpPet{Buffs: []pvpBuff{{ID: 20011577, Stack: 1}}}, nil)
	badges, _ := trait["buffs"].([]map[string]any)
	if len(badges) != 1 || badges[0]["k"] != "t" || badges[0]["n"] != "月牙雪糕" {
		t.Fatalf("trait badge = %#v", trait["buffs"])
	}
}

func TestDuplicateTraitBadgeDeduped(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	// 尖嘴狐仙:特性本体 20230840 + 效果占位 20230850 同名「灵魂灼伤」,只显示一枚。
	brief := p.pvpPetBrief(&pvpPet{Buffs: []pvpBuff{{ID: 20230840, Stack: 1}, {ID: 20230850, Stack: 1}}}, nil)
	badges, _ := brief["buffs"].([]map[string]any)
	n := 0
	for _, b := range badges {
		if b["k"] == "t" && b["n"] == "灵魂灼伤" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("灵魂灼伤 trait badges = %d, want 1: %#v", n, badges)
	}
}

func TestComboBadgeAndStages(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	buffs := []pvpBuff{{ID: 20450090, Stack: 3}}
	pet := p.pvpPetBrief(&pvpPet{Buffs: buffs}, nil)
	t.Logf("badges: %#v", pet["buffs"])
	stg := p.pvpBuffStages(buffs, true)
	if stg.comboAdd != -3 {
		t.Fatalf("comboAdd = %d, want -3", stg.comboAdd)
	}

	// 多段技能(7020500, 5 段)带 3 层「连击次数-1」后总伤应降到 2/5。
	u := &pvpPet{PetID: 1, Lv: 60, Matk: 300, Patk: 300}
	tgt := &pvpDmgTarget{mdef: 200, pdef: 200, curHp: 100000}
	base, baseHits, _ := p.pvpEstDamage(&pvpState{}, u, 7020500, tgt)
	u.Buffs = buffs
	debuffed, debHits, _ := p.pvpEstDamage(&pvpState{}, u, 7020500, tgt)
	t.Logf("damage 5hits=%d(%d) 2hits=%d(%d)", base, baseHits, debuffed, debHits)
	if baseHits != 5 || debHits != 2 {
		t.Fatalf("hits base=%d debuffed=%d, want 5/2", baseHits, debHits)
	}
	if base <= 0 || debuffed != base*2/5 {
		t.Fatalf("combo damage mismatch: base=%d debuffed=%d", base, debuffed)
	}

	// 特性 buff(爆燃)只出一枚按名字展示的徽章,但 21 层的 +210% 仍进入伤害乘区。
	traitPet := p.pvpPetBrief(&pvpPet{Buffs: []pvpBuff{{ID: 20011522, Stack: 21}}}, nil)
	badges, _ := traitPet["buffs"].([]map[string]any)
	if len(badges) != 1 || badges[0]["k"] != "t" || badges[0]["n"] != "爆燃" || badges[0]["s"] != int32(21) {
		t.Fatalf("trait badges = %#v", traitPet["buffs"])
	}
	tst := p.pvpBuffStages([]pvpBuff{{ID: 20011522, Stack: 21}}, true)
	if tst.atkU != 21000 || tst.matkU != 21000 {
		t.Fatalf("trait stages = %+v", tst)
	}

	// 放晴:光系技能威力+10%/层,5 层 → 光系技能 +50%,其他系不受影响。
	eff, ok := db.BuffEffectOf(20230900)
	if !ok || eff.ElemPowPct[6] != 1000 {
		t.Fatalf("放晴 effect = %+v, ok=%v", eff, ok)
	}
	sun := p.pvpPetBrief(&pvpPet{Buffs: []pvpBuff{{ID: 20230900, Stack: 5}}}, nil)
	sunBadges, _ := sun["buffs"].([]map[string]any)
	if len(sunBadges) != 1 || sunBadges[0]["k"] != "e" || sunBadges[0]["l"] != "光系威力+50%" {
		t.Fatalf("sun badges = %#v", sun["buffs"])
	}
	sst := p.pvpBuffStages([]pvpBuff{{ID: 20230900, Stack: 5}}, true)
	if sst.elemPowPct[6] != 5000 {
		t.Fatalf("sun stages = %+v", sst)
	}
	lightU := &pvpPet{PetID: 2, Lv: 60, Patk: 300, Matk: 300}
	lightTgt := &pvpDmgTarget{pdef: 200, mdef: 200, curHp: 100000}
	noSun, noSunHits, _ := p.pvpEstDamage(&pvpState{}, lightU, 7060180, lightTgt)
	lightU.Buffs = []pvpBuff{{ID: 20230900, Stack: 5}}
	withSun, withSunHits, _ := p.pvpEstDamage(&pvpState{}, lightU, 7060180, lightTgt)
	if noSun <= 0 || withSun != noSun*3/2 {
		t.Fatalf("light skill damage noSun=%d withSun=%d", noSun, withSun)
	}
	if noSunHits != 1 || withSunHits != 1 {
		t.Fatalf("light skill hits %d/%d, want 1/1", noSunHits, withSunHits)
	}
	// 非光系技能(7020500,无系别)不受放晴影响。
	elem0No, _, _ := p.pvpEstDamage(&pvpState{}, &pvpPet{PetID: 3, Lv: 60, Patk: 300, Matk: 300}, 7020500, lightTgt)
	elem0Yes, _, _ := p.pvpEstDamage(&pvpState{}, &pvpPet{PetID: 3, Lv: 60, Patk: 300, Matk: 300, Buffs: []pvpBuff{{ID: 20230900, Stack: 5}}}, 7020500, lightTgt)
	if elem0No != elem0Yes {
		t.Fatalf("element mismatch: noSun=%d withSun=%d", elem0No, elem0Yes)
	}

	// 魔能爆:按当前能量查 0~10 威力表(45…210),不是固定 dam_para[0]。
	mb, ok := db.SkillBattleOf(7880058)
	if !ok || len(mb.EnergyPower) != 11 || mb.EnergyPower[0] != 45 || mb.EnergyPower[10] != 210 {
		t.Fatalf("mana burst table = %+v, ok=%v", mb, ok)
	}
	manaU := &pvpPet{PetID: 4, Lv: 60, Matk: 300, Energy: 0, HasEnergy: true}
	manaTgt := &pvpDmgTarget{mdef: 200, pdef: 200, curHp: 100000}
	d0, h0, _ := p.pvpEstDamage(&pvpState{}, manaU, 7880058, manaTgt)
	manaU.Energy = 10
	d10, h10, _ := p.pvpEstDamage(&pvpState{}, manaU, 7880058, manaTgt)
	t.Logf("mana burst 0energy=%d(%dhits) 10energy=%d(%dhits)", d0, h0, d10, h10)
	if d0 <= 0 || d10 <= d0*4 || d10 >= d0*5 || h0 != 1 || h10 != 1 {
		t.Fatalf("mana burst scaling wrong: d0=%d d10=%d hits=%d/%d", d0, d10, h0, h10)
	}
}
