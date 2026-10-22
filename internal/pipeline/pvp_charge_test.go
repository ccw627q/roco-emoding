package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 龙系蓄力:技能需蓄力一回合,服务器下发 20880010/20880020 时显示「蓄力」状态;
// 不改变伤害公式,只提示下回合释放。
func TestPvpChargeState(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	if sb, ok := db.SkillBattleOf(7100130); !ok || !sb.Charge {
		t.Fatalf("吹炎 charge = %+v, ok=%v", sb, ok)
	}
	if sb, ok := db.SkillBattleOf(7100180); !ok || sb.Charge {
		t.Fatalf("架势 should not require charge: %+v, ok=%v", sb, ok)
	}
	if be, ok := db.BuffEffectOf(20880010); !ok || !be.Charge {
		t.Fatalf("charge buff = %+v, ok=%v", be, ok)
	}
	if pvpChargeStacks([]pvpBuff{{ID: 20880010, Stack: 1}, {ID: 20880020, Stack: 1}}) != 2 {
		t.Fatal("charge stacks mismatch")
	}

	u := &pvpPet{PetID: 1, Base: 3343, Name: "龙", Lv: 60, Hp: 400,
		Buffs:  []pvpBuff{{ID: 20880010, Stack: 1}},
		Skills: []int32{7100130, 7100180},
	}
	brief := p.pvpPetBrief(u, map[int32]int32{1: 400})
	if brief["charge"] != true {
		t.Fatalf("charge flag missing: %+v", brief)
	}
	if buffs, ok := brief["buffs"].([]map[string]any); ok {
		for _, b := range buffs {
			if b["k"] == "ch" {
				t.Fatalf("duplicate charge badge: %+v", buffs)
			}
		}
	}
	skills := p.pvpPetSkills(nil, u, nil)
	if len(skills) != 2 || skills[0]["charge"] != true || skills[1]["charge"] != nil {
		t.Fatalf("skill charge flags = %+v", skills)
	}

	st := &pvpState{lastSkill: map[int32]int32{1: 7100130}}
	team := pvpTeam{Uin: 1, Name: "x", Pets: []pvpPet{*u}}
	payload := p.pvpTeamPayload(st, team, map[int32]int32{1: 400}, 1, nil)
	pet := payload["pet"].(map[string]any)
	if pet["charge"] != true || pet["chargeSkill"] != "吹炎" {
		t.Fatalf("charge payload = %+v", pet)
	}
}
