package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 透镜实验(7060260):敌方对位携带光系技能时威力+50。只看对位那一只精灵的
// 当前技能(主 4 + 额外),不看敌方全队。
func TestPvpLensLightCarry(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	sb, ok := db.SkillBattleOf(7060260)
	if !ok || sb.LightCarryPower != 50 || sb.Power != 115 {
		t.Fatalf("透镜实验 = %+v, ok=%v", sb, ok)
	}

	// 对位带光系(7060090)→ 标记;不带 → 不标记;额外技能里的光系也算。
	light := p.pvpDmgTarget(&pvpPet{PetID: 2, Skills: []int32{7020570, 7060090}}, 100000)
	if !light.lightSkill {
		t.Fatal("对位携带光系技能,lightSkill 应为 true")
	}
	plain := p.pvpDmgTarget(&pvpPet{PetID: 3, Skills: []int32{7020570}}, 100000)
	if plain.lightSkill {
		t.Fatal("对位没有光系技能,lightSkill 应为 false")
	}
	extra := p.pvpDmgTarget(&pvpPet{PetID: 4, ExtraSkills: []int32{7060100}}, 100000)
	if !extra.lightSkill {
		t.Fatal("额外技能里的光系也应标记")
	}

	// 伤害预估:对位有光系时按 115+50 计算,明显高于 115。
	u := &pvpPet{PetID: 1, Lv: 60, Patk: 300}
	tgtNo := &pvpDmgTarget{pdef: 200, curHp: 100000}
	tgtLight := &pvpDmgTarget{pdef: 200, curHp: 100000, lightSkill: true}
	base, _, _ := p.pvpEstDamage(&pvpState{}, u, 7060260, tgtNo)
	boost, _, _ := p.pvpEstDamage(&pvpState{}, u, 7060260, tgtLight)
	if boost <= base {
		t.Fatalf("对位携带光系技能应提高透镜实验伤害: base=%d boost=%d", base, boost)
	}
}
