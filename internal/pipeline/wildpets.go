package pipeline

import (
	"sort"
	"strconv"
	"time"

	"github.com/ccw627q/roco-emoding/internal/gamedata"
	"github.com/ccw627q/roco-emoding/internal/pet"
	"github.com/ccw627q/roco-emoding/internal/scene"
)

// ---- 实时地图的野生宠物图层(见 docs/data.md 3.5)----
//
// 大世界的野生宠物是普通 NPC 实体(ActorInfo),个体属性就挂在 npc_base 上:身高、体重、嗓音、
// 变异(mutation_type)、炫彩(glass_info)——**捕捉后这些原样进 PetData**(2026-08-02 用捕捉
// 珀尔鼬/友爱天天的 pcap 逐字段核对过),所以丢球之前就能筛。实体来源与星星同两处:进场景/传送后的周边快照(0x014a)
// 与移动中随 AOI 补发的动作通知(0x0413/0x0414 的 actor_enter)。
//
// **下发范围**:普通野生宠是水平 80m 的圆(高度不计,走到 88-90m 才收到 actor_leave),首领 150/200m;
// 跨进边界到实体真正下发另有滞后(中位 6.3s、最大 47s),故「附近没标记」不等于「附近没有」。
// 见 docs/data.md 3.7。
//
// 只跟踪**可丢球捕捉**的所有野生宠(非可丢球类的 NPC/采集物/星星都没有身高体重):
//   - 炫彩(glass_info.glass_type != GT_NULL,等价于 mutation_type 的 MDT_GLASS 位);
//   - 异色(mutation_type 的 MDT_SHINING 位);
//   - 污染(mutation_type 的 MDT_CHAOS 家族);这类丢球即进战斗,打完才解除污染;
//   - 嗓音拉满(voice >= 96);高分直接透传给前端,奖牌筛选在前端按 voice/weightPct 现算。
//
// 每个实体下发都至少带 `wild` 标签——「全部野生」图层与「稀有提醒」都在前端按这个筛。
//
// 炫彩不另按 mutation 位判:两者严格等价(全部 pcap 363 只变异宠物零反例),
// 用 glass_info 还能顺带说出是哪一种炫彩。MDT_VACANT(空缺态)客户端自己都不出变异标,忽略。
//
// **标记位置是实体下发时的位置,之后不再更新**:野生宠的 AI 跑在客户端(NpcBase.is_server_ai
// 为假),它在刷新点附近的溜达根本不过网——16 份 pcap 里 server_move 只出现 1 次、client_move
// 全是玩家 avatar,没有一条属于野生宠。故位置≈刷新点,误差是它自己绕的那几米。
const (
	wildVoiceMax = 100 // 嗓音上限(PET_GLOBAL_CONFIG.pet_voice_high)
	// 出 AOI 后「最后所见」的灰点还留多久(超时由 pushWilds 顺手丢弃)。取 4 小时是为了
	// 让灰点当作「本次上线在这一带见过什么」的备忘:野生宠刷新周期远长于几分钟,隔一阵回来
	// 多半还在。灰点不会无限堆积——换场景/传送即清空,自己捉走的当场撤。
	wildStaleTTL = 4 * time.Hour
)

// wildPet 是一只被跟踪的野生宠物(当前场景会话内)。
type wildPet struct {
	actorID    uint64
	cfgID      int32
	lv         int32
	height     int32
	weight     int32
	voice      int32
	mutation   int32
	glassType  int32
	glassValue int32
	shiny      bool            // 异色(NPC_REFRESH_CONTENT_CONF.is_bonus_shining)
	pollution  bool            // 污染(NPC_REFRESH_CONTENT_CONF.custom_mutation_type)
	refreshID  int32           // npc_content_cfg_id(调试用,查 NPC_REFRESH_CONTENT_CONF)
	rawFields  map[int32]int64 // npc_base 所有 varint 字段(调试用)
	pos        scene.Position
	seenAt     time.Time // 最近一次确认它还在 AOI 里的时刻
	tleft      bool      // 已离开 AOI
	left       bool      // 已离开 AOI:标记转为「最后所见」,置灰显示,wildStaleTTL 后丢弃
}

// wildTracker 是一个连接在当前场景会话内的野生宠物/花种观测态(换场景/传送即重置)。
type wildTracker struct {
	pets    map[uint64]*wildPet   // 可丢球捕捉的野生宠物(见 wildMatch)
	flowers map[uint64]*flowerEnt // 花种稀兽植物:带身高体重但不可丢球的,见 isFlower / pushFlowers
	chess   map[uint64]*chessEnt  // S5 连续捕捉龙棋士(29401/29402),见 chess.go
	clouds  map[uint64]*cloudEnt  // S6 奇遇云朵(296001~296008),见 clouds.go
	res     int32
}

