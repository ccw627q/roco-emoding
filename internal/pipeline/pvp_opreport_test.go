package pipeline

import (
	"encoding/binary"
	"testing"

	"github.com/whoisnian/rocom-capture/internal/pbdesc"
)

// 0x1336 战报:字段解析 + 用换宠记录校正观战面板停留在上一只的问题。
func TestPvpRoundOpRspParse(t *testing.T) {
	db, err := pbdesc.Load()
	if err != nil {
		t.Fatal(err)
	}
	md, err := db.Find(".Next.ZoneBattleRoundOpQueryRsp")
	if err != nil {
		t.Fatal(err)
	}

	// BattleOpRecord{change_pet_op{down_pet:1, up_pet:2, round:5}}
	change := append(pbVarintField(1, 1), pbVarintField(2, 2)...)
	change = append(change, pbVarintField(3, 5)...)
	op := append(pbBytesField(2, change), pbVarintField(3, 2)...) // field3 type=CHANGE_PET
	// CliSimpleBattlePet{pet_id:1, owner_uin:222, pet_base_id:3499, name:"旧宠", side:1, level:60}
	pet1 := append(pbVarintField(1, 1), pbVarintField(2, 222)...)
	pet1 = append(pet1, pbVarintField(4, 3499)...)
	pet1 = append(pet1, pbBytesField(5, []byte("旧宠"))...)
	pet1 = append(pet1, pbVarintField(7, 1)...)
	pet1 = append(pet1, pbVarintField(8, 60)...)
	pet2 := append(pbVarintField(1, 2), pbVarintField(2, 222)...)
	pet2 = append(pet2, pbVarintField(4, 3499)...)
	pet2 = append(pet2, pbBytesField(5, []byte("新宠"))...)
	pet2 = append(pet2, pbVarintField(7, 1)...)
	pet2 = append(pet2, pbVarintField(8, 60)...)

	body := append(pbBytesField(2, op), pbBytesField(3, pet1)...)
	body = append(body, pbBytesField(3, pet2)...)
	msg := pbdesc.New(md)
	if err := protoUnmarshalDynamic(body, msg); err != nil {
		t.Fatal(err)
	}
	pets, changes := parsePvpRoundReport(msg)
	if len(pets) != 2 || len(changes) != 1 {
		t.Fatalf("解析结果不符: pets=%+v changes=%+v", pets, changes)
	}
	if pets[0].PetID != 1 || pets[0].Owner != 222 || pets[0].Base != 3499 ||
		pets[0].Name != "旧宠" || pets[0].Side != 1 || pets[0].Lv != 60 {
		t.Fatalf("simple_pets 字段解析不符: %+v", pets[0])
	}
	if changes[0].Down != 1 || changes[0].Up != 2 || changes[0].Round != 5 {
		t.Fatalf("change_pet_op 解析不符: %+v", changes[0])
	}
}

