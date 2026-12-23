package pipeline

import "testing"

// 引电:2 层引爆,25% 最大生命的电系伤害;只吃电系克制/抵抗,电系精灵免疫。
func TestPvpElectrifiedPreview(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}
	if got := pvpShockStacks([]pvpBuff{{ID: 20011586, Stack: 3}}); got != 2 {
		t.Fatalf("shock stacks cap = %d, want 2", got)
	}
	if got := pvpShockStacks(nil); got != 0 {
		t.Fatalf("empty shock stacks = %d", got)
	}

	// 水系目标:电系克制 ×2,25%×400×2=200;1 层显示“再叠1层”。
	u := &pvpPet{PetID: 1, Base: 3005, Hp: 400, Buffs: []pvpBuff{{ID: 20011586, Stack: 1}}}
	brief := p.pvpPetBrief(u, map[int32]int32{1: 400})
	shock, ok := brief["shock"].(map[string]any)
	if !ok {
		t.Fatalf("shock missing: %+v", brief)
	}
	if shock["s"] != int32(1) || shock["per"] != int32(200) ||
		shock["dmg"] != int32(0) || shock["next"] != int32(200) ||
		shock["mult"] != float32(2.0) || shock["immune"] != false {
		t.Fatalf("shock 1 stack = %+v", shock)
	}
	// 2 层且当前生命低于引爆伤害 → 斩杀。
	u.Buffs = []pvpBuff{{ID: 20011586, Stack: 2}}
	brief = p.pvpPetBrief(u, map[int32]int32{1: 150})
	shock = brief["shock"].(map[string]any)
	if shock["s"] != int32(2) || shock["dmg"] != int32(200) || shock["lethal"] != true {
		t.Fatalf("shock 2 stacks = %+v", shock)
	}
	// 引电不再作为普通状态徽章重复显示。
	if bf, ok := brief["buffs"].([]map[string]any); ok {
		for _, b := range bf {
			if b["n"] == "引电" {
				t.Fatalf("duplicate shock badge: %+v", bf)
			}
		}
	}

	// 抵抗:草系目标电系 ×0.5,25%×400×0.5=50。
	resist := &pvpPet{PetID: 2, Base: 3001, Hp: 400, Buffs: []pvpBuff{{ID: 20011586, Stack: 2}}}
	brief = p.pvpPetBrief(resist, map[int32]int32{2: 400})
	shock = brief["shock"].(map[string]any)
	if shock["mult"] != float32(0.5) || shock["dmg"] != int32(50) {
		t.Fatalf("shock resistance = %+v", shock)
	}

	// 电系精灵免疫。
	immune := &pvpPet{PetID: 3, Base: 3188, Hp: 400, Buffs: []pvpBuff{{ID: 20011586, Stack: 2}}}
	brief = p.pvpPetBrief(immune, map[int32]int32{3: 400})
	shock = brief["shock"].(map[string]any)
	if shock["immune"] != true || shock["dmg"] != int32(0) || shock["per"] != int32(0) {
		t.Fatalf("shock immunity = %+v", shock)
	}
}
