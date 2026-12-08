package gamedata

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

// Medal 是奖牌的名称与描述。
type Medal struct {
	Name string `json:"name"`
	Desc string `json:"desc"`
}

// imageEntry 是 petbase 形态的图片文件名(头像为数字,全身图去掉 JL_ 前缀)。
type imageEntry struct {
	H   string `json:"h"`   // 小头像文件名
	B   string `json:"b"`   // 大头像文件名
	P   string `json:"p"`   // 全身图拼音键(实际文件名为 JL_<p>)
	PS  string `json:"ps"`  // 全身缩略拼音键
	SH  string `json:"sh"`  // 异色小头像(形如 3010_1;仅有专属异色图者)
	SB  string `json:"sb"`  // 异色大头像
	SPS string `json:"sps"` // 异色全身缩略拼音键(形如 emoding_yise)
}

// PetImage 是宠物各尺寸图片的相对路径(相对图片根,空串表示缺图)。
type PetImage struct {
	Head          string `json:"head"`          // 小头像 HeadIcon/<n>.webp
	BigHead       string `json:"bigHead"`       // 大头像 BigHeadIcon256/<n>.webp
	Portrait      string `json:"portrait"`      // 全身图 Pet1024/JL_<x>.webp
	PortraitSmall string `json:"portraitSmall"` // 全身缩略 Pet256/JL_<x>.webp
}

// PetBaseInfo 是 petbase 形态的元数据(名称/图鉴号/形态名/进化阶段/进化链分组/身高体重范围)。
type PetBaseInfo struct {
	Name  string // 当前形态名(火神/音速犬/岚鸟…)
	Book  uint32 // 图鉴编号(pictorial_book_id)
	Form  string // 地区/季节形态名(春天的样子…),普通宠物为空
	Stage uint32 // 进化阶段(1 起)
	Evo   uint32 // 进化链分组 id(同链共享),用于重建进化链
	// 当前图鉴条目的主形态,且为一阶;盒子里的内精灵只会是这种形态。
	HandbookFirst bool
	HP            uint32  // 六维种族值里的 HP
	UnitTypes     []int32 // 系别(SkillDamType 枚举值)
	// 身高/体重取值范围(原始整数,与 PetData.height/weight 同单位:height÷100=米,weight÷1000=千克)。
	HeightLow  uint32
	HeightHigh uint32
	WeightLow  uint32
	WeightHigh uint32
	EggGroups  []uint32 // 蛋组(繁殖组)编号,1~2 个,对应 EggGroup.ID
}

// EggGroup 是蛋组(繁殖组)信息:社区流行名 + 官方描述(源自 PET_LIKE_ELEMENT_CONF)。
type EggGroup struct {
	ID   uint32 `json:"id"`
	Name string `json:"name"`
	Desc string `json:"desc"`
}

// NatureEffect 是性格对六维的增减维度(六维编号 1-6:1生命2物攻3魔攻4物防5魔防6速度)。
type NatureEffect struct {
	Pos int32 `json:"pos"` // +10% 维度
	Neg int32 `json:"neg"` // -10% 维度
}

// PetImage 返回宠物各尺寸图片的相对路径(经 base_id 归并到 petbase 形态;缺图为空串);
// shiny=true 时优先取异色图(无专属异色图或未 embed 时回退普通)。
func (db *DB) PetImage(confID uint32, shiny bool) PetImage {
	pid, ok := db.imageBase[key(confID)]
	if !ok {
		pid = key(confID) // base==自身,直接按 conf_id 查 petbase
	}
	return db.imageOf(pid, shiny)
}

// PetImageByBase 按 petbase_id 直接取图片(base_conf_id 本身即 petbase id,给出当前形态)。
func (db *DB) PetImageByBase(petbaseID uint32, shiny bool) PetImage {
	return db.imageOf(key(petbaseID), shiny)
}

