package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/pbdesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

func TestPvpAttrActual(t *testing.T) {
	db, err := pbdesc.Load()
	if err != nil {
		t.Fatal(err)
	}
	md, err := db.Find(".Next.PetAttributeInfo")
	if err != nil {
		t.Fatal(err)
	}
	m := dynamicpb.NewMessage(md)
	mf := md.Fields()
	def := m.Mutable(mf.ByName("defense")).Message()
	df := def.Descriptor().Fields()
	def.Set(df.ByName("base_value"), protoreflect.ValueOfUint32(125))
	def.Set(df.ByName("effort_add"), protoreflect.ValueOfUint32(50))
	if got := pvpAttrActual(m, "defense"); got != 175 {
		t.Fatalf("defense actual = %d, want 175", got)
	}
	sd := m.Mutable(mf.ByName("special_defense")).Message()
	sf := sd.Descriptor().Fields()
	sd.Set(sf.ByName("base_value"), protoreflect.ValueOfUint32(87))
	sd.Set(sf.ByName("effort_add"), protoreflect.ValueOfUint32(50))
	if got := pvpAttrActual(m, "special_defense"); got != 137 {
		t.Fatalf("special defense actual = %d, want 137", got)
	}
}

// 敌方 battle_attr 双防为 0 时,优先用 attribute_info 的实际面板,而不是种族回退。
func TestPvpDefenseAttrPreferred(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	// 龙息帕尔(萌化后实际物防 175 / 魔防 137,来自 attribute_info)。
	u := &pvpPet{PetID: 1, Base: 3182, Hp: 398, PdefAttr: 175, MdefAttr: 137}
	tgt := p.pvpDmgTarget(u, 398)
	if tgt.pdef != 175 || tgt.mdef != 137 {
		t.Fatalf("defense attr target = %d/%d, want 175/137", tgt.pdef, tgt.mdef)
	}
	brief := p.pvpPetBrief(u, map[int32]int32{1: 398})
	if brief["pdef"] != int32(175) || brief["mdef"] != int32(137) {
		t.Fatalf("defense attr payload = %v/%v", brief["pdef"], brief["mdef"])
	}

	// battle_attr 有值时仍以服务器面板为准。
	u.Pdef, u.Mdef = 150, 160
	tgt = p.pvpDmgTarget(u, 398)
	brief = p.pvpPetBrief(u, map[int32]int32{1: 398})
	if tgt.pdef != 150 || tgt.mdef != 160 || brief["pdef"] != int32(150) || brief["mdef"] != int32(160) {
		t.Fatalf("battle_attr should win: target %d/%d payload %v/%v",
			tgt.pdef, tgt.mdef, brief["pdef"], brief["mdef"])
	}

	// 两项都没有时才退回种族值:龙息帕尔物防 237 / 魔防 189。
	u.Pdef, u.Mdef, u.PdefAttr, u.MdefAttr = 0, 0, 0, 0
	tgt = p.pvpDmgTarget(u, 398)
	if tgt.pdef != 237 || tgt.mdef != 189 {
		t.Fatalf("race fallback = %d/%d, want 237/189", tgt.pdef, tgt.mdef)
	}
}
