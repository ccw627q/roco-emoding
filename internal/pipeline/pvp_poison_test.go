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
	if poison["dmg"] != int32(25) || poison["resist"] != true {
		t.Fatalf("poison with resistance = %+v", poison)
	}

	// 毒系精灵(Base 3017,草/毒)免疫。
	immunePet := &pvpPet{PetID: 2, Base: 3017, Hp: 345,
		Buffs: []pvpBuff{{ID: 20070010, Stack: 5}}}
	poison = p.pvpPetBrief(immunePet, map[int32]int32{2: 345})["poison"].(map[string]any)
	if poison["immune"] != true || poison["dmg"] != int32(0) {
		t.Fatalf("poison immune payload = %+v", poison)
	}
}
