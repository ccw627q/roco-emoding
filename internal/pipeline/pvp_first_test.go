package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestPvpFirstStrike(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	state := &pvpState{}

	// 顺风(岚鸟特性):buff 只在先手时计入,慢于对手时即使快照里还残留也不加成。
	wind, ok := db.BuffEffectOf(20210050)
	if !ok || !wind.First || wind.PowPct != 5000 {
		t.Fatalf("顺风 effect = %+v, ok=%v", wind, ok)
	}
	windU := &pvpPet{PetID: 1, Lv: 60, Patk: 300, Spd: 200, Buffs: []pvpBuff{{ID: 20210050, Stack: 1}}}
	fastTgt := &pvpDmgTarget{pdef: 200, spd: 150, curHp: 100000}
	slowTgt := &pvpDmgTarget{pdef: 200, spd: 250, curHp: 100000}
	plainTgt := &pvpDmgTarget{pdef: 200, spd: 250, curHp: 100000}
	plainU := &pvpPet{PetID: 1, Lv: 60, Patk: 300, Spd: 200}
	fast, fastHits, _ := p.pvpEstDamage(state, windU, 7000220, fastTgt)
	slow, slowHits, _ := p.pvpEstDamage(state, windU, 7000220, slowTgt)
	plain, plainHits, _ := p.pvpEstDamage(state, plainU, 7000220, plainTgt)
	if fast <= slow || fastHits != 1 || slowHits != 1 || plainHits != 1 {
		t.Fatalf("顺风 damage fast=%d slow=%d hits=%d/%d/%d", fast, slow, fastHits, slowHits, plainHits)
	}
	if slow != plain {
		t.Fatalf("顺风 should not apply when slower: slow=%d plain=%d", slow, plain)
	}
	if fast != plain*3/2 {
		t.Fatalf("顺风 +50%% mismatch: fast=%d plain=%d", fast, plain)
	}

	// 静态特性:岚鸟家族(base 3285=岚鸟·春天的样子,玩家昵称可能显示为「圣羽翼王」)
	// 固有顺风,即使服务器快照还没下发 buff,先手时也要计入;
	// 已观测到同效果(含 28910057 同名版本)时不重复叠加。
	pc, ok := db.PetCombatOf(3285)
	if !ok || len(pc.FeatureFirst) != 1 || pc.FeatureFirst[0] != 20210050 {
		t.Fatalf("岚鸟 feature first = %+v, ok=%v", pc.FeatureFirst, ok)
	}
	// 真正的圣羽翼王(base 3397)特性是 200211,不属于岚鸟家族,不能静态带顺风。
	if sky, ok := db.PetCombatOf(3397); !ok || len(sky.FeatureFirst) != 0 {
		t.Fatalf("圣羽翼王 should not have first trait: %+v, ok=%v", sky.FeatureFirst, ok)
	}
	traitU := &pvpPet{PetID: 9, Base: 3285, Lv: 60, Patk: 300, Spd: 220}
	traitFast, _, _ := p.pvpEstDamage(state, traitU, 7000220, &pvpDmgTarget{pdef: 200, spd: 159, curHp: 100000})
	traitSlow, _, _ := p.pvpEstDamage(state, traitU, 7000220, &pvpDmgTarget{pdef: 200, spd: 304, curHp: 100000})
	if traitFast != plain*3/2 || traitSlow != plain {
		t.Fatalf("static 顺风 fast=%d slow=%d plain=%d", traitFast, traitSlow, plain)
	}
	traitU.Buffs = []pvpBuff{{ID: 28910057, Stack: 1}} // 同名不同版本,应去重
	dup, _, _ := p.pvpEstDamage(state, traitU, 7000220, &pvpDmgTarget{pdef: 200, spd: 159, curHp: 100000})
	if dup != traitFast {
		t.Fatalf("static 顺风 double counted: dup=%d traitFast=%d", dup, traitFast)
	}

	// 扇风的「若先于敌方攻击,本次技能威力+50%」:技能本身带先手加成,不需要 buff。
	fanFast, _, _ := p.pvpEstDamage(state, plainU, 7150060, fastTgt)
	fanSlow, _, _ := p.pvpEstDamage(state, plainU, 7150060, slowTgt)
	if fanFast <= fanSlow {
		t.Fatalf("扇风 first bonus missing: fast=%d slow=%d", fanFast, fanSlow)
	}

	// 疾风刺:先手时 1 连击改为 3 连击。
	_, jfFastHits, _ := p.pvpEstDamage(state, plainU, 7150090, fastTgt)
	_, jfSlowHits, _ := p.pvpEstDamage(state, plainU, 7150090, slowTgt)
	if jfFastHits != 3 || jfSlowHits != 1 {
		t.Fatalf("疾风刺 hits fast=%d slow=%d, want 3/1", jfFastHits, jfSlowHits)
	}

	// 固定加威力按层数:羽化加速 buff 每层 +10,两层 +20。
	fixed := p.pvpBuffStages([]pvpBuff{{ID: 20230440, Stack: 2}}, true)
	if fixed.powAdd != 20 {
		t.Fatalf("fixed power stacks = %d, want 20", fixed.powAdd)
	}

	// 先手判定:优先级 >5 先制、<5 后制;同优先级严格比速度。
	cases := []struct {
		atk, def, pr int32
		want         bool
	}{
		{100, 200, 6, true},
		{100, 200, 4, false},
		{200, 150, 5, true},
		{150, 200, 5, false},
		{0, 200, 5, true},
		{200, 0, 5, true},
	}
	for _, c := range cases {
		if got := pvpActsFirst(c.atk, c.def, c.pr); got != c.want {
			t.Errorf("pvpActsFirst(%d,%d,%d) = %v, want %v", c.atk, c.def, c.pr, got, c.want)
		}
	}

	// 双系克制:一增一减取 1,双克制 3,双抵抗 1/4。
	if got := db.RestrainMulti(4, []int32{3, 13}); got != 3 {
		t.Errorf("火打草/虫 = %v, want 3", got)
	}
	if got := db.RestrainMulti(4, []int32{3, 5}); got != 1 {
		t.Errorf("火打草/水 = %v, want 1", got)
	}
	if got := db.RestrainMulti(4, []int32{5, 5}); got != 0.25 {
		t.Errorf("火打水/水 = %v, want 0.25", got)
	}
	if got := db.RestrainMulti(4, []int32{3}); got != 2 {
		t.Errorf("火打草 = %v, want 2", got)
	}
}
