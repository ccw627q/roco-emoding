package pipeline

import (
	"math"
	"testing"

	"github.com/ccw627q/roco-emoding/internal/gamedata"
	"github.com/ccw627q/roco-emoding/internal/pbdesc"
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

func TestBattleAttrHP(t *testing.T) {
	cases := []struct {
		name string
		vals []int32
		want int32
	}{
		{"normal eel", []int32{403, 312, 2500, 2000, 379, 379, 8, 3, 1, 758, 758}, 758},
		{"shiny eel >1000", []int32{403, 312, 2500, 2000, 379, 379, 8, 3, 1, 1137, 1137}, 1137},
		{"fallback", []int32{390, 0}, 390},
	}
	for _, c := range cases {
		if got := lastBattleAttrHP(c.vals); got != c.want {
			t.Errorf("%s: lastBattleAttrHP = %d, want %d", c.name, got, c.want)
		}
	}
	cases2 := []struct {
		ratio     float64
		wantProb  float64
		wantValid bool
		wantState string
	}{
		{0.72, 0, false, "impossible"},
		{0.85, 0, true, "normal"},
		{1.05, 0, true, "normal"},
		{1.20, 0.25, true, "suspect"},
		{1.32, 0.7, true, "shiny"},
		{1.58, 1, true, "shiny"},
		{1.90, 0, false, "abnormal"},
	}
	for _, c := range cases2 {
		gotProb, gotValid, gotState := shellShinyInference(c.ratio)
		if math.Abs(gotProb-c.wantProb) > 0.001 || gotValid != c.wantValid || gotState != c.wantState {
			t.Errorf("shellShinyInference(%v) = (%v,%v,%q), want (%v,%v,%q)",
				c.ratio, gotProb, gotValid, gotState, c.wantProb, c.wantValid, c.wantState)
		}
	}
}

// TestMeteorProb 覆盖删掉绝对血量阈值后的最终依据。
func TestMeteorProb(t *testing.T) {
	cases := []struct {
		name string
		mut  int32
		base int32
		want any
	}{
		{"破壳后异色", 1, 3506, 1.0},
		{"破壳后普通花怨鳗(外壳 758,旧阈值会误判 100%)", 0, 3506, 0.0},
		{"未破壳,外观未下发", 0, 0, nil},
	}
	for _, c := range cases {
		if got := meteorProb(c.mut, c.base); got != c.want {
			t.Errorf("%s: meteorProb(%d,%d) = %v, want %v", c.name, c.mut, c.base, got, c.want)
		}
	}
}

func TestDisplayedMeteorType(t *testing.T) {
	st := &meteorState{isMeteor: true, enemyBlood: 6} // 混乱·地
	if got := displayedMeteorType(st, "shiny"); got != "异色" {
		t.Errorf("inferred shiny type = %q, want 异色", got)
	}
	if got := displayedMeteorType(st, "suspect"); got != "混乱·地" {
		t.Errorf("suspect type = %q, want 混乱·地", got)
	}
	st.enemyMut = 1
	if got := displayedMeteorType(st, "shiny"); got != "异色" {
		t.Errorf("exact shiny type = %q, want 异色", got)
	}
	st.enemyMut, st.enemyBase = 0, 3810
	if got := displayedMeteorType(st, "shiny"); got != "混乱·地" {
		t.Errorf("post-break normal type = %q, want 混乱·地", got)
	}
}

func TestFilterShellCandidatesByHP(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	// 图中异色花怨鳗:68cm/3974g/草系,Lv43,外壳 1173,温顺(HP中性)。
	cands := db.PetShellCandidates(68, 3974, []int32{8, 3}, 6)
	if len(cands) == 0 || cands[0].ID != 3506 {
		t.Fatalf("shell candidates = %+v, want 花怨鳗 first", cands)
	}
	info := candidateShellInfo(db, cands[0], 43, 1173, 17)
	if !info.OK || info.State != "shiny" || math.Abs(info.Ratio-1.579) > 0.01 {
		t.Fatalf("eel info = %+v, want shiny ratio 1.58", info)
	}
	got := filterShellCandidates(cands, db, 43, 1173, 17)
	hasEel, hasMeow := false, false
	for _, c := range got {
		if c.ID == 3506 {
			hasEel = true
		}
		if c.ID == 3001 {
			hasMeow = true
		}
	}
	if !hasEel || hasMeow {
		t.Fatalf("filtered candidates = %+v, want 花怨鳗 kept and 喵喵 removed", got)
	}
}

// TestRankShellCandidatesTableFirst 覆盖小剪影/小灵面体型重叠时的假异色:
// 小灵面区间更窄排在前,但它的估算基准偏低,会把普通小剪影算成 1.5 倍。
func TestRankShellCandidatesTableFirst(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	cands := db.PetShellCandidates(50, 400, []int32{17}, 6)
	if len(cands) < 2 || cands[0].ID != 3060 {
		t.Fatalf("size candidates = %+v, want 小灵面 first before ranking", cands)
	}
	// 普通小剪影 Lv43 外壳 434:排序后应换成小剪影,且判为普通。
	ranked := rankShellCandidates(cands, db, 43, 434, 0)
	if ranked[0].ID != 3818 {
		t.Fatalf("ranked first = %+v, want 小剪影 3818", ranked[0])
	}
	if info := candidateShellInfo(db, ranked[0], 43, 434, 0); info.State != "normal" {
		t.Fatalf("normal 小剪影 info = %+v, want state normal", info)
	}
	if got := filterShellCandidates(ranked, db, 43, 434, 0); len(got) != 1 || got[0].ID != 3818 {
		t.Fatalf("filtered = %+v, want only 小剪影", got)
	}
	// 异色小剪影 Lv43 外壳 651:同样换成小剪影,且判为异色。
	if ranked := rankShellCandidates(cands, db, 43, 651, 0); ranked[0].ID != 3818 {
		t.Fatalf("ranked first = %+v, want 小剪影 3818", ranked[0])
	}
	// 真实小灵面 Lv43 外壳 245:表里没有对得上的形态,保持按体型排序。
	if ranked := rankShellCandidates(cands, db, 43, 245, 0); ranked[0].ID != 3060 {
		t.Fatalf("ranked first = %+v, want 小灵面 3060 kept", ranked[0])
	}
	// 异色花怨鳗不受影响:表内异色基准仍然坐庄。
	eels := db.PetShellCandidates(68, 3974, []int32{8, 3}, 6)
	if ranked := rankShellCandidates(eels, db, 43, 1137, 17); ranked[0].ID != 3506 {
		t.Fatalf("eel ranked first = %+v, want 花怨鳗 3506", ranked[0])
	}
}

// TestFilterShellCandidatesDropsTooLow 覆盖 26cm/2552g/Lv43/逞强/外壳 288 这只盒子:
// 菇菇丁体型略窄排前,但 288 只有它基准的 0.72 倍,连 HP- 下限都不到,应被剔除。
func TestFilterShellCandidatesDropsTooLow(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	cands := db.PetShellCandidates(26, 2552, []int32{8}, 6)
	if len(cands) != 2 || cands[0].ID != 3378 || cands[1].ID != 3799 {
		t.Fatalf("size candidates = %+v, want 菇菇丁 first then 地银链", cands)
	}
	// 逞强 = 生命-(×0.818):地银链表值 326 → 基准 267,288 落在正常档。
	low := candidateShellInfo(db, cands[0], 43, 288, 5)
	if low.State != "impossible" || low.Valid {
		t.Fatalf("菇菇丁 info = %+v, want impossible/invalid", low)
	}
	ok := candidateShellInfo(db, cands[1], 43, 288, 5)
	if ok.State != "normal" || math.Abs(ok.Ratio-1.080) > 0.01 {
		t.Fatalf("地银链 info = %+v, want normal ratio 1.08", ok)
	}
	got := filterShellCandidates(cands, db, 43, 288, 5)
	if len(got) != 1 || got[0].ID != 3799 {
		t.Fatalf("filtered = %+v, want only 地银链", got)
	}
	// 全部候选都对不上时不删,免得外壳血量估低把真身也剔掉。
	if got := filterShellCandidates(cands, db, 43, 120, 5); len(got) != len(cands) {
		t.Fatalf("all-impossible filtered = %+v, want candidates kept", got)
	}
}

// TestShellAttrPair 覆盖 battle_attr 的按下标读取(下标即 AttributeType 属性 id)与倍率分档。
func TestShellAttrPair(t *testing.T) {
	attrs := make([]int32, 97)
	attrs[attrInnerMaxHP] = 157
	attrs[attrShellShield] = 314
	inner, shield, ok := shellAttrPair(attrs)
	if !ok || inner != 157 || shield != 314 {
		t.Fatalf("shellAttrPair = (%d,%d,%v), want (157,314,true)", inner, shield, ok)
	}
	if _, _, ok := shellAttrPair(attrs[:96]); ok {
		t.Fatal("short battle_attr accepted")
	}
	cases := []struct {
		inner, shield int32
		state         string
		ok            bool
	}{
		{157, 314, "normal", true}, // 实测普通地银链
		{157, 471, "shiny", true},  // 道具改异色后的同一只
		{163, 326, "normal", true}, // 表内 41~45 基础/普通
		{163, 489, "shiny", true},  // 表内 41~45 异色
		{157, 393, "", false},      // 2.5 倍不认,交给生命表兜底
	}
	for _, c := range cases {
		state, ok := shellShinyState(float64(c.shield) / float64(c.inner))
		if state != c.state || ok != c.ok {
			t.Errorf("%d/%d -> (%q,%v), want (%q,%v)", c.shield, c.inner, state, ok, c.state, c.ok)
		}
	}
}

// TestFillBattleUnitsShellAttrs 用实测进战包的地银链外壳单位验证字段能取到:
// battle_attr 在 battle_inside_pet_info 侧,个体值在 battle_common_pet_info 侧。
func TestFillBattleUnitsShellAttrs(t *testing.T) {
	pbd, err := pbdesc.Load()
	if err != nil {
		t.Fatal(err)
	}
	md, err := pbd.Find(".Next.BattlePetInfo")
	if err != nil {
		t.Fatal(err)
	}
	insideFd, commonFd := md.Fields().ByName("battle_inside_pet_info"), md.Fields().ByName("battle_common_pet_info")
	if insideFd == nil || commonFd == nil {
		t.Fatal("battle_inside_pet_info/battle_common_pet_info field missing")
	}
	// 实测这只盒子 Lv43 内精灵生命上限 157;护盾 314=普通、471=异色。
	build := func(base int64, shield int32) protoreflect.Message {
		attrs := make([]int32, 97)
		attrs[attrInnerMaxHP], attrs[25] = 157, 157
		attrs[attrShellShield], attrs[95] = shield, shield
		m := dynamicpb.NewMessage(md)
		inside := m.Mutable(insideFd).Message()
		setScalar(inside, "base_conf_id", base)
		setInt32List(inside, "battle_attr", attrs)
		common := m.Mutable(commonFd).Message()
		setScalar(common, "base_conf_id", 9006)
		setScalar(common, "level", 43)
		setScalar(common, "height", 32)
		setScalar(common, "weight", 3136)
		return m
	}
	cases := []struct {
		name   string
		base   int64
		shield int32
		state  string
	}{
		{"异色外壳", 9006, 471, "shiny"},
		{"普通外壳", 9006, 314, "normal"},
	}
	for _, c := range cases {
		st := &meteorState{isMeteor: true}
		fillBattleUnits(st, build(c.base, c.shield))
		if st.shellInner != 157 || st.shellShield != c.shield {
			t.Fatalf("%s: shell attrs = (%d,%d), want (157,%d)", c.name, st.shellInner, st.shellShield, c.shield)
		}
		state, ok := shellShinyState(float64(st.shellShield) / float64(st.shellInner))
		if !ok || state != c.state {
			t.Fatalf("%s: ratio state = (%q,%v), want %s", c.name, state, ok, c.state)
		}
	}
	// PVP/野怪战没有 9000 系占位,不能误读我方宠物的 battle_attr。
	if _, _, ok := collectShellAttrPair(build(3799, 471)); ok {
		t.Fatal("non-star unit produced a shell attr pair")
	}
}

// TestRankShellCandidatesByInner 用真实盒子验证内部生命上限口径:
// 只按 dev 排序给 top1(真身偏差小排第一),不做硬剔(混源+拟合误差会误杀),
// 重合区真身必须仍在候选里;want[0]=期望 top1,其余=必须保留的 id。
func TestRankShellCandidatesByInner(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name          string
		h, w, lv      int32
		types         []int32
		nature, inner int32
		want          []uint32
	}{
		// 菇菇丁预测 175.5 vs 实测 152(偏 13.4%),地银链 148.2(偏 2.6%)→ top1 地银链。
		{"地银链 Lv41", 26, 2644, 41, []int32{8}, 19, 152, []uint32{3799}},
		{"地银链 Lv41 普通", 15, 1560, 41, []int32{8}, 3, 152, []uint32{3799}},
		// 异色同一只:内部生命不变,top1 同样地银链。
		{"异色地银链 Lv43", 32, 3136, 43, []int32{8}, 14, 157, []uint32{3799}},
		// 可爱猿 200.0 vs 爆焰仔 185.9:inner208 仍在爆焰仔表值+满配上限内,不能判死,保留但排后。
		{"可爱猿 Lv42", 70, 21609, 42, []int32{4}, 7, 208, []uint32{3083, 3572}},
		// 无强匹配:inner130 低于地银链表值下限 → 判死;菇菇丁走拟合保留 → top1 菇菇丁。
		{"无强匹配", 26, 2644, 41, []int32{8}, 19, 130, []uint32{3378}},
	}
	for _, c := range cases {
		in := db.PetShellCandidates(c.h, c.w, c.types, 6)
		got := rankShellCandidatesByInner(in, db, c.lv, c.nature, c.inner)
		if len(got) == 0 || got[0].ID != c.want[0] {
			t.Fatalf("%s: top1 = %+v, want top1 %d", c.name, got, c.want[0])
		}
		seen := map[uint32]bool{}
		for _, g := range got {
			seen[g.ID] = true
		}
		for _, id := range c.want {
			if !seen[id] {
				t.Fatalf("%s: missing %d in %+v", c.name, id, got)
			}
		}
	}
	// 2026-11-21 实测 A/B/C(体型重合区):保守口径下真身必须仍在候选里(不误杀)。
	// 破壳前硬滤不可靠(表/拟合混源+拟合误差与物种差同量级),靠 preBreakTop1 日志积累真值。
	keep := []struct {
		h, w, lv      int32
		types         []int32
		nature, inner int32
		trueID        uint32
	}{
		{44, 2340, 41, []int32{16, 3}, 30, 197, 3822}, // A 真身待破壳确认,呆呆铃/春团之一
		{52, 3339, 41, []int32{16, 3}, 3, 187, 3822},  // B 破壳真身呆呆铃
		{48, 2892, 43, []int32{16, 3}, 24, 187, 3822}, // C 破壳真身呆呆铃
		{72, 29585, 43, []int32{10}, 0, 165, 3209},   // 异色小翼龙场:三候选全拟合,真身须保留
	}
	for _, c := range keep {
		in := db.PetShellCandidates(c.h, c.w, c.types, 6)
		got := rankShellCandidatesByInner(in, db, c.lv, c.nature, c.inner)
		found := false
		for _, g := range got {
			if g.ID == c.trueID || (c.trueID == 3822 && g.ID == 3161) {
				found = true
			}
		}
		if !found {
			t.Fatalf("重合区误杀真身: h%d w%d got %+v", c.h, c.w, got)
		}
	}
}

