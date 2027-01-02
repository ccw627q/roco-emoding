package pipeline

// 陨星(S4 赛季 白月/紫月陨星 → 打碎后出精灵)的实时战斗识别。
// 数据源(消息结构见 cmd/pcapdump 转储,已离线核对):
//   - 0x1316 ENTER:  战斗开始,含敌我双方单位。
//   - 0x131a ROUND:  每回合下发战场单位,陨星占位(名含"陨星"/base_conf∈[9000,9099])
//                    与「内精灵」都出现在 battle_common_pet_info;内精灵的 mutation_type
//                    即其类型(实测: 1=异色、32=污染、0=普通,奇异/混血为其它码)。
//   - 0x1324 PERFORM: 敌方血量通过 pet_sync_info 里的 attr_type=95(attr_change/attr_result)同步。
//   - 0x132c FINISH:  战斗结束,据此结算一次「盒子」计数并广播结果。
//
// 异色结论只认两个实锤:破壳后的 mutation_type,与破壳前 battle_attr[96]/[1] 的
// 护盾/生命倍率(2=普通、3=异色)。旧的「按绝对血量猜」已删除——S5 花怨鳗普通外壳
// 就有 758,超过 S4 的 610 阈值会被一律判成 100%。

import (
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/ccw627q/roco-emoding/internal/capture"
	"github.com/ccw627q/roco-emoding/internal/gamedata"
	"github.com/ccw627q/roco-emoding/internal/pbdesc"
	"github.com/ccw627q/roco-emoding/internal/pet"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// mutation 是 mutation_type 常用码 -> 中文类型(未知码原样显示)。
// 注意 mutation_type 只对有外观/污染突变的内精灵非 0:
//
//	0=无外观突变(普通或奇异都可能是 0,需靠 blood_id 区分)、1=异色(外观)。
//
// 2~18/污染/奇异等「血脉类」一律以 blood_id(见 bloodName)为准,别用 mutation_type 判。
var mutationName = map[int32]string{
	0:  "普通",
	1:  "异色",
	32: "污染",
}

// bloodName 由 PET_BLOOD_CONF 的 blood id 映射(battle unit.blood_id 即此值):
// 1=普通系、2~18=元素(对应「混乱」)、19~22=首领/巨兽/黑魔法/异核、23=污染、24=奇异。
var elemName = map[int32]string{
	1: "普通", 2: "草", 3: "火", 4: "水", 5: "光", 6: "地", 7: "冰", 8: "龙",
	9: "电", 10: "毒", 11: "虫", 12: "武", 13: "翼", 14: "萌", 15: "幽", 16: "恶",
	17: "机械", 18: "幻",
}

// meteorType 用「外观突变(mutation_type)+血脉(blood_id)」合出权威类型名。
func meteorType(mut, blood int32) string {
	if mut == 1 { // 异色是外观突变,非血脉,最高优先
		return "异色"
	}
	switch blood {
	case 19:
		return "首领"
	case 20:
		return "巨兽"
	case 21:
		return "黑魔法"
	case 22:
		return "异核"
	case 23:
		return "污染"
	case 24:
		return "奇异"
	}
	if s, ok := elemName[blood]; ok && blood >= 2 && blood <= 18 {
		return "混乱·" + s
	}
	if s, ok := mutationName[mut]; ok {
		return s
	}
	if s, ok := elemName[blood]; ok {
		return "混乱·" + s
	}
	return "未知"
}

// meteorState 是单条连接的陨星战斗观测态(换战斗即重置)。
type meteorState struct {
	inBattle bool  // 处于野生/陨星战斗(出现过敌方 gid=0 单位)
	isMeteor bool  // 本场是陨星战(否则按普通野生/PVE 战展示身高/体重/声音)
	round    int32 // 当前回合
	hp       int32 // 敌方当前血量(pet_sync_info.hp_result 最新值)
	maxHP    int32 // 敌方最大血估算:首击(剩血>0)按 伤害+剩血,倒下按累计承伤
	taken    int32 // 敌方累计承伤
	broken   bool  // 陨星外壳已击破(result==0);此后血同步属内精灵,不再累计
	box      int   // 本账号累计结算的陨星盒子数
	// 陨星占位即「内精灵」本体:名(金月/赤月/白月陨星)、mutation_type、blood_id。类型以
	// meteorType(mut,blood) 合出(异色=外观突变 mut=1;污染=blood23;奇异=blood24;混乱=blood2~18)。
	// 血量/体型显示的是占位哨兵值(如 weight=500000),不可当真;打碎后内精灵真实数据才落库。
	starName    string
	starNature  int32 // 陨星/内精灵性格 nature id(如龙棋士)
	starPetID   int32 // 陨星/内精灵的战场 pet_id(我方上阵宠 1-6,敌方 401+)
	enemyName     string
	enemyBase     int32
	enemyMut      int32
	enemyBlood    int32
	enemyMixblood bool // 破盾包(0x1324)的 is_mixblood 标志;具体元素血脉(2..18)未下发前先标"混乱"
	enemyLv       int32
	enemyH      int32
	enemyW      int32
	enemyVoice  int32
	enemyNature int32
	enemySpec   int32 // 敌方特长 speciality_id / pet_speciality_id(仅在服务端下发且 >1 时有效)
	enemyTypes  []int32 // 外壳 skill_dam_type,破壳前用于收窄内精灵候选
	// 进战包 init_info.battle_cfg_id(repeated,取首个):BATTLE_CONF -> MONSTER_CONF.base_id
	// 直接落到内精灵 petbase,是破壳前的确定身份(龙棋士外壳 9006 时有效)。
	battleCfg int32
	// 外壳单位的 battle_attr 直读:内精灵生命上限与外壳护盾上限。
	// 护盾/生命 = 2 普通、= 3 异色,和物种/性格/等级无关,是破壳前的实锤依据。
	shellInner  int32
	shellShield int32
	// 破壳前最后一张卡的 top1 候选名:破壳时与真身回比,记命中率日志验证收窄容差。
	preBreakTop1 string
}

// isStarHp 判断 pet_sync_info 是否属于陨星/内精灵。0x1324 同包会同步双方血量,
// 我方上阵宠是 pet_id 1-6,只认星 pet_id(401+);未知时按敌方 side 的 400+ 段兜底,
// 宁可暂不更新也不把自家精灵的血显示到龙棋士血条上。
func (st *meteorState) isStarHp(petID int32) bool {
	if st.starPetID != 0 {
		return petID == st.starPetID
	}
	return petID >= 400
}

// onMeteor 解析陨星战斗相关消息,并广播实时状态(见 connState.meteor)。
func (p *Pipeline) onMeteor(m capture.Message, acc string) {
	cs := p.conn(m.Session)
	if cs.meteor == nil {
		cs.meteor = &meteorState{}
	}
	st := cs.meteor
	switch m.Opcode {
	case pet.OpBattleEnterNotify:
		p.meteorEnter(st, m, acc)
	case pet.OpBattleRoundStartNotify:
		p.meteorRound(st, m, acc)
	case pet.OpBattlePerformStartNotify:
		p.meteorPerform(st, m, acc)
	case pet.OpBattleFinishNotify:
		p.meteorFinish(st, m, acc)
	}
}

// meteorEnter 0x1316:重置战斗态,解 enemy 单位判断是否陨星战并预置占位名。
// 敌方最大血在进场即下发(见 battle_attrHP):陨星占位单位位于 battle_attr 序列末尾,
// 其末尾值(=敌方最大血,如异色 645/648、普通/污染 430-456)进场即可拿来算异色概率。
func (p *Pipeline) meteorEnter(st *meteorState, m capture.Message, acc string) {
	st.inBattle = false
	st.isMeteor = false
	st.round = 0
	st.hp, st.maxHP, st.taken = 0, 0, 0
	st.broken = false
	st.enemyName, st.enemyBase, st.enemyMut = "", 0, 0
	st.enemyBlood = 0
	st.enemyMixblood = false
	st.enemyLv, st.enemyH, st.enemyW, st.enemyVoice = 0, 0, 0, 0
	st.preBreakTop1 = ""
	st.enemyNature = 0
	st.enemySpec = 0
	st.enemyTypes = st.enemyTypes[:0]
	st.shellInner, st.shellShield = 0, 0
	st.battleCfg = 0
	st.starName = ""
	st.starNature = 0
	st.starPetID = 0
	pd := p.parseBattle(m.Opcode, m.AppBody)
	if pd == nil {
		return
	}
	st.isMeteor = detectEnemyBattleIn(pd)
	if !st.isMeteor && !detectWildBattleIn(pd) { // PVP/非野怪战斗不接管
		return
	}
	st.inBattle = true
	st.starPetID = collectStarPetID(pd)
	if h := battleAttrHP(pd); h > 0 {
		st.hp, st.maxHP = h, h // 进场即知满血
	}
	fillBattleUnits(st, pd)
	if st.isMeteor {
		// 龙棋士外壳进战包带 init_info.battle_cfg_id,直接锁定内精灵身份。
		st.battleCfg = firstInt(pd, "battle_cfg_id")
		p.meteorLogEntry(st, pd)
	}
	p.pushMeteor(st, m.Time, acc, "inbattle")
}

// meteorRound 0x131a:收集战场单位;内精灵的 mutation_type / 体型在此实锤。
// 若 ENTER(0x1316)未带出占位单位(整树没解到),在这里兜底补判一次陨星战。
func (p *Pipeline) meteorRound(st *meteorState, m capture.Message, acc string) {
	pd := p.parseBattle(m.Opcode, m.AppBody)
	if pd == nil {
		return
	}
	if !st.inBattle {
		// 兜底只认陨星:普通野生/PVE 战必须在 0x1316 ENTER 判定(那里有 enemy_team
		// 的 role_uin 可区分 PVP),回合包单独出现时不接管,避免把 PVP 当野怪。
		if !detectEnemyBattleIn(pd) {
			return
		}
		st.isMeteor = true
		st.inBattle = true
		p.pushMeteor(st, m.Time, acc, "inbattle")
	}
	st.round = firstInt(pd, "round")
	if st.starPetID == 0 { // ENTER 没解到时用回合包补一次
		st.starPetID = collectStarPetID(pd)
	}
	// 兜底:进场未取到最大血时(如 ENTER 未带出),首回合 battle_attr 的末尾值即敌方满血。
	if st.maxHP == 0 {
		if h := battleAttrHP(pd); h > 0 {
			st.maxHP, st.hp = h, h
		}
	}
	if mn := firstStr(pd, "star_name"); mn != "" {
		st.starName = mn
	}
	fillBattleUnits(st, pd)
	p.pushMeteor(st, m.Time, acc, "battle")
}

// fillBattleUnits 把战场上的敌方单位填进状态:陨星战区分占位星与内精灵,
// 普通野生/PVE 战则把 gid=0、带身高体重的野怪直接当敌方。
func fillBattleUnits(st *meteorState, pd protoreflect.Message) {
	if inner, shield, ok := collectShellAttrPair(pd); ok {
		st.shellInner, st.shellShield = inner, shield
	}
	if spec := firstPositiveInt(pd, "pet_speciality_id"); spec > 1 {
		st.enemySpec = spec
	}
	for _, u := range collectBattleUnits(pd) {
		if u.Gid > 0 || u.Base <= 0 { // gid>0 是玩家上阵宠;base=0 是空单位/非宠物
			continue
		}
		if st.isMeteor && u.Star() { // 陨星/龙棋士外壳
			st.starName = u.Name
			if u.Nature > 0 {
				st.starNature = u.Nature
			}
			// S5+ 赛季奇遇外壳(9006..9099)的 height/weight/voice/blood 已是内精灵个体值;
			// 破壳前(enemyBase==0)先把这些值带出来,便于提前算体重百分位与候选身份。
			if st.enemyBase == 0 && u.Base >= 9006 && u.Base <= 9099 {
				if u.Height > 0 {
					st.enemyH = u.Height
				}
				if u.Weight > 0 {
					st.enemyW = u.Weight
				}
				if u.Voice != 0 {
					st.enemyVoice = u.Voice
				}
				if u.Blood > 0 {
					st.enemyBlood = u.Blood
				}
				if u.Nature > 0 {
					st.enemyNature = u.Nature
				}
				if u.Speciality > 1 {
					st.enemySpec = u.Speciality
				}
				if u.Lv > 0 {
					st.enemyLv = u.Lv
				}
				if len(u.Types) > 0 {
					st.enemyTypes = append(st.enemyTypes[:0], u.Types...)
				}
			}
			continue
		}
		// 内精灵/野怪:内精灵 name 常为空,不能拿 name=="" 当“尚未找到”,
		// 否则后续 base=0 的空单位会把已取到的 base 覆盖掉。优先带 mutation/blood 的单位,
		// 且绝不用后续回合包里的 0 冲掉 0x1324 破盾包已揭示的异色/奇异/污染血脉。
		if st.enemyBase == 0 || u.Base == st.enemyBase || u.Mut != 0 || u.Blood != 0 {
			if u.Name != "" {
				st.enemyName = u.Name
			}
			st.enemyBase = u.Base
			if u.Mut != 0 && st.enemyMut != 1 {
				st.enemyMut = u.Mut
			}
			if u.Blood != 0 {
				st.enemyBlood = u.Blood
			}
			if u.Lv > 0 {
				st.enemyLv = u.Lv
			}
			if u.Height > 0 {
				st.enemyH = u.Height
			}
			if u.Weight > 0 {
				st.enemyW = u.Weight
			}
			if u.Voice != 0 {
				st.enemyVoice = u.Voice
			}
			if u.Nature > 0 {
				st.enemyNature = u.Nature
			}
			if u.Speciality > 1 {
				st.enemySpec = u.Speciality
			}
		}
	}
}

// detectWildBattleIn 判断是否为普通野生/PVE 战斗:敌方单位 gid=0(怪物/NPC);
// PVP 对手的精灵有玩家 gid,据此排除。陨星战由 detectEnemyBattleIn 先行命中。
func detectWildBattleIn(pd protoreflect.Message) bool {
	if foe, ok := collectPvpTeam(pd, "enemy_team"); ok {
		for _, u := range foe.Pets {
			if u.Gid > 0 { // 对手真实拥有的精灵 → PVP
				return false
			}
		}
	}
	for _, u := range collectBattleUnits(pd) {
		if u.Gid == 0 && u.Height > 0 && u.Weight > 0 {
			return true
		}
	}
	return false
}

// meteorPerform 0x1324:attr_type=95 即敌方血量同步,累计承伤估算最大血;
// 同时解析 S4/S5/S6 破盾表演消息(child_dream_shield_break / dice_shield_break / star_shield_break),
// 补齐被内嵌 pet_info 省略的 is_shiny / is_fantastic(奇异24) / is_nightmare(污染23) / is_mixblood(混乱)。
func (p *Pipeline) meteorPerform(st *meteorState, m capture.Message, acc string) {
	if !st.inBattle {
		return
	}
	pd := p.parseBattle(m.Opcode, m.AppBody)
	if pd == nil {
		return
	}
	changed := false
	if sb, ok := collectShieldBreak(pd); ok {
		st.broken = true
		if sb.BaseConfID > 0 {
			st.enemyBase = sb.BaseConfID
		}
		if sb.IsShiny {
			st.enemyMut = 1
		}
		if sb.IsFantastic {
			st.enemyBlood = 24 // 奇异
		} else if sb.IsNightmare {
			st.enemyBlood = 23 // 污染
		}
		if sb.IsMixblood {
			st.enemyMixblood = true
		}
		if sb.PetInfo != nil {
			fillBattleUnits(st, sb.PetInfo)
		}
		changed = true
	}
	for _, hpcs := range collectHpSync(pd) {
		if !st.isStarHp(hpcs.PetID) {
			continue
		}
		st.hp = hpcs.Result
		st.broken = st.broken || hpcs.Result == 0 // 外壳血量归零即已击破,后续血同步是内精灵的
		if st.broken && st.maxHP > 0 {
			continue // 击破后不再累计,冻结触发时刻的概率
		}
		// attr_type=95:attr_change 为负值(承伤),取正得到本击伤害。
		damage := -hpcs.Change
		if damage < 0 {
			damage = 0
		}
		st.taken += damage
		// 最大血:首次见到剩血>0 → 伤害+剩血即上界;倒下(result==0) → 累计承伤。
		if damage > 0 {
			if hpcs.Result > 0 {
				max := damage + hpcs.Result
				if max > st.maxHP {
					st.maxHP = max
				}
			} else if st.taken > st.maxHP {
				st.maxHP = st.taken
			}
		}
	}
	if changed || st.taken > 0 {
		p.pushMeteor(st, m.Time, acc, "battle")
	}
}

// meteorFinish 0x132c:结算一个盒子,广播最终结果。
func (p *Pipeline) meteorFinish(st *meteorState, m capture.Message, acc string) {
	if !st.inBattle {
		return
	}
	if st.isMeteor {
		st.box++
		meteorLogLine("FINISH star=%q nature=%d(%s) enemy=%q enemyNature=%d(%s) base=%d mut=%d blood=%d lv=%d maxHP=%d prob=%v type=%s",
			st.starName, st.starNature, p.db.Nature(uint32(st.starNature)),
			st.enemyName, st.enemyNature, p.db.Nature(uint32(st.enemyNature)),
			st.enemyBase, st.enemyMut, st.enemyBlood, st.enemyLv, st.maxHP,
			probLog(meteorProb(st.enemyMut, st.enemyBase)), meteorType(st.enemyMut, st.enemyBlood))
	}
	st.inBattle = false // 结算即离开战斗(占位被击破/野怪倒下)
	p.pushMeteor(st, m.Time, acc, "done")
}

// parseBattle 按 opcode 解出动态消息;s2c 无子头,直接从 body 起始解,失败返回 nil。
func (p *Pipeline) parseBattle(op uint16, body []byte) protoreflect.Message {
	md := p.d.FindOp(op)
	if md == nil {
		return nil
	}
	msg := pbdesc.New(md)
	if err := protoUnmarshalDynamic(body, msg); err != nil {
		return nil
	}
	return msg
}

// —— 陨星进战指纹的持久化日志(用于反推 roco_helper 的异色概率) ——
var (
	meteorLogMu   sync.Mutex
	meteorLogFile *os.File
)

// meteorLogLine 追加一行到 exe 同目录的 meteor_capture.log。
func meteorLogLine(format string, args ...any) {
	meteorLogMu.Lock()
	defer meteorLogMu.Unlock()
	if meteorLogFile == nil {
		dir := "."
		if exe, err := os.Executable(); err == nil {
			dir = filepath.Dir(exe)
		}
		f, err := os.OpenFile(filepath.Join(dir, "meteor_capture.log"),
			os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		meteorLogFile = f
	}
	all := append([]any{time.Now().Format("2006-01-02 15:04:05.000")}, args...)
	fmt.Fprintf(meteorLogFile, "[%s] "+format+"\n", all...)
}

// leafF 是浮点叶(概率常以 float 下发,如 0.4997=49.97%,旧 collectLeaves 会丢掉其值)。
type leafF struct {
	name string
	fval float64
}

// collectLeafFloats 递归收集消息树里所有 Float/Double 字段值。
func collectLeafFloats(m protoreflect.Message) []leafF {
	var out []leafF
	fields := m.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		if !m.Has(fd) {
			continue
		}
		v := m.Get(fd)
		switch {
		case fd.IsList() && fd.Kind() == protoreflect.MessageKind:
			l := v.List()
			for j := 0; j < l.Len(); j++ {
				out = append(out, collectLeafFloats(l.Get(j).Message())...)
			}
		case fd.Kind() == protoreflect.FloatKind:
			if fd.IsList() {
				l := v.List()
				for j := 0; j < l.Len(); j++ {
					out = append(out, leafF{string(fd.Name()), float64(l.Get(j).Float())})
				}
			} else {
				out = append(out, leafF{string(fd.Name()), float64(v.Float())})
			}
		case fd.Kind() == protoreflect.DoubleKind:
			if fd.IsList() {
				l := v.List()
				for j := 0; j < l.Len(); j++ {
					out = append(out, leafF{string(fd.Name()), l.Get(j).Float()})
				}
			} else {
				out = append(out, leafF{string(fd.Name()), v.Float()})
			}
		case fd.Kind() == protoreflect.MessageKind:
			if fd.IsList() {
				l := v.List()
				for j := 0; j < l.Len(); j++ {
					out = append(out, collectLeafFloats(l.Get(j).Message())...)
				}
			} else {
				out = append(out, collectLeafFloats(v.Message())...)
			}
		}
	}
	return out
}

// meteorLogEntry 记录一次陨星进战的完整指纹,含命中率字段候选(float)、非零 battle_attr 等。
func (p *Pipeline) meteorLogEntry(st *meteorState, pd protoreflect.Message) {
	if st == nil || pd == nil {
		return
	}
	var battl []int32
	var probL []leafF
	for _, l := range collectLeaves(pd, 0) {
		if l.name == "battle_attr" && l.ival != 0 {
			battl = append(battl, l.ival)
		}
	}
	for _, lf := range collectLeafFloats(pd) {
		if lf.fval != 0 {
			probL = append(probL, lf)
		}
	}
	// 进战包已带 battle_common_pet_info.nature;先记下来,回合包再兜底刷新。
	if st.starNature == 0 || st.enemyNature == 0 {
		for _, u := range collectBattleUnits(pd) {
			if u.Nature == 0 {
				continue
			}
			if u.Star() {
				if st.starNature == 0 {
					st.starNature = u.Nature
				}
				if st.starName == "" {
					st.starName = u.Name
				}
				continue
			}
			if u.Gid == 0 && st.enemyNature == 0 {
				st.enemyNature = u.Nature
			}
		}
	}
	meteorLogLine(
		"ENTER star=%q nature=%d(%s) base=%d mut=%d blood=%d lv=%d maxHP=%d battle_attr=%v floats=%v",
		st.starName, st.starNature, p.db.Nature(uint32(st.starNature)),
		st.enemyBase, st.enemyMut, st.enemyBlood, st.enemyLv, st.maxHP, battl, probL)
}

// —— 动态字段提取 ——

type meteorUnit struct {
	Gid        int32 // 归属我方(玩家已拥有且上阵)的宠物才有非零 gid;星占位/内精灵 gid=0
	Name       string
	Base       int32
	Mut        int32
	Blood      int32
	Lv         int32
	Height     int32
	Weight     int32
	Voice      int32
	Nature     int32
	Speciality int32   // speciality_id / real_speciality_ids(>1 有效,1 为「无」)
	Types      []int32 // skill_dam_type(SkillDamType 枚举值)
}

// battle_attr 里我们关心的两个属性 id(下标即 AttributeType 枚举值)。
const (
	attrInnerMaxHP  = 1  // AT_HPMAX 内精灵生命上限
	attrShellShield = 96 // AI_BOX_SHIELD_MAX 外壳护盾上限
)

// shellAttrPair 取外壳单位的内精灵生命上限与护盾上限;字段缺失或为 0 时 ok=false。
func shellAttrPair(attrs []int32) (inner, shield int32, ok bool) {
	if len(attrs) <= attrShellShield {
		return 0, 0, false
	}
	inner, shield = attrs[attrInnerMaxHP], attrs[attrShellShield]
	return inner, shield, inner > 0 && shield > 0
}

// collectShellAttrPair 从 battle_inside_pet_info 侧取龙棋士外壳的两个上限。
// battle_attr 只挂在 inside(BattleInsidePetInfo)上,PetData 里没有这个字段,
// 而 inside 也带 base_conf_id,据此认准 9000 系的占位单位。
func collectShellAttrPair(m protoreflect.Message) (inner, shield int32, ok bool) {
	walkMessage(m, 0, true, func(_ protoreflect.Name, msg protoreflect.Message) bool {
		if ok {
			return false
		}
		if base := firstInt(msg, "base_conf_id"); base < 9000 || base > 9099 {
			return true
		}
		attrs := make([]int32, 0, attrShellShield+1)
		for _, l := range collectLeaves(msg, 0) {
			if l.name == "battle_attr" {
				attrs = append(attrs, l.ival)
			}
		}
		inner, shield, ok = shellAttrPair(attrs)
		return true
	}, "battle_inside_pet_info")
	return inner, shield, ok
}

// shellShinyState 把护盾/生命倍率映射为实锤结论。
// 2026-11-07 实测:普通 314/157=2.000、异色 471/157=3.000,且同一只盒子用道具
// 把内精灵改成异色后,下一次进战护盾立刻按 3 倍下发。只认这两档,
// 落在中间(第二层已破壳、字段缺失等)返回 ok=false,交给生命表倍率兜底。
func shellShinyState(ratio float64) (state string, ok bool) {
	switch {
	case ratio >= 2.85:
		return "shiny", true
	case ratio >= 1.85 && ratio <= 2.15:
		return "normal", true
	default:
		return "", false
	}
}

func (u meteorUnit) Star() bool {
	return u.Base >= 9000 && u.Base <= 9099 || containsAny(u.Name, "陨星")
}

func containsAny(s string, keys ...string) bool {
	for _, k := range keys {
		if s != "" && len(s) >= len(k) && indexOfStr(s, k) >= 0 {
			return true
		}
	}
	return false
}

func indexOfStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func firstInt(m protoreflect.Message, key string) int32 {
	leaves := collectLeaves(m, 0)
	for _, l := range leaves {
		if l.name == key {
			return l.ival
		}
	}
	return 0
}

func firstPositiveInt(m protoreflect.Message, key string) int32 {
	for _, l := range collectLeaves(m, 0) {
		if l.name == key && l.ival > 0 {
			return l.ival
		}
	}
	return 0
}

func firstStr(m protoreflect.Message, key string) string {
	leaves := collectLeaves(m, 0)
	for _, l := range leaves {
		if l.name == key && l.text != "" {
			return l.text
		}
	}
	return ""
}

// collectStarPetID 从 battle_inside_pet_info 里找陨星/内精灵的 pet_id。
// 战场编号固定:我方上阵宠 1-6,敌方 side 从 401 起。pet_sync_info 只按 pet_id
// 关联,血量必须认准敌方这一只,否则同包里的我方回血会把敌方血条覆盖掉。
func collectStarPetID(m protoreflect.Message) int32 {
	var id int32
	walkMessage(m, 0, true, func(_ protoreflect.Name, msg protoreflect.Message) bool {
		pid := msg.Descriptor().Fields().ByName("pet_id")
		if pid == nil || !msg.Has(pid) {
			return true
		}
		v := leafFor(pid, msg.Get(pid)).ival
		if v >= 400 {
			id = v
			return false
		}
		return true
	}, "battle_inside_pet_info")
	return id
}

// collectBattleUnits 遍历战场的所有 battle_common_pet_info,聚合为单位快照。
func collectBattleUnits(m protoreflect.Message) []meteorUnit {
	var out []meteorUnit
	walkMessage(m, 0, true, func(nm protoreflect.Name, msg protoreflect.Message) bool {
		leaves := collectLeaves(msg, 0)
		var u meteorUnit
		for _, l := range leaves {
			switch l.name {
			case "gid":
				u.Gid = l.ival
			case "name":
				u.Name = l.text
			case "base_conf_id":
				u.Base = l.ival
			case "mutation_type":
				u.Mut = l.ival
			case "blood_id":
				u.Blood = l.ival
			case "level":
				u.Lv = l.ival
			case "height":
				u.Height = l.ival
			case "weight":
				u.Weight = l.ival
			case "voice":
				u.Voice = l.ival
			case "nature":
				u.Nature = l.ival
			case "speciality_id", "pet_speciality_id":
				if l.ival > 1 {
					u.Speciality = l.ival
				}
			case "real_speciality_ids":
				if u.Speciality <= 1 && l.ival > 1 {
					u.Speciality = l.ival
				}
			case "skill_dam_type":
				u.Types = append(u.Types, l.ival)
			}
		}
		out = append(out, u)
		return true
	}, "battle_common_pet_info")
	return out
}

type shieldBreak struct {
	PetID       int32
	BaseConfID  int32
	IsShiny     bool
	IsFantastic bool
	IsNightmare bool
	IsMixblood  bool
	PetInfo     protoreflect.Message
}

// collectShieldBreak 从 0x1324 PERFORM 中提取赛季奇遇破盾结构(S6 child_dream_shield_break /
// S5 dice_shield_break / S4 star_shield_break)。S6 破盾内嵌的 pet_info.pet_data 省略了
// blood_id(47),而是把外观/血脉标志放在破盾结构本身的字段 4..7(is_shiny/is_fantastic/
// is_nightmare/is_mixblood)。只读取破盾结构的直属标量,避免误读内嵌 pet_info 同名字段。
func collectShieldBreak(m protoreflect.Message) (shieldBreak, bool) {
	var got shieldBreak
	var found bool
	for _, fieldName := range []string{
		"child_dream_shield_break",
		"dice_shield_break",
		"star_shield_break",
	} {
		walkMessage(m, 0, true, func(_ protoreflect.Name, msg protoreflect.Message) bool {
			if found {
				return false
			}
			fields := msg.Descriptor().Fields()
			for i := 0; i < fields.Len(); i++ {
				fd := fields.Get(i)
				if !msg.Has(fd) {
					continue
				}
				v := msg.Get(fd)
				if fd.Kind() == protoreflect.MessageKind {
					if string(fd.Name()) == "pet_info" && !fd.IsList() {
						got.PetInfo = v.Message()
					}
					continue
				}
				if fd.IsList() {
					continue
				}
				l := leafFor(fd, v)
				switch l.name {
				case "pet_id":
					got.PetID = l.ival
				case "base_conf_id":
					got.BaseConfID = l.ival
				case "is_shiny":
					got.IsShiny = l.ival != 0
				case "is_fantastic":
					got.IsFantastic = l.ival != 0
				case "is_nightmare":
					got.IsNightmare = l.ival != 0
				case "is_mixblood":
					got.IsMixblood = l.ival != 0
				}
			}
			found = true
			return false
		}, fieldName)
		if found {
			return got, true
		}
	}
	return shieldBreak{}, false
}

type hpSync struct {
	PetID  int32 // pet_sync_info.pet_id:我方 1-6,陨星/内精灵 401+
	Change int32
	Result int32
}

// collectHpSync 提取 pet_sync_info 中的敌方血量同步(attr_type=95 击破信号 + 逐击 hp_change/hp_result)。
func collectHpSync(m protoreflect.Message) []hpSync {
	var out []hpSync
	walkMessage(m, 0, true, func(nm protoreflect.Name, msg protoreflect.Message) bool {
		// 敌方(陨星外壳)血量的两种同步形态都要吃:
		//   - attr_type=95: 仅在击破时下发(attr_change 负承伤 / attr_result=0);
		//   - hp_change/hp_result: 每击实时同步(如 -23 → 428)。陨星外壳是纯被动,
		//     战斗中只有它掉血,所以这些时段性血量必属敌方,可据此首击即估算最大血。
		var petID, change, result int32
		has95, hasHp := false, false
		leaves := collectLeaves(msg, 0)
		for _, l := range leaves {
			switch l.name {
			case "pet_id":
				petID = l.ival
			case "attr_type":
				if l.ival == 95 {
					has95 = true
				}
			case "attr_change":
				change = l.ival
			case "attr_result":
				result = l.ival
			case "hp_change":
				hasHp = true
				change = l.ival
			case "hp_result":
				hasHp = true
				result = l.ival
			}
		}
		if has95 || hasHp {
			out = append(out, hpSync{PetID: petID, Change: change, Result: result})
		}
		return true
	}, "pet_sync_info")
	return out
}

type leaf struct {
	name string
	ival int32
	text string
}

// collectLeaves 收集消息子树里全部标量叶子(字段名->值),用于按名查找。
func collectLeaves(m protoreflect.Message, depth int) []leaf {
	var out []leaf
	fields := m.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		if !m.Has(fd) {
			continue
		}
		v := m.Get(fd)
		switch {
		case fd.IsList() && fd.Kind() == protoreflect.MessageKind:
			l := v.List()
			for j := 0; j < l.Len(); j++ {
				out = append(out, collectLeaves(l.Get(j).Message(), depth+1)...)
			}
			continue
		case fd.IsList() && fd.Kind() == protoreflect.EnumKind:
			l := v.List()
			for j := 0; j < l.Len(); j++ {
				out = append(out, leaf{name: string(fd.Name()), ival: int32(l.Get(j).Enum())})
			}
			continue
		case fd.IsList():
			l := v.List()
			for j := 0; j < l.Len(); j++ {
				out = append(out, leafFor(fd, l.Get(j)))
			}
			continue
		case fd.Kind() == protoreflect.MessageKind:
			// 不深入信息量大的子树(enemy 的队伍/玩家数据),避免误抓;但 battle 单位要
			// 单独由 collectBattleUnits 处理,故这里只管聚合直属标量。
			out = append(out, collectLeaves(v.Message(), depth+1)...)
		default:
			out = append(out, leafFor(fd, v))
		}
	}
	return out
}

