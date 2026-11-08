package pipeline

import "testing"

// TestPvpNatureParsed 对手上阵宠的性格来自 battle_common_pet_info.nature
// (实测 0x1316 enemy_team 里 3596 针叶巡林 nature=2 固执;板凳槽位下发的是 0)。
func TestPvpNatureParsed(t *testing.T) {
	u := pvpPetFromLeaves([]leaf{
		{name: "pet_id", ival: 401},
		{name: "base_conf_id", ival: 3596},
		{name: "name", text: "针叶巡林"},
		{name: "level", ival: 60},
		{name: "nature", ival: 2},
	})
	if u.Nature != 2 {
		t.Fatalf("nature = %d, want 2", u.Nature)
	}
	if got := pvpPetFromLeaves([]leaf{{name: "pet_id", ival: 401}, {name: "nature", ival: 0}}).Nature; got != 0 {
		t.Fatalf("占位槽位 nature = %d, want 0", got)
	}
}

// TestPvpNatureMerge 性格只在精灵上场时才带,合并要「补上非零、不被占位覆盖」。
func TestPvpNatureMerge(t *testing.T) {
	dst := pvpTeam{Pets: []pvpPet{{PetID: 401, Base: 3596, Nature: 2}}}
	mergePvpTeam(&dst, pvpTeam{Pets: []pvpPet{{PetID: 401, Base: 3596}}})
	if dst.Pets[0].Nature != 2 {
		t.Fatalf("占位包覆盖后 nature = %d, want 2", dst.Pets[0].Nature)
	}

	dst = pvpTeam{Pets: []pvpPet{{PetID: 402, Base: 3552}}}
	mergePvpTeam(&dst, pvpTeam{Pets: []pvpPet{{PetID: 402, Base: 3552, Nature: 25}}})
	if dst.Pets[0].Nature != 25 {
		t.Fatalf("上场后 nature = %d, want 25", dst.Pets[0].Nature)
	}
}