func newWildTracker(res int32) *wildTracker {
	return &wildTracker{
		pets:    map[uint64]*wildPet{},
		flowers: map[uint64]*flowerEnt{},
		chess:   map[uint64]*chessEnt{},
		clouds:  map[uint64]*cloudEnt{},
		res:     res,
	}
}

// wildMatch 报告该实体是否是要标出的野生宠物。两道闸各有分工:
//   - IsWildPet:实体自带身高体重 ⇒ 是一只宠物实体(静态 NPC/采集物/星星都没有这两项);
//   - NpcPetBase:该 NPC 在**可丢球捕捉**清单里 ⇒ 是野外能抓的,不是家园里摆着的自己的宠物
//     (实测家园场景的宠物 NPC——幽星光 710346、鸭吉吉 710012 等——同样带身高体重叫声,
//     只靠第一道闸会把它们也标出来;它们的 NPC_CONF 没有 throwing_interact_type)。
func (p *Pipeline) wildMatch(a scene.NpcActor) bool {
	if !a.IsWildPet() || len(wildKinds(a, p.db.IsBonusShining(a.RefreshID), p.db.IsPollutionRefresh(a.RefreshID))) == 0 {
		return false
	}
	_, catchable := p.db.NpcPetBase(uint32(a.CfgID))
	return catchable
}

// wildKinds 返回该实体命中的类别键;一只可同时命中多类。前端 WILD_LAYERS 的每个开关
// 覆盖其中一个或多个(异色/炫彩合成一个开关),悬浮提示则仍按这里的细粒度分开说。
//
// 所有可丢球野生宠一律打 `wild` 基础标签——「全部野生」图层就靠它,评分奖项(大块头/小不点
// /婉转声/粗嗓门)则由前端按 weightPct/voice 现算而非后端预判,免得奖牌加减后还得改这里。
func wildKinds(a scene.NpcActor, shiny bool, pollution bool) []string {
	out := []string{"wild"}
	// 污染判定:mutation 有 CHAOS 位(可见态)或配置表标记为污染刷新点。
	// - 固定污染 NPC(mt=2/4,refresh_type=1):mutation 直接带 CHAOS 位
	// - 草丛污染(can_trans_nightmare_blood=True):草丛 VACANT 态 mutation 只有 VACANT 位,
	//   需靠 NPC_REFRESH_CONTENT_CONF 查表补充
	isPolluted := a.IsPolluted() || pollution
	// 污染精灵不叠加异色/炫彩标签——某些刷新点同时标了 is_bonus_shining 和
	// can_trans_nightmare_blood,但污染就是污染,不该再显示异色。
	if !isPolluted {
		// 炫彩判定:用 mutation 的 MDT_GLASS 位,不靠 GlassType 值——
		// 草丛精灵没有炫彩,但 0x0138 响应可能误填 glassType,导致普通草丛精灵被标炫彩。
		if a.Mutation&scene.MutationGlass != 0 {
			out = append(out, "colorful")
		}
		if shiny {
			out = append(out, "shiny")
		}
	}
	if isPolluted {
		out = append(out, "pollution")
	}
	// 声音 ≥ 96 的个体再加个标记,留给历史遗留或第三方扩展用;新版奖牌走 MEDALS(weightPct/voice)。
	if a.Voice >= 96 {
		out = append(out, "voice96")
	}
	return out
}

// resetWilds 换场景/传送时重置野生宠物观测态并推空列表(前端随即清掉上个场景的标记)。
func (p *Pipeline) resetWilds(conn, acc string, res int32, now time.Time) {
	p.conn(conn).wilds = newWildTracker(res)
	p.pushWilds(conn, acc, now)
	p.pushChess(conn, acc, now)
	p.pushClouds(conn, acc, now)
}