func TestDragonKnightShinyRatios(t *testing.T) {
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	// 表值按 +HP 性格;实际性格为中性/HP- 时先归一化,再和实测外壳 HP 比。
	cases := []struct {
		name   string
		base   uint32
		level  int32
		hp     float64
		nature uint32
		want   float64
		state  string
	}{
		{"蟹蟹椰 shiny", 3810, 42, 657, 24, 1.561, "shiny"},
		{"缇塔 shiny", 3406, 43, 477, 25, 1.606, "shiny"},
		{"花怨鳗 shiny", 3506, 41, 1137, 8, 1.531, "shiny"},
		{"花怨鳗 normal", 3506, 41, 758, 8, 1.021, "normal"},
	}
	for _, c := range cases {
		normal, _, ok := db.DragonKnightHP(c.base, c.level)
		if !ok {
			t.Fatalf("%s: missing table", c.name)
		}
		factor := natureHPFactor(db.NatureEffect(c.nature))
		ratio := c.hp / (float64(normal) * factor)
		if math.Abs(ratio-c.want) > 0.01 {
			t.Errorf("%s ratio = %.3f, want %.3f", c.name, ratio, c.want)
		}
		if _, _, state := shellShinyInference(ratio); state != c.state {
			t.Errorf("%s state = %s, want %s", c.name, state, c.state)
		}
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

// setInt32List 按字段实际类型灌一个 int32 列表(battle_attr 是无符号枚举数组)。
func setInt32List(m protoreflect.Message, name string, vals []int32) {
	fd := m.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil || !fd.IsList() {
		return
	}
	l := m.Mutable(fd).List()
	for _, v := range vals {
		switch fd.Kind() {
		case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
			l.Append(protoreflect.ValueOfUint32(uint32(v)))
		case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
			l.Append(protoreflect.ValueOfUint64(uint64(v)))
		default:
			l.Append(protoreflect.ValueOfInt32(v))
		}
	}
}

func setBool(m protoreflect.Message, name string, v bool) {
	fd := m.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd != nil && fd.Kind() == protoreflect.BoolKind {
		m.Set(fd, protoreflect.ValueOfBool(v))
	}
}

// TestCollectShieldBreakAndNoZeroOverwrite 验证 S6 破盾协议(0x1324 child_dream_shield_break)
// 的 is_shiny / is_fantastic / is_nightmare / is_mixblood 四个标志,以及后续回合包(0x131a)
// 下发 blood_id=0 / mutation_type=0 时不会冲掉破盾已揭示的血脉。
func TestCollectShieldBreakAndNoZeroOverwrite(t *testing.T) {
	pbd, err := pbdesc.Load()
	if err != nil {
		t.Fatal(err)
	}
	perfMd, err := pbd.Find(".Next.BattlePerformInfo")
	if err != nil {
		t.Fatal(err)
	}
	petMd, err := pbd.Find(".Next.BattlePetInfo")
	if err != nil {
		t.Fatal(err)
	}
	sbFd := perfMd.Fields().ByName("child_dream_shield_break")
	if sbFd == nil {
		t.Fatal("BattlePerformInfo.child_dream_shield_break field missing")
	}

	makePerf := func(base int64, shiny, fantastic, nightmare, mixblood bool) protoreflect.Message {
		perf := dynamicpb.NewMessage(perfMd)
		sb := perf.Mutable(sbFd).Message()
		setScalar(sb, "pet_id", 401)
		setScalar(sb, "base_conf_id", base)
		setBool(sb, "is_shiny", shiny)
		setBool(sb, "is_fantastic", fantastic)
		setBool(sb, "is_nightmare", nightmare)
		setBool(sb, "is_mixblood", mixblood)
		return perf
	}
	makeRoundUnit := func(base, mut, blood int64) protoreflect.Message {
		m := dynamicpb.NewMessage(petMd)
		common := m.Mutable(petMd.Fields().ByName("battle_common_pet_info")).Message()
		setScalar(common, "base_conf_id", base)
		setScalar(common, "mutation_type", mut)
		setScalar(common, "blood_id", blood)
		setScalar(common, "level", 43)
		return m
	}

	// 1. 彩虹云破盾奇异(is_fantastic=true),紧随其后的回合包 mut=0/blood=0 不得覆盖为普通
	st := &meteorState{inBattle: true, isMeteor: true}
	sb, ok := collectShieldBreak(makePerf(3175, false, true, false, false))
	if !ok || !sb.IsFantastic || sb.BaseConfID != 3175 {
		t.Fatalf("collectShieldBreak(fantastic) = %+v, ok=%v", sb, ok)
	}
	st.enemyBase = sb.BaseConfID
	if sb.IsFantastic {
		st.enemyBlood = 24
	}
	if got := displayedMeteorType(st, ""); got != "奇异" {
		t.Fatalf("after break type = %q, want 奇异", got)
	}
	fillBattleUnits(st, makeRoundUnit(3175, 0, 0))
	if st.enemyBlood != 24 || displayedMeteorType(st, "") != "奇异" {
		t.Fatalf("after round 0-fill: blood=%d type=%q, want 24 / 奇异", st.enemyBlood, displayedMeteorType(st, ""))
	}

	// 2. 莓果云破盾污染(is_nightmare=true) -> blood=23, 回合包 mut=32/blood=0 保留 blood=23
	st2 := &meteorState{inBattle: true, isMeteor: true}
	sb2, ok := collectShieldBreak(makePerf(3175, false, false, true, false))
	if !ok || !sb2.IsNightmare {
		t.Fatalf("collectShieldBreak(nightmare) = %+v, ok=%v", sb2, ok)
	}
	st2.enemyBase = sb2.BaseConfID
	st2.enemyBlood = 23
	fillBattleUnits(st2, makeRoundUnit(3175, 32, 0))
	if st2.enemyBlood != 23 || displayedMeteorType(st2, "") != "污染" {
		t.Fatalf("nightmare after round: blood=%d type=%q, want 23 / 污染", st2.enemyBlood, displayedMeteorType(st2, ""))
	}

	// 3. 混血破盾(is_mixblood=true) 先标"混乱",回合包带出元素血脉(如 3=火)后细化为"混乱·火"
	st3 := &meteorState{inBattle: true, isMeteor: true}
	sb3, ok := collectShieldBreak(makePerf(3175, false, false, false, true))
	if !ok || !sb3.IsMixblood {
		t.Fatalf("collectShieldBreak(mixblood) = %+v, ok=%v", sb3, ok)
	}
	st3.enemyBase = sb3.BaseConfID
	st3.enemyMixblood = sb3.IsMixblood
	if got := displayedMeteorType(st3, ""); got != "混乱" {
		t.Fatalf("mixblood before elem = %q, want 混乱", got)
	}
	fillBattleUnits(st3, makeRoundUnit(3175, 0, 3))
	if got := displayedMeteorType(st3, ""); got != "混乱·火" {
		t.Fatalf("mixblood after elem=3 = %q, want 混乱·火", got)
	}

	// 4. 异色 + 奇异同现:异色最高优先且保留奇异血脉,后续 mut=32/blood=0 均不冲掉
	st4 := &meteorState{inBattle: true, isMeteor: true}
	sb4, ok := collectShieldBreak(makePerf(3175, true, true, false, false))
	if !ok || !sb4.IsShiny || !sb4.IsFantastic {
		t.Fatalf("collectShieldBreak(shiny+fantastic) = %+v, ok=%v", sb4, ok)
	}
	st4.enemyBase = sb4.BaseConfID
	st4.enemyMut = 1
	st4.enemyBlood = 24
	fillBattleUnits(st4, makeRoundUnit(3175, 32, 0))
	if st4.enemyMut != 1 || st4.enemyBlood != 24 || displayedMeteorType(st4, "") != "异色" {
		t.Fatalf("shiny+fantastic after round: mut=%d blood=%d type=%q", st4.enemyMut, st4.enemyBlood, displayedMeteorType(st4, ""))
	}
}