func leafFor(fd protoreflect.FieldDescriptor, v protoreflect.Value) leaf {
	switch fd.Kind() {
	case protoreflect.StringKind:
		return leaf{name: string(fd.Name()), text: v.String()}
	case protoreflect.BytesKind:
		return leaf{name: string(fd.Name()), text: string(v.Bytes())}
	case protoreflect.EnumKind:
		return leaf{name: string(fd.Name()), ival: int32(v.Enum())}
	case protoreflect.BoolKind:
		if v.Bool() {
			return leaf{name: string(fd.Name()), ival: 1}
		}
		return leaf{name: string(fd.Name()), ival: 0}
	// 有符号整型走 .Int();无符号整型走 .Uint()(base_conf_id 等字段为 int32,但同树里
	// 常混有 uint32 字段,若一律 .Int() 会因类型不匹配 panic)。
	case protoreflect.Int32Kind, protoreflect.Int64Kind,
		protoreflect.Sint32Kind, protoreflect.Sint64Kind,
		protoreflect.Sfixed32Kind, protoreflect.Sfixed64Kind:
		return leaf{name: string(fd.Name()), ival: int32(v.Int())}
	case protoreflect.Uint32Kind, protoreflect.Uint64Kind,
		protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
		return leaf{name: string(fd.Name()), ival: int32(v.Uint())}
	default: // Float/Double 等,仅记名
		return leaf{name: string(fd.Name())}
	}
}

