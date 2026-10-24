package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 自己生命大于 80% 时本次威力+N:筛管奔流 7030480(+75)、撒花 7030580/7030581(+50)。
func TestPvpHpAbovePower(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	sb, ok := db.SkillBattleOf(7030480)
	if !ok || sb.HpAbovePct != 80 || sb.HpAbovePower != 75 || sb.Power != 80 {
		t.Fatalf("筛管奔流 = %+v, ok=%v", sb, ok)
	}
	sc, ok := db.SkillBattleOf(7030580)
	if !ok || sc.HpAbovePct != 80 || sc.HpAbovePower != 50 {
		t.Fatalf("撒花 = %+v, ok=%v", sc, ok)
	}

	// 严格大于 80%:801 满足、800 不满足;血量未同步时按满血兜底。
	if !pvpHpAbove(&pvpState{hp: map[int32]int32{7: 801}}, 7, 1000, 80) {
		t.Fatal("801/1000 应满足 >80%")
	}
	if pvpHpAbove(&pvpState{hp: map[int32]int32{7: 800}}, 7, 1000, 80) {
		t.Fatal("800/1000 是 80%,不应满足")
	}
	if !pvpHpAbove(&pvpState{}, 7, 1000, 80) {
		t.Fatal("血量未知时按满血兜底,应满足")
	}

	// 伤害:801 血时按 80+75=155,800 血时按 80。
	u := &pvpPet{PetID: 7, Lv: 60, Patk: 300, Hp: 1000}
	tgt := &pvpDmgTarget{pdef: 200, curHp: 100000}
	high, _, _ := p.pvpEstDamage(&pvpState{hp: map[int32]int32{7: 801}}, u, 7030480, tgt)
	low, _, _ := p.pvpEstDamage(&pvpState{hp: map[int32]int32{7: 800}}, u, 7030480, tgt)
	if high <= low {
		t.Fatalf("血量>80%%应提高筛管奔流伤害: high=%d low=%d", high, low)
	}
	if unknown, _, _ := p.pvpEstDamage(&pvpState{}, u, 7030480, tgt); unknown != high {
		t.Fatalf("血量未知按满血兜底: unknown=%d high=%d", unknown, high)
	}

	// 撒花是魔攻,同一套阈值 +50。
	um := &pvpPet{PetID: 8, Lv: 60, Matk: 300, Hp: 1000}
	tgtM := &pvpDmgTarget{mdef: 200, curHp: 100000}
	hiM, _, _ := p.pvpEstDamage(&pvpState{hp: map[int32]int32{8: 900}}, um, 7030580, tgtM)
	loM, _, _ := p.pvpEstDamage(&pvpState{hp: map[int32]int32{8: 800}}, um, 7030580, tgtM)
	if hiM <= loM {
		t.Fatalf("血量>80%%应提高撒花伤害: hi=%d lo=%d", hiM, loM)
	}
}
