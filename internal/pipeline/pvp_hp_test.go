package pipeline

import (
	"testing"

	"github.com/ccw627q/roco-emoding/internal/gamedata"
)

func TestPvpHpStepSkills(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	// 数据:dame_rule 10 的四个技能。
	cases := []struct {
		id       int32
		hsp, hpw int32
		ht       int32
	}{
		{7021060, 500, -10, 0}, // 彗星:自己每失5%生命 -10 威力
		{7020560, 500, 10, 0},  // 垂死反击:自己每失5% +10 (1.120 加强)
		{7040460, 500, -5, 1},  // 燃尽:敌方每失5% -5
		{7180400, 1000, 15, 0}, // 血契:自己每失10% +15
	}
	for _, c := range cases {
		sb, ok := db.SkillBattleOf(c.id)
		if !ok || sb.HpStepPct != c.hsp || sb.HpStepPower != c.hpw || sb.HpTarget != c.ht {
			t.Fatalf("skill %d HP step = %+v, ok=%v", c.id, sb, ok)
		}
	}

	// 档位边界:每 5% 一档,向下取整。
	for _, c := range []struct {
		cur, max, step, power, want int32
	}{
		{1000, 1000, 500, -10, 0},
		{950, 1000, 500, -10, -10},
		{949, 1000, 500, -10, -10},
		{900, 1000, 500, -10, -20},
		{1, 1000, 500, -10, -190},
		{900, 1000, 1000, 15, 15},
		{950, 1000, 1000, 15, 0},
	} {
		if got := pvpHpStepPower(c.cur, c.max, c.step, c.power); got != c.want {
			t.Errorf("hpStep(cur=%d,max=%d,step=%d,pow=%d)=%d want=%d", c.cur, c.max, c.step, c.power, got, c.want)
		}
	}

	st := &pvpState{hp: map[int32]int32{1: 1000}}
	tgt := &pvpDmgTarget{mdef: 200, pdef: 200, curHp: 1000, maxHp: 1000}
	u := &pvpPet{PetID: 1, Lv: 60, Patk: 300, Matk: 300, Hp: 1000}

	// 彗星:半血时威力从 240 降到 140,伤害应明显降低。
	cometFull, _, _ := p.pvpEstDamage(st, u, 7021060, tgt)
	st.hp[1] = 500
	cometHalf, _, _ := p.pvpEstDamage(st, u, 7021060, tgt)
	if cometHalf >= cometFull {
		t.Fatalf("彗星 should drop with lost HP: full=%d half=%d", cometFull, cometHalf)
	}
	// 垂死反击/血契:自己血越低威力越高。
	st.hp[1] = 1000
	backFull, _, _ := p.pvpEstDamage(st, u, 7020560, tgt)
	st.hp[1] = 500
	backHalf, _, _ := p.pvpEstDamage(st, u, 7020560, tgt)
	if backHalf <= backFull {
		t.Fatalf("垂死反击 should rise with lost HP: full=%d half=%d", backFull, backHalf)
	}
	st.hp[1] = 1000
	bloodFull, _, _ := p.pvpEstDamage(st, u, 7180400, tgt)
	st.hp[1] = 500
	bloodHalf, _, _ := p.pvpEstDamage(st, u, 7180400, tgt)
	if bloodHalf <= bloodFull {
		t.Fatalf("血契 should rise with lost HP: full=%d half=%d", bloodFull, bloodHalf)
	}

	// 燃尽:看敌方已损失生命;敌方半血时威力下降。
	tgtFull := &pvpDmgTarget{mdef: 200, curHp: 1000, maxHp: 1000}
	tgtHalf := &pvpDmgTarget{mdef: 200, curHp: 500, maxHp: 1000}
	burnFull, _, _ := p.pvpEstDamage(st, u, 7040460, tgtFull)
	burnHalf, _, _ := p.pvpEstDamage(st, u, 7040460, tgtHalf)
	if burnHalf >= burnFull {
		t.Fatalf("燃尽 should drop with target lost HP: full=%d half=%d", burnFull, burnHalf)
	}

	// pvpDmgTarget 要带生命上限,燃尽才能按敌方比例算。
	dt := p.pvpDmgTarget(&pvpPet{Hp: 777}, 500)
	if dt.maxHp != 777 || dt.curHp != 500 {
		t.Fatalf("target hp = %d/%d, want 500/777", dt.curHp, dt.maxHp)
	}
}
