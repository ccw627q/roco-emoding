// Package gamedata 提供从游戏解包数据(Bin 配置)提取的 id->中文名 查找表(编译期 embed)。
// 文件划分:pet(宠物/奖牌/蛋组/进化链)/ map(场景/底图投影/分层/POI)/ icons(UI 图标)。
package gamedata

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
)

//go:embed data/names.json
var namesJSON []byte

// 炫彩头像配色(COLOR_RANDOM_CONF 界面色 + HIDDEN_GLASS_CONF 隐藏色,由 gen_glass.py 生成)。
//
//go:embed data/glass_styles.json
var glassStylesJSON []byte

// 技能 id→名(SKILL_CONF,由解包产物 RocoTools skills.json 转出;PVP 首用技能展示用)。
//
//go:embed data/skills.json
var skillsJSON []byte

// 玩家内置头像(名片可换):CARD_ICON_CONF id → 贴图名/名称(顶栏账号头像用)。
//
//go:embed data/card_icons.json
var cardIconsJSON []byte

// 龙骑士外壳血量基准(用户整理表,按 +生命性格计算),petbase_id -> 31/36/41 档普通/异色。
//
//go:embed data/dragonknight_hp.json
var dragonKnightHPJSON []byte

// 宠物图片(webp,由 scripts/gen_images.py 从 FModel PNG 转出);未生成时仅含占位 .gitkeep。
//
//go:embed all:data/img
var imageFS embed.FS

// ImageFS 返回 embed 的宠物图片文件系统,路径形如 HeadIcon/3001.webp(见 PetImage)。
func ImageFS() fs.FS {
	sub, err := fs.Sub(imageFS, "data/img")
	if err != nil {
		return imageFS
	}
	return sub
}

// CardIcon 是玩家内置头像(名片可换)的一条配置:贴图名与显示名。
type CardIcon struct {
	Path string `json:"p"` // HeadIcon 下的文件名(数字=宠物base,img_*=特殊头像)
	Name string `json:"n"`
}

// CardIconImage 返回头像 id 对应的 embed 图片相对路径与显示名;未知 id 返回 ok=false。
func (d *DB) CardIconImage(id int32) (string, string, bool) {
	c, ok := d.cardIcons[strconv.Itoa(int(id))]
	if !ok || c.Path == "" {
		return "", "", false
	}
	return "HeadIcon/" + c.Path + ".webp", c.Name, true
}