// walkMessage 递归访问子树里所有名为 want 的 message 字段(含列表元素)。
func walkMessage(m protoreflect.Message, depth int, dig bool,
	cb func(protoreflect.Name, protoreflect.Message) bool, want string) {
	if depth > 16 {
		return
	}
	fields := m.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		if !m.Has(fd) || fd.Kind() != protoreflect.MessageKind {
			continue
		}
		v := m.Get(fd)
		if fd.IsList() {
			l := v.List()
			for j := 0; j < l.Len(); j++ {
				em := l.Get(j).Message()
				if string(fd.Name()) == want {
					if !cb(fd.Name(), em) {
						return
					}
					continue
				}
				if dig {
					walkMessage(em, depth+1, true, cb, want)
				}
			}
		} else {
			em := v.Message()
			if string(fd.Name()) == want {
				if !cb(fd.Name(), em) {
					return
				}
				continue
			}
			if dig {
				walkMessage(em, depth+1, true, cb, want)
			}
		}
	}
}

// detectEnemyBattle 粗略判断是否为陨星战斗:整树扫描,任一基号 9000 系或名字含"陨星"即命中。
func (p *Pipeline) detectEnemyBattle(md protoreflect.MessageDescriptor, body []byte) bool {
	if p.d == nil {
		return false
	}
	msg := pbdesc.New(md)
	if protoUnmarshalDynamic(body, msg) != nil {
		return false
	}
	return detectEnemyBattleIn(msg)
}

