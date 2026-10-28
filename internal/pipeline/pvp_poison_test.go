package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 中毒:回合结束受到 3% 最大生命 × 层数的毒系伤害;毒系免疫,效果抗性减半。
func TestPvpPoisonPreview(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	u := &pvpPet{PetID: 1, Base: 3005, Hp: 345,
		Buffs: []pvpBuff{{ID: 20070010, Stack: 5}}}
	brief := p.pvpPetBrief(u, map[int32]int32{1: 300})
	poison, ok := brief["poison"].(map[string]any)
	if !ok {
		t.Fatalf("poison payload missing: %#v", brief)
	}
	if poison["s"] != int32(5) || poison["pct"] != int32(15) || poison["dmg"] != int32(51) ||
		poison["pdmg"] != int32(51) || poison["mdmg"] != int32(0) ||
		poison["immune"] != false || poison["resist"] != false {
		t.Fatalf("poison payload = %+v", poison)
	}
	// 中毒由专用胶囊展示,不再混进特性/状态徽章。
	if badges, ok := brief["buffs"].([]map[string]any); ok && len(badges) > 0 {
		t.Fatalf("poison leaked into buff badges: %#v", badges)
	}

	// 效果抗性 -50%。
	u.Buffs = append(u.Buffs, pvpBuff{ID: 21660020, Stack: 1})
	poison = p.pvpPetBrief(u, map[int32]int32{1: 300})["poison"].(map[string]any)
	if poison["pdmg"] != int32(25) || poison["mdmg"] != int32(0) || poison["dmg"] != int32(25) || poison["resist"] != true {
		t.Fatalf("poison with resistance = %+v", poison)
	}

	// 毒克草:火/草双系(燃薪虫)对毒仍是 2×,2 层毒与印记都按 60 结算。
	grassPet := &pvpPet{PetID: 3, Base: 3437, Hp: 508,
		Buffs: []pvpBuff{{ID: 20070010, Stack: 2}, {ID: 20070011, Stack: 2}}}
	poison = p.pvpPetBrief(grassPet, map[int32]int32{3: 508})["poison"].(map[string]any)
	if poison["pdmg"] != int32(60) || poison["mdmg"] != int32(60) || poison["dmg"] != int32(120) {
		t.Fatalf("poison vs fire/grass = %+v", poison)
	}

	// 毒系精灵(Base 3017,草/毒)免疫中毒;中毒印记仍造成伤害。
	immunePet := &pvpPet{PetID: 2, Base: 3017, Hp: 345,
		Buffs: []pvpBuff{{ID: 20070010, Stack: 5}, {ID: 20070011, Stack: 2}}}
	poison = p.pvpPetBrief(immunePet, map[int32]int32{2: 345})["poison"].(map[string]any)
	if poison["immune"] != true || poison["pdmg"] != int32(0) || poison["mdmg"] != int32(20) || poison["dmg"] != int32(20) {
		t.Fatalf("poison immune payload = %+v", poison)
	}
}

// 中毒印记:没有 20070010 层数时也要单独出毒伤预览;印记和中毒层数合并结算。
func TestPvpPoisonMarkPreview(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	u := &pvpPet{PetID: 1, Base: 3005, Hp: 345,
		Buffs: []pvpBuff{{ID: 20070011, Stack: 2}}}
	brief := p.pvpPetBrief(u, map[int32]int32{1: 300})
	poison, ok := brief["poison"].(map[string]any)
	if !ok {
		t.Fatalf("mark-only poison payload missing: %#v", brief)
	}
	if poison["s"] != int32(0) || poison["m"] != int32(2) || poison["pct"] != int32(6) ||
		poison["pdmg"] != int32(0) || poison["mdmg"] != int32(20) || poison["dmg"] != int32(20) {
		t.Fatalf("mark payload = %+v", poison)
	}
	u.Buffs = append(u.Buffs, pvpBuff{ID: 20070010, Stack: 3})
	poison = p.pvpPetBrief(u, map[int32]int32{1: 300})["poison"].(map[string]any)
	if poison["s"] != int32(3) || poison["m"] != int32(2) || poison["pct"] != int32(15) ||
		poison["pdmg"] != int32(31) || poison["mdmg"] != int32(20) || poison["dmg"] != int32(51) {
		t.Fatalf("combined payload = %+v", poison)
	}
}

// 侵蚀:敌方每层中毒/中毒印记追加 1 段连击。
func TestPvpErosionAddsHits(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}
	att := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Patk: 300, Matk: 300}
	tgtPet := &pvpPet{PetID: 2, Base: 3003, Hp: 500, Pdef: 100, Mdef: 100, Spd: 100,
		Buffs: []pvpBuff{{ID: 20070010, Stack: 2}, {ID: 20070011, Stack: 3}}}
	tgt := p.pvpDmgTarget(tgtPet, 500)
	base, ok := p.pvpCalcDamage(&pvpState{}, att, 7180340, tgt, 0)
	if !ok || base.hits != 2 || base.hitsExtra != 0 {
		t.Fatalf("base hits = %d extra=%d ok=%v", base.hits, base.hitsExtra, ok)
	}
	att.Buffs = []pvpBuff{{ID: 20910010, Stack: 1}}
	withTrait, ok := p.pvpCalcDamage(&pvpState{}, att, 7180340, tgt, 0)
	if !ok || withTrait.hits != 7 || withTrait.hitsExtra != 5 {
		t.Fatalf("erosion hits = %d extra=%d ok=%v", withTrait.hits, withTrait.hitsExtra, ok)
	}
	// 服务器未下发侵蚀 buff 时,也应按宠物的 pet_feature(厉毒修萝 base 3420)识别。
	byFeature := &pvpPet{PetID: 1, Base: 3420, Lv: 60, Patk: 300, Matk: 300}
	withFeature, ok := p.pvpCalcDamage(&pvpState{}, byFeature, 7180340, tgt, 0)
	if !ok || withFeature.hits != 7 || withFeature.hitsExtra != 5 {
		t.Fatalf("erosion by feature hits = %d extra=%d ok=%v", withFeature.hits, withFeature.hitsExtra, ok)
	}
}
