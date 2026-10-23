package pipeline

import "testing"

// 夺目额外技能(pos 5~7):单独输出 extraSkills,正常算伤害,但不占主4号位。
func TestPvpExtraSkills(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}
	main := []int32{7070150, 7070220, 7070040, 7070120}
	extras := []int32{7070010, 7070020, 7070110}
	u := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Patk: 300, Matk: 300,
		Skills: main, SkillsFull: true, ExtraSkills: extras,
		SkillPos: map[int32]int32{7070150: 1, 7070220: 2, 7070040: 3, 7070120: 4},
	}
	mainSkills := p.pvpPetSkills(nil, u, nil)
	if len(mainSkills) != 4 || mainSkills[0]["id"] != int32(7070150) || mainSkills[0]["pos"] != int32(1) {
		t.Fatalf("main skills = %+v", mainSkills)
	}
	extraSkills := p.pvpExtraSkills(nil, u, nil)
	if len(extraSkills) != 3 {
		t.Fatalf("extra skills = %+v", extraSkills)
	}
	for _, s := range extraSkills {
		if s["extra"] != true || s["pos"] != nil {
			t.Fatalf("extra skill should have no pos: %+v", s)
		}
	}

	// 额外技能正常参与伤害预估(不占号位,不吃槽位/相邻)。
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, 500)
	if dmg, _, _ := p.pvpEstDamage(&pvpState{}, u, 7070010, tgt); dmg <= 0 {
		t.Fatalf("extra skill damage = %d", dmg)
	}
	team := pvpTeam{Uin: 1, Pets: []pvpPet{*u}}
	payload := p.pvpTeamPayload(&pvpState{}, team, map[int32]int32{1: 500}, 1, tgt)
	pet := payload["pet"].(map[string]any)
	gotExtras, _ := pet["extraSkills"].([]map[string]any)
	if len(gotExtras) != 3 || gotExtras[0]["id"] != int32(7070010) || gotExtras[0]["dmg"] == nil {
		t.Fatalf("extra payload = %+v", pet)
	}

	// 完整快照替换主技能时也替换额外技能,旧额外技能不能残留。
	dst := pvpTeam{Pets: []pvpPet{{
		PetID: 1, Skills: main, SkillsFull: true, ExtraSkills: []int32{7070180},
		SkillPos: map[int32]int32{7070150: 1, 7070220: 2, 7070040: 3, 7070120: 4},
	}}}
	mergePvpTeam(&dst, pvpTeam{Pets: []pvpPet{{
		PetID: 1, Skills: main, SkillsFull: true, ExtraSkills: extras,
		SkillPos: map[int32]int32{7070150: 1, 7070220: 2, 7070040: 3, 7070120: 4},
	}}})
	if got := dst.Pets[0].ExtraSkills; len(got) != 3 || got[0] != 7070010 {
		t.Fatalf("extra skills not replaced: %v", got)
	}
	for _, id := range dst.Pets[0].ExtraSkills {
		if id == 7070180 {
			t.Fatalf("old extra skill still present: %v", dst.Pets[0].ExtraSkills)
		}
	}
	// 完整快照不再带额外技能时也要清空,不能残留夺目旧技能。
	mergePvpTeam(&dst, pvpTeam{Pets: []pvpPet{{
		PetID: 1, Skills: main, SkillsFull: true,
		SkillPos: map[int32]int32{7070150: 1, 7070220: 2, 7070040: 3, 7070120: 4},
	}}})
	if got := dst.Pets[0].ExtraSkills; len(got) != 0 {
		t.Fatalf("extra skills not cleared: %v", got)
	}
}