// DB 是只读名称查找库。
type DB struct {
	species          map[string]string
	nature           map[string]string
	skillDamType     map[string]string
	skills           map[string]string // 技能id -> 技能名(SKILL_CONF)
	cardIcons        map[string]CardIcon // 玩家内置头像 id -> 贴图/名称(CARD_ICON_CONF)
	talentRate       map[string]string
	partnerMark      map[string]string
	speciality       map[string]string
	medal            map[string]Medal
	opcodes          map[uint16]string
	natureEffect     map[string]NatureEffect
	images           map[string]imageEntry     // petbase_id -> 文件名
	imageBase        map[string]string         // conf_id -> petbase_id(base==自身者不入表)
	petbase          map[uint32]PetBaseInfo    // petbase_id -> 形态元数据
	battleCfg        map[uint32]uint32         // BATTLE_CONF id -> 内精灵 petbase_id(龙棋士进战定身份)
	dragonKnightHP   map[uint32][3]shellHPBand // petbase_id -> 31/36/41 档外壳血量(+HP性格)
	eggGroup         map[uint32]EggGroup       // 蛋组id(1-15) -> 社区名/描述
	npcPets          map[uint32]uint32         // 野生宠 NPC_CONF id -> petbase_id(取名称/头像,见 3.5)
	npcBosses        map[uint32]bool           // 野外首领的 NPC_CONF id(throwing_interact_type=4,见 3.8)
	shinyRefresh     map[int32]bool            // 异色刷新点(NPC_REFRESH_CONTENT_CONF.is_bonus_shining)
	pollutionRefresh map[int32]bool            // 污染刷新点(NPC_REFRESH_CONTENT_CONF.custom_mutation_type)
	// 炫彩外观(见 GlassDesc):隐藏炫彩名 / 普通炫彩的粒子名与配色名。
	glassNames     map[string]string
	glassColors    map[string]string
	glassParticles map[string]string
	glassCommon    map[uint32]GlassStyle // 普通炫彩配色 id -> 两色
	glassHidden    map[uint32]GlassStyle // 隐藏炫彩 id -> 名称/两色
	evoIndex       map[uint32][]uint32   // 进化链分组 -> 该链各 petbase_id
	imgFiles       map[string]bool       // 实际 embed 的图片相对路径(异色图缺失时回退普通)
	// UI 图标索引: 语义键 -> 图标原始文件名(webp 保持原名),Go 侧拼 <组>/<原名>.webp。
	filterIcons map[string]map[string]string // 组名 -> {枚举整数值: 原名}(filter/)
	bloodIcons  map[string]string            // 血脉id -> 原名(blood/)
	bloodNames  map[string]string            // 血脉id -> 中文短名(普通/草/火…)
	medalIcons  map[string]string            // 奖牌id -> 原名(medal/)
	skillIcons  map[string]string            // 技能id -> 原名(skill/,PVP 出战宠 4 技能图标)
	staticIcons map[string]string            // 语义键 -> 原名(static/:异色/炫彩/污染等)
	// 场景与大地图(实时地图页):见 docs/data.md 3.1、3.2。
	scenes      map[string]string    // scene_cfg_id -> 场景名(SCENE_CONF)
	sceneDefRes map[string]int32     // scene_cfg_id -> 默认 scene_res_id(res 未知时兜底定位)
	sceneRes    map[string]sceneRes  // scene_res_cfg_id -> {名称, 所属 scene_cfg_id}
	maps        map[uint32]MapInfo   // 有大地图底图的 scene_res_cfg_id -> 投影参数
	layers      []LayerInfo          // 分层地图(洞穴/地下层),按 cave_name 前缀/位置定位
	poiKinds    []POIKind            // 大地图 POI 图层清单(有序,前端开关)
	pois        map[uint32][]POI     // scene_res_cfg_id -> 该场景的 POI(世界坐标)
	zones       map[string]string    // 区域(营地 id) -> 区域名;眠枭之星收集进度按此键统计
	gatherNPCs  map[uint32]GatherNPC // NPC_CONF id -> 矿物/植物采集物(靠近显示)
	// 精灵蛋与家园小窝(见 docs/data.md 3.6):
	eggConf    map[uint32]EggConf // 物种 conf_id -> 蛋自身的身高体重区间与孵化时长
	eggItems   map[uint32]EggItem // 背包蛋物品 id -> 显示名/物种/图标/品质
	eggNPCs    map[uint32]uint32  // 窝上蛋 NPC 的 NPC_CONF id -> 蛋物品 id
	eggTypes   map[int32]EggType  // 蛋品类 precious_egg_type -> 名称/排序号/角标
	sizeMedals []SizeMedal        // 按百分位自动授予的奖牌(体重两枚 + 嗓音两枚)
	nestFurn   map[uint32]string  // 小窝家具 config_id -> 家具名(实测仅 1001071 精灵小窝)
	// PVP 伤害预估表(见 dmgcalc.go):
	skillBattle     map[int32]SkillBattle       // 技能id -> 威力/伤害类型/系别
	typeNames       map[int32]string            // 系别id -> 短名
	restraint       map[int32]map[int32]float64 // 攻系别 -> {守系别: 倍率}
	petCombat       map[int32]PetCombat         // petbase_id -> 系别/种族值
	petFeatureNames map[string]bool             // 所有 pet_feature 名称(识别挂到别处的特性标记)
	buffEffects     map[int32]BuffEffect        // buff_id(BUFF_CONF id) -> 伤害公式各乘区贡献
	skillDesc       map[int32]string            // 技能id -> 描述文案(SKILL_CONF.desc,PVP 悬浮提示)
	itemNames       map[int32]string            // 道具conf_id -> 中文名(BAG/BATTLE_ITEM_CONF,PVP 携带道具展示)
}