// observeWilds 收下一个实体快照/AOI 通知里的野生宠物:匹配的进入即跟踪,离开转为「最后所见」。
// snapshot=true 表示来自进场景快照(0x014a),否则是 AOI 动作通知(0x0413/0x0414)。
func (p *Pipeline) observeWilds(conn, acc string, body []byte, now time.Time, snapshot bool) {
	cs := p.conns[conn]
	if cs == nil || cs.wilds == nil {
		return
	}
	ts := cs.wilds
	changed := false
	chessChanged := false
	cloudChanged := false

	actors := scene.ParseActorEnter(body)
	if snapshot {
		actors = scene.ParseSceneActors(body)
	}
	for _, a := range actors {
		// S5 龙棋士是 29401/29402 的特殊 NPC,不是可丢球野生宠;单独按 chess 图层跟踪。
		if isLongqishi(a) {
			trackChess(ts, a, now)
			chessChanged = true
		}
		// S6 奇遇云朵(296001~296008):按 npc_cfg_id 区分颜色与大奇遇门,单独按 clouds 图层跟踪。
		if isS6Cloud(a) {
			trackCloud(ts, a, now)
			cloudChanged = true
		}
		// 涂地跟的是**全部**野生宠实体(见 paintSeen):任何一只下发,都证明玩家到它之间
		// 这条线上的东西已经到手了,与它稀不稀有无关。下面的 wildMatch 才是地图标记那一套。
		// **首领除外**:它的下发距离是 150/200m 那两档(普通野生宠 80m,见 docs/data.md 3.7),
		// 拿它当凭据会把中间那段其实没下发过普通野生宠的地方也涂上。
		// 同理只认**可丢球捕捉**的(同 wildMatch 的第二道闸):家园宠、剧情/活动 NPC 也带身高体重,
		// 但它们不是野外刷出来的,下发规则未知,不该拿来当「这条线扫过了」的凭据。
		if _, catchable := p.db.NpcPetBase(uint32(a.CfgID)); a.IsWildPet() && catchable && !p.db.IsNpcBoss(uint32(a.CfgID)) {
			if cs.wildSeen == nil {
				cs.wildSeen = map[uint64]scene.Position{}
			}
			cs.wildSeen[a.ActorID] = a.Pos
		}
		// 花种稀兽植物:只在 0x0375 已确认的花种才在地图上标记和刷新目录——
		// 避免 isFlower 误判把非花种 NPC(如旋叶虫)混入地图和目录。
		if p.isFlower(a) && cs.flowerSeeds != nil {
			if _, confirmed := cs.flowerSeeds[a.ActorID]; confirmed {
				if old, ok := ts.flowers[a.ActorID]; ok {
					old.pos, old.seenAt, old.left = a.Pos, now, false
					old.glassType, old.glassValue = a.GlassType, a.GlassValue
				} else {
					ts.flowers[a.ActorID] = &flowerEnt{
						actorID: a.ActorID, cfgID: a.CfgID, lv: a.Lv,
						glassType: a.GlassType, glassValue: a.GlassValue,
						pos: a.Pos, seenAt: now,
					}
				}
				if seed, ok := cs.flowerSeeds[a.ActorID]; ok {
					seed.lv, seed.glassType, seed.glassValue = a.Lv, a.GlassType, a.GlassValue
					seed.lastSeen, seed.visible, seed.sceneResId = now, true, ts.res
				}
				changed = true
			}
		}
		if !p.wildMatch(a) {
			continue
		}
		if old, ok := ts.pets[a.ActorID]; ok { // 重新进入 AOI:复活标记
			old.pos, old.seenAt, old.left = a.Pos, now, false
			old.refreshID = a.RefreshID
			old.rawFields = a.RawFields
			if old.mutation != a.Mutation || old.glassType != a.GlassType || old.shiny != p.db.IsBonusShining(a.RefreshID) || old.pollution != p.db.IsPollutionRefresh(a.RefreshID) {
				old.mutation = a.Mutation
				old.glassType = a.GlassType
				old.glassValue = a.GlassValue
				old.shiny = p.db.IsBonusShining(a.RefreshID)
				old.pollution = p.db.IsPollutionRefresh(a.RefreshID)
			}
			changed = true
			continue
		}
		ts.pets[a.ActorID] = &wildPet{
			actorID: a.ActorID, cfgID: a.CfgID, lv: a.Lv,
			height: a.Height, weight: a.Weight, voice: a.Voice,
			mutation: a.Mutation, glassType: a.GlassType, glassValue: a.GlassValue,
			shiny:     p.db.IsBonusShining(a.RefreshID),
			pollution: p.db.IsPollutionRefresh(a.RefreshID),
			refreshID: a.RefreshID,
			rawFields: a.RawFields,
			pos:       a.Pos, seenAt: now,
		}
		changed = true
	}

	// 进场景快照(field 7)是「此刻视野里全部实体」的完整列表。进别人世界时 res 不变
	// (都是同一张大陆),所以不会走 resetWilds;而那些宠物退出后也再不会收到
	// actor_leave,标记就会永久残留。这里按快照对账:快照前收下、本次没再出现的,当场作废。
	if snapshot && reconcilePets(ts, actors, now) {
		changed = true
	}

	// 离开 AOI:不立刻抹掉,置灰保留一段时间,免得刚瞥见一只稀有的、一转身标记就没了;
	// 超过 wildStaleTTL 由 pushWilds 清理。**自己捉走的另算**(见下),那种要当场撤。
	for _, id := range scene.ParseActorLeave(body) {
		delete(cs.wildSeen, id) // 出了视野就不再从它身上涂(走廊只代表「此刻确实看得见」)
		if w, ok := ts.pets[id]; ok && !w.left {
			w.left = true
			changed = true
		}
		// 龙棋士清理/收走后要立刻从地图消失,不像野生宠保留「最后所见」。
		if _, ok := ts.chess[id]; ok {
			delete(ts.chess, id)
			chessChanged = true
		}
		if _, ok := ts.clouds[id]; ok {
			delete(ts.clouds, id)
			cloudChanged = true
		}
		// 花种稀兽植物离开 AOI:从地图标记移除,但在目录里保留并标记「不可见」
		// (目录是跨场景累积的发现清单,即使当前不在视野也该留着,供 /flower-seed 卡片展示)。
		if _, ok := ts.flowers[id]; ok {
			delete(ts.flowers, id)
			if seed, ok2 := cs.flowerSeeds[id]; ok2 {
				seed.visible, seed.lastSeen = false, now
			}
			changed = true
		}
	}

	// 自己丢球捉走的:实体不是「走远了」而是真没了,标记当场撤掉,不留灰点。
	// (捕捉失败的 act 同样会来,带 is_catch_success=false,ParseCaughtByThrow 已挡掉。)
	for _, id := range scene.ParseCaughtByThrow(body) {
		delete(cs.wildSeen, id)
		if _, ok := ts.pets[id]; ok {
			delete(ts.pets, id)
			changed = true
		}
		if _, ok := ts.chess[id]; ok {
			delete(ts.chess, id)
			chessChanged = true
		}
		if _, ok := ts.clouds[id]; ok {
			delete(ts.clouds, id)
			cloudChanged = true
		}
	}

	// 世界地图清理 NPC 不一定带 actor_leave;remove_npc_logic_id 同样要撤掉棋子/云朵标记。
	for _, logicID := range scene.ParseRemovedNpcLogicIDs(body) {
		for id, c := range ts.chess {
			if c.logicID == logicID {
				delete(ts.chess, id)
				chessChanged = true
			}
		}
		for id, c := range ts.clouds {
			if c.logicID == logicID {
				delete(ts.clouds, id)
				cloudChanged = true
			}
		}
	}

	// 新看到的宠物 = 新的方向,当场涂一次(玩家可能站着不动,等不到下一个移动包)。
	p.paintSeen(conn, acc, cs.res, nil)

	if changed {
		p.pushWilds(conn, acc, now)
		p.pushFlowers(conn, acc, now)
		p.pushFlowerSeeds(conn, acc, now)
	}
	if chessChanged {
		p.pushChess(conn, acc, now)
	}
	if cloudChanged {
		p.pushClouds(conn, acc, now)
	}
}

