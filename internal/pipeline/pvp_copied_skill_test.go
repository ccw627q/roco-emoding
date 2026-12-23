package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/pbdesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// 取念:服务器同一 pos 下发「取念(禁用)+ 复制技能(change_src_skill=取念×100)」;
// 技能栏应整体替换成复制技能,而不是把取念留在第 4 位。
func TestPvpCopiedSkillReplacesSlot(t *testing.T) {
	pbd, err := pbdesc.Load()
	if err != nil {
		t.Fatal(err)
	}
	md, err := pbd.Find(".Next.BattlePetInfo")
	if err != nil {
		t.Fatal(err)
	}
	m := dynamicpb.NewMessage(md)
	bi := m.Mutable(md.Fields().ByName("battle_inside_pet_info")).Message()
	skf := bi.Descriptor().Fields().ByName("skill_round_data")
	if skf == nil {
		t.Fatal("skill_round_data field missing")
	}
	list := bi.Mutable(skf).List()
	add := func(id, skillID, pos, src, cost int64) {
		em := dynamicpb.NewMessage(skf.Message())
		set := func(name string, n int64) {
			fd := em.Descriptor().Fields().ByName(protoreflect.Name(name))
			if fd == nil {
				return
			}
			var v protoreflect.Value
			switch fd.Kind() {
			case protoreflect.Uint32Kind:
				v = protoreflect.ValueOfUint32(uint32(n))
			case protoreflect.Uint64Kind:
				v = protoreflect.ValueOfUint64(uint64(n))
			case protoreflect.EnumKind:
				v = protoreflect.ValueOfEnum(protoreflect.EnumNumber(n))
			default:
				v = protoreflect.ValueOfInt32(int32(n))
			}
			em.Set(fd, v)
		}
		set("id", id)
		set("skill_id", skillID)
		set("type", 1)
		set("pos", pos)
		set("change_src_skill", src)
		set("cost_energy", cost)
		list.Append(protoreflect.ValueOfMessage(em))
	}
	add(707001000, 7070010, 1, 0, 2)
	add(707012000, 7070120, 2, 0, 2)
	add(707004000, 7070040, 3, 0, 2)
	add(702085000, 7020850, 4, 0, 0)         // 取念本体(禁用)
	add(717024000, 7170240, 4, 702085000, 0) // 取念复制出的技能

	var u pvpPet
	enrichPvpPet(&u, m)
	if len(u.Skills) != 4 {
		t.Fatalf("skills = %v, want 4", u.Skills)
	}
	for _, id := range u.Skills {
		if id == 7020850 {
			t.Fatalf("original 取念 still in skills: %v", u.Skills)
		}
	}
	if !pvpHasSkill(u.Skills, 7170240) {
		t.Fatalf("copied skill missing: %v", u.Skills)
	}
	if u.SkillCopiedFrom[7170240] != 7020850 {
		t.Fatalf("copiedFrom = %v, want 7020850", u.SkillCopiedFrom)
	}
	if !u.SkillsFull {
		t.Fatal("4-skill snapshot should stay full")
	}
	u.Base, u.Lv, u.Patk, u.Matk = 3005, 60, 300, 300
	payload := (&Pipeline{db: mustDB(t)}).pvpPetSkills(nil, &u, nil)
	foundCopy := false
	for _, s := range payload {
		if s["id"] == int32(7170240) {
			foundCopy = true
			if s["copiedFrom"] != int32(7020850) || s["copiedName"] != "取念" {
				t.Fatalf("copied payload = %+v", s)
			}
		}
		if s["id"] == int32(7020850) {
			t.Fatalf("original 取念 leaked into payload: %+v", payload)
		}
	}
	if !foundCopy {
		t.Fatalf("copied skill payload missing: %+v", payload)
	}
}

func pvpHasSkill(list []int32, id int32) bool {
	for _, v := range list {
		if v == id {
			return true
		}
	}
	return false
}

