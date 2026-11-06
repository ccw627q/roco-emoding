package scene

import (
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

// chessActorInfo 构造连续捕捉棋子 ActorInfo:npc(11) → {npc_base(3), npc_bonus_info(27)}。
func chessActorInfo(cfgID int32, dropDice bool) []byte {
	var nb []byte
	nb = protowire.AppendTag(nb, 1, protowire.VarintType)
	nb = protowire.AppendVarint(nb, uint64(uint32(cfgID)))

	var bonus []byte
	bonus = protowire.AppendTag(bonus, 2, protowire.VarintType) // chess_emotion_id
	bonus = protowire.AppendVarint(bonus, 105)
	bonus = protowire.AppendTag(bonus, 3, protowire.VarintType) // chess_drop_dice
	if dropDice {
		bonus = protowire.AppendVarint(bonus, 1)
	} else {
		bonus = protowire.AppendVarint(bonus, 0)
	}

	var npc []byte
	npc = protowire.AppendTag(npc, 3, protowire.BytesType)
	npc = protowire.AppendBytes(npc, nb)
	npc = protowire.AppendTag(npc, 27, protowire.BytesType)
	npc = protowire.AppendBytes(npc, bonus)

	var actor []byte
	actor = protowire.AppendTag(actor, 11, protowire.BytesType)
	actor = protowire.AppendBytes(actor, npc)
	return actor
}

func TestParseRemovedNpcLogicIDs(t *testing.T) {
	const logicID = 12541377518633192

	var npcEntry []byte
	npcEntry = protowire.AppendTag(npcEntry, 6, protowire.VarintType) // remove_npc_logic_id
	npcEntry = protowire.AppendVarint(npcEntry, logicID)

	var entry []byte
	entry = protowire.AppendTag(entry, 8, protowire.BytesType) // npc_entry_info
	entry = protowire.AppendBytes(entry, npcEntry)

	var entries []byte
	entries = protowire.AppendTag(entries, 1, protowire.BytesType) // entry_infos
	entries = protowire.AppendBytes(entries, entry)

	var change []byte
	change = protowire.AppendTag(change, 2, protowire.BytesType) // changed_entries
	change = protowire.AppendBytes(change, entries)

	var acts []byte
	acts = protowire.AppendTag(acts, 221, protowire.BytesType) // world_map_infos_change
	acts = protowire.AppendBytes(acts, change)

	var body []byte
	body = protowire.AppendTag(body, 1, protowire.BytesType) // acts
	body = protowire.AppendBytes(body, acts)

	got := ParseRemovedNpcLogicIDs(body)
	if len(got) != 1 || got[0] != logicID {
		t.Fatalf("ParseRemovedNpcLogicIDs = %v, want [%d]", got, logicID)
	}
}

func TestParseChessBonus(t *testing.T) {
	for _, tc := range []struct {
		name     string
		dropDice bool
	}{
		{name: "big", dropDice: true},
		{name: "small", dropDice: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, ok := parseActorInfo(chessActorInfo(29401, tc.dropDice))
			if !ok {
				t.Fatal("parseActorInfo failed")
			}
			if a.CfgID != 29401 {
				t.Fatalf("CfgID = %d", a.CfgID)
			}
			if a.ChessEmotionID != 105 {
				t.Fatalf("ChessEmotionID = %d", a.ChessEmotionID)
			}
			if a.ChessDropDice != tc.dropDice {
				t.Fatalf("ChessDropDice = %v, want %v", a.ChessDropDice, tc.dropDice)
			}
		})
	}
}