// onBattleFinish 处理战斗结算(0x132c):被污染的野生宠丢球只是开战,结果要等这里
// (见 docs/data.md 3.5)。捉走与打死对标记是一回事——那儿已经没这只了,当场撤掉;
// 战斗期间它早已离开 AOI 被置灰,这一步把灰点也抹掉。打输/它逃跑则不在此列,灰点照旧。
func (p *Pipeline) onBattleFinish(conn, acc string, body []byte, now time.Time) {
	cs := p.conns[conn]
	if cs == nil || cs.wilds == nil {
		return
	}
	changed := false
	for _, id := range scene.ParseBattleGoneNpcs(body) {
		if _, ok := cs.wilds.pets[id]; ok {
			delete(cs.wilds.pets, id)
			changed = true
		}
	}
	// 新看到的宠物 = 新的方向,当场涂一次(玩家可能站着不动,等不到下一个移动包)。
	p.paintSeen(conn, acc, cs.res, nil)

	if changed {
		p.pushWilds(conn, acc, now)
	}
}

// wildMark 是推送给前端的一只野生宠物标记(u/v 已按底图投影,与玩家位置同一套)。
type wildMark struct {
	ID     string   `json:"id"`            // actor_id;uint64 超出 JS 安全整数,用字符串
	Name   string   `json:"n"`             // 形态名(珀尔鼬…);表里查不到时为空
	Img    string   `json:"img,omitempty"` // 头像相对路径 HeadIcon/<n>.webp
	Kinds  []string `json:"kinds"`         // 命中的类别:colorful / shiny / pollution / voice
	U      float64  `json:"u"`
	V      float64  `json:"v"`
	X      int32    `json:"x"`
	Y      int32    `json:"y"`
	Z      int32    `json:"z"`
	Lv     int32    `json:"lv,omitempty"`
	Voice  *int32   `json:"voice,omitempty"`
	Height int32    `json:"height,omitempty"`
	Weight int32    `json:"weight,omitempty"`
	// 体重在本形态取值范围内的百分位(0-100),与宠物列表/事件页的「W xx%」同一口径
	// (pet.SizePercentile);形态范围缺失时为 nil。
	WeightPct *float64 `json:"weightPct,omitempty"`
	Glass     string   `json:"glass,omitempty"`    // 炫彩外观描述(暗夜拾光 / 四角星·亮X暗 - 浅紫橙);空=非炫彩
	Mutation  int32    `json:"mutation,omitempty"` // 原始 mutation_type 位标志(排查用)
	Stale     bool     `json:"stale,omitempty"`    // 已离开 AOI:位置是最后所见,前端置灰
	// 调试字段(omitempty,正常使用不受影响):
	CfgID      int32            `json:"cfgId,omitempty"`      // npc_cfg_id
	RefreshID  int32            `json:"refreshId,omitempty"`  // npc_content_cfg_id,查 NPC_REFRESH_CONTENT_CONF
	GlassType  int32            `json:"glassType,omitempty"`  // 原始 glass_type(0=无,1=普通炫彩,2=隐藏炫彩)
	GlassValue int32            `json:"glassValue,omitempty"` // 原始 glass_value
	RawFields  map[string]int64 `json:"rawFields,omitempty"`  // 调试:npc_base 所有 varint 字段(字段号转字符串,避免 JS 数字问题)
}

