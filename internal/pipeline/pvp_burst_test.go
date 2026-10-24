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

	// 雷暴(7110240):迸发「获得所有生效过的迸发」,每触发 1 次 +10 威力(能耗+1 不建模);
	// 计数按全队累计,队友触发的也算(A 双联脉冲 7110350 → B 雷暴 +1 次)。
	rb, ok := db.SkillBattleOf(7110240)
	if !ok || rb.BurstCopy != 10 || rb.BurstPower != 0 || !rb.BurstCast {
		t.Fatalf("雷暴 burst = %+v, ok=%v", rb, ok)
	}
	// 双联脉冲自身不加威力(本技能使用次数+1),但同样算一次生效过的迸发。
	dbp, ok := db.SkillBattleOf(7110350)
	if !ok || !dbp.BurstCast || dbp.BurstPower != 0 {
		t.Fatalf("双联脉冲 burst = %+v, ok=%v", dbp, ok)
	}
	// A(10) 已用双联脉冲触发过一次迸发 → 同队 B(11) 的雷暴计数为 1。
	st := &pvpState{
		me:           pvpTeam{Pets: []pvpPet{{PetID: 10}, {PetID: 11}, {PetID: 12}}},
		burstPending: map[int32]bool{11: true},
		burstUses:    map[int32]int32{10: 1},
	}
	if n := p.pvpBurstCount(st, &pvpPet{PetID: 11}); n != 1 {
		t.Fatalf("team burst uses = %d, want 1(队友的迸发计数)", n)
	}
	// 记录也能纳入双联脉冲(无加威力迸发):队友计数随之 +1。
	p.pvpRecordBurst(st, 10, 7110350)
	if st.burstUses[10] != 2 || p.pvpBurstCount(st, &pvpPet{PetID: 11}) != 2 {
		t.Fatalf("双联脉冲 burst uses = %d, team = %d", st.burstUses[10], p.pvpBurstCount(st, &pvpPet{PetID: 11}))
	}
	// 不带迸发的技能不计数。
	p.pvpRecordBurst(st, 12, 7020570)
	if st.burstUses[12] != 0 {
		t.Fatalf("非迸发技能不应计数: %d", st.burstUses[12])
	}
	// 雷暴预估:入场首次行动时按全队已触发的迸发次数加威力。
	ur := &pvpPet{PetID: 11, Lv: 60, Matk: 300}
	tgtR := &pvpDmgTarget{mdef: 200, curHp: 100000}
	noBurst, _, _ := p.pvpEstDamage(&pvpState{
		me: pvpTeam{Pets: []pvpPet{{PetID: 11}}}, burstPending: map[int32]bool{11: true},
	}, ur, 7110240, tgtR)
	withBurst, _, _ := p.pvpEstDamage(&pvpState{
		me:           pvpTeam{Pets: []pvpPet{{PetID: 10}, {PetID: 11}}},
		burstPending: map[int32]bool{11: true},
		burstUses:    map[int32]int32{10: 2},
	}, ur, 7110240, tgtR)
	if withBurst <= noBurst {
		t.Fatalf("雷暴 burst copy should raise damage: noBurst=%d withBurst=%d", noBurst, withBurst)
	}
}
