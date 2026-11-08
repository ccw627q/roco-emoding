package pipeline

import (
	"sort"
	"strconv"
	"time"

	"github.com/whoisnian/rocom-capture/internal/scene"
)

// ---- 实时地图的 S5 龙棋士图层 ----
//
// 龙棋士是连续捕捉玩法里的特殊 NPC(npc_cfg_id 29401/29402),不是可丢球野生宠。
// 客户端的 SceneNpc:GetBonusInfoDiceSize() 用 npc_bonus_info.chess_drop_dice 决定模型缩放:
// true 走 SEASON_GLOBAL_CONFIG 45(当前 110%),false 走 46(80%)。所以这个布尔值就是
// 「大模型/必掉骰子」的权威标志,不需要等进战。
// 异色**没有**战前标志:npc_base.mutation_type 的 MDT_NPC_SHINING(256) 只代表外壳被道具染过色
// (那颗里面确实异色,2026-11-08 实测 [96]/[1]=630/210=3.000),而自然 roll 出的异色棋子根本不带
// 这个字段(同一口战斗 564/188=3.000)。只能进战按倍率判,见 meteor.go 的 shellShinyState。
const (
	chessNpcCfgID     = 29401 // 棋子-单人
	chessVisitorCfgID = 29402 // 棋子-访客
)

type chessEnt struct {
	actorID uint64
	logicID uint64
	lv      int32
	big     bool // chess_drop_dice:true=大模型(必掉骰子)
	pos     scene.Position
	seenAt  time.Time
}

type chessMark struct {
	ID  string  `json:"id"`
	Lv  int32   `json:"lv,omitempty"`
	U   float64 `json:"u"`
	V   float64 `json:"v"`
	X   int32   `json:"x"`
	Y   int32   `json:"y"`
	Z   int32   `json:"z"`
	Big bool    `json:"big"`
}

func isLongqishi(a scene.NpcActor) bool {
	return a.CfgID == chessNpcCfgID || a.CfgID == chessVisitorCfgID
}

func trackChess(ts *wildTracker, a scene.NpcActor, now time.Time) {
	if old, ok := ts.chess[a.ActorID]; ok {
		old.pos, old.seenAt = a.Pos, now
		old.logicID, old.lv, old.big = a.LogicID, a.Lv, a.ChessDropDice
		return
	}
	ts.chess[a.ActorID] = &chessEnt{
		actorID: a.ActorID, logicID: a.LogicID, lv: a.Lv, big: a.ChessDropDice,
		pos: a.Pos, seenAt: now,
	}
}

func (p *Pipeline) pushChess(conn, acc string, now time.Time) {
	cs := p.conn(conn)
	if cs == nil || cs.wilds == nil {
		return
	}
	ts := cs.wilds
	marks := make([]chessMark, 0, len(ts.chess))
	for _, c := range ts.chess {
		u, v, ok := p.db.Project(uint32(ts.res), c.pos.X, c.pos.Y)
		if !ok {
			continue
		}
		marks = append(marks, chessMark{
			ID: strconv.FormatUint(c.actorID, 10), Lv: c.lv,
			U: u, V: v, X: c.pos.X, Y: c.pos.Y, Z: c.pos.Z,
			Big: c.big,
		})
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i].ID < marks[j].ID })

	payload := map[string]any{"account": acc, "sceneResId": ts.res, "chess": marks}
	p.srv.SetLastChess(acc, payload)
	p.srv.Hub().Broadcast("chess", acc, payload)
}
