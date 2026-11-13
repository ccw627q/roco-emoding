package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 恶龙的奢望(冥古龙 200327):伪等级=真实+39,回合末-10 一直扣,7100370 击杀+20。
// 2026-11-13 bid3071 录包快照 99→89→79→(击杀)89→79 后冻结(阵亡不再刷新)。
func TestPvpEvilDragonLevel(t *testing.T) {
	p := &Pipeline{}
	st := &pvpState{}
	st.me = pvpTeam{Pets: []pvpPet{{PetID: 406, Lv: 60, Buffs: []pvpBuff{{ID: pvpEvilDragonBuffID, Stack: 1}}}}}
	p.pvpTrackEvilDragon(st)
	if got := st.evilLv[406]; got != 99 {
		t.Fatalf("入场伪等级 = %d,  want 99", got)
	}
	// 重复登记不重置(换下再上场保留衰减)。
	p.pvpTrackEvilDragon(st)
	if got := st.evilLv[406]; got != 99 {
		t.Fatalf("重复登记后 = %d, want 99", got)
	}
	for _, want := range []int32{89, 79, 69} {
		pvpEvilDecay(st)
		if got := st.evilLv[406]; got != want {
			t.Fatalf("扣级后 = %d, want %d", got, want)
		}
	}
	st.evilLv[406] += 20 // 7100370 击杀
	for _, want := range []int32{79, 69, 59} {
		pvpEvilDecay(st)
		if got := st.evilLv[406]; got != want {
			t.Fatalf("击杀回补后扣级 = %d, want %d", got, want)
		}
	}
	// 无特性标记的宠不登记。
	st.foe = pvpTeam{Pets: []pvpPet{{PetID: 1, Lv: 60}}}
	p.pvpTrackEvilDragon(st)
	if _, ok := st.evilLv[1]; ok {
		t.Fatal("无 20010823 标记不应登记伪等级")
	}
}

// 伪等级进等级系数;伪等级<80 的防守方受到伤害×1.4。
func TestPvpEvilDragonDamage(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	u := &pvpPet{PetID: 7, Lv: 60, Patk: 300, Hp: 1000}
	def := &pvpPet{PetID: 9, Lv: 60, Pdef: 200, Hp: 1000}
	tgt := p.pvpDmgTarget(def, 1000)

	base, _, _ := p.pvpEstDamage(&pvpState{}, u, 7170290, tgt)
	pseudo, _, _ := p.pvpEstDamage(&pvpState{evilLv: map[int32]int32{7: 99}}, u, 7170290, tgt)
	if pseudo <= base {
		t.Fatalf("伪等级 99 的伤害应高于真实 60: pseudo=%d base=%d", pseudo, base)
	}

	// 防守方伪等级 89(≥80)与 79(<80):后者每段×1.4。
	st89 := &pvpState{evilLv: map[int32]int32{9: 89}}
	st79 := &pvpState{evilLv: map[int32]int32{9: 79}}
	hi, _, _ := p.pvpEstDamage(st89, u, 7170290, tgt)
	lo, _, _ := p.pvpEstDamage(st79, u, 7170290, tgt)
	if lo <= hi {
		t.Fatalf("<80 应受伤+40%%: lo=%d hi=%d", lo, hi)
	}
	if ratio := float64(lo) / float64(hi); ratio < 1.35 || ratio > 1.45 {
		t.Fatalf("受伤倍率 = %.3f, want ≈1.4", ratio)
	}
}