// detectEnemyBattleIn 递归扫描整棵消息树:命中「is_continuous_catch_battle=true」
// (1.120+ 赛季连捕奇遇标记)、「base_conf_id∈[9000,9099]」或任意字符串含"陨星"。
func detectEnemyBattleIn(msg protoreflect.Message) bool {
	for _, l := range collectLeaves(msg, 0) {
		if l.name == "is_continuous_catch_battle" && l.ival != 0 {
			return true
		}
		if l.name == "base_conf_id" && l.ival >= 9000 && l.ival <= 9099 {
			return true
		}
		if l.text != "" && indexOfStr(l.text, "陨星") >= 0 {
			return true
		}
	}
	return false
}

// battleAttrHP 从战斗进场/回合消息里取敌方最大血。
// battle_attr 是各单位属性数组按序拼成一个扁平列表,敌方(陨星占位)单位恒在最后,
// 其末尾两个值是该单位的当前/最大血。S5 龙棋士外壳可超过 1000(异色花怨鳗 1137),
// 不能再按旧的 <1000 上限过滤。该值在 0x1316 ENTER / 0x131a ROUND 进场即下发。
func battleAttrHP(m protoreflect.Message) int32 {
	vals := make([]int32, 0, 128)
	for _, l := range collectLeaves(m, 0) {
		if l.name == "battle_attr" {
			vals = append(vals, l.ival)
		}
	}
	return lastBattleAttrHP(vals)
}

