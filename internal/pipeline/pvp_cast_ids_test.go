package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/pbdesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

func TestPvpCastIDNormalizedAndGrowth(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	pbd, err := pbdesc.Load()
	if err != nil {
		t.Fatal(err)
	}
	md, err := pbd.Find(".Next.BattlePerformInfo")
	if err != nil {
		t.Fatal(err)
	}
	m := dynamicpb.NewMessage(md)
	sc := m.Mutable(md.Fields().ByName("skill_cast")).Message()
	setNum := func(name string, n int64) {
		fd := sc.Descriptor().Fields().ByName(protoreflect.Name(name))
		var v protoreflect.Value
		switch fd.Kind() {
		case protoreflect.Uint32Kind, protoreflect.Uint64Kind:
			v = protoreflect.ValueOfUint32(uint32(n))
		case protoreflect.EnumKind:
			v = protoreflect.ValueOfEnum(protoreflect.EnumNumber(n))
		default:
			v = protoreflect.ValueOfInt32(int32(n))
		}
		if fd.IsList() {
			sc.Mutable(fd).List().Append(v)
			return
		}
		sc.Set(fd, v)
	}
	setNum("caster_id", 7)
	setNum("target_id", 8)
	setNum("skill_id", 704020000) // 技能id×100
	setNum("type", 1)
	casts := p.collectPvpSkillCasts(m)
	if len(casts) != 1 || casts[0].skillID != 7040200 || casts[0].caster != 7 || casts[0].target != 8 {
		t.Fatalf("casts = %+v", casts)
	}

	// 吹火:每次使用 +20;3 次使用后威力 +60。
	blow, ok := db.SkillBattleOf(7040200)
	if !ok {
		t.Fatal("吹火 data missing")
	}
	st := &pvpState{casts: map[int32]map[int32]int32{7: {7040200: 3}}}
	if got := p.pvpGrowthPower(st, &pvpPet{PetID: 7}, 7040200, blow); got != blow.Power+60 {
		t.Fatalf("吹火 power = %d, want %d", got, blow.Power+60)
	}
	// 山火:每用 1 次其他火系技能翻倍(4 次 → x16)。
	mountain, ok := db.SkillBattleOf(7040250)
	if !ok {
		t.Fatal("山火 data missing")
	}
	st2 := &pvpState{elemCasts: map[int32]map[int32]int32{7: {4: 4}}}
	if got := p.pvpGrowthPower(st2, &pvpPet{PetID: 7}, 7040250, mountain); got != mountain.Power<<4 {
		t.Fatalf("山火 power = %d, want %d", got, mountain.Power<<4)
	}
}
