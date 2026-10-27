package pipeline

import (
	"math"
	"testing"
)

// 星陨印记:非幻系攻击引爆全部层数,额外结算一次幻系伤害(n²+24n-24),
// 并计入总伤害与斩杀;幻系技能不引爆。
// 多维击打:幻系不引爆星陨印记,但敌方每层印记使本次连击 +1(实测 16 层 → 17 段)。
func TestPvpMultiStarHits(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}
	attacker := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Patk: 300, Matk: 300, Spd: 100}
	target := &pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500,
		Buffs: []pvpBuff{{ID: 20940010, Stack: 16}}}
	tgt := p.pvpDmgTarget(target, 500)
	c, ok := p.pvpCalcDamage(&pvpState{}, attacker, 7190260, tgt, 0)
	if !ok {
		t.Fatal("calc failed")
	}
	if c.starHits != 16 || c.hits != 17 {
		t.Fatalf("star hits = %d total hits = %d, want 16/17", c.starHits, c.hits)
	}
	if c.star != 0 {
		t.Fatalf("幻系不应引爆星陨: star=%v", c.star)
	}
	total, hits, _ := p.pvpEstDamage(&pvpState{}, attacker, 7190260, tgt)
	if hits != 17 || total != int32(math.Floor(c.per*17)) {
		t.Fatalf("total=%d hits=%d per=%v", total, hits, c.per)
	}

	// 没有印记时仍是 1 段。
	noMark := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, 500)
	c0, _ := p.pvpCalcDamage(&pvpState{}, attacker, 7190260, noMark, 0)
	if c0.starHits != 0 || c0.hits != 1 {
		t.Fatalf("no-mark hits = %d/%d", c0.starHits, c0.hits)
	}

	// payload 带 starHits,总段数同步。
	attacker.Skills = []int32{7190260}
	payload := p.pvpTeamPayload(&pvpState{}, pvpTeam{Uin: 1, Pets: []pvpPet{*attacker}},
		map[int32]int32{1: 500}, 1, tgt)
	skills := payload["pet"].(map[string]any)["skills"].([]map[string]any)
	if s := skills[0]; s["starHits"] != int32(16) || s["hits"] != int32(17) {
		t.Fatalf("star hits payload = %+v", s)
	}
}

// 超级糖果:隐藏 buff 20640890 给 7160140 固定 +60 威力(实测满血 252 伤害对得上)。
func TestPvpSuperCandyOrder64Power(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}
	attacker := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Patk: 300, Matk: 300, Spd: 100}
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, 500)
	base, ok := p.pvpCalcDamage(&pvpState{}, attacker, 7160140, tgt, 0)
	if !ok {
		t.Fatal("calc failed")
	}
	if base.disp != 50 { // 100 威力 × 萌→火 0.5
		t.Fatalf("base disp = %v, want 50", base.disp)
	}
	buffed := *attacker
	buffed.Buffs = []pvpBuff{{ID: 20640890, Stack: 1}}
	c, _ := p.pvpCalcDamage(&pvpState{}, &buffed, 7160140, tgt, 0)
	if c.disp != 80 { // (100+60) × 0.5
		t.Fatalf("candy disp = %v, want 80", c.disp)
	}
	if c.per <= base.per {
		t.Fatalf("candy damage not raised: %v -> %v", base.per, c.per)
	}
}

// 预警:拿到精确速度后,预警 buff 出现就 +50;速度未知(Spd=0)时不凭空加。
func TestPvpWarningTraitUsesServerSpeed(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}
	u := &pvpPet{Spd: 244, Buffs: []pvpBuff{{ID: 20011529, Stack: 1}}}
	if got := p.pvpEffectiveSpeed(u); got != 294 {
		t.Fatalf("warning speed = %d, want 294", got)
	}
	// 其他速度百分比仍正常生效。
	u.Buffs = append(u.Buffs, pvpBuff{ID: 20010430, Stack: 1})
	if got := p.pvpEffectiveSpeed(u); got != 353 { // (244+50) × 1.2
		t.Fatalf("warning + speed buff = %d, want 353", got)
	}
	// 没有精确速度时返回 0,前端显示范围,不硬加 +50。
	unknown := &pvpPet{Spd: 0, SpdMin: 183, SpdMax: 267, Buffs: []pvpBuff{{ID: 20011529, Stack: 1}}}
	if got := p.pvpEffectiveSpeed(unknown); got != 0 {
		t.Fatalf("unknown speed = %d, want 0", got)
	}
}

