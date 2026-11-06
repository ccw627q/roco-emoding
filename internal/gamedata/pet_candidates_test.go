package gamedata

import "testing"

func TestPetBaseCandidates(t *testing.T) {
	db, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	has := func(list []PetBaseCandidate, id uint32) bool {
		for _, c := range list {
			if c.ID == id {
				return true
			}
		}
		return false
	}
	// 蛋包蛋 / 噼啪鸟的实测个体值应出现在候选中。
	if got := db.PetBaseCandidates(40, 2629, 6); !has(got, 3808) {
		t.Fatalf("40cm/2629g candidates missing 蛋包蛋: %+v", got)
	}
	if got := db.PetBaseCandidates(214, 123343, 6); !has(got, 3444) {
		t.Fatalf("214cm/123343g candidates missing 噼啪鸟: %+v", got)
	}
	// 候选数量受 limit 限制，且不会为空。
	if got := db.PetBaseCandidates(21, 1913, 6); len(got) == 0 || len(got) > 6 {
		t.Fatalf("21cm/1913g candidates len=%d: %+v", len(got), got)
	}
}
