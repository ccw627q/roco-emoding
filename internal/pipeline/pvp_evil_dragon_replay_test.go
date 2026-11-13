package pipeline

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/server"
	"github.com/whoisnian/rocom-capture/internal/store"
)

// 用 2026-11-13 冥古龙实测录包回放,核对伪等级逐回合序列:
// 入场 99 → 89 → 79 →(7100370 击杀+20 再扣)89 → 79 → 69(一直扣;
// wire 快照第 4 回合后冻结在 79 是阵亡不再刷新,模型按规则继续扣)。
// pcap 在 tools/tmp(不随仓库),缺失时跳过。
func TestPvpEvilDragonReplay(t *testing.T) {
	pcap := "../../tools/tmp/mingulong_20261113.pcap"
	if _, err := os.Stat(pcap); err != nil {
		t.Skip("实测 pcap 不在,跳过回放")
	}
	db, err := gamedata.Load()
	if err != nil {
		t.Fatal(err)
	}
	sto, err := store.New(filepath.Join(t.TempDir(), "replay.db"), db)
	if err != nil {
		t.Fatal(err)
	}
	defer sto.Close() // Windows 下不关句柄 TempDir 清理会失败
	p := New(sto, db, server.New(sto, server.NewHub(), db))
	eng := capture.NewEngine(8195)
	eng.Keys = sto
	go func() { _ = eng.RunOffline(pcap) }()

	var seq []int32
	lastRound := int32(-1)
	for m := range eng.Out {
		p.onPvp(m, "replay")
		st := p.conn(m.Session).pvp
		if st == nil || st.round == lastRound {
			continue
		}
		lastRound = st.round
		if lv, ok := st.evilLv[406]; ok {
			seq = append(seq, lv)
		}
	}
	want := []int32{99, 89, 79, 89, 79, 69}
	if len(seq) != len(want) {
		t.Fatalf("伪等级序列 = %v, want %v", seq, want)
	}
	for i := range want {
		if seq[i] != want[i] {
			t.Fatalf("伪等级序列 = %v, want %v", seq, want)
		}
	}
}