// reconcilePets 按进场景快照对账野生宠物:早于本次快照收下、且没出现在快照里的实体一律作废。
// seenAt 等于本次时刻的是刚在这条快照里确认过的,保留;这样换世界/换实例不会留下旧视野的点。
func reconcilePets(ts *wildTracker, actors []scene.NpcActor, now time.Time) bool {
	inSnap := make(map[uint64]bool, len(actors))
	for _, a := range actors {
		inSnap[a.ActorID] = true
	}
	removed := false
	for id, w := range ts.pets {
		if w.seenAt.Before(now) && !inSnap[id] {
			delete(ts.pets, id)
			removed = true
		}
	}
	return removed
}

// pushWilds 缓存并广播当前场景的野生宠物标记(顺带清理过期的「最后所见」)。
// 只在成员/状态真的变了时调用:实体进出 AOI 是低频事件,不必节流。
// now 取**消息时刻**而非 time.Now():离线回放的包时间是几小时前的,用挂钟一比就全过期了。
func (p *Pipeline) pushWilds(conn, acc string, now time.Time) {
	cs := p.conns[conn]
	if cs == nil || cs.wilds == nil {
		return
	}
	ts := cs.wilds
	marks := []wildMark{}
	for id, w := range ts.pets {
		if w.left && now.Sub(w.seenAt) > wildStaleTTL {
			delete(ts.pets, id)
			continue
		}
		u, v, ok := p.db.Project(uint32(ts.res), w.pos.X, w.pos.Y)
		if !ok { // 该场景无底图:投影无从谈起,标记也就无处可画
			continue
		}
		m := wildMark{
			ID: strconv.FormatUint(w.actorID, 10), U: u, V: v,
			X: w.pos.X, Y: w.pos.Y, Z: w.pos.Z,
			Lv: w.lv, Height: w.height, Weight: w.weight,
			Mutation: w.mutation, Stale: w.left,
			CfgID: w.cfgID, RefreshID: w.refreshID,
			GlassType: w.glassType, GlassValue: w.glassValue,
			Kinds: wildKinds(scene.NpcActor{CfgID: w.cfgID, Voice: w.voice, Mutation: w.mutation, GlassType: w.glassType}, w.shiny, w.pollution),
		}
		// 调试:原始字段(key 转字符串避免 JSON number 精度问题)
		if len(w.rawFields) > 0 {
			m.RawFields = make(map[string]int64, len(w.rawFields))
			for k, v := range w.rawFields {
				m.RawFields[strconv.Itoa(int(k))] = v
			}
		}
		if w.voice != 0 {
			m.Voice = &w.voice
		}
		if w.glassType != gamedata.GlassNull {
			m.Glass = p.db.GlassDesc(w.glassType, w.glassValue)
			if m.Glass == "" { // 配置里查不到(新赛季款/新色号)时至少标出是炫彩
				m.Glass = "炫彩"
			}
		}
		if base, ok := p.db.NpcPetBase(uint32(w.cfgID)); ok {
			if info, ok := p.db.PetBase(base); ok {
				m.Name = info.Name
				// 体重单位与 PetData 一致(÷1000 千克),百分位口径同宠物列表。
				m.WeightPct = pet.SizePercentile(float64(w.weight)/1000,
					float64(info.WeightLow)/1000, float64(info.WeightHigh)/1000)
			}
			// 异色个体有专属头像的就用异色版(无则 PetImageByBase 自动回退普通)。
			// 污染精灵不用异色头像——某些刷新点同时标了 is_bonus_shining,
			// 但污染就是污染,头像用普通版。
			isPolluted := scene.NpcActor{Mutation: w.mutation}.IsPolluted() || w.pollution
			useShiny := !isPolluted && (w.shiny || w.mutation&scene.MutationShiny != 0)
			m.Img = p.db.PetImageByBase(base, useShiny).Head
		}
		marks = append(marks, m)
	}
	// 顺序稳定(前端按 id 作 key,免得每次推送都重排 DOM)。
	sort.Slice(marks, func(i, j int) bool { return marks[i].ID < marks[j].ID })

	payload := map[string]any{"account": acc, "sceneResId": ts.res, "pets": marks}
	p.srv.SetLastWildPets(acc, payload)
	p.srv.Hub().Broadcast("wildpets", acc, payload)
}

