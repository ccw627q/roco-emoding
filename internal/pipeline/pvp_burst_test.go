package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestPvpBurst(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	// 技能自带迸发(order93):电弧 +40、天旋地转 +30、引雷 +20。
	for id, want := range map[int32]int32{7110180: 40, 7020980: 30, 7110210: 20} {
		sb, ok := db.SkillBattleOf(id)
		if !ok || sb.BurstPower != want {
			t.Fatalf("skill %d burst = %+v, ok=%v, want %d", id, sb, ok, want)
		}
	}
	// 被动授予的迸发在 buff 表里(p3=0 不限技能):电流刺激 +40。
	if eff, ok := db.BuffEffectOf(20930110); !ok || eff.BurstPower != 40 {
		t.Fatalf("电流刺激 burst = %+v, ok=%v", eff, ok)
	}

	u := &pvpPet{PetID: 1, Lv: 60, Patk: 300}
	tgt := &pvpDmgTarget{pdef: 200, curHp: 100000}
	stateNo := &pvpState{}
	stateBurst := &pvpState{burstPending: map[int32]bool{1: true}}
	base, _, _ := p.pvpEstDamage(stateNo, u, 7110180, tgt)
	burst, _, _ := p.pvpEstDamage(stateBurst, u, 7110180, tgt)
	if burst != base*3/2 {
		t.Fatalf("电弧 burst should be 80->120 power: base=%d burst=%d", base, burst)
	}

	// 带电流刺激:再叠一层被动迸发 +40。
	passive := *u
	passive.Buffs = []pvpBuff{{ID: 20930110, Stack: 1}}
	passiveBurst, _, _ := p.pvpEstDamage(stateBurst, &passive, 7110180, tgt)
	if passiveBurst <= burst || passiveBurst != base*2 {
		t.Fatalf("电流刺激 burst stack: base=%d burst=%d passive=%d", base, burst, passiveBurst)
	}
	// 非首次行动:两层迸发都不生效。
	passiveNo, _, _ := p.pvpEstDamage(stateNo, &passive, 7110180, tgt)
	if passiveNo != base {
		t.Fatalf("burst should not apply after first action: base=%d got=%d", base, passiveNo)
	}
}