func lastBattleAttrHP(vals []int32) int32 {
	if n := len(vals); n >= 2 {
		v := vals[n-1]
		if v > 0 && v == vals[n-2] && v < 1_000_000 {
			return v
		}
	}
	for i := len(vals) - 1; i >= 0; i-- {
		if vals[i] > 0 && vals[i] < 1000 {
			return vals[i]
		}
	}
	return 0
}

// protoUnmarshalDynamic 把字节灌进动态消息。AppBody 尾部带校验尾(tsf4g 锚点,约 9~24B),
// 不能直接 proto.Unmarshal(会因尾字节解不出而报 invalid wire)。故以 tsf4g 为锚点回退尝试
// 候选终点,取「无未知字段 + 回序列化长度一致 + 消费最多」者(与 pcapdump/typed.go 的 decodeTyped 同法)。
// s2c 战斗消息起始偏移为 0,故只剥尾部。
func protoUnmarshalDynamic(body []byte, m protoreflect.Message) error {
	ends := []int{len(body)}
	if tail := indexOfBytes(body, []byte("tsf4g")); tail >= 0 {
		for e := tail; e >= tail-24 && e >= 0; e-- {
			ends = append(ends, e)
		}
	}
	best, bestExact := -1, false
	for _, e := range ends {
		seg := body[:e]
		mif := m.Interface()
		if err := proto.Unmarshal(seg, mif); err != nil {
			continue
		}
		if len(m.GetUnknown()) > 0 { // 有未知字段说明终点或类型不对
			continue
		}
		out, err := proto.Marshal(mif)
		exact := err == nil && len(out) == len(seg) // 回序列化长度一致的边界最可信
		if best < 0 || (exact && !bestExact) || (exact == bestExact && e > best) {
			best, bestExact = e, exact
		}
	}
	if best < 0 {
		return fmt.Errorf("meteor: 无法解析战斗消息尾部")
	}
	return proto.Unmarshal(body[:best], m.Interface())
}

