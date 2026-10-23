package pipeline

import (
	"math"
	"testing"
)

// 星陨印记:非幻系攻击引爆全部层数,额外结算一次幻系伤害(n²+24n-24),
// 并计入总伤害与斩杀;幻系技能不引爆。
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
