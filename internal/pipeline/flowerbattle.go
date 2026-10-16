package pipeline

// 花种稀兽植物的「战斗 NPC」消息接入(消息结构见 internal/scene/flower.go):
//
//   - 0x0375 ZONE_SCENE_QUERY_BOSS_NPC_INFO_RSP:进场景时服务器把**全场景**的花种目录
//     (flower_npcs,实测一屏 23 条)整包下发——不必等玩家走进每只花种的 AOI,卡片页就有
//     全量清单与星级/血量/结束时间。
//   - 0x0338 ZONE_SCENE_TEAM_BATTLE_INFO_QUERY_RSP:玩家走近/交互某只花种,客户端发 823
//     查询后服务器回的**个体详情**——等级、炫彩(battle_npc_shiny)、可丢球数、结束时间。
//
// 两者都按 npc_obj_id(与 AOI 实体通知的 actor id 同一 ID 空间,2026-08-22 用 flower3.pcap
// 交叉核对)合并进 connState.flowerSeeds 目录;0x0338 另同步当前场景的 flowers 实时标记,
// 地图上点开即可见倒计时与炫彩。
//
// 注意:这两包的条目**没有位置**,地图标记仍以 AOI 实体通知为准;0x0375 建出的条目
// visible=false(没在视野里),只进卡片目录。

import (
	"time"

	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/scene"
	"github.com/whoisnian/rocom-capture/internal/store"
)

// onFlowerNpcList 处理 0x0375:把全场景花种目录合并进 cs.flowerSeeds(找不到旧条目就新建)。
// 目录条目不带位置与 AOI 可见性,只补目录属性;lastSeen 用包时刻(该包只证明「这一刻它在该场景」)。
func (p *Pipeline) onFlowerNpcList(m capture.Message, acc string) {
	cs := p.conns[m.Session]
	if cs == nil {
		return
	}
	infos := scene.ParseFlowerNpcs(m.AppBody)
	if len(infos) == 0 {
		return
	}
	now := m.Time
	// 在消息级别推断世界主人:取本条消息中非零 selectOwnerID 出现最多的那个
	// 只看当前消息,不混入其他场景的花种,避免误判
	var inferredOwner uint32
	ownerCount := map[uint32]int{}
	for _, info := range infos {
		if info.SelectOwnerID != 0 {
			ownerCount[info.SelectOwnerID]++
		}
	}
	for oid, cnt := range ownerCount {
		if cnt > ownerCount[inferredOwner] {
			inferredOwner = oid
		}
	}
	for _, info := range infos {
		seed := p.flowerSeedOf(cs, info.NpcObjID, now)
		seed.cfgID = int32(info.NpcCfgID)
		seed.star, seed.blood = info.Star, info.Blood
		seed.endTs = info.EndTimestamp
		seed.specSeed = info.SpecFlowerSeed
		seed.selectOwnerID = info.SelectOwnerID
		seed.logicID = info.NpcLogicID
		// 固化主人:有 selectOwnerID 直接用;没有则用本条消息推断的主人;都没有则归自己
		if info.SelectOwnerID != 0 {
			seed.resolvedOwnerID = info.SelectOwnerID
		} else if seed.resolvedOwnerID == 0 {
			// 只在未固化时推断一次,之后不再变
			if inferredOwner != 0 {
				seed.resolvedOwnerID = inferredOwner
			}
			// inferredOwner=0 → 说明这条消息里全是 selectOwnerID=0 → 自己的世界 → resolvedOwnerID 保持0
		}
		if info.BattlePetBaseID != 0 {
			seed.petBaseID = info.BattlePetBaseID
		}
		if info.Level != 0 {
			seed.lv = info.Level
		}
		seed.sceneResId = cs.res
		p.fixFlowerSeedName(seed)
	}
	p.saveFlowerSeeds(cs, acc)
	p.pushFlowerSeeds(m.Session, acc, now)
}

// onFlowerBattleInfo 处理 0x0338:把单只花种的个体详情(等级/炫彩/可丢球数/结束时间)
// 合并进目录,并同步当前场景的实时标记(在 AOI 里的话),地图点击即可见倒计时与炫彩。
func (p *Pipeline) onFlowerBattleInfo(m capture.Message, acc string) {
	cs := p.conns[m.Session]
	if cs == nil {
		return
	}
	info, ok := scene.ParseTeamBattleInfo(m.AppBody)
	if !ok {
		return
	}
	now := m.Time
	seed := p.flowerSeedOf(cs, info.NpcObjID, now)
	seed.cfgID = int32(info.NpcCfgID)
	seed.star, seed.blood = info.Star, info.Blood
	seed.endTs = info.EndTimestamp
	seed.catchQty = info.CatchVitemQty
	seed.specSeed = info.SpecFlowerSeed
	seed.shiny = info.Shiny
	seed.queried = true
	if info.BattlePetBaseID != 0 {
		seed.petBaseID = info.BattlePetBaseID
	}
	if info.Lv != 0 {
		seed.lv = int32(info.Lv)
	}
	// GlassInfo(0x0338)与实体 npc_base 的 glass_info 同义:非零即炫彩,顺带记住类型/色号。
	if info.GlassType != gamedata.GlassNull {
		seed.glassType, seed.glassValue = info.GlassType, info.GlassValue
	}
	p.fixFlowerSeedName(seed)
	seed.sceneResId = cs.res

	// 同步当前场景的实时标记(该实体此刻多半就在 AOI 里;不在则仅更新目录)。
	if ts := cs.wilds; ts != nil {
		if fl, ok := ts.flowers[info.NpcObjID]; ok {
			fl.endTs, fl.shiny = info.EndTimestamp, info.Shiny
			if info.Lv != 0 {
				fl.lv = int32(info.Lv)
			}
			if info.GlassType != gamedata.GlassNull {
				fl.glassType, fl.glassValue = info.GlassType, info.GlassValue
			}
		}
	}
	p.saveFlowerSeeds(cs, acc)
	p.pushFlowerSeeds(m.Session, acc, now)
	if ts := cs.wilds; ts != nil {
		p.pushFlowers(m.Session, acc, now)
	}
}