func TestPvpApplyRoundReport(t *testing.T) {
	// 观战中双方 Uin 未知、敌方还停在第 1 只:战报的 owner 反填归属,
	// change 记录把第 2 只设为出战并补入队伍。
	st := &pvpState{
		spectating: true,
		foe:        pvpTeam{Pets: []pvpPet{{PetID: 1, Name: "旧宠"}}},
		foeActive:  0, // 中途观战:实时包还没给出出战宠
		hp:         map[int32]int32{},
	}
	pets := []pvpReportPet{
		{PetID: 1, Owner: 222, Side: 1, Name: "旧宠"},
		{PetID: 2, Owner: 222, Side: 1, Name: "新宠", Base: 3499, Lv: 60},
		{PetID: 3, Owner: 222, Side: 1, Name: "替补", Base: 3500, Lv: 60},
	}
	changes := []pvpReportChange{{Down: 1, Up: 2, Round: 5}}
	if !pvpApplyRoundReport(st, pets, changes) {
		t.Fatal("战报应产生变化")
	}
	if st.foe.Uin != 222 {
		t.Fatalf("应由 owner_uin 反填敌方 uin: %d", st.foe.Uin)
	}
	if st.foeActive != 2 {
		t.Fatalf("应把换上的宠设为出战: %d", st.foeActive)
	}
	if u := findPvpPet(st.foe, 2); u == nil || u.Name != "新宠" || u.Base != 3499 || u.Lv != 60 {
		t.Fatalf("换上的宠未正确入册: %+v", u)
	}
	if findPvpPet(st.foe, 1) == nil {
		t.Fatal("换下的宠应保留在队伍里")
	}
	if findPvpPet(st.foe, 3) == nil {
		t.Fatal("战报里的替补应按 side 归入敌方")
	}

	// 已入册的 pet_id 不跨侧搬迁:即使战报写另一侧,仍保留原归属。
	st2 := &pvpState{
		me:  pvpTeam{Uin: 111, Pets: []pvpPet{{PetID: 7}}},
		foe: pvpTeam{Uin: 222},
	}
	pets2 := []pvpReportPet{{PetID: 7, Owner: 222, Side: 1, Name: "已在对面"}}
	if pvpApplyRoundReport(st2, pets2, nil) {
		t.Fatal("仅补身份且已入册时不应改动归属")
	}
	if findPvpPet(st2.me, 7) == nil || findPvpPet(st2.foe, 7) != nil {
		t.Fatal("已入册的宠不应被搬到另一侧")
	}

	// items 乱序时按 round 重排,最近一次换宠(round 6)才是当前出战。
	st3 := &pvpState{
		spectating: true,
		foe:        pvpTeam{Uin: 222, Pets: []pvpPet{{PetID: 1}}},
		foeActive:  0,
	}
	pets3 := []pvpReportPet{
		{PetID: 1, Owner: 222, Side: 1},
		{PetID: 2, Owner: 222, Side: 1},
		{PetID: 3, Owner: 222, Side: 1},
	}
	changes3 := []pvpReportChange{
		{Down: 1, Up: 3, Round: 6},
		{Down: 1, Up: 2, Round: 5},
	}
	if !pvpApplyRoundReport(st3, pets3, changes3) || st3.foeActive != 3 {
		t.Fatalf("乱序战报应按 round 以最后一次换宠为准: active=%d", st3.foeActive)
	}

	// 实时包已给出该侧出战宠时,战报历史换宠不能把面板切回上一只(Tab 不应清状态)。
	st4 := &pvpState{
		spectating: true,
		foe:        pvpTeam{Uin: 222, Pets: []pvpPet{{PetID: 1}, {PetID: 2}}},
		foeActive:  2,
	}
	pvpApplyRoundReport(st4, pets3, changes3)
	if st4.foeActive != 2 {
		t.Fatalf("实时出战宠被战报覆盖: active=%d", st4.foeActive)
	}

	// 实时出战宠已阵亡等待换新时,战报的换宠仍然有效。
	st5 := &pvpState{
		spectating: true,
		foe:        pvpTeam{Uin: 222, Pets: []pvpPet{{PetID: 1}, {PetID: 2}}},
		foeActive:  1,
		foeDown:    true,
	}
	if !pvpApplyRoundReport(st5, pets3, changes3) || st5.foeActive != 3 {
		t.Fatalf("阵亡换宠未采用战报: active=%d", st5.foeActive)
	}

	// state_bits 未标阵亡、但实时血量已同步为 0 时同样允许战报补换宠。
	st6 := &pvpState{
		spectating: true,
		foe:        pvpTeam{Uin: 222, Pets: []pvpPet{{PetID: 1}, {PetID: 2}}},
		foeActive:  1,
		hp:         map[int32]int32{1: 0},
	}
	if !pvpApplyRoundReport(st6, pets3, changes3) || st6.foeActive != 3 {
		t.Fatalf("零血换宠未采用战报: active=%d", st6.foeActive)
	}
}

// pbVarint 编码 protobuf varint。
func pbVarint(v uint64) []byte {
	var b [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(b[:], v)
	return b[:n]
}

func pbVarintField(field int, v uint64) []byte {
	return append(pbVarint(uint64(field<<3|0)), pbVarint(v)...)
}

func pbBytesField(field int, data []byte) []byte {
	out := append(pbVarint(uint64(field<<3|2)), pbVarint(uint64(len(data)))...)
	return append(out, data...)
}
