package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestPvpEntryGrowth(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	sb, ok := db.SkillBattleOf(7110230) // 落雷:每次入场威力永久+40
	if !ok || sb.GMode != 1 || sb.GAdd != 40 {
		t.Fatalf("落雷 growth = %+v, ok=%v", sb, ok)
	}
	u := &pvpPet{PetID: 2, Lv: 60, Matk: 300}
	tgt := &pvpDmgTarget{mdef: 200, curHp: 100000}
	one := &pvpState{entries: map[int32]int32{2: 1}}
	five := &pvpState{entries: map[int32]int32{2: 5}}
	dOne, _, _ := p.pvpEstDamage(one, u, 7110230, tgt)
	dFive, _, _ := p.pvpEstDamage(five, u, 7110230, tgt)
	if dFive <= dOne*4 {
		t.Fatalf("落雷 entry growth: one=%d five=%d", dOne, dFive)
	}
}

func TestPvpMixedBlood(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	sb, ok := db.SkillBattleOf(7060270) // 色散:对混血精灵伤害+50%
	if !ok || sb.MixedPct != 50 {
		t.Fatalf("色散 = %+v, ok=%v", sb, ok)
	}
	// base 3285 是翼系岚鸟,blood_id=3 是火系血脉(非本系)→ 混血。
	if !p.pvpIsMixedBlood(&pvpPet{Base: 3285, Blood: 3}) {
		t.Fatal("火血脉岚鸟应判定为混血")
	}
	if p.pvpIsMixedBlood(&pvpPet{Base: 3285}) {
		t.Fatal("无血脉岚鸟不应判定为混血")
	}
	atk := &pvpPet{PetID: 1, Lv: 60, Matk: 300}
	normal := p.pvpDmgTarget(&pvpPet{Base: 3285}, 100000)
	mixed := p.pvpDmgTarget(&pvpPet{Base: 3285, Blood: 3}, 100000)
	dNo, _, _ := p.pvpEstDamage(&pvpState{}, atk, 7060270, normal)
	dMixed, _, _ := p.pvpEstDamage(&pvpState{}, atk, 7060270, mixed)
	if dMixed <= dNo || dMixed < dNo*3/2-2 || dMixed > dNo*3/2+2 {
		t.Fatalf("色散 mixed damage: normal=%d mixed=%d", dNo, dMixed)
	}
}
