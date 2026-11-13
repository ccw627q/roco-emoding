package pet

import (
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

// petDataBytes 拼一份最小 PetData:gid(1)/conf_id(2)/name(3)/name_src(5)/base_conf_id(15)/add_time(32)。
// name 为空时不写该字段,与服务端实际下发一致(空 name 而非零长 bytes)。
func petDataBytes(gid, conf, base uint32, name string, nameSrc, addTime uint64) []byte {
	v := func(b []byte, n protowire.Number, x uint64) []byte {
		return protowire.AppendVarint(protowire.AppendTag(b, n, protowire.VarintType), x)
	}
	b := v(nil, 1, uint64(gid))
	b = v(b, 2, uint64(conf))
	if name != "" {
		b = protowire.AppendBytes(protowire.AppendTag(b, 3, protowire.BytesType), []byte(name))
	}
	b = v(b, 5, nameSrc)
	b = v(b, 15, uint64(base))
	return v(b, 32, addTime)
}

// catchRewardBody 按实测结构嵌套:ret_info(1).goods_reward(3).repeated GoodsItem(1).pet_data(8)。
func catchRewardBody(pd []byte) []byte {
	item := protowire.AppendBytes(protowire.AppendTag(nil, 8, protowire.BytesType), pd)
	reward := protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), item)
	ret := protowire.AppendBytes(protowire.AppendTag(nil, 3, protowire.BytesType), reward)
	return protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), ret)
}

// 服务端已改为下发空 name + name_src=PNS_MONSTER_CONF(2),名字由客户端查 PETBASE_CONF 得到。
// 实测 raw_action.pcap 里 8 只新捕宠物全是这个形状,旧的名字门槛把它们全漏掉(不入库/不记事件)。
func TestFindNewPetEmptyName(t *testing.T) {
	body := catchRewardBody(petDataBytes(97427, 300214, 3227, "", 2, 1793847991))
	pd := FindNewPet(body)
	if pd == nil {
		t.Fatal("空名字的新宠物被漏检")
	}
	if pd.GetGid() != 97427 || pd.GetConfId() != 300214 || pd.GetBaseConfId() != 3227 {
		t.Fatalf("解出的宠物不对: gid=%d conf=%d base=%d", pd.GetGid(), pd.GetConfId(), pd.GetBaseConfId())
	}
	if pd.GetAddTime() != 1793847991 {
		t.Fatalf("add_time=%d", pd.GetAddTime())
	}
}

// 旧协议(带中文名)仍要认,add_time 缺失也不影响。
func TestFindNewPetLegacyName(t *testing.T) {
	body := catchRewardBody(petDataBytes(123, 300214, 3227, "音速犬", 0, 0))
	if pd := FindNewPet(body); pd == nil || pd.GetGid() != 123 {
		t.Fatalf("带名字的宠物应命中, got %v", pd)
	}
}

// 奖励通知里混着的对手/预览快照没有 add_time,不能当成新宠物入库。
func TestFindNewPetRejectsSnapshot(t *testing.T) {
	for _, nameSrc := range []uint64{0, 2, 128075} {
		body := catchRewardBody(petDataBytes(1646, 9006, 4886, "", nameSrc, 0))
		if pd := FindNewPet(body); pd != nil {
			t.Fatalf("name_src=%d 的无 add_time 快照被误判为新宠物: gid=%d", nameSrc, pd.GetGid())
		}
	}
}

// 实测 2026-11-13 放生两只:ZonePetFreeRsp 顶层 pet_gid(2) 在 wire 上出现两次,
// 而描述符把它声明成单个 uint32——用生成消息 Unmarshal 只会留下最后一个,批量放生就漏删。
func TestParseFreeRspRepeatedGid(t *testing.T) {
	var b []byte
	for _, gid := range []uint64{102735, 102736} {
		b = protowire.AppendVarint(protowire.AppendTag(b, 2, protowire.VarintType), gid)
	}
	got := ParseFreeRsp(b)
	if len(got) != 2 || got[0] != 102735 || got[1] != 102736 {
		t.Fatalf("重复出现的 pet_gid 应全部取到, got %v", got)
	}
}

func TestParseFreeRspPackedGid(t *testing.T) {
	packed := protowire.AppendVarint(protowire.AppendVarint(nil, 102735), 102736)
	b := protowire.AppendBytes(protowire.AppendTag(nil, 2, protowire.BytesType), packed)
	got := ParseFreeRsp(b)
	if len(got) != 2 || got[0] != 102735 || got[1] != 102736 {
		t.Fatalf("packed pet_gid 应展开, got %v", got)
	}
}

// 同一份回包的 ret_info.goods_change_info 里还嵌着一份盒位快照,内含大量无关 pet_gid(2)
// 与补零占位。只认顶层字段,否则放生两只就会顺手删掉盒子里十几只无辜宠物。
func TestParseFreeRspIgnoresNestedGid(t *testing.T) {
	var snapshot []byte
	for _, gid := range []uint64{95904, 96121, 0, 0} {
		snapshot = protowire.AppendVarint(protowire.AppendTag(snapshot, 2, protowire.VarintType), gid)
	}
	change := protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), snapshot)
	gci := protowire.AppendBytes(protowire.AppendTag(nil, 4, protowire.BytesType), change)
	ret := protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), gci)
	b := protowire.AppendVarint(protowire.AppendTag(ret, 2, protowire.VarintType), 102735)
	got := ParseFreeRsp(b)
	if len(got) != 1 || got[0] != 102735 {
		t.Fatalf("嵌套盒位快照里的 gid 不能被当成放生对象, got %v", got)
	}
}