func (db *DB) imageOf(petbaseID string, shiny bool) PetImage {
	e, ok := db.images[petbaseID]
	if !ok {
		return PetImage{}
	}
	head, big, ps := e.H, e.B, e.PS
	// 异色变体仅在「索引有该字段且对应 webp 确已 embed」时启用,否则回退普通图。
	if shiny {
		if e.SH != "" && db.imgFiles["HeadIcon/"+e.SH+".webp"] {
			head = e.SH
		}
		if e.SB != "" && db.imgFiles["BigHeadIcon256/"+e.SB+".webp"] {
			big = e.SB
		}
		if e.SPS != "" && db.imgFiles[db.portraitPath("Pet256", e.SPS)] {
			ps = e.SPS
		}
	}
	var img PetImage
	if head != "" {
		img.Head = "HeadIcon/" + head + ".webp"
	}
	if big != "" {
		img.BigHead = "BigHeadIcon256/" + big + ".webp"
	}
	if e.P != "" {
		img.Portrait = db.portraitPath("Pet1024", e.P)
	}
	if ps != "" {
		img.PortraitSmall = db.portraitPath("Pet256", ps)
	}
	return img
}

func (db *DB) portraitPath(dir, name string) string {
	path := dir + "/" + name + ".webp"
	if db.imgFiles[path] {
		return path
	}
	return dir + "/JL_" + name + ".webp"
}

// PetBaseOf 按宠物 conf_id 取所属 petbase 形态(与 PetImage 同一套 base 归并):
// 蛋只带 conf_id(如 3062001),而身高体重区间挂在 petbase(3062)上,故需这一跳。
func (db *DB) PetBaseOf(confID uint32) (uint32, PetBaseInfo, bool) {
	pid := key(confID)
	if b, ok := db.imageBase[pid]; ok {
		pid = b
	}
	id, err := strconv.ParseUint(pid, 10, 32)
	if err != nil {
		return 0, PetBaseInfo{}, false
	}
	info, ok := db.petbase[uint32(id)]
	return uint32(id), info, ok
}

// PetBase 返回 petbase 形态元数据(base_conf_id);ok=false 表示未知。
func (db *DB) PetBase(petbaseID uint32) (PetBaseInfo, bool) {
	v, ok := db.petbase[petbaseID]
	return v, ok
}

// PetBaseByBattleCfg 用 BATTLE_CONF id 反查内精灵 petbase。龙棋士(9006)进战包的
// init_info.battle_cfg_id 直接指向 BATTLE_CONF,再经 MONSTER_CONF.base_id 落到
// petbase,破壳前即可确定身份;查不到(多单位战斗/新配置)返回 ok=false,调用方回退体型候选。
func (db *DB) PetBaseByBattleCfg(cfgID uint32) (uint32, PetBaseInfo, bool) {
	pid, ok := db.battleCfg[cfgID]
	if !ok {
		return 0, PetBaseInfo{}, false
	}
	info, ok := db.petbase[pid]
	return pid, info, ok
}

// PetBaseCandidate 是由体型反查出的疑似内精灵形态。
type PetBaseCandidate struct {
	ID    uint32  `json:"id"`
	Name  string  `json:"name"`
	Img   string  `json:"img,omitempty"`
	HP    uint32  `json:"hp,omitempty"`    // 种族 HP(正常外壳血量基准用)
	Types []int32 `json:"types,omitempty"` // 系别(SkillDamType)
}

// PetBaseCandidates 按身高/体重落在形态区间内筛候选,越窄的区间排越前。
// 破壳前服务器只发外壳,外壳的身高/体重是内精灵个体值;这里只能给出疑似候选,
// 不能保证唯一(区间重叠时会有多个形态)。
func (db *DB) PetBaseCandidates(height, weight int32, limit int) []PetBaseCandidate {
	return db.petBaseCandidates(height, weight, nil, limit)
}

// PetShellCandidates 在体型候选上再按外壳 skill_dam_type 过滤系别;过滤后为空时
// 退回纯体型候选,避免外壳只带普通/无属性占位时整张卡没有候选。
func (db *DB) PetShellCandidates(height, weight int32, types []int32, limit int) []PetBaseCandidate {
	out := db.petBaseCandidates(height, weight, types, limit)
	if len(out) == 0 && len(types) > 0 {
		out = db.petBaseCandidates(height, weight, nil, limit)
	}
	return out
}