func TestPvpCakeTraitAddsStarByFreeze(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}
	freeze := []pvpBuff{{ID: 20580010, Stack: 6}}

	// 月牙雪糕:攻击前按目标冻结层数补等量星陨印记,非幻系攻击同回合引爆。
	cake := &pvpPet{PetID: 1, Base: 3457, Lv: 60, Patk: 300, Matk: 300, Spd: 100}
	target := &pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500, Buffs: freeze}
	tgt := p.pvpDmgTarget(target, 500)
	if tgt.freeze != 6 {
		t.Fatalf("target freeze = %d", tgt.freeze)
	}
	c, ok := p.pvpCalcDamage(&pvpState{}, cake, 7070010, tgt, 0)
	if !ok {
		t.Fatal("calc failed")
	}
	if c.starCake != 6 || c.starStacks != 6 {
		t.Fatalf("cake star = cake:%d stacks:%d, want 6/6", c.starCake, c.starStacks)
	}
	if c.starPower != 6*6+24*6-24 {
		t.Fatalf("cake star power = %d", c.starPower)
	}
	if c.star <= 0 || c.star != pvpStarDamageFor(c, 6) {
		t.Fatalf("cake star damage = %v, want %v", c.star, pvpStarDamageFor(c, 6))
	}

	// 已有印记与雪糕补层叠加,一起引爆。
	target2 := &pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500,
		Buffs: append([]pvpBuff{{ID: 20940010, Stack: 2}}, freeze...)}
	tgt2 := p.pvpDmgTarget(target2, 500)
	c2, _ := p.pvpCalcDamage(&pvpState{}, cake, 7070010, tgt2, 0)
	if c2.starCake != 6 || c2.starStacks != 8 || c2.starPower != 8*8+24*8-24 {
		t.Fatalf("stacked star = cake:%d stacks:%d power:%d", c2.starCake, c2.starStacks, c2.starPower)
	}
	if c2.star != pvpStarDamageFor(c2, 8) {
		t.Fatalf("stacked star damage = %v", c2.star)
	}

	// 无特性不补层;特性 buff 20231130 单独下发时也应生效。
	plain := &pvpPet{PetID: 2, Base: 3005, Lv: 60, Patk: 300, Matk: 300, Spd: 100}
	if c3, _ := p.pvpCalcDamage(&pvpState{}, plain, 7070010, tgt, 0); c3.starStacks != 0 || c3.star != 0 {
		t.Fatalf("non-trait star = %+v", c3)
	}
	byBuff := *plain
	byBuff.Buffs = []pvpBuff{{ID: 20231130, Stack: 1}}
	if c4, _ := p.pvpCalcDamage(&pvpState{}, &byBuff, 7070010, tgt, 0); c4.starCake != 6 || c4.starStacks != 6 {
		t.Fatalf("trait buff star = cake:%d stacks:%d", c4.starCake, c4.starStacks)
	}

	// 幻系攻击只叠印记不引爆,本次不追加星陨伤害。
	if c5, _ := p.pvpCalcDamage(&pvpState{}, cake, 7190210, tgt, 0); c5.star != 0 || c5.starCake != 0 || c5.starStacks != 0 {
		t.Fatalf("illusion cake star = %+v", c5)
	}

	// 无冻结不触发;payload 中雪糕补层计入 starStacks,并正常给出斩杀线。
	noFreeze := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, 500)
	if c6, _ := p.pvpCalcDamage(&pvpState{}, cake, 7070010, noFreeze, 0); c6.starCake != 0 || c6.starStacks != 0 {
		t.Fatalf("no-freeze cake star = %+v", c6)
	}
	cake.Skills = []int32{7070010}
	payload := p.pvpTeamPayload(&pvpState{}, pvpTeam{Uin: 1, Pets: []pvpPet{*cake}},
		map[int32]int32{1: 500}, 1, tgt)
	skills := payload["pet"].(map[string]any)["skills"].([]map[string]any)
	if s := skills[0]; s["starStacks"] != int32(6) || s["starCake"] != int32(6) || s["starNeed"] == nil {
		t.Fatalf("cake payload = %+v", s)
	}
}