// Load 加载 embed 的名称表。
func Load() (*DB, error) {
	var raw struct {
		Species          map[string]string            `json:"species"`
		Nature           map[string]string            `json:"nature"`
		SkillDamType     map[string]string            `json:"skill_dam_type"`
		TalentRate       map[string]string            `json:"talent_rate"`
		PartnerMark      map[string]string            `json:"partner_mark"`
		Speciality       map[string]string            `json:"speciality"`
		Medal            map[string]Medal             `json:"medal"`
		Opcodes          map[string]string            `json:"opcodes"`
		NatureEffect     map[string]NatureEffect      `json:"nature_effect"`
		FilterIcons      map[string]map[string]string `json:"filter_icons"`
		BloodIcons       map[string]string            `json:"blood_icons"`
		BloodNames       map[string]string            `json:"blood_names"`
		MedalIcons       map[string]string            `json:"medal_icons"`
		SkillIcons       map[string]string            `json:"skill_icons"`
		StaticIcons      map[string]string            `json:"static_icons"`
		Images           map[string]imageEntry        `json:"images"`
		ImageBase        map[string]uint32            `json:"image_base"`
		EggGroup         map[string]EggGroup          `json:"egg_group"`
		NpcPets          map[string]uint32            `json:"npc_pets"`
		NpcBosses        []uint32                     `json:"npc_bosses"`
		ShinyRefresh     map[string]bool              `json:"shiny_refresh"`
		PollutionRefresh map[string]bool              `json:"pollution_refresh"`
		GlassNames       map[string]string            `json:"glass_names"`
		GlassColors      map[string]string            `json:"glass_colors"`
		GlassParticles   map[string]string            `json:"glass_particles"`
		Petbase          map[string]struct {
			N  string   `json:"n"`
			B  uint32   `json:"b"`
			F  string   `json:"f"`
			S  uint32   `json:"s"`
			E  uint32   `json:"e"`
			HF uint32   `json:"hf"`
			HP uint32   `json:"hp"`
			UT []int32  `json:"ut"`
			Eg []uint32 `json:"eg"`
			HL uint32   `json:"hl"`
			HH uint32   `json:"hh"`
			WL uint32   `json:"wl"`
			WH uint32   `json:"wh"`
		} `json:"petbase"`
		BattleCfg       map[string]uint32   `json:"battle_cfg"`
		Scenes          map[string]string   `json:"scenes"`
		SceneDefaultRes map[string]int32    `json:"scene_default_res"`
		SceneRes        map[string]sceneRes `json:"scene_res"`
		Maps            map[string]struct {
			N     string `json:"n"`
			OX    int32  `json:"ox"`
			OY    int32  `json:"oy"`
			Side  int32  `json:"side"`
			World bool   `json:"world"`
			Rooms int    `json:"rooms"`
		} `json:"maps"`
		Layers map[string]struct {
			N    string `json:"n"`
			Grp  int32  `json:"grp"`
			Res  int32  `json:"res"`
			Img  string `json:"img"`
			OX   int32  `json:"ox"`
			OY   int32  `json:"oy"`
			Side int32  `json:"side"`
			Afid uint32 `json:"afid"`
		} `json:"layers"`
		EggConf  map[string]EggConf `json:"egg_conf"`
		EggItems map[string]struct {
			N   string `json:"n"`
			C   uint32 `json:"c"`
			Img string `json:"img"`
			NPC uint32 `json:"npc"`
			Q   int32  `json:"q"`
			S   int32  `json:"s"`
		} `json:"egg_items"`
		EggTypes      map[string]EggType   `json:"egg_types"`
		SizeMedals    []SizeMedal          `json:"size_medals"`
		NestFurniture map[string]string    `json:"nest_furniture"`
		POIKinds      []POIKind            `json:"poi_kinds"`
		POIs          map[string][]POI     `json:"pois"`        // scene_res_id -> 该场景 POI(世界坐标)
		Zones         map[string]string    `json:"zones"`       // 营地 id -> 区域名
		GatherNPCs    map[string]GatherNPC `json:"gather_npcs"` // NPC_CONF id -> 采集物类别/名称
	}
	if err := json.Unmarshal(namesJSON, &raw); err != nil {
		return nil, err
	}
	opcodes := make(map[uint16]string, len(raw.Opcodes))
	for k, v := range raw.Opcodes {
		if n, err := strconv.ParseUint(k, 10, 16); err == nil {
			opcodes[uint16(n)] = v
		}
	}
	imageBase := make(map[string]string, len(raw.ImageBase))
	for k, v := range raw.ImageBase {
		imageBase[k] = key(v)
	}
	petbase := make(map[uint32]PetBaseInfo, len(raw.Petbase))
	evoIndex := map[uint32][]uint32{}
	for k, v := range raw.Petbase {
		id, err := strconv.ParseUint(k, 10, 32)
		if err != nil {
			continue
		}
		petbase[uint32(id)] = PetBaseInfo{
			Name: v.N, Book: v.B, Form: v.F, Stage: v.S, Evo: v.E, EggGroups: v.Eg,
			HandbookFirst: v.HF != 0, HP: v.HP, UnitTypes: v.UT,
			HeightLow: v.HL, HeightHigh: v.HH, WeightLow: v.WL, WeightHigh: v.WH,
		}
		if v.E != 0 {
			evoIndex[v.E] = append(evoIndex[v.E], uint32(id))
		}
	}
	battleCfg := make(map[uint32]uint32, len(raw.BattleCfg))
	for k, v := range raw.BattleCfg {
		if id, err := strconv.ParseUint(k, 10, 32); err == nil {
			battleCfg[uint32(id)] = v
		}
	}
	npcPets := make(map[uint32]uint32, len(raw.NpcPets))
	for k, v := range raw.NpcPets {
		if id, err := strconv.ParseUint(k, 10, 32); err == nil {
			npcPets[uint32(id)] = v
		}
	}
	npcBosses := make(map[uint32]bool, len(raw.NpcBosses))
	for _, id := range raw.NpcBosses {
		npcBosses[id] = true
	}
	shinyRefresh := make(map[int32]bool, len(raw.ShinyRefresh))
	for k := range raw.ShinyRefresh {
		if id, err := strconv.ParseInt(k, 10, 32); err == nil {
			shinyRefresh[int32(id)] = true
		}
	}
	pollutionRefresh := make(map[int32]bool, len(raw.PollutionRefresh))
	for k := range raw.PollutionRefresh {
		if id, err := strconv.ParseInt(k, 10, 32); err == nil {
			pollutionRefresh[int32(id)] = true
		}
	}
	eggGroup := make(map[uint32]EggGroup, len(raw.EggGroup))
	for k, v := range raw.EggGroup {
		if id, err := strconv.ParseUint(k, 10, 32); err == nil {
			eggGroup[uint32(id)] = EggGroup{ID: uint32(id), Name: v.Name, Desc: v.Desc}
		}
	}
	// embed 的图片清单:异色图未导出时据此回退普通图,避免空图标。
	imgFiles := map[string]bool{}
	fs.WalkDir(ImageFS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			imgFiles[p] = true
		}
		return nil
	})
	maps := make(map[uint32]MapInfo, len(raw.Maps))
	for k, v := range raw.Maps {
		if id, err := strconv.ParseUint(k, 10, 32); err == nil {
			maps[uint32(id)] = MapInfo{Name: v.N, OX: v.OX, OY: v.OY, Side: v.Side, World: v.World, Rooms: v.Rooms}
		}
	}
	layers := make([]LayerInfo, 0, len(raw.Layers))
	for k, v := range raw.Layers {
		id, err := strconv.ParseUint(k, 10, 32)
		if err != nil {
			continue
		}
		layers = append(layers, LayerInfo{ID: uint32(id), Name: v.N, Group: v.Grp, Res: v.Res,
			Img: v.Img, OX: v.OX, OY: v.OY, Side: v.Side, AreaFunc: v.Afid})
	}
	sort.Slice(layers, func(i, j int) bool { return layers[i].ID < layers[j].ID })
	eggConf := make(map[uint32]EggConf, len(raw.EggConf))
	for k, v := range raw.EggConf {
		if id, err := strconv.ParseUint(k, 10, 32); err == nil {
			eggConf[uint32(id)] = v
		}
	}
	eggItems := make(map[uint32]EggItem, len(raw.EggItems))
	eggNPCs := make(map[uint32]uint32, len(raw.EggItems))
	for k, v := range raw.EggItems {
		id, err := strconv.ParseUint(k, 10, 32)
		if err != nil {
			continue
		}
		eggItems[uint32(id)] = EggItem{ID: uint32(id), Name: v.N, Conf: v.C, Icon: v.Img, Quality: v.Q, SortID: v.S}
		if v.NPC != 0 {
			eggNPCs[v.NPC] = uint32(id)
		}
	}
	eggTypes := make(map[int32]EggType, len(raw.EggTypes))
	for k, v := range raw.EggTypes {
		if id, err := strconv.ParseInt(k, 10, 32); err == nil {
			v.ID = int32(id)
			eggTypes[int32(id)] = v
		}
	}
	nestFurn := make(map[uint32]string, len(raw.NestFurniture))
	for k, v := range raw.NestFurniture {
		if id, err := strconv.ParseUint(k, 10, 32); err == nil {
			nestFurn[uint32(id)] = v
		}
	}
	pois := make(map[uint32][]POI, len(raw.POIs))
	for k, v := range raw.POIs {
		if res, err := strconv.ParseUint(k, 10, 32); err == nil {
			pois[uint32(res)] = v
		}
	}
	gatherNPCs := make(map[uint32]GatherNPC, len(raw.GatherNPCs))
	for k, v := range raw.GatherNPCs {
		if id, err := strconv.ParseUint(k, 10, 32); err == nil {
			gatherNPCs[uint32(id)] = v
		}
	}
	var skills map[string]string
	if err := json.Unmarshal(skillsJSON, &skills); err != nil {
		return nil, err
	}
	var rawShellHP map[string]map[string]struct {
		N uint32 `json:"n"`
		S uint32 `json:"s"`
	}
	if err := json.Unmarshal(dragonKnightHPJSON, &rawShellHP); err != nil {
		return nil, err
	}
	dragonKnightHP := make(map[uint32][3]shellHPBand, len(rawShellHP))
	for k, bands := range rawShellHP {
		id, err := strconv.ParseUint(k, 10, 32)
		if err != nil {
			continue
		}
		var arr [3]shellHPBand
		for band, v := range bands {
			switch band {
			case "31":
				arr[0] = shellHPBand{Normal: v.N, Shiny: v.S}
			case "36":
				arr[1] = shellHPBand{Normal: v.N, Shiny: v.S}
			case "41":
				arr[2] = shellHPBand{Normal: v.N, Shiny: v.S}
			}
		}
		dragonKnightHP[uint32(id)] = arr
	}
	db := &DB{
		scenes:           raw.Scenes,
		sceneDefRes:      raw.SceneDefaultRes,
		sceneRes:         raw.SceneRes,
		maps:             maps,
		layers:           layers,
		poiKinds:         raw.POIKinds,
		pois:             pois,
		zones:            raw.Zones,
		gatherNPCs:       gatherNPCs,
		species:          raw.Species,
		nature:           raw.Nature,
		skillDamType:     raw.SkillDamType,
		skills:           skills,
		talentRate:       raw.TalentRate,
		partnerMark:      raw.PartnerMark,
		speciality:       raw.Speciality,
		medal:            raw.Medal,
		opcodes:          opcodes,
		natureEffect:     raw.NatureEffect,
		filterIcons:      raw.FilterIcons,
		bloodIcons:       raw.BloodIcons,
		bloodNames:       raw.BloodNames,
		medalIcons:       raw.MedalIcons,
		skillIcons:       raw.SkillIcons,
		staticIcons:      raw.StaticIcons,
		images:           raw.Images,
		imageBase:        imageBase,
		petbase:          petbase,
		battleCfg:        battleCfg,
		dragonKnightHP:   dragonKnightHP,
		eggGroup:         eggGroup,
		npcPets:          npcPets,
		npcBosses:        npcBosses,
		shinyRefresh:     shinyRefresh,
		pollutionRefresh: pollutionRefresh,
		glassNames:       raw.GlassNames,
		glassColors:      raw.GlassColors,
		glassParticles:   raw.GlassParticles,
		evoIndex:         evoIndex,
		imgFiles:         imgFiles,
		eggConf:          eggConf,
		eggItems:         eggItems,
		eggNPCs:          eggNPCs,
		eggTypes:         eggTypes,
		sizeMedals:       raw.SizeMedals,
		nestFurn:         nestFurn,
	}
	if err := db.loadDmgCalc(); err != nil {
		return nil, err
	}
	if err := db.loadGlassStyles(); err != nil {
		return nil, err
	}
	var cardIcons map[string]CardIcon
	if err := json.Unmarshal(cardIconsJSON, &cardIcons); err != nil {
		return nil, fmt.Errorf("card_icons: %w", err)
	}
	db.cardIcons = cardIcons
	return db, nil
}

