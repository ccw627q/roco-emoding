package pipeline

import "testing"

// 条件特性:狂欢开始(受克制伤害+25%)、和弦共振(不同印记→魔攻)、宇宙之眼(敌方星陨→物防)。
func TestPvpConditionalTraits(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}

	// 狂欢开始:火系打机械系 2× 时受到伤害 +25%;非克制技能不受影响。
	carnival := &pvpPet{Base: 3733, Hp: 500, Pdef: 100, Mdef: 100, Spd: 100}
	tgtC := p.pvpDmgTarget(carnival, 500)
	if !tgtC.carnival {
		t.Fatal("狂欢开始 not detected from pet feature")
	}
	att := &pvpPet{PetID: 2, Base: 3005, Lv: 60, Patk: 300, Matk: 300}
	ctrl := *tgtC
	ctrl.carnival = false
	dmgOn, _, _ := p.pvpEstDamage(&pvpState{}, att, 7000376, tgtC) // 火系魔攻,对机械 2×
	dmgOff, _, _ := p.pvpEstDamage(&pvpState{}, att, 7000376, &ctrl)
	if dmgOn <= dmgOff || dmgOn < dmgOff*122/100 || dmgOn > dmgOff*128/100 {
		t.Fatalf("狂欢开始克制伤害: with=%d without=%d", dmgOn, dmgOff)
	}
	neutralOn, _, _ := p.pvpEstDamage(&pvpState{}, att, 7070010, tgtC)
	neutralOff, _, _ := p.pvpEstDamage(&pvpState{}, att, 7070010, &ctrl)
	if neutralOn != neutralOff {
		t.Fatalf("狂欢开始不应影响非克制伤害: %d/%d", neutralOn, neutralOff)
	}

	// 和弦共振:双方场上 2 种印记 → 魔攻+100%;用幻系技能避免触发星陨。
	resonance := &pvpPet{PetID: 3, Base: 3718, Lv: 60, Matk: 300, Patk: 300}
	plainTarget := &pvpPet{Base: 3003, Pdef: 100, Mdef: 100, Spd: 100, Hp: 500}
	markedTarget := &pvpPet{Base: 3003, Pdef: 100, Mdef: 100, Spd: 100, Hp: 500,
		Buffs: []pvpBuff{{ID: 20940010, Stack: 1}, {ID: 20070011, Stack: 1}}}
	if got := p.pvpMarkKinds(nil, markedTarget.Buffs); got != 2 {
		t.Fatalf("mark kinds = %d, want 2", got)
	}
	plainTgt := p.pvpDmgTarget(plainTarget, 500)
	markedTgt := p.pvpDmgTarget(markedTarget, 500)
	plainDmg, _, _ := p.pvpEstDamage(&pvpState{}, resonance, 7190230, plainTgt) // 幻系魔攻
	markedDmg, _, _ := p.pvpEstDamage(&pvpState{}, resonance, 7190230, markedTgt)
	if markedDmg < plainDmg*18/10 || markedDmg > plainDmg*22/10 {
		t.Fatalf("和弦共振 2 种印记: plain=%d marked=%d", plainDmg, markedDmg)
	}

	// 宇宙之眼:攻击方每层星陨 → 防守方物防+10%;幻系物理避免引爆。
	eyeTarget := &pvpPet{Base: 3236, Hp: 500, Pdef: 100, Mdef: 100, Spd: 100}
	noMarkAtt := &pvpPet{PetID: 4, Base: 3005, Lv: 60, Patk: 300, Matk: 300}
	markAtt := *noMarkAtt
	markAtt.Buffs = []pvpBuff{{ID: 20940010, Stack: 3}}
	tgtEye := p.pvpDmgTarget(eyeTarget, 500)
	if !tgtEye.eye {
		t.Fatal("宇宙之眼 not detected")
	}
	dNo, _, _ := p.pvpEstDamage(&pvpState{}, noMarkAtt, 7190210, tgtEye)
	dEye, _, _ := p.pvpEstDamage(&pvpState{}, &markAtt, 7190210, tgtEye)
	if dEye >= dNo*85/100 || dEye < dNo*70/100 {
		t.Fatalf("宇宙之眼 3 层星陨物防: no-mark=%d with-mark=%d", dNo, dEye)
	}
	// 服务器已下发 20011609 时不再叠加本地补正。
	withNamed := *eyeTarget
	withNamed.Buffs = []pvpBuff{{ID: 20011609, Stack: 3}}
	tgtNamed := p.pvpDmgTarget(&withNamed, 500)
	dNamed, _, _ := p.pvpEstDamage(&pvpState{}, &markAtt, 7190210, tgtNamed)
	dNamedNoMark, _, _ := p.pvpEstDamage(&pvpState{}, noMarkAtt, 7190210, tgtNamed)
	if dNamed != dNamedNoMark {
		t.Fatalf("named 宇宙之眼 should not double count: %d/%d", dNamed, dNamedNoMark)
	}
}