// indexOfBytes 返回子串 sub 在 b 中的下标,未命中返回 -1。
func indexOfBytes(b, sub []byte) int {
	if len(sub) == 0 || len(sub) > len(b) {
		return -1
	}
	for i := 0; i+len(sub) <= len(b); i++ {
		if string(b[i:i+len(sub)]) == string(sub) {
			return i
		}
	}
	return -1
}

// pushMeteor 广播一条战斗实时状态(meteor=true 为陨星战,false 为普通野生/PVE 战)。
func (p *Pipeline) pushMeteor(st *meteorState, t time.Time, acc string, state string) {
	var prob any
	if st.isMeteor { // 破壳后按 mutation_type 实锤;破壳前等 battle_attr 倍率
		prob = meteorProb(st.enemyMut, st.enemyBase)
	}
	enemyName := st.enemyName
	if enemyName == "" && st.enemyBase > 0 {
		if info, ok := p.db.PetBase(uint32(st.enemyBase)); ok {
			enemyName = info.Name
		}
	}
	// 破壳前只有外壳(9006)。首选直读外壳单位的 battle_attr:[1] 是内精灵生命上限、
	// [96] 是外壳护盾上限,倍率 3=异色、2=普通(实测,且道具改异色后下一次进战立刻生效),
	// 与物种/性格/等级无关。读不到时才退回「体型候选 + 生命表倍率」的估算。
	// 龙棋士(9006)外壳:进战包的 init_info.battle_cfg_id 指向 BATTLE_CONF,再经
	// MONSTER_CONF.base_id 落到 petbase,这是破壳前的确定身份(不再猜体型候选)。
	var shellPetID uint32
	var shellPet gamedata.PetBaseInfo
	var shellPetOK bool
	if st.isMeteor && st.enemyBase == 0 && st.battleCfg > 0 {
		shellPetID, shellPet, shellPetOK = p.db.PetBaseByBattleCfg(uint32(st.battleCfg))
	}
	var candidates []gamedata.PetBaseCandidate
	var shinyRatio float64
	var shinyNormal int32
	var shinyState string
	var shinySpecies string
	var shinyExact bool
	if st.isMeteor && st.enemyBase == 0 && !shellPetOK && st.enemyH > 0 && st.enemyW > 0 {
		candidates = p.db.PetShellCandidates(st.enemyH, st.enemyW, st.enemyTypes, 6)
	}
	if st.isMeteor && st.enemyBase == 0 && st.shellInner > 0 && st.shellShield > 0 {
		r := float64(st.shellShield) / float64(st.shellInner)
		if state, ok := shellShinyState(r); ok {
			shinyRatio, shinyNormal, shinyState, shinyExact = r, st.shellInner, state, true
			if st.enemyMut != 1 {
				prob = 0.0
				if state == "shiny" {
					prob = 1.0
				}
			}
		}
	}
	if st.isMeteor && st.enemyBase == 0 && st.enemyLv > 0 && len(candidates) > 0 && (st.shellInner > 0 || st.maxHP > 1) {
		nature := st.enemyNature
		if nature <= 0 {
			nature = st.starNature
		}
		if st.shellInner > 0 {
			// 有内部生命上限就按它收窄候选:与异色无关,也不会被护盾的 2/3 倍结构带偏
			// (菇菇丁/小灵面这类体型重叠形态靠这一步排除)。
			candidates = rankShellCandidatesByInner(candidates, p.db, st.enemyLv, nature, st.shellInner)
		} else {
			// 退回旧口径:先让生命表对得上的候选坐庄,再按外壳 HP 倍率剔除不可能的形态。
			candidates = rankShellCandidates(candidates, p.db, st.enemyLv, st.maxHP, uint32(nature))
			candidates = filterShellCandidates(candidates, p.db, st.enemyLv, st.maxHP, uint32(nature))
		}
		// 破壳前记住 top1,破壳后与真身回比记命中率,用于验证收窄容差是否误杀。
		if st.enemyBase == 0 {
			if len(candidates) > 0 {
				st.preBreakTop1 = candidates[0].Name
			}
		} else if st.preBreakTop1 != "" {
			trueName := st.enemyName
			if info, ok := p.db.PetBase(uint32(st.enemyBase)); ok && info.Name != "" {
				trueName = info.Name
			}
			log.Printf("龙棋士破壳核对: 破壳前top1=%s 真身=%s 命中=%v (lv%d inner%d)",
				st.preBreakTop1, trueName, st.preBreakTop1 == trueName, st.enemyLv, st.shellInner)
			st.preBreakTop1 = ""
		}
		if !shinyExact && st.maxHP > 1 {
			c := candidates[0]
			if info := candidateShellInfo(p.db, c, st.enemyLv, st.maxHP, uint32(nature)); info.OK {
				shinyRatio = info.Ratio
				shinyNormal = info.Normal
				shinySpecies = c.Name
				shinyState = info.State
				if st.enemyMut != 1 {
					if info.Valid {
						prob = info.Prob
					} else {
						prob = nil
					}
				}
			}
		}
	}
	payload := map[string]any{
		"ts":       t.Unix(),
		"box":      st.box,
		"meteor":   st.isMeteor,
		"state":    state, // inbattle | battle | done
		"in":       st.inBattle,
		"star":     st.starName,
		"enemy":    enemyName,
		"base":     st.enemyBase,
		"mut":      st.enemyMut,
		"blood":    st.enemyBlood,
		"typeName": displayedMeteorType(st, shinyState),
		"lv":       st.enemyLv,
		"height":   st.enemyH,
		"weight":   st.enemyW,
		"voice":    st.enemyVoice,
		"hp":       st.hp,
		"max":      st.maxHP,
		"prob":     prob,
	}
	if shellPetOK {
		// 破壳前由 battle_cfg_id 锁定的内精灵身份:名字/头像直接给前端,
		// 不再显示"疑似内精灵"候选。破壳后统一走 enemyBase 的 img。
		sp := map[string]any{"id": shellPetID, "name": shellPet.Name}
		// 异色已由护盾倍率实锤(shinyState=shiny)时直接给异色头像(缺图自动回退普通)。
		if img := p.db.PetImageByBase(shellPetID, st.enemyMut == 1 || shinyState == "shiny").Head; img != "" {
			sp["img"] = img
		}
		payload["shellPet"] = sp
		// 破壳后与真身回比,继续记命中率日志。
		if st.preBreakTop1 == "" {
			st.preBreakTop1 = shellPet.Name
		}
	}
	if len(candidates) > 0 {
		payload["candidates"] = candidates
	}
	if shinyExact {
		payload["shinyExact"] = true
		payload["shellInner"] = st.shellInner
		payload["shellShield"] = st.shellShield
	}
	if shinyRatio > 0 {
		payload["shinyRatio"] = math.Round(shinyRatio*100) / 100
		payload["shinyNormal"] = shinyNormal
		payload["shinyState"] = shinyState
		payload["shinySpecies"] = shinySpecies
	}
	nature := st.starNature
	if !st.isMeteor {
		nature = st.enemyNature // 普通野怪没有占位星,性格取敌方本体
	}
	if nature > 0 {
		payload["nature"] = nature
		payload["natureName"] = p.db.Nature(uint32(nature))
		// 性格对六维的 +10%/-10% 维度(1生命 2物攻 3魔攻 4物防 5魔防 6速度),
		// 供前端在性格旁标出对应属性图标与升降箭头。
		ne := p.db.NatureEffect(uint32(nature))
		payload["naturePos"] = ne.Pos
		payload["natureNeg"] = ne.Neg
	}
	if st.enemyNature > 0 {
		payload["enemyNature"] = st.enemyNature
		payload["enemyNatureName"] = p.db.Nature(uint32(st.enemyNature))
	}
	if st.enemyBase > 0 {
		if img := p.db.PetImageByBase(uint32(st.enemyBase), st.enemyMut == 1).Head; img != "" {
			payload["img"] = img
		}
	}
	if st.enemySpec > 1 {
		if name := p.db.Speciality(uint32(st.enemySpec)); name != "" && name != "无" {
			payload["speciality"] = name
			payload["specialityId"] = st.enemySpec
		}
	}
	if st.enemyBlood > 0 {
		if name := p.db.BloodName(uint32(st.enemyBlood)); name != "" {
			payload["bloodName"] = name
		}
		if icon := p.db.BloodIcon(uint32(st.enemyBlood)); icon != "" {
			payload["bloodIcon"] = icon
		}
	}
	// 身高/体重百分位(口径同宠物列表/野生宠):当前身高/体重在该形态区间的位置。
	// 破壳前已由 battle_cfg_id 锁定内精灵(shellPetID)或体型候选唯一时,直接提前算,不必等破壳。
	sizeBase := uint32(st.enemyBase)
	if sizeBase == 0 && shellPetOK {
		sizeBase = shellPetID
	} else if sizeBase == 0 && len(candidates) == 1 {
		sizeBase = candidates[0].ID
	}
	var rawTypes []int32
	if sizeBase > 0 {
		if info, ok := p.db.PetBase(sizeBase); ok {
			rawTypes = info.UnitTypes
			if st.enemyH > 0 {
				if pct := pet.SizePercentile(float64(st.enemyH)/100,
					float64(info.HeightLow)/100, float64(info.HeightHigh)/100); pct != nil {
					payload["heightPct"] = *pct
				}
			}
			if st.enemyW > 0 {
				if pct := pet.SizePercentile(float64(st.enemyW)/1000,
					float64(info.WeightLow)/1000, float64(info.WeightHigh)/1000); pct != nil {
					payload["weightPct"] = *pct
				}
			}
		}
	}
	if len(rawTypes) == 0 && len(st.enemyTypes) > 0 {
		rawTypes = st.enemyTypes
	}
	if len(rawTypes) > 0 {
		pts := make([]map[string]string, 0, len(rawTypes))
		for _, tid := range rawTypes {
			ic := p.db.SkillDamTypeIcon(tid)
			nm := p.db.SkillDamType(tid)
			if ic != "" || nm != "" {
				pts = append(pts, map[string]string{"name": nm, "icon": ic})
			}
		}
		if len(pts) > 0 {
			payload["petTypes"] = pts
		}
	}
	p.srv.SetLastMeteorLive(acc, payload)
	p.srv.Hub().Broadcast("meteor", acc, payload)
}