// ---- 实时地图的花种稀兽植物图层 ----
//
// 花种(稀兽植物)不是「可丢球捕捉」的普通野生宠——它走到触发点就进战斗,不能对之丢球,
// 故不在 NpcPetBase 清单里;但它同样以带身高体重的 ActorInfo 形式下发(IsWildPet 为真),
// 个体属性挂在 npc_base 上:变异(mutation_type)、炫彩(glass_info)。这正是 rocom-helper
// 能「点地图花种查是不是炫彩精灵」的底层依据——**花种实体身上的 glass_info 字段,
// 就是这只花种稀兽个体的炫彩状态**(花种只有「正常 / 炫彩」,没有异色),无需捕捉即可查。
//
// 识别(见 isFlower):带身高体重、非家园、非星星、非首领、且**不可丢球**的实体。
// 识别若误标(把别的不可丢球稀兽也标进来),改用花种 cfg_id 白名单过滤。
//
// 花种交互后即进战斗/消失,不会「走远」,故离开 AOI 直接移除(见 observeWilds),
// 不像普通野生宠那样保留「最后所见」灰点。换场景/传送由 resetWilds→newWildTracker 清空。

// flowerEnt 是一只被跟踪的花种稀兽植物(当前场景会话内)。花种只有「正常 / 炫彩」两种状态,没有异色,
// 故只记录炫彩(glass)信息即可。
type flowerEnt struct {
	actorID    uint64
	cfgID      int32
	lv         int32
	glassType  int32
	glassValue int32
	endTs      uint32 // 结束时间戳(0x0338 详情包;0=未知)
	shiny      bool   // 是否炫彩(0x0338 详情包的 battle_npc_shiny)
	pos        scene.Position
	seenAt     time.Time // 最近一次确认它还在 AOI 里的时刻
	left       bool      // 已离开 AOI
}

// isFlower 报告该实体是否是要标出的花种稀兽植物。四道闸:
//   - IsWildPet:实体自带身高体重 ⇒ 是一只宠物实体(静态 NPC/采集物/星星都没有这两项);
//   - HomePet==nil:不是入住小窝的自己的宠物;
//   - !IsStar:不是眠枭之星;
//   - !IsNpcBoss:不是首领;
//   - 不在可丢球捕捉清单(NpcPetBase 第二返回值为 false)⇒ 不是野外能抓的普通野生宠,
//     剩下「带身高体重但不可丢球」的,就是花种稀兽植物。
func (p *Pipeline) isFlower(a scene.NpcActor) bool {
	if !a.IsWildPet() || a.HomePet != nil || a.IsStar() {
		return false
	}
	if p.db.IsNpcBoss(uint32(a.CfgID)) {
		return false
	}
	_, catchable := p.db.NpcPetBase(uint32(a.CfgID))
	return !catchable
}

// flowerMark 是推送给前端的一只花种稀兽植物标记(u/v 已按底图投影,与玩家位置同一套)。
// 点击它即可查它是否炫彩——该状态来自实体自身的 glass_info。花种没有异色。
type flowerMark struct {
	ID    string  `json:"id"`              // actor_id;uint64 超出 JS 安全整数,用字符串
	Name  string  `json:"n,omitempty"`     // 显示名;gamedata 无花种形态名时为空,前端回退「花种稀兽」
	CfgID int32   `json:"cfgId,omitempty"` // npc_cfg_id(后台识别/区分用)
	U     float64 `json:"u"`
	V     float64 `json:"v"`
	X     int32   `json:"x"`
	Y     int32   `json:"y"`
	Z     int32   `json:"z"`
	Lv    int32   `json:"lv,omitempty"`
	Glass string  `json:"glass,omitempty"` // 炫彩外观描述(暗夜拾光 / 四角星·亮X暗 - 浅紫橙);空=非炫彩
	EndTs uint32  `json:"endTs,omitempty"` // 结束时间戳(0x0338 详情;0=未知),前端换算剩余倒计时
	Shiny bool    `json:"shiny,omitempty"` // 是否炫彩(0x0338 详情包 battle_npc_shiny)
}

