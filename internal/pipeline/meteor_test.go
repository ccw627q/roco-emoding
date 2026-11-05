package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/pbdesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// 陨星/内精灵 pet_id 的识别:我方上阵宠固定 1-6,敌方 side 从 401 起。
func TestCollectStarPetID(t *testing.T) {
	pbd, err := pbdesc.Load()
	if err != nil {
		t.Fatal(err)
	}
	md, err := pbd.Find(".Next.BattlePetInfo")
	if err != nil {
		t.Fatal(err)
	}
	inside := md.Fields().ByName("battle_inside_pet_info")
	if inside == nil {
		t.Fatal("battle_inside_pet_info field missing")
	}
	cases := []struct {
		name  string
		petID int64
		want  int32
	}{
		{"wild star", 401, 401},
		{"own pet", 1, 0},
		{"own reserve", 6, 0},
	}
	for _, c := range cases {
		m := dynamicpb.NewMessage(md)
		bi := m.Mutable(inside).Message()
		setScalar(bi, "pet_id", c.petID)
		if got := collectStarPetID(m); got != c.want {
			t.Errorf("%s: collectStarPetID = %d, want %d", c.name, got, c.want)
		}
	}
}

// 同一 0x1324 包会同步双方血量,只有星 pet_id 的 hp_result 能更新龙棋士血量。
func TestMeteorIsStarHp(t *testing.T) {
	st := &meteorState{starPetID: 401}
	for _, c := range []struct {
		petID int32
		want  bool
	}{{401, true}, {1, false}, {6, false}, {0, false}} {
		if got := st.isStarHp(c.petID); got != c.want {
			t.Errorf("starPetID=401: isStarHp(%d) = %v, want %v", c.petID, got, c.want)
		}
	}
	unknown := &meteorState{}
	if !unknown.isStarHp(401) || unknown.isStarHp(1) || unknown.isStarHp(0) {
		t.Error("unknown star pet id should only accept the 400+ enemy side")
	}
}

func setScalar(m protoreflect.Message, name string, n int64) {
	fd := m.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil {
		return
	}
	switch fd.Kind() {
	case protoreflect.Uint32Kind:
		m.Set(fd, protoreflect.ValueOfUint32(uint32(n)))
	case protoreflect.Uint64Kind:
		m.Set(fd, protoreflect.ValueOfUint64(uint64(n)))
	case protoreflect.Int64Kind:
		m.Set(fd, protoreflect.ValueOfInt64(n))
	default:
		m.Set(fd, protoreflect.ValueOfInt32(int32(n)))
	}
}
