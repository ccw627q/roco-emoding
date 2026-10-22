package pipeline

import (
	"math"
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 轮班/钢钻/六自由度/轴承支撑/减压阀:
// 钢钻=两邻位面板威力和×33%;六自由度=基础30+两邻位差×25%;
// 轮班 1 号位 +65;减压阀给两侧 +10 威力、自身 +20;轴承支撑给两侧 -1 能耗、自身 -1。
func TestPvpAdjacentMechanics(t *testing.T) {
	p := &Pipeline{db: mustDB(t)}
	base := &pvpPet{PetID: 1, Base: 3005, Lv: 60, Patk: 300, Matk: 300, Spd: 100}
	tgt := p.pvpDmgTarget(&pvpPet{Base: 3003, Pdef: 120, Mdef: 100, Spd: 100, Hp: 1000}, 1000)
	st := &pvpState{}

	// 钢钻/六自由度读取的是相邻技能“界面显示威力”(本系/克制/攻防等级后)。
	drill := *base
	drill.Skills = []int32{7070010, 7070030, 7070150, 7000010}
	drill.SkillPos = map[int32]int32{7070010: 1, 7070030: 2, 7070150: 3, 7000010: 4}
	dl := p.pvpDisplayPower(st, &drill, 7070010, tgt)
	dr := p.pvpDisplayPower(st, &drill, 7070150, tgt)
	if dl <= 0 || dr <= 0 {
		t.Fatalf("相邻显示威力 = %d/%d", dl, dr)
	}
	value, replace, left, right, ok := p.pvpRule24Extra(st, &drill, 7070030, 2, tgt)
	if !ok || !replace || left != dl || right != dr || math.Abs(value-(float64(dl)+float64(dr))/3) > 0.01 {
		t.Fatalf("钢钻 value=%v replace=%v l=%d r=%d disp=%d/%d ok=%v", value, replace, left, right, dl, dr, ok)
	}
	steelValue := value
	if dmg, hits, _ := p.pvpEstDamage(st, &drill, 7070030, tgt); dmg <= 0 || hits != 1 {
		t.Fatalf("钢钻 damage=%d hits=%d", dmg, hits)
	} else {
		// 钢钻自身机械系无本系加成,攻防等级 1;显示威力=round(两侧显示威力和/3×克制)。
		expDisp := math.Round((float64(dl) + float64(dr)) / 3 * p.db.RestrainMulti(19, tgt.types))
		lf := (60*45/100.0 + 10) / 41
		expDmg := int32(math.Floor(math.Round(300*expDisp*lf) / 120))
		if dmg != expDmg {
			t.Fatalf("钢钻 damage=%d want %d (disp=%v)", dmg, expDmg, expDisp)
		}
	}

	// 六自由度:基础 30 + |左显示威力-右显示威力|÷4。
	free := *base
	free.Skills = []int32{7070010, 7070200, 7070150, 7000010}
	free.SkillPos = map[int32]int32{7070010: 1, 7070200: 2, 7070150: 3, 7000010: 4}
	value, replace, left, right, ok = p.pvpRule24Extra(st, &free, 7070200, 2, tgt)
	if !ok || replace || math.Abs(value-math.Abs(float64(left-right))/4) > 0.01 {
		t.Fatalf("六自由度 value=%v replace=%v l=%d r=%d ok=%v", value, replace, left, right, ok)
	}
	if dmg, _, _ := p.pvpEstDamage(st, &free, 7070200, tgt); dmg <= 0 {
		t.Fatalf("六自由度 damage=%d", dmg)
	}

	// 轮班:1 号位 +65,2 号位不加;二选一标记用于提示。
	if sb, ok := p.db.SkillBattleOf(7070220); !ok || !sb.Choice || pvpSlotVal(sb.SlotPower, 1) != 65 {
		t.Fatalf("轮班 data = %+v, ok=%v", sb, ok)
	}
	shift := *base
	shift.Skills = []int32{7070220, 7070010, 7000010, 7000030}
	shift.SkillPos = map[int32]int32{7070220: 1, 7070010: 2, 7000010: 3, 7000030: 4}
	d1, _, _ := p.pvpEstDamage(st, &shift, 7070220, tgt)
	shift.SkillPos[7070220] = 2
	d2, _, _ := p.pvpEstDamage(st, &shift, 7070220, tgt)
	if d1 <= d2*18/10 || d1 >= d2*21/10 {
		t.Fatalf("轮班 1号位=%d 2号位=%d", d1, d2)
	}

	// 减压阀:两侧技能威力 +10,自身能耗不变。
	valve := *base
	valve.Skills = []int32{7070010, 7070250, 7070150, 7000010}
	valve.SkillPos = map[int32]int32{7070010: 1, 7070250: 2, 7070150: 3, 7000010: 4}
	if got := p.pvpNearBonus(&valve, 1, func(sb gamedata.SkillBattle) int32 { return sb.NearPower }); got != 10 {
		t.Fatalf("减压阀相邻威力 = %d, want 10", got)
	}
	plain := *base
	plain.Skills = []int32{7070010, 7000010, 7070150, 7000030}
	plain.SkillPos = map[int32]int32{7070010: 1, 7000010: 2, 7070150: 3, 7000030: 4}
	withValve, _, _ := p.pvpEstDamage(st, &valve, 7070010, tgt)
	withoutValve, _, _ := p.pvpEstDamage(st, &plain, 7070010, tgt)
	if withValve <= withoutValve || withValve > withoutValve*12/10 {
		t.Fatalf("减压阀 械斗 with=%d without=%d", withValve, withoutValve)
	}
	if cost := p.pvpSkillCost(st, &valve, 7070250); cost != 1 {
		t.Fatalf("减压阀 cost = %d, want 1", cost)
	}

	// 轴承支撑:首次使用前服务器仍显示 6(实战 round1 已验证);使用后自身 -1。
	// 相邻械斗 1-1=0;相邻齿轮切开 5-2(槽位)-1=2。
	support := *base
	support.Skills = []int32{7070010, 7070060, 7070150, 7000010}
	support.SkillPos = map[int32]int32{7070010: 1, 7070060: 2, 7070150: 3, 7000010: 4}
	if cost := p.pvpSkillCost(st, &support, 7070060); cost != 6 {
		t.Fatalf("轴承支撑 pre-use cost = %d, want 6", cost)
	}
	support.SkillCastCnt = map[int32]int32{7070060: 1}
	if cost := p.pvpSkillCost(st, &support, 7070060); cost != 5 {
		t.Fatalf("轴承支撑 after-use cost = %d, want 5", cost)
	}
	support.SkillCastCnt = nil
	if cost := p.pvpSkillCost(st, &support, 7070010); cost != 0 {
		t.Fatalf("械斗相邻轴承支撑 cost = %d, want 0", cost)
	}
	if cost := p.pvpSkillCost(st, &support, 7070150); cost != 2 {
		t.Fatalf("齿轮切开相邻轴承支撑 cost = %d, want 2", cost)
	}
	// 服务器能耗优先。
	support.SkillCost = map[int32]int32{7070150: 3}
	if cost := p.pvpSkillCost(st, &support, 7070150); cost != 3 {
		t.Fatalf("server cost = %d, want 3", cost)
	}
	// 4 号位的轴承支撑与 1 号位相邻(技能位环形)。
	edge := *base
	edge.Skills = []int32{7070010, 7000010, 7070150, 7070060}
	edge.SkillPos = map[int32]int32{7070010: 1, 7000010: 2, 7070150: 3, 7070060: 4}
	if cost := p.pvpSkillCost(st, &edge, 7070010); cost != 0 {
		t.Fatalf("4号位轴承支撑相邻 1号位 cost = %d, want 0", cost)
	}

	// payload 明示两侧威力与相邻被动,前端 tooltip 用。
	skills := p.pvpPetSkills(st, &drill, tgt)
	for _, s := range skills {
		if s["id"] == int32(7070030) {
			if s["adjMode"] != int32(1) || s["adjDiv"] != int32(3) ||
				s["adjL"] != dl || s["adjR"] != dr || s["adjVal"] != int32(math.Round(steelValue)) {
				t.Fatalf("钢钻 payload = %+v", s)
			}
		}
	}
	skills = p.pvpPetSkills(st, &valve, nil)
	for _, s := range skills {
		if s["id"] == int32(7070010) && s["nearPow"] != int32(10) {
			t.Fatalf("减压阀相邻 payload = %+v", s)
		}
	}
	shift.SkillPos[7070220] = 1
	skills = p.pvpPetSkills(st, &shift, nil)
	for _, s := range skills {
		if s["id"] == int32(7070220) && (s["choice"] != true || s["slotPow"] != int32(65)) {
			t.Fatalf("轮班 payload = %+v", s)
		}
	}
	skills = p.pvpPetSkills(st, &support, nil)
	for _, s := range skills {
		if s["id"] == int32(7070010) &&
			(s["nearCost"] != int32(-1) || s["cost"] != int32(0) || s["costBase"] != int32(1)) {
			t.Fatalf("轴承支撑相邻 payload = %+v", s)
		}
	}
}
