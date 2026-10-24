package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 黑加尔「一意孤行」(特性 200305/298056):使用「选择」技能后额外释放 1 次相同效果,
// 伤害按完整两次结算;触发后隔 1 回合才能再次触发。白加尔「有求必应」不翻倍。
func TestPvpChoiceRepeat(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	// 伤害/状态选择技能都标记 fc;普通技能不标记。
	for _, id := range []int32{7030580, 7030600, 7000364, 7021190} {
		sb, ok := db.SkillBattleOf(id)
		if !ok || !sb.ForkSkill {
			t.Fatalf("skill %d 应标记为选择技能: %+v ok=%v", id, sb, ok)
		}
	}
	if sb, ok := db.SkillBattleOf(7020570); ok && sb.ForkSkill {
		t.Fatal("能量刃不应标记为选择技能")
	}

	black := &pvpPet{PetID: 7, Base: 3233, Lv: 60, Matk: 300, Hp: 1000} // 黑化加尔 一意孤行
	white := &pvpPet{PetID: 8, Base: 3232, Lv: 60, Matk: 300, Hp: 1000} // 加尔 有求必应
	tgt := &pvpDmgTarget{mdef: 200, curHp: 100000}

	// 第 1 回合未触发过:黑加尔按两次结算,白加尔只有一次。
	st1 := &pvpState{round: 1, hp: map[int32]int32{7: 1000, 8: 1000}}
	repeat, _, _ := p.pvpEstDamage(st1, black, 7030580, tgt)
	normal, _, _ := p.pvpEstDamage(st1, white, 7030580, tgt)
	if repeat != normal*2 {
		t.Fatalf("黑加尔选择技能应按两次结算: repeat=%d normal=%d", repeat, normal)
	}

	// 隔 1 回合:第 2 回合(上次触发在第 1 回合)不翻倍,第 3 回合恢复。
	st2 := &pvpState{round: 2, choiceRepeatRound: map[int32]int32{7: 1}, hp: map[int32]int32{7: 1000}}
	if dmg, _, _ := p.pvpEstDamage(st2, black, 7030580, tgt); dmg != normal {
		t.Fatalf("触发后下一回合不应翻倍: dmg=%d want=%d", dmg, normal)
	}
	st3 := &pvpState{round: 3, choiceRepeatRound: map[int32]int32{7: 1}, hp: map[int32]int32{7: 1000}}
	if dmg, _, _ := p.pvpEstDamage(st3, black, 7030580, tgt); dmg != normal*2 {
		t.Fatalf("隔 1 回合后应恢复翻倍: dmg=%d want=%d", dmg, normal*2)
	}

	// 本回合已行动过(施法后的预估):下一次在下一回合,按同一间隔判断。
	st4 := &pvpState{
		round: 2, lastSkillRound: map[int32]int32{7: 2}, lastSkill: map[int32]int32{7: 7030580},
		choiceRepeatRound: map[int32]int32{7: 1}, hp: map[int32]int32{7: 1000},
	}
	if dmg, _, _ := p.pvpEstDamage(st4, black, 7030580, tgt); dmg != normal*2 {
		t.Fatalf("已行动过:下一次在回合 3,距上次触发 2 回合应翻倍: dmg=%d want=%d", dmg, normal*2)
	}

	// 非选择技能不受影响:吹散是选择技能,能量刃不是。
	st5 := &pvpState{round: 1, hp: map[int32]int32{8: 1000}}
	bDmg, _, _ := p.pvpEstDamage(st5, black, 7020570, tgt)
	wDmg, _, _ := p.pvpEstDamage(st5, white, 7020570, tgt)
	if bDmg != wDmg {
		t.Fatalf("非选择技能不应翻倍: black=%d white=%d", bDmg, wDmg)
	}
}
