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
// 客户端拿血量做预筛(异色陨星实测约 645,污染/普通约 430-460),mutation_type 做最终实锤。

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/pet"
	"github.com/whoisnian/rocom-capture/internal/pbdesc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// mutation 是 mutation_type 常用码 -> 中文类型(未知码原样显示)。
// 注意 mutation_type 只对有外观/污染突变的内精灵非 0:
//   0=无外观突变(普通或奇异都可能是 0,需靠 blood_id 区分)、1=异色(外观)。
// 2~18/污染/奇异等「血脉类」一律以 blood_id(见 bloodName)为准,别用 mutation_type 判。
var mutationName = map[int32]string{
	0: "普通",
	1: "异色",
	32: "污染",
}

// bloodName 由 PET_BLOOD_CONF 的 blood id 映射(battle unit.blood_id 即此值):
// 1=普通系、2~18=元素(对应「混乱」)、19~22=首领/巨兽/黑魔法/异核、23=污染、24=奇异。
var elemName = map[int32]string{
	1: "普通", 2: "草", 3: "火", 4: "水", 5: "光", 6: "地", 7: "冰", 8: "龙",
	9:  "电", 10: "毒", 11: "虫", 12: "武", 13: "翼", 14: "萌", 15: "幽", 16: "恶",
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
	inBattle bool  // 处于陨星战斗(出现过陨星占位单位)
	round    int32 // 当前回合
	hp       int32 // 敌方(陨星占位)当前血量(attr_type95 最新值)
	maxHP    int32 // 敌方最大血估算:首击(剩血>0)按 伤害+剩血,倒下按累计承伤
	taken    int32 // 敌方累计承伤
	broken   bool  // 外壳已击破(result==0);此后血同步属内精灵,不再累计
	box      int   // 本账号累计结算的陨星盒子数
	// 陨星占位即「内精灵」本体:名(金月/赤月/白月陨星)、mutation_type、blood_id。类型以
	// meteorType(mut,blood) 合出(异色=外观突变 mut=1;污染=blood23;奇异=blood24;混乱=blood2~18)。
	// 血量/体型显示的是占位哨兵值(如 weight=500000),不可当真;打碎后内精灵真实数据才落库。
	starName   string
	enemyName  string
	enemyBase  int32
	enemyMut   int32
	enemyBlood int32
	enemyLv    int32
	enemyH     int32
	enemyW     int32
	enemyVoice int32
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
	st.round = 0
	st.hp, st.maxHP, st.taken = 0, 0, 0
	st.broken = false
	st.enemyName, st.enemyBase, st.enemyMut = "", 0, 0
	st.enemyBlood = 0
	st.enemyLv, st.enemyH, st.enemyW, st.enemyVoice = 0, 0, 0, 0
	st.starName = ""
	pd := p.parseBattle(m.Opcode, m.AppBody)
	if pd == nil {
		return
	}
	// 仅探测是否有「陨星」占位名或 9000 系敌基,用于打上陨星战标记。
	if !detectEnemyBattleIn(pd) {
		return
	}
	st.inBattle = true
	if h := battleAttrHP(pd); h > 0 {
		st.hp, st.maxHP = h, h // 进场即知满血
	}
	p.meteorLogEntry(st, pd)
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
		if !detectEnemyBattleIn(pd) {
			return
		}
		st.inBattle = true
		p.pushMeteor(st, m.Time, acc, "inbattle")
	}
	st.round = firstInt(pd, "round")
	// 兜底:进场未取到最大血时(如 ENTER 未带出),首回合 battle_attr 的末尾值即敌方满血。
	if st.maxHP == 0 {
		if h := battleAttrHP(pd); h > 0 {
			st.maxHP, st.hp = h, h
		}
	}
	if mn := firstStr(pd, "star_name"); mn != "" {
		st.starName = mn
	}
	// 敌方单位列表:遍历 battle_common_pet_info。
	for _, u := range collectBattleUnits(pd) {
		if u.Gid > 0 { // gid>0 是玩家自带上阵宠(如 lv60 战队),不是陨星内精灵,跳过
			continue
		}
		if u.Star() { // 陨星占位
			st.starName = u.Name
			continue
		}
		// 内精灵:非占位、非我方宠单位。多只时优先带 mutation 的。
		if u.Mut != 0 || u.Blood != 0 || st.enemyName == "" {
			st.enemyName = u.Name
			st.enemyBase = u.Base
			st.enemyMut = u.Mut
			st.enemyBlood = u.Blood
			st.enemyLv = u.Lv
			st.enemyH = u.Height
			st.enemyW = u.Weight
			st.enemyVoice = u.Voice
		}
	}
	p.pushMeteor(st, m.Time, acc, "battle")
}

