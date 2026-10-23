package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

func TestPvpActiveHpRetainedOnSwitch(t *testing.T) {
	st := &pvpState{
		hp:       map[int32]int32{},
		me:       pvpTeam{Pets: []pvpPet{{PetID: 1, Hp: 400}, {PetID: 2, Hp: 350}, {PetID: 3, Hp: 300}}},
		meActive: 1,
	}
	// 出战宠未同步时按上限占位。
	pvpFillActiveHp(st, &st.me, st.meActive)
	if st.hp[1] != 400 {
		t.Fatalf("active hp = %d, want 400", st.hp[1])
	}
	// 换宠后,旧宠的最后血量仍保留在场下;新出战宠补上限。
	st.meActive = 2
	pvpFillActiveHp(st, &st.me, st.meActive)
	if st.hp[1] != 400 || st.hp[2] != 350 {
		t.Fatalf("hp after switch = %+v", st.hp)
	}
	// 从未上场过的场下宠不应被填成满血。
	if _, ok := st.hp[3]; ok {
		t.Fatalf("bench pet should stay unknown: %+v", st.hp)
	}
}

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
