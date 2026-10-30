package pipeline

import (
	"sort"
	"strconv"
	"time"

	"github.com/whoisnian/rocom-capture/internal/scene"
)

// ---- 实时地图的采集物图层(矿物/植物)----
//
// 矿石/花不是 WORLD_MAP_CONF 的静态点:那两条只是玩家自定义标记的图标模板。
// 实际实体是普通场景 NPC(向阳花 50041、黄石榴石 50900-50902、洋红珊瑚 65590…),
// 由服务器在靠近时通过 0x014a 快照 / 0x0413/0x0414 AOI 通知下发,和野生宠同一套。
// NPC_CONF.genre 26=矿物、27=植物/花,gen_gamedata.py 据此生成 gather_npcs 映射。
//
// 与野生宠/陨星不同,采集物是固定节点:离开 AOI 即删除,不保留「最后所见」灰点。
// 位置取实体下发时的坐标;节点本身不会移动。
type gatherEnt struct {
	actorID uint64
	kind    string
	name    string
	pos     scene.Position
}

type gatherTracker struct {
	ents map[uint64]*gatherEnt
	res  int32
}

func newGatherTracker(res int32) *gatherTracker {
	return &gatherTracker{ents: map[uint64]*gatherEnt{}, res: res}
}

// resetGathers 换场景/传送时重置采集物观测态并推空列表(前端立刻清屏)。
func (p *Pipeline) resetGathers(conn, acc string, res int32, now time.Time) {
	p.conn(conn).gathers = newGatherTracker(res)
	p.pushGathers(conn, acc, now)
}

// observeGathers 收下实体快照/AOI 通知里的矿物/植物:进入即跟踪,离开即删除。
// snapshot=true 表示来自进场景快照(0x014a),否则是 AOI 动作通知(0x0413/0x0414)。
func (p *Pipeline) observeGathers(conn, acc string, body []byte, now time.Time, snapshot bool) {
	cs := p.conns[conn]
	if cs == nil || cs.gathers == nil {
		return
	}
	ts := cs.gathers
	changed := false

	actors := scene.ParseActorEnter(body)
	if snapshot {
		actors = scene.ParseSceneActors(body)
	}
	for _, a := range actors {
		g, ok := p.db.GatherOf(uint32(a.CfgID))
		if !ok {
			continue
		}
		if old, ok := ts.ents[a.ActorID]; ok {
			old.pos, old.kind, old.name = a.Pos, g.K, g.N
		} else {
			ts.ents[a.ActorID] = &gatherEnt{actorID: a.ActorID, kind: g.K, name: g.N, pos: a.Pos}
		}
		changed = true
	}

	for _, id := range scene.ParseActorLeave(body) {
		if _, ok := ts.ents[id]; ok {
			delete(ts.ents, id)
			changed = true
		}
	}

	if changed {
		p.pushGathers(conn, acc, now)
	}
}

// gatherMark 是推送给前端的一个采集物标记(u/v 已按底图投影,与玩家位置同一套)。
type gatherMark struct {
	ID   string  `json:"id"`   // actor_id;uint64 超出 JS 安全整数,用字符串
	Kind string  `json:"kind"` // ore / plant
	N    string  `json:"n"`    // 向阳花/黄石榴石…
	U    float64 `json:"u"`
	V    float64 `json:"v"`
	X    int32   `json:"x"`
	Y    int32   `json:"y"`
	Z    int32   `json:"z"`
}

// pushGathers 缓存并广播当前场景的采集物标记。
func (p *Pipeline) pushGathers(conn, acc string, now time.Time) {
	cs := p.conns[conn]
	if cs == nil || cs.gathers == nil {
		return
	}
	ts := cs.gathers
	marks := []gatherMark{}
	for id, g := range ts.ents {
		u, v, ok := p.db.Project(uint32(ts.res), g.pos.X, g.pos.Y)
		if !ok { // 该场景无底图:投影无从谈起,标记也就无处可画
			continue
		}
		marks = append(marks, gatherMark{
			ID: strconv.FormatUint(id, 10), Kind: g.kind, N: g.name,
			U: u, V: v, X: g.pos.X, Y: g.pos.Y, Z: g.pos.Z,
		})
	}
	// 顺序稳定(前端按 id 作 key,免得每次推送都重排 DOM)。
	sort.Slice(marks, func(i, j int) bool {
		if marks[i].ID != marks[j].ID {
			return marks[i].ID < marks[j].ID
		}
		return marks[i].Kind < marks[j].Kind
	})

	payload := map[string]any{"account": acc, "sceneResId": ts.res, "gathers": marks}
	p.srv.SetLastGathers(acc, payload)
	p.srv.Hub().Broadcast("gathers", acc, payload)
}