func (db *DB) loadGlassStyles() error {
	var raw struct {
		Common map[string]GlassStyle `json:"common"`
		Hidden map[string]GlassStyle `json:"hidden"`
	}
	if err := json.Unmarshal(glassStylesJSON, &raw); err != nil {
		return err
	}
	db.glassCommon = make(map[uint32]GlassStyle, len(raw.Common))
	for k, v := range raw.Common {
		if id, err := strconv.ParseUint(k, 10, 32); err == nil {
			db.glassCommon[uint32(id)] = v
		}
	}
	db.glassHidden = make(map[uint32]GlassStyle, len(raw.Hidden))
	for k, v := range raw.Hidden {
		if id, err := strconv.ParseUint(k, 10, 32); err == nil {
			db.glassHidden[uint32(id)] = v
		}
	}
	return nil
}

// OpcodeNames 返回 opcode 整数到 ZoneSvrCmd 名称的映射。
func (db *DB) OpcodeNames() map[uint16]string { return db.opcodes }

// IsBonusShining 报告该刷新点(npc_content_cfg_id)是否为异色加成刷新点。
// 判据来自 NPC_REFRESH_CONTENT_CONF.is_bonus_shining(静态配置,gen_gamedata.py 导出)。
// 服务器下发实体带 npc_content_cfg_id,据此查表即可在精灵刷新时判定异色,无需进入战斗。
func (db *DB) IsBonusShining(refreshID int32) bool { return db.shinyRefresh[refreshID] }

// IsPollutionRefresh 报告该刷新点(npc_content_cfg_id)是否为污染刷新点。
// 判据来自 NPC_REFRESH_CONTENT_CONF.custom_mutation_type ∈ {2,3,4}(噩梦家族)。
// 草丛里的污染精灵 mutation 不含 CHAOS 位(同异色 VACANT 态不设 SHINING 位),
// 需靠配置表判定。
func (db *DB) IsPollutionRefresh(refreshID int32) bool { return db.pollutionRefresh[refreshID] }

func key(id uint32) string { return strconv.FormatUint(uint64(id), 10) }
