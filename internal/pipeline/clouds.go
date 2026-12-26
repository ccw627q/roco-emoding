package pipeline

import (
	"sort"
	"strconv"
	"time"

	"github.com/ccw627q/roco-emoding/internal/scene"
)

// ---- 实时地图的 S6 奇遇云朵图层 ----
//
// 源自 1.120 预下载包 NPC_CONF:S6 赛季大世界奇遇为各色「冰淇淋云」与「大奇遇门」,
// 按 npc_cfg_id 直接区分颜色与类型(296001~296008)。
// 追踪方式与 S5 龙棋士一致:在 wildTracker 内维护,换场景重置、离开 AOI/清理时移除;
// 若交互后实体仍留在原地,onCloudTouch 也会将其标记为 acted 置暗。
const (
	cloudWhiteCfgID      = 296001 // S6冰淇淋-白
	cloudDualCfgID       = 296002 // S6冰淇淋-双色
	cloudBerryCfgID      = 296003 // S6冰淇淋-莓果
	cloudRainbowCfgID    = 296004 // S6冰淇淋-彩虹
	cloudDoorCfgID       = 296005 // S6大奇遇-门
	cloudNewYearCfgID    = 296006 // S6冰淇淋-新年
	cloudBigWhiteCfgID   = 296007 // S6冰淇淋-大奇遇白
	cloudBigShinyCfgID   = 296008 // S6冰淇淋-大奇遇白-异色
)

// cloudKind 返回该 npc_cfg_id 对应的 S6 奇遇云朵类型键;非 S6 奇遇云返回空串。
func cloudKind(cfgID int32) string {
	switch cfgID {
	case cloudWhiteCfgID:
		return "white"
	case cloudDualCfgID:
		return "dual"
	case cloudBerryCfgID:
		return "berry"
	case cloudRainbowCfgID:
		return "rainbow"
	case cloudDoorCfgID:
		return "door"
	case cloudNewYearCfgID:
		return "newyear"
	case cloudBigWhiteCfgID:
		return "big_white"
	case cloudBigShinyCfgID:
		return "big_shiny"
	default:
		return ""
	}
}

func isS6Cloud(a scene.NpcActor) bool { return cloudKind(a.CfgID) != "" }

type cloudEnt struct {
	actorID uint64
	logicID uint64
	cfgID   int32
	kind    string
	lv      int32
	pos     scene.Position
	seenAt  time.Time
	acted   bool
}

type cloudMark struct {
	ID    string  `json:"id"`
	CfgID int32   `json:"cfgId"`
	Kind  string  `json:"kind"`
	Lv    int32   `json:"lv,omitempty"`
	U     float64 `json:"u"`
	V     float64 `json:"v"`
	X     int32   `json:"x"`
	Y     int32   `json:"y"`
	Z     int32   `json:"z"`
	Acted bool    `json:"acted,omitempty"`
}

func trackCloud(ts *wildTracker, a scene.NpcActor, now time.Time) {
	k := cloudKind(a.CfgID)
	if old, ok := ts.clouds[a.ActorID]; ok {
		old.pos, old.seenAt = a.Pos, now
		old.logicID, old.cfgID, old.kind, old.lv = a.LogicID, a.CfgID, k, a.Lv
		return
	}
	ts.clouds[a.ActorID] = &cloudEnt{
		actorID: a.ActorID, logicID: a.LogicID, cfgID: a.CfgID, kind: k, lv: a.Lv,
		pos: a.Pos, seenAt: now,
	}
}

// onCloudTouch 玩家与云朵交互(c2s 0x0137)后将其置暗(若随后离场则直接移除)。
func (p *Pipeline) onCloudTouch(conn, acc string, actorID uint64, now time.Time) {
	cs := p.conns[conn]
	if cs == nil || cs.wilds == nil {
		return
	}
	c, ok := cs.wilds.clouds[actorID]
	if !ok || c.acted {
		return
	}
	c.acted = true
	p.pushClouds(conn, acc, now)
}

func (p *Pipeline) pushClouds(conn, acc string, now time.Time) {
	cs := p.conn(conn)
	if cs == nil || cs.wilds == nil {
		return
	}
	ts := cs.wilds
	marks := make([]cloudMark, 0, len(ts.clouds))
	for _, c := range ts.clouds {
		u, v, ok := p.db.Project(uint32(ts.res), c.pos.X, c.pos.Y)
		if !ok {
			continue
		}
		marks = append(marks, cloudMark{
			ID: strconv.FormatUint(c.actorID, 10), CfgID: c.cfgID, Kind: c.kind, Lv: c.lv,
			U: u, V: v, X: c.pos.X, Y: c.pos.Y, Z: c.pos.Z,
			Acted: c.acted,
		})
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i].ID < marks[j].ID })

	payload := map[string]any{"account": acc, "sceneResId": ts.res, "clouds": marks}
	p.srv.SetLastClouds(acc, payload)
	p.srv.Hub().Broadcast("clouds", acc, payload)
}
