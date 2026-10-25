package pipeline

import "testing"

// 独角兽特性「目空」:buff 20230910 在数据表里是无名占位,不能显示成「普通系威力+25%」;
// 伤害乘区应覆盖所有非光系技能,光系技能不加成。
func TestPvpUnicornTraitDisplay(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}
	u := &pvpPet{PetID: 1, Base: 3063, Hp: 400,
		Buffs: []pvpBuff{{ID: 20230910, Stack: 1}}}
	brief := p.pvpPetBrief(u, map[int32]int32{1: 400})
	buffs, _ := brief["buffs"].([]map[string]any)
	found := false
	for _, b := range buffs {
		if b["k"] == "t" && b["n"] == "目空" {
			found = true
		}
		if s, _ := b["l"].(string); s == "普通系威力+25%" {
			t.Fatalf("unicorn trait rendered as element badge: %#v", b)
		}
	}
	if !found {
		t.Fatalf("unicorn trait badge missing: %#v", buffs)
	}

	att := &pvpPet{Base: 3063, Lv: 60, Patk: 300, Matk: 300}
	withBuff := *att
	withBuff.Buffs = []pvpBuff{{ID: 20230910, Stack: 1}}
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3003, Hp: 500, Pdef: 200, Mdef: 200, Spd: 100}, 500)
	plain, ok := p.pvpCalcDamage(&pvpState{}, att, 7000376, tgt, 0) // 火系魔攻(非光)
	if !ok {
		t.Fatal("fire skill estimate failed")
	}
	buffed, _ := p.pvpCalcDamage(&pvpState{}, &withBuff, 7000376, tgt, 0)
	if buffed.disp < plain.disp*12/10 || buffed.disp > plain.disp*13/10 {
		t.Fatalf("non-light power: plain=%v buffed=%v", plain.disp, buffed.disp)
	}
	lightPlain, _ := p.pvpCalcDamage(&pvpState{}, att, 7000381, tgt, 0) // 光系
	lightBuffed, _ := p.pvpCalcDamage(&pvpState{}, &withBuff, 7000381, tgt, 0)
	if lightPlain.disp != lightBuffed.disp {
		t.Fatalf("light skill should not be boosted: %v/%v", lightPlain.disp, lightBuffed.disp)
	}
}