// pushFlowers 缓存并广播当前场景的花种稀兽植物标记。
// 只在 observeWilds 判定 changed 时调用:实体进出 AOI 是低频事件,不必节流。
// now 取**消息时刻**而非 time.Now()(见 pushWilds)。
func (p *Pipeline) pushFlowers(conn, acc string, now time.Time) {
	cs := p.conns[conn]
	if cs == nil || cs.wilds == nil {
		return
	}
	ts := cs.wilds
	marks := []flowerMark{}
	for _, fl := range ts.flowers {
		u, v, ok := p.db.Project(uint32(ts.res), fl.pos.X, fl.pos.Y)
		if !ok { // 该场景无底图:投影无从谈起,标记也就无处可画
			continue
		}
		m := flowerMark{
			ID:    strconv.FormatUint(fl.actorID, 10),
			CfgID: fl.cfgID,
			U:     u,
			V:     v,
			X:     fl.pos.X,
			Y:     fl.pos.Y,
			Z:     fl.pos.Z,
			Lv:    fl.lv,
			EndTs: fl.endTs,
			Shiny: fl.shiny,
		}
		if fl.glassType != gamedata.GlassNull {
			m.Glass = p.db.GlassDesc(fl.glassType, fl.glassValue)
			if m.Glass == "" { // 配置里查不到(新赛季款/新色号)时至少标出是炫彩
				m.Glass = "炫彩"
			}
		}
		marks = append(marks, m)
	}
	// 顺序稳定(前端按 id 作 key,免得每次推送都重排 DOM)。
	sort.Slice(marks, func(i, j int) bool { return marks[i].ID < marks[j].ID })

	payload := map[string]any{"account": acc, "sceneResId": ts.res, "flowers": marks}
	p.srv.SetLastFlowers(acc, payload)
	p.srv.Hub().Broadcast("flowers", acc, payload)
}

// flowerSeed 是花种稀兽植物**目录**里的一条(当前连接会话内,跨场景累积)。
// 与 flowerEnt(只活在单个场景、离开即删)不同,花种稀兽植物发现一次就记下,
// 换场景/传送不清空,供 /flower-seed 页面以卡片网格展示「我抓包至今遇见过的所有花种」。
// 花种只有「正常 / 炫彩」两种状态,没有异色,故只记 glass。
//
// 数据来源有三处,按 npc_obj_id(=场景 actor id)合并:
//   - AOI 实体通知(0x0413/0x0414/0x014a):位置、等级、glass_info(见 observeWilds);
//   - 全场景目录(0x0375 ZoneSceneQueryBossNpcInfoRsp.flower_npcs):星级/血量/petbase/结束时间
//     ——**不进 AOI 也能拿到全场景清单**(见 flowerbattle.go);
//   - 交互详情(0x0338 ZoneSceneTeamBattleInfoQueryRsp):走近后的等级/炫彩/可丢球数。
type flowerSeed struct {
	actorID         uint64
	cfgID           int32
	name            string // 显示名(经 flowerInfo 取 petbase 名;取不到回退「花种稀兽」)
	image           string // 头像相对路径(HeadIcon/...webp;空=无图,前端回退 🌸)
	lv              int32
	glassType       int32
	glassValue      int32
	petBaseID       uint32    // battle_petbase_id:花种对应精灵形态(名字/头像优先按它取)
	star            uint32    // 星级(0x0375)
	blood           uint32    // 血量/挑战次数(0x0375)
	endTs           uint32    // 结束时间戳 unix 秒(0x0375/0x0338;0=未知)
	catchQty        uint32    // 可丢球数量(0x0338)
	specSeed        uint32    // 特殊(活动)花种 id(0=普通花种)
	shiny           bool      // 是否炫彩(0x0338 的 battle_npc_shiny;未走近过则未知)
	queried         bool      // 是否已通过 0x0338 查询过(走近交互后才有炫彩/可丢球等详情)
	logicID         uint64    // npc_logic_id(逻辑id)
	selectOwnerID   uint32    // 协议下发的花种主人 id(0=未下发)
	resolvedOwnerID uint32    // 已确定的世界主人 id(0=自己 / 首次推断后固化)
	firstSceneResId int32     // 首次发现时的场景 res(只按这个场景推断主人)
	sceneResId      int32     // 最近一次被看见时所在的场景 res(用于展示场景名)
	firstSeen       time.Time // 首次发现时刻
	lastSeen        time.Time // 最近一次确认还在 AOI 的时刻
	visible         bool      // 当前是否仍在视野 AOI 内
}

// flowerInfo 由花种 npc_cfg_id 取显示名与头像相对路径。
// 花种不在可丢球清单(NpcPetBase 查不到),但 npc_cfg_id 往往就是 petbase id 或能经 imageBase 归并,
// 故直接走 PetBaseOf / PetImage;取不到就回退空串,交由前端显示 🌸 / 「花种稀兽」。
func (p *Pipeline) flowerInfo(cfgID int32) (name, image string) {
	base, info, ok := p.db.PetBaseOf(uint32(cfgID))
	if ok && info.Name != "" {
		name = info.Name
	}
	if img := p.db.PetImage(base, false); img.Head != "" {
		image = img.Head
	}
	return name, image
}

