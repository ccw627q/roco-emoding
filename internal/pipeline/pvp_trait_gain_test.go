package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 变形活画:敌方每有 1 层增益,本次技能威力 +10%、速度 +5。
// 只统计 BUFF_CONF type=1 的增益,特性/印记/减益不算。
func TestPvpMimicGain(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	if got := p.pvpGainStacks([]pvpBuff{
		{ID: 20010010, Stack: 3}, // 物攻等级提升(type=1)
		{ID: 20150070, Stack: 1}, // 过载(type=1,无属性乘区)
	}); got != 4 {
		t.Fatalf("gain stacks = %d, want 4", got)
	}
	if got := p.pvpGainStacks([]pvpBuff{
		{ID: 20011542, Stack: 4}, // 悼亡:特性(type=3)
		{ID: 20580010, Stack: 2}, // 冻结:减益(type=2)
		{ID: 20940010, Stack: 3}, // 星陨印记(type=4)
	}); got != 0 {
		t.Fatalf("trait/debuff/mark counted as gain: %d", got)
	}

	if pc, ok := db.PetCombatOf(3609); !ok || pc.FeatureName != "变形活画" {
		t.Fatalf("3609 feature = %q, ok=%v, want 变形活画", pc.FeatureName, ok)
	}

	tgt := &pvpDmgTarget{spd: 100, buffs: []pvpBuff{{ID: 20010010, Stack: 3}}}
	u := &pvpPet{PetID: 1, Base: 3609, Lv: 60, Spd: 100}
	if got := p.pvpActionSpeed(u, tgt); got != 115 {
		t.Fatalf("mimic action speed = %d, want 115", got)
	}
	// 旧版画间沉铁兽同样按 +5/层处理。
	old := &pvpPet{PetID: 2, Base: 8202, Lv: 60, Spd: 100}
	if got := p.pvpActionSpeed(old, tgt); got != 115 {
		t.Fatalf("old mimic action speed = %d, want 115", got)
	}

	// 服务器把对手的变形活画标记挂到本宠身上时,不能按本宠特性结算。
	foreign := &pvpPet{PetID: 3, Base: 3267, Buffs: []pvpBuff{{ID: 20630080, Stack: 1}}}
	if p.pvpOwnTrait(foreign, "变形活画", pvpMimicTraitBuffIDs) {
		t.Fatal("foreign 变形活画 marker treated as own trait")
	}

	atk := &pvpPet{PetID: 4, Base: 3609, Lv: 60, Patk: 300}
	no := &pvpDmgTarget{pdef: 200, curHp: 100000}
	yes := &pvpDmgTarget{pdef: 200, curHp: 100000, buffs: []pvpBuff{{ID: 20010010, Stack: 3}}}
	dNo, _, _ := p.pvpEstDamage(&pvpState{}, atk, 7120060, no)
	dYes, _, _ := p.pvpEstDamage(&pvpState{}, atk, 7120060, yes)
	if dYes <= dNo || dYes < dNo*12/10 {
		t.Fatalf("mimic gain damage: no=%d yes=%d", dNo, dYes)
	}
}

// 血型吸引:敌方每携带 1 种系别的技能,自己攻击时威力 +10。
func TestPvpBloodAttract(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	// 主 4 技能里 12/2/6 三种系别(重复的 12 只算一次);额外技能不算携带。
	tgtPet := &pvpPet{PetID: 2, Skills: []int32{7120060, 7020570, 7060260, 7120060},
		ExtraSkills: []int32{7190260}}
	if got := p.pvpDmgTarget(tgtPet, 100000).skillKinds; got != 3 {
		t.Fatalf("skill kinds = %d, want 3", got)
	}

	// 敌方挂来的同名标记不能当成本宠特性。
	foreign := &pvpPet{PetID: 3, Base: 3267, Buffs: []pvpBuff{{ID: 20890050, Stack: 1}}}
	if p.pvpOwnTrait(foreign, "血型吸引", pvpBloodTraitBuffIDs) {
		t.Fatal("foreign 血型吸引 marker treated as own trait")
	}

	atk := &pvpPet{PetID: 4, Base: 3614, Lv: 60, Patk: 300}
	no := &pvpDmgTarget{pdef: 200, curHp: 100000}
	yes := &pvpDmgTarget{pdef: 200, curHp: 100000, skillKinds: 3}
	dNo, _, _ := p.pvpEstDamage(&pvpState{}, atk, 7120060, no)
	dYes, _, _ := p.pvpEstDamage(&pvpState{}, atk, 7120060, yes)
	if dYes <= dNo {
		t.Fatalf("blood attract damage: no=%d yes=%d", dNo, dYes)
	}
}
