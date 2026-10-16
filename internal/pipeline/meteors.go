package pipeline

import (
	"sort"
	"strconv"
	"time"

	"github.com/whoisnian/rocom-capture/internal/scene"
)

// ---- 实时地图的陨星图层(S4 赛季「S4流星陨石」)----
//
// 陨星在捕捉精灵时随机出现,是普通 NPC 实体(npc_cfg_id=294101),带世界坐标与 npc_interact:
// option 100138=白月陨星、100139=紫月陨星(enabled 的那个即当前类型,见 scene.parseMeteorOption)。
// 实体来源与野生宠同两处:进场景/传送后的周边快照(0x014a)与移动中随 AOI 补发的动作通知
// (0x0413/0x0414 的 actor_enter)。
//
// 玩家「触碰」陨星(交互按键,c2s 0x0137 带该陨星的 actor_id)后,陨星图标在地图上**变暗**
// (acted=true),与野生宠「已离开视野」的灰点同一套视觉。陨星碰过之后仍在原地、实体继续下发,
// 故只用 acted 置暗、不撤标记;换场景/传送即清空。
const meteorStaleTTL = 4 * time.Hour

// meteorEnt 是一颗被跟踪的陨星(当前场景会话内)。
type meteorEnt struct {
	actorID uint64
	kind    int32 // scene.MeteorWhite / scene.MeteorPurple
	pos     scene.Position
	seenAt  time.Time
	acted   bool // 已触碰(交互后置暗)
	left    bool // 已离开 AOI
}

// meteorTracker 是一个连接在当前场景会话内的陨星观测态(换场景/传送即重置)。
type meteorTracker struct {
	mets map[uint64]*meteorEnt
	res  int32
}

func newMeteorTracker(res int32) *meteorTracker {
	return &meteorTracker{mets: map[uint64]*meteorEnt{}, res: res}
}

// resetMeteors 换场景/传送时重置陨星观测态并推空列表(前端随即清掉上个场景的标记)。
func (p *Pipeline) resetMeteors(conn, acc string, res int32, now time.Time) {
	p.conn(conn).meteors = newMeteorTracker(res)
	p.pushMeteors(conn, acc, now)
}

// observeMeteors 收下一个实体快照/AOI 通知里的陨星:匹配的进入即跟踪,离开转为「最后所见」。
// snapshot=true 表示来自进场景快照(0x014a),否则是 AOI 动作通知(0x0413/0x0414)。
func (p *Pipeline) observeMeteors(conn, acc string, body []byte, now time.Time, snapshot bool) {
	cs := p.conns[conn]
	if cs == nil || cs.meteors == nil {
		return
	}
	ts := cs.meteors
	changed := false

	actors := scene.ParseActorEnter(body)
	if snapshot {
		actors = scene.ParseSceneActors(body)
	}
	for _, a := range actors {
		if !a.IsMeteor() || a.MeteorKind == scene.MeteorNone {
			continue
		}
		if old, ok := ts.mets[a.ActorID]; ok { // 重新进入 AOI:复活标记(已触碰的仍保持置暗)
			old.pos, old.seenAt, old.left = a.Pos, now, false
			old.kind = a.MeteorKind
			changed = true
			continue
		}
		ts.mets[a.ActorID] = &meteorEnt{actorID: a.ActorID, kind: a.MeteorKind, pos: a.Pos, seenAt: now}
		changed = true
	}

	// 离开 AOI:不立刻抹掉,置灰保留一段时间(同野生宠的最后所见),超时由 pushMeteors 清理。
	for _, id := range scene.ParseActorLeave(body) {
		if m, ok := ts.mets[id]; ok && !m.left {
			m.left = true
			changed = true
		}
	}

	if changed {
		p.pushMeteors(conn, acc, now)
	}
}

// onMeteorTouch 处理玩家「触碰陨星」(c2s 0x0137):命中的陨星标记置暗。
func (p *Pipeline) onMeteorTouch(conn, acc string, actorID uint64, now time.Time) {
	cs := p.conns[conn]
	if cs == nil || cs.meteors == nil {
		return
	}
	m, ok := cs.meteors.mets[actorID]
	if !ok || m.acted {
		return
	}
	m.acted = true
	p.pushMeteors(conn, acc, now)
}

// meteorMark 是推送给前端的一颗陨星标记(u/v 已按底图投影,与玩家位置同一套)。
type meteorMark struct {
	ID    string  `json:"id"`             // actor_id;uint64 超出 JS 安全整数,用字符串
	Kind  int32   `json:"kind"`           // 1=白月陨星,2=紫月陨星
	U     float64 `json:"u"`
	V     float64 `json:"v"`
	X     int32   `json:"x"`
	Y     int32   `json:"y"`
	Z     int32   `json:"z"`
	Acted bool    `json:"acted,omitempty"` // 已触碰:图标置暗
	Stale bool    `json:"stale,omitempty"` // 已离开 AOI:位置是最后所见,前端置灰
}

// pushMeteors 缓存并广播当前场景的陨星标记(顺带清理过期的「最后所见」)。
// 只在成员/状态真的变了时调用:实体进出 AOI 是低频事件,不必节流。
// now 取**消息时刻**而非 time.Now()(离线回放的包时间是几小时前的,用挂钟一比就全过期了)。
func (p *Pipeline) pushMeteors(conn, acc string, now time.Time) {
	cs := p.conns[conn]
	if cs == nil || cs.meteors == nil {
		return
	}
	ts := cs.meteors
	marks := []meteorMark{}
	for id, m := range ts.mets {
		if m.left && now.Sub(m.seenAt) > meteorStaleTTL {
			delete(ts.mets, id)
			continue
		}
		u, v, ok := p.db.Project(uint32(ts.res), m.pos.X, m.pos.Y)
		if !ok { // 该场景无底图:投影无从谈起,标记也就无处可画
			continue
		}
		marks = append(marks, meteorMark{
			ID: strconv.FormatUint(m.actorID, 10), Kind: m.kind,
			U: u, V: v, X: m.pos.X, Y: m.pos.Y, Z: m.pos.Z,
			Acted: m.acted, Stale: m.left,
		})
	}
	// 顺序稳定(前端按 id 作 key,免得每次推送都重排 DOM)。
	sort.Slice(marks, func(i, j int) bool { return marks[i].ID < marks[j].ID })

	payload := map[string]any{"account": acc, "sceneResId": ts.res, "meteors": marks}
	p.srv.SetLastMeteors(acc, payload)
	p.srv.Hub().Broadcast("meteors", acc, payload)
}