package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/pbdesc"
	"github.com/whoisnian/rocom-capture/internal/store"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

func findInt(m protoreflect.Message, name string) (int32, bool) {
	var out int32
	found := false
	var walk func(mm protoreflect.Message)
	walk = func(mm protoreflect.Message) {
		if found {
			return
		}
		mm.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
			if fd.Name() == protoreflect.Name(name) {
				conv := func(v protoreflect.Value) int32 {
					switch fd.Kind() {
					case protoreflect.Uint32Kind, protoreflect.Uint64Kind,
						protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
						return int32(v.Uint())
					case protoreflect.EnumKind:
						return int32(v.Enum())
					}
					return int32(v.Int())
				}
				switch {
				case fd.IsList():
					if fd.Kind() != protoreflect.MessageKind && fd.Kind() != protoreflect.BytesKind && v.List().Len() > 0 {
						out, found = conv(v.List().Get(0)), true
					}
				case fd.Kind() == protoreflect.MessageKind, fd.Kind() == protoreflect.BytesKind:
				default:
					out, found = conv(v), true
				}
				return !found
			}
			if fd.Kind() == protoreflect.MessageKind {
				if fd.IsList() {
					for i := 0; i < v.List().Len(); i++ {
						walk(v.List().Get(i).Message())
					}
				} else {
					walk(v.Message())
				}
			}
			return !found
		})
	}
	walk(m)
	return out, found
}

func indexOfBytes(b, sub []byte) int {
	for i := 0; i+len(sub) <= len(b); i++ {
		if string(b[i:i+len(sub)]) == string(sub) {
			return i
		}
	}
	return -1
}

func unmarshalWithTail(body []byte, m protoreflect.Message) error {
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
		return fmt.Errorf("cannot find protobuf end")
	}
	return proto.Unmarshal(body[:best], m.Interface())
}

func main() {
	pcapPath := flag.String("pcap", "", "pcap 文件路径")
	dbPath := flag.String("db", "tools/tmp/rocom_snapshot.db", "缓存了 sessions 密钥的 rocom.db 副本(可从 dist-windows 复制)")
	opFilter := flag.String("op", "", "只输出指定 opcode(十六进制,逗号分隔);默认 0x1316,0x131a,0x1324,0x132c,0x1336")
	flag.Parse()
	if *pcapPath == "" {
		fmt.Println("usage: pvpdecode -pcap <file> [-db <rocom.db snapshot>] [-op 0x131a,0x1324]")
		flag.PrintDefaults()
		os.Exit(2)
	}
	var filter map[uint16]bool
	if *opFilter != "" {
		filter = map[uint16]bool{}
		for _, tok := range strings.Split(*opFilter, ",") {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			v, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimPrefix(tok, "0x"), "0X"), 16, 16)
			if err != nil {
				fmt.Printf("invalid -op %q: %v\n", tok, err)
				os.Exit(2)
			}
			filter[uint16(v)] = true
		}
	}
	gd, err := gamedata.Load()
	if err != nil {
		fmt.Println("gamedata:", err)
		os.Exit(1)
	}
	st, err := store.New(*dbPath, gd)
	if err != nil {
		fmt.Println("store:", err)
		os.Exit(1)
	}
	db, err := pbdesc.Load()
	if err != nil {
		fmt.Println("pbdesc:", err)
		os.Exit(1)
	}
	eng := capture.NewEngine(8195)
	eng.Keys = st
	go func() {
		if err := eng.RunOffline(*pcapPath); err != nil {
			fmt.Println("offline:", err)
		}
	}()
	counts := map[uint16]int{}
	total := 0
	for m := range eng.Out {
		counts[m.Opcode]++
		total++
		if filter != nil {
			if !filter[m.Opcode] {
				continue
			}
		} else {
			switch m.Opcode {
			case 0x1316, 0x131a, 0x1324, 0x132c, 0x1336:
			default:
				continue
			}
		}
		md := db.FindOp(m.Opcode)
		if md == nil {
			continue
		}
		pm := dynamicpb.NewMessage(md)
		if err := unmarshalWithTail(m.AppBody, pm); err != nil {
			fmt.Printf("\n===== op=0x%04x DECODE_FAIL len=%d err=%v head=%x md=%s =====\n", m.Opcode, len(m.AppBody), err, m.AppBody[:min(24, len(m.AppBody))], md.FullName())
			continue
		}
		bid, _ := findInt(pm, "battle_id")
		round, _ := findInt(pm, "round")
		fmt.Printf("\n===== op=0x%04x bid=%d round=%d len=%d =====\n", m.Opcode, bid, round, len(m.AppBody))
		fmt.Println(prototext.Format(pm))
	}
	fmt.Printf("\n### total=%d opcodes=%d\n", total, len(counts))
	for op, n := range counts {
		if op >= 0x1300 && op <= 0x1500 {
			fmt.Printf("  op=0x%04x %d\n", op, n)
		}
	}
}
