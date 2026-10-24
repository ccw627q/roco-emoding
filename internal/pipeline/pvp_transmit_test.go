package pipeline

import (
	"testing"

	"github.com/whoisnian/rocom-capture/internal/gamedata"
)

// 传动结算的 16 种单层情况(roco-showdown 传动指南):位序 bit0=1号位,
// 有传动的相邻技能视为整体与下一个技能交换(4→1 循环)。
func TestPvpResolveTransmissionMasks(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	a, b, c, d := int32(7070010), int32(7070030), int32(7070060), int32(7070170)
	lay := [4]int32{a, b, c, d}
	cases := []struct {
		mask int
		want [4]int32
	}{
		{0, [4]int32{a, b, c, d}},
		{1, [4]int32{b, a, c, d}},  // 1000
		{2, [4]int32{a, c, b, d}},  // 0100
		{4, [4]int32{a, b, d, c}},  // 0010
		{8, [4]int32{d, b, c, a}},  // 0001
		{10, [4]int32{d, c, b, a}}, // 0101
		{5, [4]int32{b, a, d, c}},  // 1010
		{12, [4]int32{d, b, a, c}}, // 0011
		{6, [4]int32{a, d, b, c}},  // 0110
		{3, [4]int32{c, a, b, d}},  // 1100
		{9, [4]int32{d, a, c, b}},  // 1001
		{14, [4]int32{d, a, b, c}}, // 0111
		{13, [4]int32{d, a, b, c}}, // 1011
		{11, [4]int32{d, a, b, c}}, // 1101
		{7, [4]int32{d, a, b, c}},  // 1110
		{15, [4]int32{d, a, b, c}}, // 1111
	}
	for _, tc := range cases {
		layers := map[int32]int32{}
		for i, id := range lay {
			if tc.mask&(1<<i) != 0 {
				layers[id] = 1
			}
		}
		got := p.pvpResolveTransmission(lay, layers)
		if got != tc.want {
			t.Fatalf("mask=%04b got=%v want=%v", tc.mask, got, tc.want)
		}
	}
}

// 向心力示例(指南):齿轮切开 技能传动1+特性传动1=2 层,金属噪音 特性1 层,
// 啮合传递 技能1 层,齿轮扭矩 0 层。第一层三个整体换位,第二层只剩齿轮切开。
func TestPvpResolveTransmissionCentripetal(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	u := &pvpPet{Base: 3406, Skills: []int32{7070150, 7040260, 7070170, 7070020}}
	lay := [4]int32{7070150, 7040260, 7070170, 7070020}
	layers := map[int32]int32{}
	for i, id := range lay {
		if n := p.pvpEffectiveTransmit(u, id, int32(i+1)); n > 0 {
			layers[id] = n
		}
	}
	if layers[7070150] != 2 || layers[7040260] != 1 || layers[7070170] != 1 || layers[7070020] != 0 {
		t.Fatalf("层数 = %v", layers)
	}
	want := [4]int32{7070020, 7040260, 7070150, 7070170}
	if got := p.pvpResolveTransmission(lay, layers); got != want {
		t.Fatalf("向心力结算 got=%v want=%v", got, want)
	}
}

// 主轴/锁芯位置固定:只有其余 3 个号位按循环规则结算。
func TestPvpResolveTransmissionFixedSlot(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	lay := [4]int32{7070010, 7070160, 7070060, 7070170} // 2号位主轴
	layers := map[int32]int32{7070010: 1, 7070060: 1, 7070170: 1}
	want := [4]int32{7070170, 7070160, 7070010, 7070060}
	if got := p.pvpResolveTransmission(lay, layers); got != want {
		t.Fatalf("固定号位结算 got=%v want=%v", got, want)
	}
}

// 特性传动:贪心算法/翼轴 1 号位 +1,向心力 1、2 号位 +1,机械变式不提供传动。
func TestPvpTraitTransmit(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	cases := []struct {
		base int32
		want [4]int32
	}{
		{3203, [4]int32{1, 0, 0, 0}}, // 贪心算法
		{3406, [4]int32{1, 1, 0, 0}}, // 向心力
		{3484, [4]int32{1, 0, 0, 0}}, // 翼轴
		{3410, [4]int32{0, 0, 0, 0}}, // 机械变式
	}
	for _, tc := range cases {
		u := &pvpPet{Base: tc.base}
		for i, want := range tc.want {
			if got := p.pvpTraitTransmit(u, int32(i+1)); got != want {
				t.Fatalf("base=%d pos=%d got=%d want=%d", tc.base, i+1, got, want)
			}
		}
	}
}

