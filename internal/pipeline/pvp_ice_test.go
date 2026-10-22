package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestPvpIceDrillTrait(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	// 自身特性 buff 20630190 应显示为特性“冰钻”;敌方层数标记 20340060 不应显示为特性。
	self, ok := db.BuffEffectOf(20630190)
	if !ok || !self.Trait || self.Name != "冰钻" {
		t.Fatalf("20630190 = %+v, ok=%v", self, ok)
	}
	marker, ok := db.BuffEffectOf(20340060)
	if !ok || marker.Trait {
		t.Fatalf("20340060 should be a non-trait marker: %+v, ok=%v", marker, ok)
	}
	selfBadges, _ := p.pvpPetBrief(&pvpPet{Buffs: []pvpBuff{{ID: 20630190, Stack: 1}}}, nil)["buffs"].([]map[string]any)
	if len(selfBadges) != 1 || selfBadges[0]["k"] != "t" || selfBadges[0]["n"] != "冰钻" {
		t.Fatalf("self trait badges = %#v", selfBadges)
	}
	if badges := p.pvpPetBrief(&pvpPet{Buffs: []pvpBuff{{ID: 20340060, Stack: 13}}}, nil)["buffs"]; badges != nil {
		t.Fatalf("enemy marker should not render a badge: %#v", badges)
	}

	// 冰钻特性按敌方标记层数给自身攻击加威力:13 层 = +130%。
	u := &pvpPet{PetID: 1, Lv: 60, Patk: 300, Buffs: []pvpBuff{{ID: 20630190, Stack: 1}}}
	no := &pvpDmgTarget{pdef: 200, curHp: 100000}
	with := &pvpDmgTarget{pdef: 200, iceDrill: 13, curHp: 100000}
	dNo, _, _ := p.pvpEstDamage(&pvpState{}, u, 7000220, no)
	dWith, _, _ := p.pvpEstDamage(&pvpState{}, u, 7000220, with)
	if dNo <= 0 || dWith < dNo*2 {
		t.Fatalf("冰钻 trait power = %d vs %d (want >2x)", dWith, dNo)
	}

	// pvpDmgTarget 从敌方身上的 20340060 读取层数。
	tgt := p.pvpDmgTarget(&pvpPet{Buffs: []pvpBuff{{ID: 20340060, Stack: 13}}, Pdef: 200}, 1000)
	if tgt.iceDrill != 13 {
		t.Fatalf("iceDrill stacks = %d, want 13", tgt.iceDrill)
	}
}
