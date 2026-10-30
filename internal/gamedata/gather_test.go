package gamedata

import "testing"

func TestGatherNPCs(t *testing.T) {
	db, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := map[uint32]GatherNPC{
		50041: {K: "plant", N: "向阳花"},
		50900: {K: "ore", N: "小型黄石榴石"},
		65590: {K: "plant", N: "洋红珊瑚"},
	}
	for id, w := range want {
		got, ok := db.GatherOf(id)
		if !ok || got != w {
			t.Fatalf("GatherOf(%d) = %+v, %v; want %+v", id, got, ok, w)
		}
	}
	if _, ok := db.GatherOf(294101); ok {
		t.Fatal("meteor NPC should not be a gather NPC")
	}
}
