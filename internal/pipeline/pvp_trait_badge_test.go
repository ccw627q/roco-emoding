package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 悼亡等特性 buff 的 buff_id 也可能被敌方效果引用,数据表里未必标 t;
// 自身 pet_feature 与 buff 同名时必须按特性展示,不能拆成力增/魔增。
func TestPvpTraitByFeatureName(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	pc, ok := db.PetCombatOf(5016) // 恶魔狼王,特性 悼亡
	if !ok || pc.FeatureName != "悼亡" {
		t.Fatalf("5016 feature name = %q, ok=%v", pc.FeatureName, ok)
	}
	u := &pvpPet{PetID: 1, Base: 5016, Name: "恶魔狼", Lv: 60, Hp: 417,
		Buffs: []pvpBuff{{ID: 20011542, Stack: 21}}}
	brief := p.pvpPetBrief(u, map[int32]int32{1: 323})
	buffs, _ := brief["buffs"].([]map[string]any)
	if len(buffs) != 1 || buffs[0]["k"] != "t" || buffs[0]["n"] != "悼亡" || buffs[0]["s"] != int32(21) {
		t.Fatalf("悼亡 trait badges = %+v", buffs)
	}
	for _, b := range buffs {
		if b["k"] == "p+" || b["k"] == "m+" {
			t.Fatalf("悼亡 should not be decomposed into 力增/魔增: %+v", buffs)
		}
	}

	// 敌方冰钻标记(20340060)不能被当成布鲁斯的自身特性。
	marker := &pvpPet{PetID: 2, Base: 3433, Name: "海枝枝", Lv: 60,
		Buffs: []pvpBuff{{ID: 20340060, Stack: 13}}}
	mb := p.pvpPetBrief(marker, map[int32]int32{2: 100})
	if mb["buffs"] != nil {
		for _, b := range mb["buffs"].([]map[string]any) {
			if b["k"] == "t" {
				t.Fatalf("enemy 冰钻 marker must not be a trait: %+v", mb["buffs"])
			}
		}
	}
}

// 服务器会把对面特性标记挂到本侧精灵身上:闪电鳗鱼(生物电)不能显示
// 沉铁兽的「变形活画」,但本侧自己的特性仍要保留。
func TestPvpForeignTraitNotShown(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	u := &pvpPet{PetID: 405, Base: 3267, Name: "闪电鳗鱼", Lv: 60, Hp: 355,
		Buffs: []pvpBuff{{ID: 20930030, Stack: 1}, {ID: 20630080, Stack: 1}}}
	brief := p.pvpPetBrief(u, map[int32]int32{405: 335})
	buffs, _ := brief["buffs"].([]map[string]any)
	if len(buffs) != 1 || buffs[0]["k"] != "t" || buffs[0]["n"] != "生物电" {
		t.Fatalf("foreign trait should be hidden, got %+v", buffs)
	}
}
