package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 见招拆招:紧邻上一回合使用状态技能时,本次固定威力 +55。
func TestPvpLastStatusSkill(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	sb, ok := db.SkillBattleOf(7020430)
	if !ok || sb.LastStatusPower != 55 {
		t.Fatalf("见招拆招 = %+v, ok=%v", sb, ok)
	}
	u := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Patk: 300, Matk: 100, Spd: 200}
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 500}, 500)
	plain, _, _ := p.pvpEstDamage(&pvpState{round: 5}, u, 7020430, tgt)
	statusPrev := &pvpState{round: 5,
		lastSkill: map[int32]int32{1: 7020620}, lastSkillRound: map[int32]int32{1: 4}}
	withStatus, _, _ := p.pvpEstDamage(statusPrev, u, 7020430, tgt)
	damagePrev := &pvpState{round: 5,
		lastSkill: map[int32]int32{1: 7020400}, lastSkillRound: map[int32]int32{1: 4}}
	withDamage, _, _ := p.pvpEstDamage(damagePrev, u, 7020430, tgt)
	oldStatus := &pvpState{round: 5,
		lastSkill: map[int32]int32{1: 7020620}, lastSkillRound: map[int32]int32{1: 3}}
	old, _, _ := p.pvpEstDamage(oldStatus, u, 7020430, tgt)
	if withStatus <= plain {
		t.Fatalf("status previous damage = %d, plain = %d", withStatus, plain)
	}
	if withStatus < plain*18/10 || withStatus > plain*19/10 {
		t.Fatalf("+55 power mismatch: plain=%d withStatus=%d", plain, withStatus)
	}
	if withDamage != plain || old != plain {
		t.Fatalf("non-adjacent/non-status should not trigger: plain=%d dmgPrev=%d old=%d", plain, withDamage, old)
	}

	st := &pvpState{}
	pvpRecordCastSkill(st, pvpSkillCast{caster: 1, skillID: 7020620}, 4)
	if st.lastSkill[1] != 7020620 || st.lastSkillRound[1] != 4 {
		t.Fatalf("record cast = %+v / %+v", st.lastSkill, st.lastSkillRound)
	}
}