// 断流侧传动模拟:只有出战宠每回合结算一次;场下宠不结算。
func TestPvpTrackPositionsBlind(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	u := pvpPet{
		PetID: 22, Base: 3406, Skills: []int32{7070150, 7040260, 7070170, 7070020},
		SkillPos: map[int32]int32{7070150: 1, 7040260: 2, 7070170: 3, 7070020: 4},
	}
	st := &pvpState{}
	st.reset(1)
	st.inBattle, st.spectating = true, true
	st.round = 5
	st.foe = pvpTeam{Uin: 2, Pets: []pvpPet{u}}
	st.foeActive = 22
	// 上一回合布局快照(服务器最后下发的技能位)。
	st.posSnap[22] = map[int32]int32{7070150: 1, 7040260: 2, 7070170: 3, 7070020: 4}

	p.pvpTrackPositions(st)
	u = st.foe.Pets[0]
	if !u.PosStale {
		t.Fatal("断流侧出战宠应标记技能位模拟")
	}
	if got := u.SkillPos; got[7070020] != 1 || got[7040260] != 2 || got[7070150] != 3 || got[7070170] != 4 {
		t.Fatalf("第 1 层结算后技能位 = %v", got)
	}
	if n := st.skillPosChanges[22][7070150]; n != 1 {
		t.Fatalf("齿轮切开位置变化次数 = %d, want 1", n)
	}
	// 同一回合重复消息不再结算。
	p.pvpTrackPositions(st)
	if got := st.foe.Pets[0].SkillPos[7070020]; got != 1 {
		t.Fatalf("同一回合不应重复结算, 齿轮扭矩位置 = %d", got)
	}
	// 下一回合继续从新布局结算:向心力让 1、2 号位的技能各有 1 层,齿轮切开 1 层,
	// 三连块整体下移 1 格。
	st.round = 6
	p.pvpTrackPositions(st)
	u = st.foe.Pets[0]
	if got := u.SkillPos; got[7070170] != 1 || got[7070020] != 2 || got[7040260] != 3 || got[7070150] != 4 {
		t.Fatalf("第 6 回合结算后技能位 = %v", got)
	}
	// 场下宠不结算:换上一只替补后,原出战宠的技能位保持不变。
	st.foe.Pets = append(st.foe.Pets, pvpPet{PetID: 33, Base: 3203})
	st.foeActive = 33
	st.round = 7
	before := copyPvpPos(st.foe.Pets[0].SkillPos)
	p.pvpTrackPositions(st)
	if got := st.foe.Pets[0].SkillPos; got[7070150] != before[7070150] || got[7070020] != before[7070020] {
		t.Fatalf("场下宠不应结算传动: before=%v after=%v", before, got)
	}
}

// 服务器新鲜技能位:按位置差统计号位变化;换过技能时只重建基线不计数。
func TestPvpTrackPositionsLive(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{db: db}
	st := &pvpState{}
	st.reset(1)
	st.inBattle = true
	st.round = 3
	st.me = pvpTeam{Uin: 1, Pets: []pvpPet{{
		PetID: 11, Base: 3203, SkillPosFresh: true,
		Skills:   []int32{7070010, 7070030, 7070060, 7070170},
		SkillPos: map[int32]int32{7070010: 2, 7070030: 1, 7070060: 3, 7070170: 4},
	}}}
	st.meActive = 11
	st.posSnap[11] = map[int32]int32{7070010: 1, 7070030: 2, 7070060: 3, 7070170: 4}

	p.pvpTrackPositions(st)
	if n := st.skillPosChanges[11][7070010]; n != 1 {
		t.Fatalf("1号位技能换位次数 = %d, want 1", n)
	}
	if u := st.me.Pets[0]; u.PosStale {
		t.Fatal("服务器新鲜下发不应标记模拟")
	}
	// 换了技能(借用):新技能只重建基线,原有技能位置没动就不计数。
	st.round = 4
	st.me.Pets[0].Skills = []int32{7070010, 7070030, 7070060, 7070200}
	st.me.Pets[0].SkillPos = map[int32]int32{7070010: 2, 7070030: 1, 7070060: 3, 7070200: 4}
	p.pvpTrackPositions(st)
	if n := st.skillPosChanges[11][7070010]; n != 1 {
		t.Fatalf("换技能后不应继续计数, got %d", n)
	}
	if n := st.skillPosChanges[11][7070200]; n != 0 {
		t.Fatalf("新技能不应计数, got %d", n)
	}
}
