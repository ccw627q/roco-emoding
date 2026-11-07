package gamedata

import (
	"math"
	"testing"
)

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

func TestPetShellCandidatesAndNormalHP(t *testing.T) {
	db, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// 提塔一阶体型 + 机械系,应唯一命中 3406。
	got := db.PetShellCandidates(70, 41700, []int32{19}, 6)
	if len(got) == 0 || got[0].ID != 3406 {
		t.Fatalf("tita shell candidates = %+v", got)
	}
	if got[0].HP != 73 {
		t.Fatalf("tita candidate HP = %d, want 73", got[0].HP)
	}
	// 花怨鳗一阶体型 + 石/草系,应命中 3506(喵喵同系但体型契合度更低)。
	eel := db.PetShellCandidates(65, 3625, []int32{8, 3}, 6)
	if len(eel) == 0 || eel[0].ID != 3506 {
		t.Fatalf("eel shell candidates = %+v", eel)
	}

	// 拟合基准:花怨鳗 lv41 正常约 720,异色 1137 约 1.58x;
	// 提塔 lv43 正常约 350,异色 477 约 1.36x。
	eelBase := NormalShellHP(232, 41)
	if math.Abs(eelBase-720.1) > 5 {
		t.Fatalf("花怨鳗 normal shell HP = %.1f, want ~720", eelBase)
	}
	if ratio := 1137 / eelBase; ratio < 1.45 || ratio > 1.75 {
		t.Fatalf("花怨鳗 shiny ratio = %.2f, want ~1.58", ratio)
	}
	titaBase := NormalShellHP(73, 43)
	if math.Abs(titaBase-350.1) > 5 {
		t.Fatalf("提塔 normal shell HP = %.1f, want ~350", titaBase)
	}
	if ratio := 477 / titaBase; ratio < 1.25 || ratio > 1.5 {
		t.Fatalf("提塔 shiny ratio = %.2f, want ~1.36", ratio)
	}
}

func TestDragonKnightHPTable(t *testing.T) {
	db, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		base          uint32
		level         int32
		normal, shiny uint32
	}{
		{3810, 42, 463, 694},  // 蟹蟹椰 41~45
		{3406, 43, 363, 544},  // 缇塔 41~45
		{3506, 41, 817, 1225}, // 花怨鳗 41~45
	}
	for _, c := range cases {
		n, s, ok := db.DragonKnightHP(c.base, c.level)
		if !ok || n != c.normal || s != c.shiny {
			t.Fatalf("DragonKnightHP(%d,%d) = (%d,%d,%v), want (%d,%d,true)",
				c.base, c.level, n, s, ok, c.normal, c.shiny)
		}
	}
	if _, _, ok := db.DragonKnightHP(3506, 50); ok {
		t.Fatal("out-of-band level should not return table HP")
	}
}
