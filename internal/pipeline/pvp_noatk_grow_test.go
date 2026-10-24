package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 绵里藏针(7100260):若自己上回合未使用攻击技能,本技能威力永久+20(可累计)。
func TestPvpNoAtkGrow(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	sb, ok := db.SkillBattleOf(7100260)
	if !ok || sb.GMode != 9 || sb.GAdd != 20 || sb.Power != 60 {
		t.Fatalf("绵里藏针 growth = %+v, ok=%v", sb, ok)
	}

	// 上回合用了攻击技能不满足;用状态技能或没行动则满足。
	if p.pvpNoAtkThisRound(&pvpState{round: 5, lastSkillRound: map[int32]int32{7: 4}, lastSkill: map[int32]int32{7: 7020570}}, 7) {
		t.Fatal("上回合用了攻击技能(能量刃),不应满足")
	}
	if !p.pvpNoAtkThisRound(&pvpState{round: 5, lastSkillRound: map[int32]int32{7: 4}, lastSkill: map[int32]int32{7: 7110260}}, 7) {
		t.Fatal("上回合用状态技能(增程电池),应满足")
	}
	if !p.pvpNoAtkThisRound(&pvpState{round: 5, lastSkillRound: map[int32]int32{7: 2}}, 7) {
		t.Fatal("上回合没行动,应满足")
	}

	u := &pvpPet{PetID: 7, Lv: 60, Matk: 300}
	tgt := &pvpDmgTarget{mdef: 200, curHp: 100000}

	// 本次施法不提前吃到加成:累计 0 次时,无论上回合是否用攻击技能,都按基础 60。
	hit := &pvpState{round: 5, lastSkillRound: map[int32]int32{7: 4}, lastSkill: map[int32]int32{7: 7020570}}
	base, _, _ := p.pvpEstDamage(hit, u, 7100260, tgt)
	status := &pvpState{round: 5, lastSkillRound: map[int32]int32{7: 4}, lastSkill: map[int32]int32{7: 7110260}}
	boosted, _, _ := p.pvpEstDamage(status, u, 7100260, tgt)
	if boosted != base {
		t.Fatalf("本次施法结束前不应有加成: base=%d boosted=%d", base, boosted)
	}

	// 满足条件施放结束后累计 +1(下一次起生效):已累计 2 次 → 威力 60 + 20×2 = 100。
	grown := &pvpState{
		round:          5,
		lastSkillRound: map[int32]int32{7: 4},
		lastSkill:      map[int32]int32{7: 7110260},
		noAtkGrow:      map[int32]map[int32]int32{7: {7100260: 2}},
	}
	if got := p.pvpGrowthPower(grown, u, 7100260, sb); got != 100 {
		t.Fatalf("累计 2 次 = 100 威力, got %d", got)
	}
	if dmg, _, _ := p.pvpEstDamage(grown, u, 7100260, tgt); dmg <= boosted {
		t.Fatalf("累计次数应继续提高伤害: boosted=%d grown=%d", boosted, dmg)
	}

	// 本次满足条件施放一次后计数 +1 → 下一次预估按 80。
	after := &pvpState{
		round:          5,
		lastSkillRound: map[int32]int32{7: 4},
		lastSkill:      map[int32]int32{7: 7110260},
		noAtkGrow:      map[int32]map[int32]int32{7: {7100260: 1}},
	}
	if got := p.pvpGrowthPower(after, u, 7100260, sb); got != 80 {
		t.Fatalf("满足条件施放一次后: 60+20×1=80, got %d", got)
	}
}
