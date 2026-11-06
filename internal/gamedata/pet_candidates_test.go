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
	// 当前 S5 壳体样本:只保留一阶段真实形态,应命中噼啪鸟。
	if got := db.PetBaseCandidates(211, 115447, 6); len(got) == 0 || got[0].ID != 3444 {
		t.Fatalf("211cm/115447g candidates first=%+v", got)
	}
	for _, c := range db.PetBaseCandidates(40, 2629, 6) {
		info, ok := db.PetBase(c.ID)
		if !ok || info.Stage != 1 || !info.HandbookFirst {
			t.Fatalf("candidate %+v is not a current-handbook first stage: %+v", c, info)
		}
	}
	// 鸭吉吉国王(4012)是图鉴附加组里的剧情形态,不应进入候选。
	info, ok := db.PetBase(4012)
	if !ok {
		t.Fatal("missing story form 4012")
	}
	if info.HandbookFirst {
		t.Fatal("story form 4012 marked as handbook first stage")
	}
	h := int32((info.HeightLow + info.HeightHigh) / 2)
	w := int32((info.WeightLow + info.WeightHigh) / 2)
	for _, c := range db.PetBaseCandidates(h, w, 100) {
		if c.ID == 4012 {
			t.Fatalf("story form 4012 leaked into candidates: %+v", c)
		}
	}
}
