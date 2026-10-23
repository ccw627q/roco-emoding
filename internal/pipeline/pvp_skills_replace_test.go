package pipeline

import (
	"reflect"
	"testing"
)

// 完整 skill_round_data 4 技能快照按当前位置整体替换:借用/取念/隐藏条款换技能后
// 旧技能不能继续留在网页上;不完整的敌方历史技能仍按并集累积。
func TestPvpSkillsReplacement(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}
	oldSkills := []int32{7070010, 7070120, 7070040, 7070220}
	newSkills := []int32{7070150, 7070120, 7070040, 7070220}

	dst := pvpTeam{Pets: []pvpPet{{
		PetID: 1, Skills: oldSkills, SkillsFull: true,
		SkillPos: map[int32]int32{7070010: 1, 7070120: 2, 7070040: 3, 7070220: 4},
	}}}
	src := pvpTeam{Pets: []pvpPet{{
		PetID: 1, Skills: newSkills, SkillsFull: true,
		SkillPos: map[int32]int32{7070150: 1, 7070120: 2, 7070040: 3, 7070220: 4},
	}}}
	mergePvpTeam(&dst, src)
	got := dst.Pets[0]
	if !reflect.DeepEqual(got.Skills, newSkills) || !got.SkillsFull {
		t.Fatalf("full snapshot should replace skills: %v full=%v", got.Skills, got.SkillsFull)
	}
	for _, id := range got.Skills {
		if id == 7070010 {
			t.Fatalf("old borrowed skill still present: %v", got.Skills)
		}
	}

	// UI 按新 pos 展示,旧技能不再出现,新技能带号位。
	got.Base = 3005
	got.Lv = 60
	got.Patk = 300
	got.Matk = 300
	skills := p.pvpPetSkills(nil, &got, nil)
	if len(skills) != 4 || skills[0]["id"] != int32(7070150) || skills[0]["pos"] != int32(1) {
		t.Fatalf("replaced skill payload = %+v", skills)
	}
	for _, s := range skills {
		if s["id"] == int32(7070010) {
			t.Fatalf("replaced skill still in payload: %+v", skills)
		}
	}

	// 新技能正常参与伤害预估。
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, 500)
	if dmg, _, _ := p.pvpEstDamage(&pvpState{}, &got, 7070150, tgt); dmg <= 0 {
		t.Fatalf("new borrowed skill damage = %d", dmg)
	}

	// 不完整快照仍与已有技能并集(敌方 used_original_skill 的增量路径)。
	partial := pvpTeam{Pets: []pvpPet{{PetID: 2, Skills: []int32{7070010, 7070120}}}}
	mergePvpTeam(&partial, pvpTeam{Pets: []pvpPet{{PetID: 2, Skills: []int32{7070040}, SkillsFull: false}}})
	if len(partial.Pets[0].Skills) != 3 || partial.Pets[0].SkillsFull {
		t.Fatalf("partial snapshot should accumulate: %v full=%v", partial.Pets[0].Skills, partial.Pets[0].SkillsFull)
	}
}
