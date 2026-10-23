package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestPvpHpKnownFlag(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	u := &pvpPet{PetID: 7, Hp: 435}

	missing := p.pvpPetBrief(u, map[int32]int32{})
	if missing["hpKnown"] != false || missing["hp"] != int32(0) {
		t.Fatalf("missing hp: %#v", missing)
	}
	zero := p.pvpPetBrief(u, map[int32]int32{7: 0})
	if zero["hpKnown"] != true || zero["hp"] != int32(0) {
		t.Fatalf("zero hp should be known: %#v", zero)
	}
	full := p.pvpPetBrief(u, map[int32]int32{7: 435})
	if full["hpKnown"] != true || full["hp"] != int32(435) {
		t.Fatalf("full hp: %#v", full)
	}
}