// flowerSeedOf 取目录里的花种条目,没有就新建(名字/头像随后由 fixFlowerSeedName 补)。
func (p *Pipeline) flowerSeedOf(cs *connState, objID uint64, now time.Time) *flowerSeed {
	if cs.flowerSeeds == nil {
		cs.flowerSeeds = map[uint64]*flowerSeed{}
	}
	if seed, ok := cs.flowerSeeds[objID]; ok {
		seed.lastSeen = now
		return seed
	}
	seed := &flowerSeed{
		actorID: objID, sceneResId: cs.res, firstSceneResId: cs.res,
		firstSeen: now, lastSeen: now, visible: false,
	}
	cs.flowerSeeds[objID] = seed
	return seed
}

// fixFlowerSeedName 按 petbase id(0x0375/0x0338 的 battle_petbase_id,最准)或 npc_cfg_id
// 回填显示名与头像;已有名字则不覆盖(AOI 实体路径也可能填过)。
func (p *Pipeline) fixFlowerSeedName(seed *flowerSeed) {
	if seed.name != "" {
		return
	}
	if seed.petBaseID != 0 {
		if info, ok := p.db.PetBase(seed.petBaseID); ok && info.Name != "" {
			seed.name = info.Name
		}
		if img := p.db.PetImageByBase(seed.petBaseID, false); img.Head != "" {
			seed.image = img.Head
		}
		return
	}
	seed.name, seed.image = p.flowerInfo(seed.cfgID)
}

// saveFlowerSeeds 把内存里的花种目录全量同步到数据库(收到 0x0375/0x0338 后调用)。
// 每条独立 upsert:列表消息只更新描述列(检测结果保留),详情消息覆盖检测列。
func (p *Pipeline) saveFlowerSeeds(cs *connState, acc string) {
	if cs.flowerSeeds == nil {
		return
	}
	sc := p.st.For(acc)
	for _, s := range cs.flowerSeeds {
		sc.UpsertFlowerSeed(store.FlowerSeedRow{
			ObjID:           s.actorID,
			CfgID:           s.cfgID,
			Name:            s.name,
			Image:           s.image,
			Lv:              s.lv,
			GlassType:       s.glassType,
			GlassValue:      s.glassValue,
			PetBaseID:       s.petBaseID,
			Star:            s.star,
			Blood:           s.blood,
			EndTs:           s.endTs,
			CatchQty:        s.catchQty,
			SpecSeed:        s.specSeed,
			Shiny:           s.shiny,
			Queried:         s.queried,
			SelectOwnerID:   s.selectOwnerID,
			ResolvedOwnerID: s.resolvedOwnerID,
			SceneResID:      s.sceneResId,
			FirstSceneResID: s.firstSceneResId,
			FirstSeen:       s.firstSeen.Unix(),
			LastSeen:        s.lastSeen.Unix(),
		})
	}
}

// loadFlowerSeedsFromDB 从数据库恢复花种目录到内存(连接首次绑定时调用)。
// 只恢复库里有的(已发现过的),0x0375 随后会增量更新。
func (p *Pipeline) loadFlowerSeedsFromDB(cs *connState, acc string) {
	rows := p.st.For(acc).LoadFlowerSeeds()
	if len(rows) == 0 {
		return
	}
	if cs.flowerSeeds == nil {
		cs.flowerSeeds = map[uint64]*flowerSeed{}
	}
	now := time.Now()
	for _, r := range rows {
		seed := &flowerSeed{
			actorID:          r.ObjID,
			cfgID:            r.CfgID,
			name:             r.Name,
			image:            r.Image,
			lv:               r.Lv,
			glassType:        r.GlassType,
			glassValue:       r.GlassValue,
			petBaseID:        r.PetBaseID,
			star:             r.Star,
			blood:            r.Blood,
			endTs:            r.EndTs,
			catchQty:         r.CatchQty,
			specSeed:         r.SpecSeed,
			shiny:            r.Shiny,
			queried:          r.Queried,
			selectOwnerID:    r.SelectOwnerID,
			resolvedOwnerID:  r.ResolvedOwnerID,
			sceneResId:       r.SceneResID,
			firstSceneResId:  r.FirstSceneResID,
			firstSeen:        time.Unix(r.FirstSeen, 0),
			lastSeen:         time.Unix(r.LastSeen, 0),
			visible:          false,
		}
		cs.flowerSeeds[r.ObjID] = seed
	}
	// 清掉过期行(服务器早已重投,库里的位置/检测结果作废)。
	p.st.For(acc).PurgeFlowerSeeds(now.Unix())
}
