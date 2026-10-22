package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestPvpConditionalPower(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	// damage_rule 29 配置。
	cases := []struct {
		id, target, kind, condBuff, power int32
	}{
		{7160210, 0, 2, 0, 60},         // 破罐破摔:自己有减益 +60
		{7021210, 0, 2, 0, 40},         // 急中生智:自己有减益 +40
		{7160330, 1, 0, 21020040, 100}, // 拆礼物:敌方有萌化 +100
		{7090140, 1, 0, 20580010, 60},  // 极寒领域:敌方有冻结 +60
		{7190420, 2, 26, 0, 40},        // 星痕:敌方有印记 +40
	}
	for _, c := range cases {
		sb, ok := db.SkillBattleOf(c.id)
		if !ok || sb.CondTarget != c.target || sb.CondKind != c.kind || sb.CondBuff != c.condBuff || sb.CondPower != c.power {
			t.Fatalf("skill %d cond = %+v, ok=%v", c.id, sb, ok)
		}
	}
	// 萌化/冻结是减益,印记是标记。
	if eff, ok := db.BuffEffectOf(21020040); !ok || !eff.Debuff || eff.Name != "萌化" {
		t.Fatalf("萌化 effect = %+v, ok=%v", eff, ok)
	}
	if eff, ok := db.BuffEffectOf(20580010); !ok || !eff.Debuff {
		t.Fatalf("冻结 effect = %+v, ok=%v", eff, ok)
	}
	if eff, ok := db.BuffEffectOf(20210040); !ok || !eff.Mark {
		t.Fatalf("风起印记 effect = %+v, ok=%v", eff, ok)
	}

	// 破罐破摔:自己带萌化(减益)时 80→140。
	u := &pvpPet{PetID: 1, Lv: 60, Matk: 300}
	tgt := &pvpDmgTarget{mdef: 200, curHp: 100000}
	no, _, _ := p.pvpEstDamage(&pvpState{}, u, 7160210, tgt)
	u.Buffs = []pvpBuff{{ID: 21020040, Stack: 1}}
	yes, _, _ := p.pvpEstDamage(&pvpState{}, u, 7160210, tgt)
	if yes <= no || yes < no*7/4-1 || yes > no*7/4+1 {
		t.Fatalf("破罐破摔 debuff power: no=%d yes=%d", no, yes)
	}
	// 急中生智同样吃减益 +40。
	jNo, _, _ := p.pvpEstDamage(&pvpState{}, &pvpPet{PetID: 2, Lv: 60, Matk: 300}, 7021210, tgt)
	jYes, _, _ := p.pvpEstDamage(&pvpState{}, &pvpPet{PetID: 2, Lv: 60, Matk: 300, Buffs: []pvpBuff{{ID: 21020040, Stack: 1}}}, 7021210, tgt)
	if jYes <= jNo {
		t.Fatalf("急中生智 debuff power: no=%d yes=%d", jNo, jYes)
	}

	// 拆礼物:敌方 50 带萌化 → 150 威力。
	atkP := &pvpPet{PetID: 3, Lv: 60, Patk: 300}
	tNo := &pvpDmgTarget{pdef: 200, curHp: 100000}
	tMorph := &pvpDmgTarget{pdef: 200, curHp: 100000, buffs: []pvpBuff{{ID: 21020040, Stack: 1}}}
	dNo, _, _ := p.pvpEstDamage(&pvpState{}, atkP, 7160330, tNo)
	dMorph, _, _ := p.pvpEstDamage(&pvpState{}, atkP, 7160330, tMorph)
	if dMorph < dNo*5/2 || dMorph > dNo*4 {
		t.Fatalf("拆礼物 morph power: no=%d morph=%d", dNo, dMorph)
	}

	// 极寒领域:敌方有冻结 +60。
	atkM := &pvpPet{PetID: 4, Lv: 60, Matk: 300}
	freeze := &pvpDmgTarget{mdef: 200, curHp: 100000, buffs: []pvpBuff{{ID: 20580010, Stack: 1}}}
	fNo, _, _ := p.pvpEstDamage(&pvpState{}, atkM, 7090140, tgt)
	fYes, _, _ := p.pvpEstDamage(&pvpState{}, atkM, 7090140, freeze)
	if fYes <= fNo {
		t.Fatalf("极寒领域 freeze power: no=%d yes=%d", fNo, fYes)
	}

	// 星痕:敌方有印记 +40。
	mark := &pvpDmgTarget{mdef: 200, curHp: 100000, buffs: []pvpBuff{{ID: 20210040, Stack: 1}}}
	sNo, _, _ := p.pvpEstDamage(&pvpState{}, atkM, 7190420, tgt)
	sYes, _, _ := p.pvpEstDamage(&pvpState{}, atkM, 7190420, mark)
	if sYes <= sNo {
		t.Fatalf("星痕 mark power: no=%d yes=%d", sNo, sYes)
	}

	// 萌化没有数值乘区时也要出一枚状态徽章。
	badges, _ := p.pvpPetBrief(&pvpPet{Buffs: []pvpBuff{{ID: 21020040, Stack: 2}}}, nil)["buffs"].([]map[string]any)
	if len(badges) != 1 || badges[0]["k"] != "db" || badges[0]["n"] != "萌化" || badges[0]["s"] != int32(2) {
		t.Fatalf("萌化 badge = %#v", badges)
	}
}
