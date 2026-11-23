// meteorprobe — 离线回放 pcap,用与 backend 相同的动态提取逻辑跑一遍陨石识别,
// 打印会广播的字段,用于核对检测/提取是否命中真实消息结构。用完即删。
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/pbdesc"
	"github.com/whoisnian/rocom-capture/internal/pet"
	"github.com/whoisnian/rocom-capture/internal/store"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// —— 逐字复制自 internal/pipeline/meteor.go ——

type leaf struct{ name, text string; ival int32 }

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
		case fd.IsList() && fd.Kind() == protoreflect.EnumKind:
			l := v.List()
			for j := 0; j < l.Len(); j++ {
				out = append(out, leaf{name: string(fd.Name()), ival: int32(l.Get(j).Enum())})
			}
		case fd.IsList():
			l := v.List()
			for j := 0; j < l.Len(); j++ {
				out = append(out, leafFor(fd, l.Get(j)))
			}
		case fd.Kind() == protoreflect.MessageKind:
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
	case protoreflect.Int32Kind, protoreflect.Int64Kind,
		protoreflect.Sint32Kind, protoreflect.Sint64Kind,
		protoreflect.Sfixed32Kind, protoreflect.Sfixed64Kind:
		return leaf{name: string(fd.Name()), ival: int32(v.Int())}
	case protoreflect.Uint32Kind, protoreflect.Uint64Kind,
		protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
		return leaf{name: string(fd.Name()), ival: int32(v.Uint())}
	default:
		return leaf{name: string(fd.Name())}
	}
}

func indexOfStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

type leafF struct{ name string; fval float64 }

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

func detectEnemyBattleIn(msg protoreflect.Message) bool {
	for _, l := range collectLeaves(msg, 0) {
		if l.name == "base_conf_id" && l.ival >= 9000 && l.ival <= 9099 {
			fmt.Printf("    [detect] base_conf_id=%d 命中占位\n", l.ival)
			return true
		}
		if l.text != "" && indexOfStr(l.text, "陨星") >= 0 {
			fmt.Printf("    [detect] 名字=%q 命中\n", l.text)
			return true
		}
	}
	return false
}

