package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 过曝:每使用过 1 个其他系别技能,本技能威力永久 +30;按 pet 分侧统计,不串到对手。
func TestPvpOtherElementGrowth(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	sb, ok := db.SkillBattleOf(7060120)
	if !ok || sb.GMode != 7 || sb.GAdd != 30 {
		t.Fatalf("过曝 = %+v, ok=%v", sb, ok)
	}
	u := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Patk: 100, Matk: 300, Spd: 200}
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 100, Mdef: 100, Spd: 100, Hp: 500}, 500)
	plain, _, _ := p.pvpEstDamage(&pvpState{}, u, 7060120, tgt)
	// 水系天洪 2 次 = 2 个其他系技能;过曝自己(光系)1 次不计;另一只宠的水系 10 次也不能串入。
	st := &pvpState{
		casts: map[int32]map[int32]int32{
			1: {7050210: 2, 7060120: 1},
			2: {7050210: 10},
		},
		elemCasts: map[int32]map[int32]int32{
			1: {5: 2, 6: 1},
			2: {5: 10},
		},
	}
	grown, _, _ := p.pvpEstDamage(st, u, 7060120, tgt)
	if grown <= plain || grown < plain*19/10 || grown > plain*21/10 {
		t.Fatalf("过曝 growth: plain=%d grown=%d", plain, grown)
	}

	// 迫近攻击按 pet 分侧统计:二号宠使用 2 次,+90 威力。
	far, _, _ := p.pvpEstDamage(&pvpState{}, &pvpPet{PetID: 2, Base: 3005, Lv: 60, Patk: 300}, 7020400, tgt)
	farGrown, _, _ := p.pvpEstDamage(&pvpState{casts: map[int32]map[int32]int32{2: {7020400: 2}}},
		&pvpPet{PetID: 2, Base: 3005, Lv: 60, Patk: 300}, 7020400, tgt)
	if farGrown < far*19/10 || farGrown > far*21/10 {
		t.Fatalf("迫近攻击 per-pet growth: base=%d grown=%d", far, farGrown)
	}
}