// meteorPerform 0x1324:attr_type=95 即敌方血量同步,累计承伤估算最大血。
func (p *Pipeline) meteorPerform(st *meteorState, m capture.Message, acc string) {
	if !st.inBattle {
		return
	}
	pd := p.parseBattle(m.Opcode, m.AppBody)
	if pd == nil {
		return
	}
	for _, hpcs := range collectHpSync(pd) {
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
	if st.taken > 0 {
		p.pushMeteor(st, m.Time, acc, "battle")
	}
}

// meteorFinish 0x132c:结算一个盒子,广播最终结果。
func (p *Pipeline) meteorFinish(st *meteorState, m capture.Message, acc string) {
	if !st.inBattle {
		return
	}
	st.box++
	st.inBattle = false // 结算即离开战斗(占位被击破)
	meteorLogLine("FINISH star=%q enemy=%q base=%d mut=%d blood=%d lv=%d maxHP=%d prob=%v type=%s",
		st.starName, st.enemyName, st.enemyBase, st.enemyMut, st.enemyBlood, st.enemyLv, st.maxHP,
		meteorProb(st.enemyMut, st.maxHP), meteorType(st.enemyMut, st.enemyBlood))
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
	meteorLogLine(
		"ENTER star=%q base=%d mut=%d blood=%d lv=%d maxHP=%d battle_attr=%v floats=%v",
		st.starName, st.enemyBase, st.enemyMut, st.enemyBlood, st.enemyLv, st.maxHP, battl, probL)
}

// —— 动态字段提取 ——

type meteorUnit struct {
	Gid    int32 // 归属我方(玩家已拥有且上阵)的宠物才有非零 gid;星占位/内精灵 gid=0
	Name   string
	Base   int32
	Mut    int32
	Blood  int32
	Lv     int32
	Height int32
	Weight int32
	Voice  int32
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

func firstStr(m protoreflect.Message, key string) string {
	leaves := collectLeaves(m, 0)
	for _, l := range leaves {
		if l.name == key && l.text != "" {
			return l.text
		}
	}
	return ""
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
			}
		}
		out = append(out, u)
		return true
	}, "battle_common_pet_info")
	return out
}

type hpSync struct {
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
		var change, result int32
		has95, hasHp := false, false
		leaves := collectLeaves(msg, 0)
		for _, l := range leaves {
			switch l.name {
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
			out = append(out, hpSync{Change: change, Result: result})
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
	if depth > 7 {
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

// detectEnemyBattleIn 递归扫描整棵消息树:命中「base_conf_id∈[9000,9099]」或任意字符串含"陨星"。
func detectEnemyBattleIn(msg protoreflect.Message) bool {
	for _, l := range collectLeaves(msg, 0) {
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
// 其最大血即该序列末尾最近一个在 (0,1000) 的值(异色 645/648、普通/污染 430-456)。
// 该值在 0x1316 ENTER / 0x131a ROUND 进场即下发,无须等承伤。
func battleAttrHP(m protoreflect.Message) int32 {
	hp := int32(0)
	for _, l := range collectLeaves(m, 0) {
		if l.name == "battle_attr" && l.ival > 0 && l.ival < 1000 {
			hp = l.ival // 覆盖到最后一次时,即敌方段末尾的血量
		}
	}
	return hp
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

// pushMeteor 广播一条陨星实时状态。
func (p *Pipeline) pushMeteor(st *meteorState, t time.Time, acc string, state string) {
	prob := meteorProb(st.enemyMut, st.maxHP)
	payload := map[string]any{
		"ts":    t.Unix(),
		"box":   st.box,
		"state": state, // inbattle | battle | done
		"in":    st.inBattle,
		"star":  st.starName,
		"enemy": st.enemyName,
		"base":  st.enemyBase,
		"mut":   st.enemyMut,
		"blood": st.enemyBlood,
		"typeName": meteorType(st.enemyMut, st.enemyBlood),
		"lv":    st.enemyLv,
		"height": st.enemyH,
		"weight": st.enemyW,
		"voice": st.enemyVoice,
		"hp":    st.hp,
		"max":   st.maxHP,
		"prob":  prob,
	}
	// 体重百分位(口径同宠物列表/野生宠):当前体重在该形态体重区间的位置。
	if st.enemyW > 0 && st.enemyBase > 0 {
		if info, ok := p.db.PetBase(uint32(st.enemyBase)); ok {
			if pct := pet.SizePercentile(float64(st.enemyW)/1000,
				float64(info.WeightLow)/1000, float64(info.WeightHigh)/1000); pct != nil {
				payload["weightPct"] = *pct
			}
		}
	}
	p.srv.Hub().Broadcast("meteor", acc, payload)
}

// meteorProb 由敌方最大血推断「疑似异色」概率(本次小样本经验:异色≈645、污染/普通≈430-460)。
// 血量越高越像异色;≤470 按 0、≥610 按 1,中间线性插值。mutation_type 实锤=1 时直接 100%。
func meteorProb(mut, maxHP int32) any {
	if mut == 1 { // 服务端已下发异色标记,直接实锤
		return 1.0
	}
	if maxHP <= 0 {
		return nil
	}
	low, high := int32(470), int32(610)
	if maxHP <= low {
		return 0.0
	}
	if maxHP >= high {
		return 1.0
	}
	return float64(maxHP-low) / float64(high-low)
}