// 传动暴露敌方技能(BPT_SKILL_POS_CHANGE):同一 new_pos 上取念复制的新技能直接覆盖取念本体,
// 保持 4 槽不新增第 5 槽;下回合重新获取复制技能时整体覆盖为新技能。
func TestPvpSkillPosChangeExposesFoeSkillsAndOverwritesCopy(t *testing.T) {
	pbd, err := pbdesc.Load()
	if err != nil {
		t.Fatal(err)
	}
	md, err := pbd.Find(".Next.ZoneBattleRoundStartNotify")
	if err != nil {
		t.Fatal(err)
	}
	buildMsg := func(petID int64, items [][3]int64) protoreflect.Message {
		m := dynamicpb.NewMessage(md)
		setNum := func(msg protoreflect.Message, name string, n int64) {
			fd := msg.Descriptor().Fields().ByName(protoreflect.Name(name))
			if fd == nil {
				return
			}
			switch fd.Kind() {
			case protoreflect.Uint32Kind:
				msg.Set(fd, protoreflect.ValueOfUint32(uint32(n)))
			case protoreflect.Uint64Kind:
				msg.Set(fd, protoreflect.ValueOfUint64(uint64(n)))
			default:
				msg.Set(fd, protoreflect.ValueOfInt32(int32(n)))
			}
		}
		pc := m.Mutable(md.Fields().ByName("perform_cmd")).Message()
		pif := pc.Descriptor().Fields().ByName("perform_info")
		pi := dynamicpb.NewMessage(pif.Message())
		spc := pi.Mutable(pi.Descriptor().Fields().ByName("skill_pos_change")).Message()
		setNum(spc, "pet_id", petID)
		inf := spc.Descriptor().Fields().ByName("skill_pos_infos")
		list := spc.Mutable(inf).List()
		for _, it := range items {
			em := dynamicpb.NewMessage(inf.Message())
			setNum(em, "skill_id", it[0])
			setNum(em, "old_pos", it[1])
			setNum(em, "new_pos", it[2])
			list.Append(protoreflect.ValueOfMessage(em))
		}
		pc.Mutable(pif).List().Append(protoreflect.ValueOfMessage(pi))
		return m
	}

	st := &pvpState{
		foe: pvpTeam{Pets: []pvpPet{{PetID: 401, Base: 3246, Lv: 60}}},
	}

	// Round 1: 光刃(3)、草虫冲击(2)、啮合传递(1)、取念(4) + 复制的疫病吐息(4)
	r1 := buildMsg(401, [][3]int64{
		{706018000, 3, 3},
		{713035000, 2, 2},
		{707017000, 4, 1},
		{702085000, 1, 4},
		{712024000, 4, 4},
	})
	if !pvpMergeSkillPosChanges(st, r1) {
		t.Fatal("round 1 skill_pos_change not applied")
	}
	u := &st.foe.Pets[0]
	wantR1 := []int32{7070170, 7130350, 7060180, 7120240}
	if len(u.Skills) != 4 {
		t.Fatalf("r1 skills = %v, want 4", u.Skills)
	}
	for i, w := range wantR1 {
		if u.Skills[i] != w || u.SkillPos[w] != int32(i+1) {
			t.Fatalf("r1 slot %d: got id=%d pos=%d, want id=%d", i+1, u.Skills[i], u.SkillPos[w], w)
		}
	}
	if u.SkillCopiedFrom[7120240] != 7020850 {
		t.Fatalf("r1 copiedFrom = %v, want 7120240->7020850", u.SkillCopiedFrom)
	}

	// Round 3: 回合切换清空 SkillPosFresh 后，取念重新复制到加大功率(7110270)，直接覆盖 4 号位。
	u.SkillPosFresh = false
	r3 := buildMsg(401, [][3]int64{
		{706018000, 3, 3},
		{713035000, 2, 1},
		{707017000, 1, 2},
		{702085000, 4, 4},
		{711027000, 4, 4},
	})
	if !pvpMergeSkillPosChanges(st, r3) {
		t.Fatal("round 3 skill_pos_change not applied")
	}
	wantR3 := []int32{7130350, 7070170, 7060180, 7110270}
	if len(u.Skills) != 4 {
		t.Fatalf("r3 skills = %v, want 4", u.Skills)
	}
	for i, w := range wantR3 {
		if u.Skills[i] != w || u.SkillPos[w] != int32(i+1) {
			t.Fatalf("r3 slot %d: got id=%d pos=%d, want id=%d", i+1, u.Skills[i], u.SkillPos[w], w)
		}
	}
	if pvpHasSkill(u.Skills, 7120240) || pvpHasSkill(u.Skills, 7020850) {
		t.Fatalf("stale or original skill leaked into r3: %v", u.Skills)
	}
	if u.SkillCopiedFrom[7110270] != 7020850 || len(u.SkillCopiedFrom) != 1 {
		t.Fatalf("r3 copiedFrom = %v, want only 7110270->7020850", u.SkillCopiedFrom)
	}
}
