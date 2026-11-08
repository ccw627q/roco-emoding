package pipeline

import (
	"testing"
	"time"

	"github.com/whoisnian/rocom-capture/internal/scene"
)

// TestReconcilePets 覆盖「进别人世界再退出来」的残留:同 res 不会走 resetWilds,
// 而那些实体也再不会收到 actor_leave,只能靠进场景快照对账清掉。
func TestReconcilePets(t *testing.T) {
	now := time.Now()
	ts := &wildTracker{pets: map[uint64]*wildPet{
		11: {actorID: 11, seenAt: now.Add(-time.Minute)}, // 上一段视野(别人世界)的
		12: {actorID: 12, seenAt: now},                   // 本次快照里的
		13: {actorID: 13, seenAt: now.Add(-time.Minute)}, // 本次快照也有,刚被刷新
		14: {actorID: 14, seenAt: now.Add(-time.Hour)},   // 早已离开视野
	}}
	actors := []scene.NpcActor{{ActorID: 12}, {ActorID: 13}}
	ts.pets[13].seenAt = now // 模拟快照循环已刷新

	if !reconcilePets(ts, actors, now) {
		t.Fatal("reconcilePets 应报告有清理")
	}
	if _, ok := ts.pets[11]; ok {
		t.Error("别人世界的残留标记应被清掉")
	}
	if _, ok := ts.pets[14]; ok {
		t.Error("快照里没出现的旧标记应被清掉")
	}
	for _, id := range []uint64{12, 13} {
		if _, ok := ts.pets[id]; !ok {
			t.Errorf("本次快照确认过的 %d 不该被删", id)
		}
	}

	// 快照没带任何宠物时不该误删同一时刻刚由 AOI 补上的实体。
	ts = &wildTracker{pets: map[uint64]*wildPet{
		21: {actorID: 21, seenAt: now},
	}}
	if reconcilePets(ts, nil, now) {
		t.Error("同刻刚确认的实体不应被删")
	}
}