// natureHPFactor 把 +生命性格表值换算到实际性格:HP+ 1.0、中性 1/1.1、HP- 0.9/1.1。
func natureHPFactor(ne gamedata.NatureEffect) float64 {
	switch {
	case ne.Pos == 1:
		return 1
	case ne.Neg == 1:
		return 0.9 / 1.1
	default:
		return 1 / 1.1
	}
}

type shellCandidateInfo struct {
	Ratio  float64
	Normal int32
	Prob   float64
	Valid  bool
	State  string
	OK     bool
	Exact  bool    // 用户生命表里有该形态的普通/异色基准
	Err    float64 // 外壳HP 与「普通」或「异色」基准的最小相对误差
}

// shellMatchTol 表内基准可容忍的相对误差:实测个体在 ±4% 内,留些余量。
const shellMatchTol = 0.10

// candidateShellInfo 用候选种正常血量和外壳实际性格,算出该候选对应的异色倍率档。
func candidateShellInfo(db *gamedata.DB, c gamedata.PetBaseCandidate, level, shellHP int32, nature uint32) shellCandidateInfo {
	if c.HP == 0 || level <= 0 || shellHP <= 1 {
		return shellCandidateInfo{}
	}
	normal := gamedata.NormalShellHP(c.HP, uint32(level))
	tableNormal, tableShiny, inTable := db.DragonKnightHP(c.ID, level)
	if inTable && nature > 0 {
		normal = float64(tableNormal) * natureHPFactor(db.NatureEffect(nature))
	}
	if normal <= 0 {
		return shellCandidateInfo{}
	}
	ratio := float64(shellHP) / normal
	prob, valid, state := shellShinyInference(ratio)
	info := shellCandidateInfo{
		Ratio: ratio, Normal: int32(math.Round(normal)), Prob: prob,
		Valid: valid, State: state, OK: true,
	}
	if inTable {
		info.Exact = true
		info.Err = shellTableErr(db, shellHP, tableNormal, tableShiny, nature)
	}
	return info
}

// shellTableErr 外壳HP 与表内「普通 / 异色」两档基准的最小相对误差。
// 性格未知时三种系数都试,免得性格缺失把正确形态挡在表匹配之外。
func shellTableErr(db *gamedata.DB, shellHP int32, normal, shiny uint32, nature uint32) float64 {
	factors := []float64{1, 1 / 1.1, 0.9 / 1.1}
	if nature > 0 {
		factors = []float64{natureHPFactor(db.NatureEffect(nature))}
	}
	best := math.Inf(1)
	for _, f := range factors {
		for _, base := range []float64{float64(normal) * f, float64(shiny) * f} {
			if base <= 0 {
				continue
			}
			if e := math.Abs(float64(shellHP)-base) / base; e < best {
				best = e
			}
		}
	}
	return best
}

