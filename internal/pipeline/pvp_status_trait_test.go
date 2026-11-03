package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 状态附加特性:灵魂灼伤/爆裂玉米/生物碱/高浓生物碱/毒腺/扩散侵蚀。
func TestPvpStatusTraitApplications(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	st := &pvpState{}
	tgt := &pvpDmgTarget{maxHp: 400, curHp: 400, mark: 3, types: []int32{3}}

	// 灵魂灼伤:冰系技能 +4 灼烧;火系技能 +2 冻结。
	soul := &pvpPet{PetID: 1, Base: 3075, Lv: 60}
	if app := p.pvpStatusApplications(st, soul, 7090110, tgt); app.burn != 4 || app.burnTrait != "灵魂灼伤" {
		t.Fatalf("灵魂灼伤 ice burn = %+v", app)
	}
	if got := p.pvpFreezeApply(st, soul, 7040260); got != 2 {
		t.Fatalf("灵魂灼伤 fire freeze = %d, want 2", got)
	}
	if app := p.pvpStatusApplications(st, soul, 7040260, tgt); app.burn != 10 || app.burnTrait != "" {
		t.Fatalf("引燃 base burn = %+v", app)
	}

	// 爆裂玉米:草系 +4 灼烧;火系 +1 寄生(孢子自身还有 3 层寄生)。
	corn := &pvpPet{PetID: 2, Base: 3759, Lv: 60}
	if app := p.pvpStatusApplications(st, corn, 7030260, tgt); app.burn != 4 || app.parasite != 3 {
		t.Fatalf("爆裂玉米 grass = %+v", app)
	}
	if app := p.pvpStatusApplications(st, corn, 7040260, tgt); app.burn != 10 || app.parasite != 1 {
		t.Fatalf("爆裂玉米 fire = %+v", app)
	}

	// 生物碱/高浓生物碱:草系技能 +2/+3 中毒。
	if app := p.pvpStatusApplications(st, &pvpPet{PetID: 3, Base: 3017}, 7030260, tgt); app.poison != 2 {
		t.Fatalf("生物碱 poison = %d, want 2", app.poison)
	}
	if app := p.pvpStatusApplications(st, &pvpPet{PetID: 4, Base: 5004}, 7030260, tgt); app.poison != 3 {
		t.Fatalf("高浓生物碱 poison = %d, want 3", app.poison)
	}

	// 毒腺:能耗≤1 的技能额外 +4 中毒(毒针自身 1 层)。
	if app := p.pvpStatusApplications(st, &pvpPet{PetID: 5, Base: 3130}, 7120060, tgt); app.poison != 5 || app.poisonTrait != "毒腺" {
		t.Fatalf("毒腺 poison = %+v", app)
	}

	// 扩散侵蚀:水系技能按目标中毒印记层数 ×2 施加中毒(目标 3 层印记 → 6 层)。
	if app := p.pvpStatusApplications(st, &pvpPet{PetID: 6, Base: 3119}, 7050180, tgt); app.poison != 6 || app.poisonTrait != "扩散侵蚀" {
		t.Fatalf("扩散侵蚀 poison = %+v", app)
	}

	// 敌方同名标记挂到本宠时不能算成自己的特性。
	if app := p.pvpStatusApplications(st, &pvpPet{PetID: 7, Base: 3267, Buffs: []pvpBuff{{ID: 20230840, Stack: 1}}}, 7090110, tgt); app.burn != 0 {
		t.Fatalf("foreign 灵魂灼伤 marker added burn: %+v", app)
	}
}

// 灼烧/寄生的回合末伤害,以及燃薪虫煤渣草把灼烧衰减改为增长。
func TestPvpBurnParasiteAndCinder(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	burnPet := &pvpPet{PetID: 1, Base: 3002, Hp: 400, Buffs: []pvpBuff{{ID: 20070020, Stack: 4}}}
	hp := map[int32]int32{1: 400}
	b := p.pvpPetBrief(burnPet, hp)["burn"].(map[string]any)
	if b["s"] != int32(4) || b["nextS"] != int32(2) || b["grow"] != false {
		t.Fatalf("burn payload = %+v", b)
	}
	if b["dmg"].(int32) <= 0 || b["nextDmg"].(int32) >= b["dmg"].(int32) {
		t.Fatalf("burn damage = %+v", b)
	}

	// 燃薪虫(3437)在场:灼烧不再减半,而是增长一半(4→6),下回合伤害更高。
	st := &pvpState{
		meActive: 1, foeActive: 2,
		me:  pvpTeam{Pets: []pvpPet{{PetID: 1, Base: 3002, Hp: 400}}},
		foe: pvpTeam{Pets: []pvpPet{{PetID: 2, Base: 3437}}},
	}
	if !p.pvpBurnGrows(st) {
		t.Fatal("煤渣草在场时 burnGrows 应为 true")
	}
	b = p.pvpPetBriefWith(st, burnPet, hp)["burn"].(map[string]any)
	if b["grow"] != true || b["nextS"] != int32(6) || b["nextDmg"].(int32) <= b["dmg"].(int32) {
		t.Fatalf("cinder burn payload = %+v", b)
	}

	paraPet := &pvpPet{PetID: 3, Base: 3002, Hp: 400, Buffs: []pvpBuff{{ID: 20050010, Stack: 2}}}
	pr := p.pvpPetBrief(paraPet, map[int32]int32{3: 400})["parasite"].(map[string]any)
	if pr["s"] != int32(2) || pr["dmg"].(int32) <= 0 || pr["heal"] != pr["dmg"] {
		t.Fatalf("parasite payload = %+v", pr)
	}
	grass := &pvpPet{PetID: 4, Base: 3001, Hp: 400, Buffs: []pvpBuff{{ID: 20050010, Stack: 2}}}
	pr = p.pvpPetBrief(grass, map[int32]int32{4: 400})["parasite"].(map[string]any)
	if pr["immune"] != true || pr["dmg"] != int32(0) {
		t.Fatalf("grass parasite payload = %+v", pr)
	}
}

// 技能提示里的状态附加与回合末伤害字段。
func TestPvpSkillStatusFields(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	u := &pvpPet{PetID: 1, Base: 3002, Lv: 60, Matk: 300, Skills: []int32{7040260}}
	tgt := &pvpDmgTarget{maxHp: 400, curHp: 400, types: []int32{3}}
	s := p.pvpSkillEntries(&pvpState{}, u, []int32{7040260}, tgt, false)[0]
	if s["burn"] != int32(10) || s["burnAfter"] != int32(10) || s["burnDmg"].(int32) <= 0 {
		t.Fatalf("引燃 status fields = %+v", s)
	}
	if s["dotDmg"].(int32) != s["burnDmg"].(int32) {
		t.Fatalf("dotDmg = %v, burnDmg = %v", s["dotDmg"], s["burnDmg"])
	}
}
