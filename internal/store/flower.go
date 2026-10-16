package store

import (
	"strconv"
	"time"
)

// 花种稀兽植物持久化(跨会话保留已检测状态)。
// 内存里的 connState.flowerSeeds 重启即丢,数据库表在收到 0x0375/0x0338 时落盘,
// 启动时读回恢复——玩家不用重新走近每朵花才知道它是不是炫彩。

// FlowerSeedRow 是 flower_seed 表的一行,字段与 pipeline.flowerSeed 对应。
type FlowerSeedRow struct {
	ObjID           uint64
	CfgID           int32
	Name            string
	Image           string
	Lv              int32
	GlassType       int32
	GlassValue      int32
	PetBaseID       uint32
	Star            uint32
	Blood           uint32
	EndTs           uint32
	CatchQty        uint32
	SpecSeed        uint32
	Shiny           bool
	Queried         bool
	SelectOwnerID   uint32
	ResolvedOwnerID uint32
	SceneResID      int32
	FirstSceneResID int32
	FirstSeen       int64
	LastSeen        int64
}

// UpsertFlowerSeed 插入或更新一朵花种(0x0375/0x0338 收到时调用)。
// 全量字段写入:列表消息(0x0375)和详情消息(0x0338)各填一部分,后者覆盖前者的检测字段。
func (sc *Scoped) UpsertFlowerSeed(r FlowerSeedRow) error {
	_, err := sc.db.Exec(`INSERT INTO flower_seed(
		account, obj_id, cfg_id, name, image, lv, glass_type, glass_value,
		petbase_id, star, blood, end_ts, catch_qty, spec_seed,
		shiny, queried, select_owner, resolved_owner,
		scene_res, first_scene_res, first_seen, last_seen, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(account, obj_id) DO UPDATE SET
			cfg_id=excluded.cfg_id, name=excluded.name, image=excluded.image,
			lv=excluded.lv, glass_type=excluded.glass_type, glass_value=excluded.glass_value,
			petbase_id=excluded.petbase_id, star=excluded.star, blood=excluded.blood,
			end_ts=excluded.end_ts, catch_qty=excluded.catch_qty, spec_seed=excluded.spec_seed,
			shiny=excluded.shiny, queried=excluded.queried,
			select_owner=excluded.select_owner, resolved_owner=excluded.resolved_owner,
			scene_res=excluded.scene_res, first_scene_res=excluded.first_scene_res,
			first_seen=excluded.first_seen, last_seen=excluded.last_seen, updated_at=excluded.updated_at`,
		sc.account, strconv.FormatUint(r.ObjID, 10),
		r.CfgID, r.Name, r.Image, r.Lv, r.GlassType, r.GlassValue,
		r.PetBaseID, r.Star, r.Blood, r.EndTs, r.CatchQty, r.SpecSeed,
		b2i(r.Shiny), b2i(r.Queried), r.SelectOwnerID, r.ResolvedOwnerID,
		r.SceneResID, r.FirstSceneResID, r.FirstSeen, r.LastSeen, time.Now().Unix())
	return err
}

// LoadFlowerSeeds 读回本账号全部未过期花种(启动时恢复内存用)。
func (sc *Scoped) LoadFlowerSeeds() []FlowerSeedRow {
	rows, err := sc.db.Query(`SELECT obj_id, cfg_id, name, image, lv, glass_type, glass_value,
		petbase_id, star, blood, end_ts, catch_qty, spec_seed,
		shiny, queried, select_owner, resolved_owner,
		scene_res, first_scene_res, first_seen, last_seen
		FROM flower_seed WHERE account=? ORDER BY obj_id`, sc.account)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []FlowerSeedRow
	for rows.Next() {
		var r FlowerSeedRow
		var id string
		var shiny, queried int
		if rows.Scan(&id, &r.CfgID, &r.Name, &r.Image, &r.Lv, &r.GlassType, &r.GlassValue,
			&r.PetBaseID, &r.Star, &r.Blood, &r.EndTs, &r.CatchQty, &r.SpecSeed,
			&shiny, &queried, &r.SelectOwnerID, &r.ResolvedOwnerID,
			&r.SceneResID, &r.FirstSceneResID, &r.FirstSeen, &r.LastSeen) != nil {
			continue
		}
		if v, err := strconv.ParseUint(id, 10, 64); err == nil {
			r.ObjID = v
		}
		r.Shiny = shiny != 0
		r.Queried = queried != 0
		out = append(out, r)
	}
	return out
}

// PurgeFlowerSeeds 删除已过期花种(end_ts>0 且已过期)。返回是否删了行。
func (sc *Scoped) PurgeFlowerSeeds(now int64) bool {
	res, err := sc.db.Exec(`DELETE FROM flower_seed WHERE account=? AND end_ts>0 AND end_ts<=?`,
		sc.account, now)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

// ResetFlowerDetection 把一朵花打回未检测(战斗后精灵重投)。
func (sc *Scoped) ResetFlowerDetection(objID uint64) error {
	_, err := sc.db.Exec(`UPDATE flower_seed SET queried=0, shiny=0, glass_type=0, glass_value=0,
		catch_qty=0, updated_at=? WHERE account=? AND obj_id=?`,
		time.Now().Unix(), sc.account, strconv.FormatUint(objID, 10))
	return err
}
