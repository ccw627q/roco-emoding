package pipeline

import (
	"encoding/hex"
	"sort"
	"time"

	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gcp"
	"github.com/whoisnian/rocom-capture/internal/pet"
	"github.com/whoisnian/rocom-capture/internal/scene"
)

// opcodeStat 是单个 opcode 的扫描统计。
type opcodeStat struct {
	Opcode    uint16 `json:"opcode"`
	Name      string `json:"name"`
	S2CCount  int    `json:"s2c"`
	C2SCount  int    `json:"c2s"`
	FirstSeen int64  `json:"firstSeen"`
	LastSeen  int64  `json:"lastSeen"`
	SampleLen int    `json:"sampleLen"`
	Handled   bool   `json:"handled"`
	SampleHex string `json:"sampleHex"` // 最后一条消息的前 128 字节的十六进制,用于人工辨识 payload 结构
}

// scanner 跟踪所有见过的 opcode 的统计信息,帮助发现未处理的消息类型。
// 游戏是闭源的,无法直接拿到协议文档;通过扫描实际流量中出现的 opcode,
// 并与 pipeline 已处理的集合对比,可以暴露出潜在有用但尚未解析的消息。
type scanner struct {
	stats         map[uint16]*opcodeStat
	handled       map[uint16]bool
	lastBroadcast time.Time
}

func newScanner() *scanner {
	s := &scanner{
		stats:   make(map[uint16]*opcodeStat),
		handled: make(map[uint16]bool),
	}
	// 所有被 pipeline 显式处理的 opcode(handleScene / handlePet / handleEgg / registerLogin)。
	// 未列入此集合的 opcode 在前端标为「未处理」,便于发现潜在有用的消息。
	for _, op := range []uint16{
		// handleScene (position.go)
		scene.OpSceneMoveReq, scene.OpEnterSceneRsp, scene.OpEnterSceneFinishAck,
		scene.OpTeleportNotify, scene.OpPlayActsBatchNotify, scene.OpPlayActsNotify,
		scene.OpQueryBossNpcInfoRsp, scene.OpTeamBattleInfoQueryRsp,
		scene.OpNpcPendantInteractReq, scene.OpNpcPendantInteractRsp,
		scene.OpNpcNextActReq, scene.OpNpcNextActRsp,
		scene.OpSetNpcPosReq, scene.OpSetNpcPosRsp,
		pet.OpBattleFinishNotify, pet.OpBattleEnterNotify,
		pet.OpBattleRoundStartNotify, pet.OpBattlePrePlayNotify,
		pet.OpBattlePvpPerformNotify,
		// handlePet (pets.go)
		pet.OpPetMedalCommonRsp, pet.OpPetEvoluteRsp, pet.OpUpdatePetCollectTagRsp,
		pet.OpCrackEggRsp, pet.OpPetCatchRsp, pet.OpGoodsRewardNotify,
		pet.OpPlayerSyncNotify, pet.OpPetFreeRsp, pet.OpTogetherCatchGiftRsp,
		pet.OpGetPetInfoByPageRsp, pet.OpLoginRsp,
		// handleEgg (eggs.go)
		pet.OpCrackEggReq, pet.OpGetBagItemInfoByPageRsp, pet.OpShopBuyItemRsp,
		pet.OpUseBagItemRsp, pet.OpGetAllHatchStatusRsp,
	} {
		s.handled[op] = true
	}
	// 盒子布局区间(6272-6292)与队伍区间(524-527):由 CarriesTeam/CarriesBackpack 匹配
	for op := uint16(6272); op <= 6292; op++ {
		s.handled[op] = true
	}
	for op := uint16(524); op <= 527; op++ {
		s.handled[op] = true
	}
	return s
}

// record 记录一条消息的统计。
func (s *scanner) record(m capture.Message, name string) {
	st := s.stats[m.Opcode]
	if st == nil {
		st = &opcodeStat{
			Opcode:    m.Opcode,
			Name:      name,
			FirstSeen: m.Time.Unix(),
			Handled:   s.handled[m.Opcode],
		}
		s.stats[m.Opcode] = st
	}
	if m.Direction == gcp.S2C {
		st.S2CCount++
	} else {
		st.C2SCount++
	}
	st.LastSeen = m.Time.Unix()
	st.SampleLen = len(m.AppBody)
	// 保存前 128 字节的十六进制,便于在前端排查未处理 opcode 的 payload 结构
	n := len(m.AppBody)
	if n > 128 {
		n = 128
	}
	st.SampleHex = hex.EncodeToString(m.AppBody[:n])
}

// shouldBroadcast 返回是否到了该广播统计快照的时机(每 3 秒一次)。
func (s *scanner) shouldBroadcast(t time.Time) bool {
	if t.Sub(s.lastBroadcast) >= 3*time.Second {
		s.lastBroadcast = t
		return true
	}
	return false
}

// snapshot 返回按「未处理优先 + 总数降序」排列的统计快照。
func (s *scanner) snapshot() []opcodeStat {
	list := make([]opcodeStat, 0, len(s.stats))
	for _, st := range s.stats {
		list = append(list, *st)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Handled != list[j].Handled {
			return !list[i].Handled // 未处理排前面
		}
		return (list[i].S2CCount+list[i].C2SCount) > (list[j].S2CCount+list[j].C2SCount)
	})
	return list
}

// buildPayload 构建广播给前端的数据。
func (s *scanner) buildPayload() map[string]any {
	stats := s.snapshot()
	total, unhandled := 0, 0
	for _, st := range stats {
		total += st.S2CCount + st.C2SCount
		if !st.Handled {
			unhandled++
		}
	}
	return map[string]any{
		"stats":     stats,
		"total":     total,
		"unhandled": unhandled,
	}
}