func walkMessage(m protoreflect.Message, depth int, dig bool, cb func(protoreflect.Name, protoreflect.Message) bool, want string) {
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

type meteorUnit struct {
	Name             string
	Base, Mut, Lv, H, W int32
	Voice, Nature    int32
	Types            []int32
	Gid              int32
}

func (u meteorUnit) Star() bool { return u.Base >= 9000 && u.Base <= 9099 || indexOfStr(u.Name, "陨星") >= 0 }

func printUnits(m protoreflect.Message, tag string) {
	fmt.Printf("  %s units:\n", tag)
	for _, u := range collectBattleUnits(m) {
		fmt.Printf("    unit name=%q base=%d gid=%d mut=%d lv=%d h=%d w=%d voice=%d nature=%d types=%v star=%v\n",
			u.Name, u.Base, u.Gid, u.Mut, u.Lv, u.H, u.W, u.Voice, u.Nature, u.Types, u.Star())
	}
}

func collectBattleUnits(m protoreflect.Message) []meteorUnit {
	var out []meteorUnit
	walkMessage(m, 0, true, func(_ protoreflect.Name, msg protoreflect.Message) bool {
		var u meteorUnit
		for _, l := range collectLeaves(msg, 0) {
			switch l.name {
			case "name":
				u.Name = l.text
			case "base_conf_id":
				u.Base = l.ival
			case "mutation_type":
				u.Mut = l.ival
			case "level":
				u.Lv = l.ival
			case "height":
				u.H = l.ival
			case "weight":
				u.W = l.ival
			case "voice":
				u.Voice = l.ival
			case "nature":
				u.Nature = l.ival
			case "skill_dam_type":
				u.Types = append(u.Types, l.ival)
			case "gid":
				u.Gid = l.ival
			}
		}
		out = append(out, u)
		return true
	}, "battle_common_pet_info")
	return out
}

type hpSync struct{ Change, Result int32 }

func collectHpSync(m protoreflect.Message) []hpSync {
	var out []hpSync
	walkMessage(m, 0, true, func(_ protoreflect.Name, msg protoreflect.Message) bool {
		var c, r int32
		has95, hasHp := false, false
		for _, l := range collectLeaves(msg, 0) {
			switch l.name {
			case "attr_type":
				if l.ival == 95 {
					has95 = true
				}
			case "attr_change":
				c = l.ival
			case "attr_result":
				r = l.ival
			case "hp_change":
				hasHp = true
				c = l.ival
			case "hp_result":
				hasHp = true
				r = l.ival
			}
		}
		if has95 || hasHp {
			out = append(out, hpSync{Change: c, Result: r})
		}
		return true
	}, "pet_sync_info")
	return out
}

func unmarshalBattle(body []byte, m protoreflect.Message) error {
	ends := []int{len(body)}
	if tail := bytesIndex(body, []byte("tsf4g")); tail >= 0 {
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
		if len(m.GetUnknown()) > 0 {
			continue
		}
		out, err := proto.Marshal(mif)
		exact := err == nil && len(out) == len(seg)
		if best < 0 || (exact && !bestExact) || (exact == bestExact && e > best) {
			best, bestExact = e, exact
		}
	}
	if best < 0 {
		return fmt.Errorf("无法解析尾部")
	}
	return proto.Unmarshal(body[:best], m.Interface())
}

func bytesIndex(b, sub []byte) int {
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

func main() {
	log.SetOutput(os.Stderr)
	dbPath := flag.String("db", "tools/tmp/rocom_snapshot.db", "缓存了 sessions 密钥的 rocom.db 副本")
	flag.Parse()
	pcaps := flag.Args()
	if len(pcaps) < 1 {
		fmt.Println("用法: meteorprobe [-db rocom.db] <pcap>...")
		os.Exit(2)
	}
	gd, err := gamedata.Load()
	if err != nil {
		log.Fatal("gamedata:", err)
	}
	st, err := store.New(*dbPath, gd)
	if err != nil {
		log.Fatal("store:", err)
	}
	db, err := pbdesc.Load()
	if err != nil {
		log.Fatal("pbdesc.Load:", err)
	}
	eng := capture.NewEngine(8195)
	eng.Keys = st
	go func() {
		_ = eng.RunOfflineFiles(pcaps...)
	}()
	inBattle := false
	var maxHP, taken int32
	for m := range eng.Out {
		switch m.Opcode {
		case pet.OpBattleEnterNotify, pet.OpBattleRoundStartNotify, pet.OpBattlePerformStartNotify, pet.OpBattleFinishNotify:
		default:
			continue
		}
		md := db.FindOp(m.Opcode)
		if md == nil {
			fmt.Printf("0x%04x 无描述符\n", m.Opcode)
			continue
		}
		msg := pbdesc.New(md)
		if err := unmarshalBattle(m.AppBody, msg); err != nil {
			fmt.Printf("0x%04x unmarshal失败: %v\n", m.Opcode, err)
			continue
		}
		fmt.Printf("==== 0x%04x len=%d ====\n", m.Opcode, len(m.AppBody))
		if m.Opcode == pet.OpBattleEnterNotify {
			maxHP, taken = 0, 0
			fmt.Printf("  检测到陨星战? %v\n", detectEnemyBattleIn(msg))
			eHP := battleAttrHP(msg)
			fmt.Printf("  进场 battle_attr 末尾最大血=%d -> 进战概率(battle_attr) %.0f%%\n", eHP, probFloat(meteorProbeProb(eHP))*100)
			seen := map[string]bool{}
			for _, l := range collectLeaves(msg, 0) {
				n := l.name
				if (containsProb(n)) && !seen[n] {
					seen[n] = true
					fmt.Printf("  [prob字段] %s = %d | %q\n", n, l.ival, l.text)
				}
				if n == "star_name" || n == "star_moon" || n == "star_lv" {
					fmt.Printf("  [star字段] %s = %d | %q\n", n, l.ival, l.text)
				}
			}
			fmt.Printf("  [float字段]")
			nf := 0
			for _, f := range collectLeafFloats(msg) {
				if f.fval != 0 {
					nf++
					fmt.Printf(" %s=%.4f", f.name, f.fval)
				}
			}
			if nf == 0 {
				fmt.Printf(" (无)")
			}
			fmt.Println()
			printUnits(msg, "enter")
		}
		if m.Opcode == pet.OpBattleRoundStartNotify {
			inBattle = detectEnemyBattleIn(msg) || inBattle
			printUnits(msg, "round")
			fmt.Printf("  ROUND battle_attr:")
			for _, l := range collectLeaves(msg, 0) {
				if l.name == "battle_attr" && l.ival != 0 {
					fmt.Printf(" %d", l.ival)
				}
			}
			fmt.Println()
		}
		if m.Opcode == pet.OpBattlePerformStartNotify {
			for _, h := range collectHpSync(msg) {
				fmt.Printf("  血量 sync change=%d result=%d", h.Change, h.Result)
				damage := -h.Change
				if damage < 0 {
					damage = 0
				}
				taken += damage
				if damage > 0 {
					if h.Result > 0 {
						if mx := damage + h.Result; mx > maxHP {
							maxHP = mx
						}
					} else if taken > maxHP {
						maxHP = taken
					}
				}
				fmt.Printf(" -> 累计估算 maxHP=%d prob=%v\n", maxHP, meteorProbeProb(maxHP))
			}
		}
		if m.Opcode == pet.OpBattleFinishNotify {
			printUnits(msg, "finish")
		}
	}
}

func meteorProbeProb(maxHP int32) any {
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

func battleAttrHP(m protoreflect.Message) int32 {
	hp := int32(0)
	for _, l := range collectLeaves(m, 0) {
		if l.name == "battle_attr" && l.ival > 0 && l.ival < 1000 {
			hp = l.ival
		}
	}
	return hp
}

func probFloat(p any) float64 {
	switch v := p.(type) {
	case nil:
		return 0
	case float64:
		return v
	default:
		return 0
	}
}

func containsProb(n string) bool {
	for _, k := range []string{"probe", "adv", "odds", "rate", "moon", "heredity", "blood", "prob", "talent", "天赋"} {
		if indexOfStr(n, k) >= 0 {
			return true
		}
	}
	return false
}