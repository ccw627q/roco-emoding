package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// TestPvpPetNameFallsBackToBase 覆盖实测到的情况:对手的地绡银龙在包里
// name_src=PNS_MONSTER_CONF、name 为空,只有 base_conf_id=3801,卡片因此显示「未知」。
func TestPvpPetNameFallsBackToBase(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}

	brief := p.pvpPetBrief(&pvpPet{PetID: 406, Base: 3801, Lv: 60}, nil)
	if brief["name"] != "地绡银龙" {
		t.Fatalf("name = %v, want 地绡银龙", brief["name"])
	}

	// 服务器发了名字时以包里的名字为准,不要被库里的名字盖掉。
	brief = p.pvpPetBrief(&pvpPet{PetID: 401, Base: 3596, Name: "针叶巡林"}, nil)
	if brief["name"] != "针叶巡林" {
		t.Fatalf("name = %v, want 针叶巡林", brief["name"])
	}

	// base 为 0(空槽位)时保持空,不要凭空编一个名字。
	if got := p.pvpPetBrief(&pvpPet{PetID: 403}, nil)["name"]; got != "" {
		t.Fatalf("empty slot name = %v, want 空", got)
	}
}
