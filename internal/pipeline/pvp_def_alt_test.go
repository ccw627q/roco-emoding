package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 双防完全未下发时给两档预估:主档维持当前算法(种族+个体10,恶魔狼 193),
// 第二档按种族+个体0 的基础面板(160)。拿到实际双防后回到单档。
func TestPvpDefAltPanel(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	// 恶魔狼 base 3011 物防种族 91:个体10 → 193,个体0 → 160。
	def := &pvpPet{PetID: 9, Base: 3011, Lv: 60, Hp: 1000}
	tgt := p.pvpDmgTarget(def, 1000)
	if tgt.pdef != 193 || tgt.pdefAlt != 160 {
		t.Fatalf("主档/第二档物防 = %d/%d, want 193/160", tgt.pdef, tgt.pdefAlt)
	}
	at := tgt.altTarget()
	if at == nil || at.pdef != 160 {
		t.Fatalf("altTarget = %+v, want pdef 160", at)
	}
	u := &pvpPet{PetID: 7, Lv: 60, Patk: 300, Hp: 1000}
	hi, _, _ := p.pvpEstDamage(&pvpState{}, u, 7170290, tgt)
	lo, _, _ := p.pvpEstDamage(&pvpState{}, u, 7170290, at)
	if lo <= hi {
		t.Fatalf("第二档防御更低,伤害应更高: lo=%d hi=%d", lo, hi)
	}
	// attribute_info 实际面板已下发 → 单档。
	def2 := &pvpPet{PetID: 9, Base: 3011, Lv: 60, PdefAttr: 160, MdefAttr: 140, Hp: 1000}
	if p.pvpDmgTarget(def2, 1000).altTarget() != nil {
		t.Fatal("attribute_info 实际面板已下发不应有第二档")
	}
	// battle_attr 实际双防已下发 → 单档。
	def3 := &pvpPet{PetID: 9, Base: 3011, Lv: 60, Pdef: 210, Mdef: 180, Hp: 1000}
	if p.pvpDmgTarget(def3, 1000).altTarget() != nil {
		t.Fatal("实际双防已下发不应有第二档")
	}
}