func TestPvpStarDetonation(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}

	if got := pvpStarStacks([]pvpBuff{{ID: 20940010, Stack: 3}, {ID: 20940011, Stack: 2}}); got != 5 {
		t.Fatalf("star stacks = %d, want 5", got)
	}
	if got := pvpStarStacks(nil); got != 0 {
		t.Fatalf("empty star stacks = %d", got)
	}
	// 印记本身仍以「星陨印记 ×N」状态徽章展示(前端据此提示引爆说明)。
	brief := p.pvpPetBrief(&pvpPet{PetID: 9, Base: 3003, Hp: 500,
		Buffs: []pvpBuff{{ID: 20940010, Stack: 5}}}, map[int32]int32{9: 500})
	buffs, _ := brief["buffs"].([]map[string]any)
	foundMark := false
	for _, b := range buffs {
		if b["n"] == "星陨印记" && b["k"] == "mk" && b["s"] == int32(5) {
			foundMark = true
		}
	}
	if !foundMark {
		t.Fatalf("star mark badge missing: %+v", buffs)
	}

	attacker := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Patk: 300, Matk: 300, Spd: 100}
	target := &pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500,
		Buffs: []pvpBuff{{ID: 20940010, Stack: 5}}}
	withStar := p.pvpDmgTarget(target, 500)
	noStar := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, 500)

	// 机械系(非幻)技能:总伤害 = 技能伤害 + 星陨伤害,星陨只结算一次。
	baseDmg, _, _ := p.pvpEstDamage(&pvpState{}, attacker, 7070010, noStar)
	total, hits, _ := p.pvpEstDamage(&pvpState{}, attacker, 7070010, withStar)
	if hits != 1 || total <= baseDmg {
		t.Fatalf("star total=%d base=%d hits=%d", total, baseDmg, hits)
	}
	n := int32(5)
	starPower := n*n + 24*n - 24
	starRestr := p.db.RestrainMulti(20, withStar.types)
	lf := (60*45/100.0 + 10) / 41
	starDisp := math.Round(float64(starPower) * starRestr)
	expStar := int32(math.Floor(math.Round(300*starDisp*lf) / 120))
	if got := total - baseDmg; got != expStar {
		t.Fatalf("star damage = %d, want %d (power=%d disp=%v)", got, expStar, starPower, starDisp)
	}

	// 幻系技能不引爆。
	illBase, _, _ := p.pvpEstDamage(&pvpState{}, attacker, 7190210, noStar)
	illTotal, _, _ := p.pvpEstDamage(&pvpState{}, attacker, 7190210, withStar)
	if illTotal != illBase {
		t.Fatalf("illusion skill detonated star: %d -> %d", illBase, illTotal)
	}

	// 星陨补足最后一段伤害时也应判斩杀。
	killHp := baseDmg + expStar - 1
	if killHp <= baseDmg {
		t.Fatalf("test hp invalid: base=%d killHp=%d", baseDmg, killHp)
	}
	tgtKill := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500,
		Buffs: []pvpBuff{{ID: 20940010, Stack: 5}}}, killHp)
	if _, _, kill := p.pvpEstDamage(&pvpState{}, attacker, 7070010, tgtKill); !kill {
		t.Fatalf("star detonation should kill at hp=%d (base=%d total=%d)", killHp, baseDmg, total)
	}
	tgtNoKill := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, killHp)
	if _, _, kill := p.pvpEstDamage(&pvpState{}, attacker, 7070010, tgtNoKill); kill {
		t.Fatalf("skill alone should not kill at hp=%d (base=%d)", killHp, baseDmg)
	}

	// 反算斩杀所需层数:killHp 比 5 层少 1,因此需要 5 层。
	cKill, _ := p.pvpCalcDamage(&pvpState{}, attacker, 7070010, tgtKill, 0)
	if need, ok := pvpMinStarForKill(cKill, tgtKill); !ok || need != 5 {
		t.Fatalf("star need = %d ok=%v, want 5", need, ok)
	}
	cNoStar, _ := p.pvpCalcDamage(&pvpState{}, attacker, 7070010, tgtNoKill, 0)
	if need, ok := pvpMinStarForKill(cNoStar, tgtNoKill); !ok || need != 5 {
		t.Fatalf("star need without current marks = %d ok=%v, want 5", need, ok)
	}
	tgtHigh := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, 1000000)
	if need, ok := pvpMinStarForKill(cKill, tgtHigh); ok || need != 99 {
		t.Fatalf("impossible star kill = %d ok=%v", need, ok)
	}
	tgtSkillKill := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, baseDmg-1)
	if need, ok := pvpMinStarForKill(cKill, tgtSkillKill); !ok || need != 0 {
		t.Fatalf("skill-only kill need = %d ok=%v", need, ok)
	}

	// payload 输出技能/引爆拆分与斩杀线,图标数字仍为总伤害。
	attacker.Skills = []int32{7070010, 7190210}
	team := pvpTeam{Uin: 1, Pets: []pvpPet{*attacker}}
	payload := p.pvpTeamPayload(&pvpState{}, team, map[int32]int32{1: killHp}, 1, tgtKill)
	skills := payload["pet"].(map[string]any)["skills"].([]map[string]any)
	found := false
	for _, s := range skills {
		if s["id"] == int32(7070010) {
			found = true
			if s["star"] == nil || s["starStacks"] != int32(5) || s["starPower"] != starPower {
				t.Fatalf("star payload = %+v", s)
			}
			if s["starNeed"] != int32(5) || s["starNeedOK"] != true {
				t.Fatalf("star need payload = %+v", s)
			}
			if s["dmg"].(int32) != s["skillDmg"].(int32)+s["star"].(int32) {
				t.Fatalf("star total mismatch: %+v", s)
			}
		}
	}
	if !found {
		t.Fatal("skill 7070010 missing from payload")
	}
}