func (db *DB) petBaseCandidates(height, weight int32, types []int32, limit int) []PetBaseCandidate {
	if height <= 0 || weight <= 0 || limit <= 0 {
		return nil
	}
	type scored struct {
		id    uint32
		info  PetBaseInfo
		score float64
	}
	cands := make([]scored, 0, 16)
	for id, info := range db.petbase {
		if info.Name == "" || info.HeightLow == 0 || info.WeightLow == 0 {
			continue
		}
		// 盒子里的内精灵只展示当前图鉴的一阶主形态;附加组里的剧情/首领形态不参与。
		if info.Stage != 1 || !info.HandbookFirst {
			continue
		}
		if len(types) > 0 && !typesOverlap(info.UnitTypes, types) {
			continue
		}
		if height < int32(info.HeightLow) || height > int32(info.HeightHigh) ||
			weight < int32(info.WeightLow) || weight > int32(info.WeightHigh) {
			continue
		}
		score := float64(info.HeightHigh-info.HeightLow)/float64(height) +
			float64(info.WeightHigh-info.WeightLow)/float64(weight)
		cands = append(cands, scored{id: id, info: info, score: score})
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score < cands[j].score
		}
		return cands[i].id < cands[j].id
	})
	out := make([]PetBaseCandidate, 0, limit)
	seen := make(map[string]bool, limit)
	for _, c := range cands {
		if seen[c.info.Name] {
			continue
		}
		seen[c.info.Name] = true
		out = append(out, PetBaseCandidate{
			ID: c.id, Name: c.info.Name, Img: db.PetImageByBase(c.id, false).Head,
			HP: c.info.HP, Types: c.info.UnitTypes,
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

func typesOverlap(a, b []int32) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

type shellHPBand struct {
	Normal uint32
	Shiny  uint32
}

// DragonKnightHP 返回某 petbase 在对应等级档的外壳血量基准。
// 表值来自用户整理表,按 +生命性格计算;实际性格由调用方归一化。
// 等级超出 31~45 或表里没有该形态时 ok=false,调用方回退 NormalShellHP。
func (db *DB) DragonKnightHP(petbaseID uint32, level int32) (normal, shiny uint32, ok bool) {
	bands, ok := db.dragonKnightHP[petbaseID]
	if !ok {
		return 0, 0, false
	}
	var idx int
	switch {
	case level >= 41 && level <= 45:
		idx = 2
	case level >= 36 && level <= 40:
		idx = 1
	case level >= 31 && level <= 35:
		idx = 0
	default:
		return 0, 0, false
	}
	b := bands[idx]
	return b.Normal, b.Shiny, b.Normal > 0
}

// NormalShellHP 估算龙棋士外壳在正常(非异色)个体上的最大血量。
// 基于 2026-11 S5 龙棋士日志的正常样本拟合: HP ≈ 1.86206*(raceHP*level)^0.65038,
// 34 个同种/同等级样本误差多在 ±10% 内。仅用于破壳前的异色倍率推断。
func NormalShellHP(raceHP, level uint32) float64 {
	if raceHP == 0 || level == 0 {
		return 0
	}
	return 1.8620649263 * math.Pow(float64(raceHP)*float64(level), 0.6503752315)
}

// NpcPetBase 返回野生宠物 NPC(NPC_CONF.id)对应的 petbase 形态 id;ok=false 表示该 NPC
// 不在可捕捉野生宠清单里(表只用于取名称/头像,判定实体是不是野生宠见 scene.NpcActor.IsWildPet)。
func (db *DB) NpcPetBase(npcCfgID uint32) (uint32, bool) {
	v, ok := db.npcPets[npcCfgID]
	return v, ok
}

// IsNpcBoss 报告该 NPC(NPC_CONF.id)是不是野外首领(throwing_interact_type=4:祭礼巨像/
// 女王蜂/钻石蜗…)。它们的 AOI 下发距离远得多(实测 128-176m,普通野生宠 80m,见 docs/data.md 3.7),
// 故涂地不能拿它们当「这条线扫过了」的凭据(见 docs/data.md 3.8);地图标记不受影响。
func (db *DB) IsNpcBoss(npcCfgID uint32) bool { return db.npcBosses[npcCfgID] }

// 炫彩类型(GlassInfo.glass_type,dataconfig.GlassType)。
const (
	GlassNull   = 0 // GT_NULL,非炫彩
	GlassCommon = 1 // GT_COMMON,普通炫彩(glass_value 是打包色号)
	GlassHidden = 2 // GT_HIDDEN,隐藏炫彩(glass_value 是 HIDDEN_GLASS_CONF.id)
)

// glassParticleShift 是普通炫彩色号的打包位宽:glass_value = (粒子id << 20) | 配色id
// (客户端 PetUtils.GetShineDataValue 即按 20 位拆)。
const glassParticleShift = 20

// GlassStyle 是炫彩头像的显示配色(COLOR_RANDOM_CONF.ui_color_1/2 或
// HIDDEN_GLASS_CONF.glass_color_1/2)。Pets 是隐藏炫彩对应的赛季宠物 petbase。
type GlassStyle struct {
	Name   string   `json:"name"`
	Color1 string   `json:"c1"`
	Color2 string   `json:"c2"`
	Season int32    `json:"season,omitempty"`
	Pets   []uint32 `json:"pets,omitempty"`
}

func containsBase(list []uint32, base uint32) bool {
	for _, id := range list {
		if id == base {
			return true
		}
	}
	return false
}

// glassPacked 解析旧格式普通炫彩:glass_value = (粒子id << 20) | 配色id。
func (db *DB) glassPacked(glassValue int32) (GlassStyle, string, bool) {
	if glassValue <= 0 {
		return GlassStyle{}, "", false
	}
	v := uint32(glassValue)
	st, ok := db.glassCommon[v&(1<<glassParticleShift-1)]
	particle := db.glassParticles[key(v>>glassParticleShift)]
	if !ok && particle == "" {
		return GlassStyle{}, "", false
	}
	return st, particle, true
}

// glassDirect 解析新格式:glass_type 直接是粒子 ID(1-4),glass_value 是色卡 ID(1-39)。
func (db *DB) glassDirect(glassType, glassValue int32) (GlassStyle, string, bool) {
	if glassType < 1 || glassType > 4 || glassValue < 1 || glassValue > 39 {
		return GlassStyle{}, "", false
	}
	st, ok := db.glassCommon[uint32(glassValue)]
	if !ok {
		return GlassStyle{}, "", false
	}
	particle := db.glassParticles[key(uint32(glassType))]
	if particle == "" {
		return GlassStyle{}, "", false
	}
	return st, particle, true
}

// GlassStyleOf 解析 glass_info。旧普通格式按 20 位拆色号/粒子;隐藏/赛季炫彩
// (glass_type=2, glass_value=隐藏样式 id 1~4/1000)优先按隐藏表解释,与“是不是赛季宠物”
// 无关——特殊渠道的其它宠物也能带赛季炫彩(如两只岚鸟 2/3=狂欢怪谈/铅字幻梦)。
// 新格式 type=1..4 粒子、value=1..39 色卡只在隐藏表没有该 value 时生效。
func (db *DB) GlassStyleOf(glassType, glassValue int32) (GlassStyle, string, bool) {
	if glassType == GlassHidden {
		if st, ok := db.glassHidden[uint32(glassValue)]; ok {
			return st, "", true
		}
	}
	if glassType == GlassCommon && glassValue > 39 {
		return db.glassPacked(glassValue)
	}
	if st, particle, ok := db.glassDirect(glassType, glassValue); ok {
		return st, particle, true
	}
	return GlassStyle{}, "", false
}

// GlassStyleForBase 保留给宠物数据调用;赛季炫彩不再按 petbase 区分,直接走 GlassStyleOf。
func (db *DB) GlassStyleForBase(glassType, glassValue int32, _ uint32) (GlassStyle, string, bool) {
	return db.GlassStyleOf(glassType, glassValue)
}

// GlassDesc 返回炫彩外观的中文描述(见 docs/data.md 3.5):
// 隐藏炫彩给外观名(暗夜拾光…),普通炫彩给「粒子·配色」(四角星·亮X暗 - 浅紫橙)。
// 非炫彩或查不到时返回空串(调用方自行兜底)。
func (db *DB) GlassDesc(glassType, glassValue int32) string {
	st, particle, ok := db.GlassStyleOf(glassType, glassValue)
	if !ok {
		return ""
	}
	if glassType == GlassHidden {
		return st.Name
	}
	switch {
	case particle != "" && st.Name != "":
		return particle + "·" + st.Name
	case st.Name != "":
		return st.Name
	default:
		return particle
	}
}

// PetEggGroups 返回某 petbase 形态的蛋组列表(社区名+描述,按配置顺序);无则返回 nil。
func (db *DB) PetEggGroups(petbaseID uint32) []EggGroup {
	info, ok := db.petbase[petbaseID]
	if !ok || len(info.EggGroups) == 0 {
		return nil
	}
	out := make([]EggGroup, 0, len(info.EggGroups))
	for _, id := range info.EggGroups {
		if g, ok := db.eggGroup[id]; ok {
			out = append(out, g)
		}
	}
	return out
}

// ChainStep 是进化链上的一个形态(按阶段升序)。
type ChainStep struct {
	Petbase uint32   `json:"petbase"`
	Name    string   `json:"name"`
	Book    uint32   `json:"book"`
	Stage   uint32   `json:"stage"`
	Image   PetImage `json:"image"`
}

// EvolutionChain 返回 petbase 所属进化链(同一形态线,按阶段升序);未知或单形态返回自身一项。
func (db *DB) EvolutionChain(petbaseID uint32) []ChainStep {
	info, ok := db.petbase[petbaseID]
	if !ok {
		return nil
	}
	ids := db.evoIndex[info.Evo]
	if info.Evo == 0 || len(ids) == 0 {
		ids = []uint32{petbaseID} // 无进化链分组:仅自身
	}
	steps := make([]ChainStep, 0, len(ids))
	for _, id := range ids {
		pi := db.petbase[id]
		steps = append(steps, ChainStep{Petbase: id, Name: pi.Name, Book: pi.Book, Stage: pi.Stage, Image: db.PetImageByBase(id, false)})
	}
	// 按阶段升序;同阶段(分支进化,如果冻→抹茶/椰浆/熔岩布丁)再按图鉴号,保证顺序稳定。
	sort.Slice(steps, func(i, j int) bool {
		if steps[i].Stage != steps[j].Stage {
			return steps[i].Stage < steps[j].Stage
		}
		return steps[i].Book < steps[j].Book
	})
	return steps
}

// isJunkName 判断是否为测试/剧情/首领/领主等非正式形态名,搜索建议和进化链扩展均跳过。
func isJunkName(name string) bool {
	return strings.Contains(name, "测试") || strings.Contains(name, "剧情") ||
		strings.Contains(name, "首领") || strings.Contains(name, "领主")
}

// SearchEvoSpecies 返回所有名称含 keyword 的进化链成员的物种名(去重,排除测试/剧情形态)。
// 用于搜索扩展:搜"果冻"时也能找到其进化"抹茶布丁"等。
func (db *DB) SearchEvoSpecies(keyword string) []string {
	if keyword == "" {
		return nil
	}
	kw := strings.ToLower(keyword)
	matchedEvos := map[uint32]bool{}
	result := []string{}
	seen := map[string]bool{}
	for id, info := range db.petbase {
		if !strings.Contains(strings.ToLower(info.Name), kw) || isJunkName(info.Name) {
			continue
		}
		evo := info.Evo
		if evo == 0 {
			evo = id
		}
		if matchedEvos[evo] {
			continue
		}
		matchedEvos[evo] = true
		chainIds := db.evoIndex[evo]
		if len(chainIds) == 0 {
			chainIds = []uint32{id}
		}
		for _, cid := range chainIds {
			if ci, ok := db.petbase[cid]; ok && !isJunkName(ci.Name) && !seen[ci.Name] {
				seen[ci.Name] = true
				result = append(result, ci.Name)
			}
		}
	}
	return result
}

// SearchSuggestItem 是搜索建议下拉的一项。
type SearchSuggestItem struct {
	Label   string   `json:"label"`   // 显示文本(如"果冻进化链（抹茶布丁分支）")
	Type    string   `json:"type"`    // "name" | "pet" | "chain"
	Species []string `json:"species"` // 点击后用于筛选的物种名列表
	Form    string   `json:"form"`    // 进化链分支的形态名(如"夏天的样子"),空则不过滤
}

// SearchSuggest 返回搜索建议列表:名称 + 宠物 + 每个进化分支单独一项。
// 排除测试/剧情/首领/领主形态。
// 名称匹配按 Name 去重(不拆 Form);进化链分支优先用 Form(如"夏天的样子")做标签,
// 同名物种若有非空 Form 的条目则跳过空 Form 条目(避免"岚鸟"作为分支多余出现)。
func (db *DB) SearchSuggest(keyword string) []SearchSuggestItem {
	if keyword == "" {
		return nil
	}
	kw := strings.ToLower(keyword)
	type evoGroup struct {
		evo     uint32
		matched []uint32
	}
	groups := []evoGroup{}
	seenEvo := map[uint32]bool{}
	directMatches := []uint32{}
	for id, info := range db.petbase {
		if !strings.Contains(strings.ToLower(info.Name), kw) || isJunkName(info.Name) {
			continue
		}
		evo := info.Evo
		if evo == 0 {
			evo = id
		}
		if !seenEvo[evo] {
			seenEvo[evo] = true
			groups = append(groups, evoGroup{evo: evo, matched: []uint32{id}})
		}
		directMatches = append(directMatches, id)
	}
	var items []SearchSuggestItem
	// 名称 + 宠物匹配:按 Name 去重,每个唯一名出一对 name/pet 建议
	seenName := map[string]bool{}
	for _, id := range directMatches {
		info := db.petbase[id]
		if seenName[info.Name] {
			continue
		}
		seenName[info.Name] = true
		items = append(items,
			SearchSuggestItem{Label: info.Name, Type: "name", Species: []string{info.Name}},
			SearchSuggestItem{Label: info.Name, Type: "pet", Species: []string{info.Name}},
		)
	}
	// 进化链:按分支拆分,每个 Stage 2+ 形态的每个 Form 独立一项
	for _, g := range groups {
		allIds := db.evoIndex[g.evo]
		if len(allIds) == 0 {
			allIds = g.matched
		}
		type formInfo struct {
			id    uint32
			name  string
			form  string
			stage uint32
			book  uint32
		}
		// 先收集所有非 junk 形态
		var all []formInfo
		seenKey := map[string]bool{}
		for _, id := range allIds {
			info := db.petbase[id]
			if isJunkName(info.Name) {
				continue
			}
			key := info.Name + "\x00" + info.Form
			if seenKey[key] {
				continue
			}
			seenKey[key] = true
			all = append(all, formInfo{id, info.Name, info.Form, info.Stage, info.Book})
		}
		if len(all) <= 1 {
			continue
		}
		sort.Slice(all, func(i, j int) bool {
			if all[i].stage != all[j].stage {
				return all[i].stage < all[j].stage
			}
			return all[i].book < all[j].book
		})
		baseName := all[0].name
		// 对 Stage 2+ 形态:如果同名物种有非空 Form 的条目,跳过空 Form 条目
		hasNonEmptyForm := map[string]bool{}
		for _, f := range all[1:] {
			if f.form != "" {
				hasNonEmptyForm[f.name] = true
			}
		}
		for _, f := range all[1:] {
			if hasNonEmptyForm[f.name] && f.form == "" {
				continue // 同名有非空 Form,跳过空 Form 条目
			}
			branchLabel := f.name
			if f.form != "" {
				branchLabel = f.form
			}
			label := baseName + "进化链（" + branchLabel + "）"
			items = append(items, SearchSuggestItem{
				Label:   label,
				Type:    "chain",
				Species: []string{baseName, f.name},
				Form:    f.form,
			})
		}
	}
	// 按 Label 去重(防止同一进化链被多个 Evo 分组重复处理)
	seen := map[string]bool{}
	dedup := items[:0]
	for _, it := range items {
		if seen[it.Label] {
			continue
		}
		seen[it.Label] = true
		dedup = append(dedup, it)
	}
	return dedup
}

// NatureEffect 返回性格的 +10%/-10% 维度(六维编号 1-6;0 表示无)。
func (db *DB) NatureEffect(natureID uint32) NatureEffect { return db.natureEffect[key(natureID)] }

// Species 返回种类名(conf_id)。
func (db *DB) Species(confID uint32) string { return db.species[key(confID)] }

// Nature 返回性格名(nature id)。
func (db *DB) Nature(id uint32) string { return db.nature[key(id)] }

// SkillDamType 返回系别名(SkillDamType enum 整数值)。
func (db *DB) SkillDamType(v int32) string { return db.skillDamType[strconv.FormatInt(int64(v), 10)] }

// SkillName 由战斗技能 id(SKILL_CONF)取技能中文名,未收录返回 ""。
func (db *DB) SkillName(v int32) string { return db.skills[strconv.FormatInt(int64(v), 10)] }

// TalentRate 返回天分评价名(talent_rank)。
func (db *DB) TalentRate(rank uint32) string { return db.talentRate[key(rank)] }

// PartnerMark 返回标记名(PetPartnerMarkType enum 整数值)。
func (db *DB) PartnerMark(v int32) string { return db.partnerMark[strconv.FormatInt(int64(v), 10)] }

// Speciality 返回特长名(speciality_id)。
func (db *DB) Speciality(id uint32) string { return db.speciality[key(id)] }

// Medal 返回奖牌名称与描述(wear_medal_conf_id)。
func (db *DB) Medal(id uint32) (Medal, bool) { m, ok := db.medal[key(id)]; return m, ok }

// MedalEntry 是带 id 的奖牌(用于全量奖牌墙)。
type MedalEntry struct {
	ID   uint32 `json:"id"`
	Name string `json:"name"`
	Desc string `json:"desc"`
	Icon string `json:"icon,omitempty"` // medal/<原名>.webp(无图或未 embed 时空)
}

// AllMedals 返回全部奖牌,按 id 升序(供前端奖牌墙展示全部奖牌)。
func (db *DB) AllMedals() []MedalEntry {
	out := make([]MedalEntry, 0, len(db.medal))
	for k, v := range db.medal {
		id, _ := strconv.ParseUint(k, 10, 32)
		out = append(out, MedalEntry{ID: uint32(id), Name: v.Name, Desc: v.Desc, Icon: db.MedalIcon(uint32(id))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// AllSpecialities 返回全部特长名(按 id 升序去重),供前端高亮规则点选。
func (db *DB) AllSpecialities() []string { return sortedNames(db.speciality) }

// sortedNames 把 id(字符串)→名 的映射按数值 id 升序取名、去空去重。
func sortedNames(m map[string]string) []string {
	type kv struct {
		id   uint64
		name string
	}
	arr := make([]kv, 0, len(m))
	for k, v := range m {
		if v == "" {
			continue
		}
		id, _ := strconv.ParseUint(k, 10, 64)
		arr = append(arr, kv{id, v})
	}
	sort.Slice(arr, func(i, j int) bool { return arr[i].id < arr[j].id })
	out := make([]string, 0, len(arr))
	seen := map[string]bool{}
	for _, e := range arr {
		if seen[e.name] {
			continue
		}
		seen[e.name] = true
		out = append(out, e.name)
	}
	return out
}

// GenderName 返回性别符号。
func GenderName(g uint32) string {
	switch g {
	case 1:
		return "♂"
	case 2:
		return "♀"
	default:
		return ""
	}
}