// rankShellCandidates 把「生命表基准能解释外壳HP」的候选提到最前再参与推断。
// 体型区间重叠时窄区间形态排前(小剪影 vs 小灵面),但它的估算基准偏低,会把
// 普通个体算成约 1.5 倍的假异色;表值是实测血量,优先采信对得上的那一档。
func rankShellCandidates(cands []gamedata.PetBaseCandidate, db *gamedata.DB, level, shellHP int32, nature uint32) []gamedata.PetBaseCandidate {
	if len(cands) <= 1 {
		return cands
	}
	idx := -1
	for i, c := range cands {
		if info := candidateShellInfo(db, c, level, shellHP, nature); info.Exact && info.Err <= shellMatchTol {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return cands
	}
	out := make([]gamedata.PetBaseCandidate, 0, len(cands))
	out = append(out, cands[idx])
	out = append(out, cands[:idx]...)
	out = append(out, cands[idx+1:]...)
	return out
}

// filterShellCandidates 保留与外壳 HP 倍率一致的候选:
// 第一遍剔除「基准高于实际血量」的不可能形态,第二遍按坐庄候选的档位保留同类候选:
// 异色只留异色/存疑,普通只留普通/存疑;坐庄本身异常时不再删,避免错误候选把真实形态过滤掉。
func filterShellCandidates(cands []gamedata.PetBaseCandidate, db *gamedata.DB, level, shellHP int32, nature uint32) []gamedata.PetBaseCandidate {
	if len(cands) <= 1 {
		return cands
	}
	infos := make([]shellCandidateInfo, len(cands))
	for i, c := range cands {
		infos[i] = candidateShellInfo(db, c, level, shellHP, nature)
	}
	keep := make([]bool, len(cands))
	anchor := -1
	kept := 0
	for i, info := range infos {
		keep[i] = !info.OK || info.State != "impossible"
		if keep[i] {
			kept++
			if anchor < 0 && info.OK {
				anchor = i
			}
		}
	}
	if kept == 0 {
		return cands
	}
	if anchor >= 0 {
		switch infos[anchor].State {
		case "shiny":
			for i, info := range infos {
				if info.OK {
					keep[i] = info.State == "shiny" || info.State == "suspect"
				}
			}
		case "normal":
			for i, info := range infos {
				if info.OK {
					keep[i] = info.State == "normal" || info.State == "suspect"
				}
			}
		case "suspect":
			for i, info := range infos {
				if info.OK {
					keep[i] = info.State != "abnormal" && info.State != "impossible"
				}
			}
		}
	}
	out := make([]gamedata.PetBaseCandidate, 0, len(cands))
	for i, c := range cands {
		if keep[i] {
			out = append(out, c)
		}
	}
	return out
}

// 内部生命上限(battle_attr[1])口径:只剔「整理表预测不可能」的候选——inner 低于表值
// 下限(个体/努力≥0)或高于表值+满配上限。拟合候选(无表值)一律保留:拟合误差 2~9% 与
// 物种差同量级,按 dev 硬剔会误杀真身(2026-11-21 B 场实测)。表值候选远离 inner 时判死,
// 使强匹配场(如异色小翼龙)破壳前即收敛单候选;排序仍按 dev。
const shellInnerTableSlack = 2 // 表值下限容差(取整/性格归一化误差)

// candidateInnerDev 算候选形态在该等级/性格下的预测内部生命上限与实测值的相对误差。
// 生命表「普通」列是 +HP 性格的外壳护盾,而护盾=2×内部生命,所以内部生命=表值/2 再按
// 性格归一化;表里没有该形态时退回拟合公式(实测误差 2~9%)。性格未知时三种系数都试。
// 返回 (相对误差, 预测值, 是否来自整理表, 是否可算)。
func candidateInnerDev(db *gamedata.DB, c gamedata.PetBaseCandidate, level, nature, inner int32) (float64, float64, bool, bool) {
	if c.HP == 0 || level <= 0 || inner <= 0 {
		return 0, 0, false, false
	}
	shield := gamedata.NormalShellHP(c.HP, uint32(level))
	fromTable := false
	if n, _, ok := db.DragonKnightHP(c.ID, level); ok && n > 0 {
		shield, fromTable = float64(n), true
	}
	if shield <= 0 {
		return 0, 0, false, false
	}
	factors := []float64{1, 1 / 1.1, 0.9 / 1.1}
	if nature > 0 {
		factors = []float64{natureHPFactor(db.NatureEffect(uint32(nature)))}
	}
	best := math.Inf(1)
	bestPred := 0.0
	for _, f := range factors {
		if pred := shield / 2 * f; pred > 0 {
			if e := math.Abs(float64(inner)-pred) / pred; e < best {
				best, bestPred = e, pred
			}
		}
	}
	if math.IsInf(best, 1) {
		return 0, 0, false, false
	}
	return best, bestPred, fromTable, true
}

// rankShellCandidatesByInner 用实测内部生命上限重排并收窄体型候选。
// 内部生命与异色无关(普通和异色的 [1] 相同),不像护盾带 2/3 倍结构,
// 所以异色盒子不必再区分表内普通列/异色列,也不会被护盾倍率带偏。
func rankShellCandidatesByInner(cands []gamedata.PetBaseCandidate, db *gamedata.DB, level, nature, inner int32) []gamedata.PetBaseCandidate {
	if len(cands) <= 1 || inner <= 0 {
		return cands
	}
	type scored struct {
		cand      gamedata.PetBaseCandidate
		dev       float64
		pred      float64
		fromTable bool
		ok        bool
	}
	list := make([]scored, 0, len(cands))
	best := math.Inf(1)
	for _, c := range cands {
		dev, pred, fromTable, ok := candidateInnerDev(db, c, level, nature, inner)
		if ok && dev < best {
			best = dev
		}
		list = append(list, scored{cand: c, dev: dev, pred: pred, fromTable: fromTable, ok: ok})
	}
	if math.IsInf(best, 1) {
		return cands
	}
	sort.SliceStable(list, func(i, j int) bool {
		di, dj := list[i].dev, list[j].dev
		if !list[i].ok {
			di = math.Inf(1)
		}
		if !list[j].ok {
			dj = math.Inf(1)
		}
		return di < dj
	})
	// 个体/努力满配对内生命上限的最大 additive 增量(性格归一化后),用于表值上限判定。
	maxAdd := float64(level) * 123 / 100
	out := make([]gamedata.PetBaseCandidate, 0, len(list))
	for _, s := range list {
		if s.ok && s.fromTable && (float64(inner) < s.pred-shellInnerTableSlack || float64(inner) > s.pred+maxAdd) {
			continue // 表值预测不可能:inner 低于 0 个体下限或高于满配上限
		}
		out = append(out, s.cand)
	}
	if len(out) == 0 {
		return cands
	}
	return out
}

// displayedMeteorType 是卡片「类型」栏文案:破壳前 HP 倍率已判为异色时直接显示异色,
// 不再用外壳血脉显示成“混乱·X”;破壳后 mutation_type=1 本来就返回异色。
// 若破盾包(0x1324)标记了 is_mixblood 且具体元素血脉(2..18)尚未补齐,先显示"混乱"。
func displayedMeteorType(st *meteorState, shinyState string) string {
	if st.isMeteor && st.enemyBase == 0 && shinyState == "shiny" {
		return "异色"
	}
	t := meteorType(st.enemyMut, st.enemyBlood)
	if t == "普通" && st.enemyMixblood {
		return "混乱"
	}
	return t
}

// shellShinyInference 把「外壳HP / 同种正常外壳HP」倍率映射成档。
// 2026-11 S5 日志:普通/污染/奇异约 0.91~1.07,异色约 1.36~1.63。
// <0.80 不可能(该形态基准高于实际血量);0.80~1.10 普通;1.10~1.30 存疑;
// 1.30~1.75 疑似异色;>1.75 异常待复核。
// 不可能/异常两档 valid=false,前端显示“—”,避免把候选/基准错误也当成概率。
func shellShinyInference(ratio float64) (prob float64, valid bool, state string) {
	switch {
	case ratio < 0.80:
		// 真身最低只到 HP- 性格的 0.82 倍(公式基准还系统性偏低 2~9%),再低就是认错形态。
		return 0, false, "impossible"
	case ratio < 1.10:
		return 0, true, "normal"
	case ratio < 1.30:
		return (ratio - 1.10) / 0.20 * 0.5, true, "suspect"
	case ratio < 1.35:
		return 0.5 + (ratio-1.30)/0.05*0.5, true, "shiny"
	case ratio <= 1.75:
		return 1, true, "shiny"
	default:
		return 0, false, "abnormal"
	}
}

// meteorProb 是异色概率的最终依据,只有两个来源:
//   - 已破壳(enemyBase!=0):mutation_type 就是答案,1=异色、0=非异色;
//   - 未破壳:外观还没下发,返回 nil,由 battle_attr 倍率(或生命表兜底)给值。
//
// 旧的绝对血量阈值(S4 档 470/610)已删除:S5 花怨鳗普通外壳就有 758、异色 1225,
// 按绝对值会一律判成 100%(实测 2026-11-08 14:20 那只 mut=0 的普通花怨鳗)。
func meteorProb(mut, base int32) any {
	if mut == 1 { // 服务端已下发异色标记,直接实锤
		return 1.0
	}
	if base == 0 {
		return nil // 未破壳:外观未知
	}
	return 0.0
}

// probLog 把概率写进日志:nil 记成 "-",避免日志里出现 <nil>。
func probLog(v any) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprintf("%v", v)
}