// flowerSeedMark 是推送给 /flower-seed 页面的一张花种稀兽植物卡片。
type flowerSeedMark struct {
	ID         string `json:"id"`              // actor_id;uint64 超出 JS 安全整数,用字符串
	CfgID      int32  `json:"cfgId,omitempty"` // npc_cfg_id;第一张图里卡片上的 #编号
	Name       string `json:"n,omitempty"`     // 显示名;空时前端回退「花种稀兽」
	Image      string `json:"img,omitempty"`   // 头像相对路径;空时前端回退 🌸
	Lv         int32  `json:"lv,omitempty"`
	Glass      string `json:"glass,omitempty"`      // 炫彩外观描述;空=普通(非炫彩)。花种无异色
	GlassType  int32  `json:"glassType,omitempty"`  // 炫彩类型:1=普通炫彩,2=隐藏炫彩
	GlassValue int32  `json:"glassValue,omitempty"` // 炫彩色值:普通炫彩=(粒子id<<20)|色卡id;隐藏炫彩=id
	Star       uint32 `json:"star,omitempty"`       // 星级(0x0375 目录)
	Blood      uint32 `json:"blood,omitempty"`      // 血量/挑战次数(0x0375 目录)
	PetBaseID  uint32 `json:"petBaseId,omitempty"`  // 花种对应精灵 petbase id
	EndTs      uint32 `json:"endTs,omitempty"`      // 结束时间戳 unix 秒;前端换算剩余倒计时
	CatchQty   uint32 `json:"catchQty,omitempty"`   // 可丢球数量(走近查询后才有)
	SpecSeedID uint32 `json:"specSeedId,omitempty"` // 特殊(活动)花种 id;0=普通
	Shiny      bool   `json:"shiny"`                // 是否炫彩(走近查询到 battle_npc_shiny 才可靠)
	Queried    bool   `json:"queried"`              // 是否已通过 0x0338 查询过(未查询则前端显示「待查询」)
	Visible    bool   `json:"visible"`              // 当前是否在视野内
	FirstSeen  int64  `json:"first"`                // 首次发现 unix 秒
	LastSeen   int64  `json:"last"`                 // 最近一次确认还在的 unix 秒
	SceneResId int32  `json:"sceneResId,omitempty"`
	SceneName  string `json:"scene,omitempty"` // 场景名(gscene_cfg.res_name);空=未知
}

// pushFlowerSeeds 缓存并广播花种稀兽植物目录(跨场景累积的全部已发现花种)。
// 花种按世界主人分组:
//   - selectOwnerID≠0 → 直接用 selectOwnerID,并固化到 resolvedOwnerID
//   - selectOwnerID=0 且 resolvedOwnerID≠0 → 用已固化的主人(首次推断后不再改变)
//   - selectOwnerID=0 且 resolvedOwnerID=0 → 按当前场景推断(取该场景非零主人中最多的),
//     推断成功则固化到 resolvedOwnerID,推断失败(场景里全是0)则归自己
//
// 每个世界主人的花种分别缓存和推送,前端按账号分组显示。
func (p *Pipeline) pushFlowerSeeds(conn, acc string, now time.Time) {
	cs := p.conns[conn]
	if cs == nil {
		return
	}
	// 按 resolvedOwnerID 分组(已在 onFlowerNpcList 消息级别推断并固化)
	groups := map[string][]flowerSeedMark{}
	for _, s := range cs.flowerSeeds {
		// 3. 用 resolvedOwnerID 分组
		ownerAcc := acc
		if s.resolvedOwnerID != 0 {
			ownerAcc = "UID:" + strconv.FormatUint(uint64(s.resolvedOwnerID), 10)
		}
		m := flowerSeedMark{
			ID:         strconv.FormatUint(s.actorID, 10),
			CfgID:      s.cfgID,
			Name:       s.name,
			Image:      s.image,
			Lv:         s.lv,
			Star:       s.star,
			Blood:      s.blood,
			PetBaseID:  s.petBaseID,
			EndTs:      s.endTs,
			CatchQty:   s.catchQty,
			SpecSeedID: s.specSeed,
			Shiny:      s.shiny,
			Queried:    s.queried,
			Visible:    s.visible,
			FirstSeen:  s.firstSeen.Unix(),
			LastSeen:   s.lastSeen.Unix(),
			SceneResId: s.sceneResId,
			SceneName:  p.db.SceneResName(s.sceneResId),
		}
		if s.glassType != gamedata.GlassNull {
			m.Glass = p.db.GlassDesc(s.glassType, s.glassValue)
			if m.Glass == "" {
				m.Glass = "炫彩"
			}
			m.GlassType = s.glassType
			m.GlassValue = s.glassValue
		}
		groups[ownerAcc] = append(groups[ownerAcc], m)
	}
	// 第三步:每组分别排序(按剩余时间从长到短)、缓存和广播
	for ownerAcc, seeds := range groups {
		sort.Slice(seeds, func(i, j int) bool {
			if seeds[i].EndTs != seeds[j].EndTs {
				return seeds[i].EndTs > seeds[j].EndTs
			}
			return seeds[i].CfgID < seeds[j].CfgID
		})
		payload := map[string]any{"account": ownerAcc, "seeds": seeds}
		p.srv.SetLastFlowerSeeds(ownerAcc, payload)
		p.srv.Hub().Broadcast("flowerseed", ownerAcc, payload)
	}
}
