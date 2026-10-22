package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 涌泉:本技能实际能耗每 -1,威力 +10;能量刃:每应对成功 1 次,威力永久 +90。
func TestPvpCostAndResponseGrowth(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	if sb, ok := db.SkillBattleOf(7050390); !ok || sb.PerCostPower != 10 || sb.EnergyCost != 6 {
		t.Fatalf("涌泉 = %+v, ok=%v", sb, ok)
	}
	if sb, ok := db.SkillBattleOf(7020570); !ok || sb.GMode != 8 || sb.GAdd != 90 {
		t.Fatalf("能量刃 = %+v, ok=%v", sb, ok)
	}
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 100, Mdef: 100, Spd: 100, Hp: 500}, 500)

	water := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Matk: 300}
	baseCost := p.pvpPetCostClone(water, map[int32]int32{7050390: 6})
	lowCost := p.pvpPetCostClone(water, map[int32]int32{7050390: 4})
	normal, _, _ := p.pvpEstDamage(&pvpState{}, baseCost, 7050390, tgt)
	boosted, _, _ := p.pvpEstDamage(&pvpState{}, lowCost, 7050390, tgt)
	if boosted <= normal || boosted < normal*12/10 || boosted > normal*13/10 {
		t.Fatalf("涌泉 cost growth: normal=%d boosted=%d", normal, boosted)
	}

	blade := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Patk: 300}
	plain, _, _ := p.pvpEstDamage(&pvpState{}, blade, 7020570, tgt)
	withResp := *blade
	withResp.SkillResponses = map[int32]int32{7020570: 2}
	grown, _, _ := p.pvpEstDamage(&pvpState{}, &withResp, 7020570, tgt)
	if grown < plain*31/10 || grown > plain*34/10 {
		t.Fatalf("能量刃 response growth: plain=%d grown=%d", plain, grown)
	}

	// 服务器快照的 cast_cnt 增加且 restraint_type=1 时累计一次应对成功。
	dst := pvpTeam{Pets: []pvpPet{{PetID: 1, SkillCastCnt: map[int32]int32{7020570: 0}, SkillRestraint: map[int32]int32{7020570: 0}}}}
	mergePvpTeam(&dst, pvpTeam{Pets: []pvpPet{{PetID: 1,
		SkillCastCnt: map[int32]int32{7020570: 1}, SkillRestraint: map[int32]int32{7020570: 1}}}})
	if got := dst.Pets[0].SkillResponses[7020570]; got != 1 {
		t.Fatalf("success response count = %d, want 1", got)
	}
	mergePvpTeam(&dst, pvpTeam{Pets: []pvpPet{{PetID: 1,
		SkillCastCnt: map[int32]int32{7020570: 2}, SkillRestraint: map[int32]int32{7020570: 0}}}})
	if got := dst.Pets[0].SkillResponses[7020570]; got != 1 {
		t.Fatalf("failed response count = %d, want 1", got)
	}
	mergePvpTeam(&dst, pvpTeam{Pets: []pvpPet{{PetID: 1,
		SkillCastCnt: map[int32]int32{7020570: 3}, SkillRestraint: map[int32]int32{7020570: 1}}}})
	if got := dst.Pets[0].SkillResponses[7020570]; got != 2 {
		t.Fatalf("second success count = %d, want 2", got)
	}
}

func (p *Pipeline) pvpPetCostClone(u *pvpPet, cost map[int32]int32) *pvpPet {
	cp := *u
	cp.SkillCost = cost
	return &cp
}
