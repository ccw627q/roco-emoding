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
