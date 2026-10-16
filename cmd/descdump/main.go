// descdump — 打印描述符树里与陨石解析相关的字段号(npc_interact / option_infos)。
// 一次性调试工具,用完即删。
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/whoisnian/rocom-capture/internal/pbdesc"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func dump(md protoreflect.MessageDescriptor, depth int, seen map[protoreflect.FullName]bool) {
	if depth > 3 || seen[md.FullName()] {
		return
	}
	seen[md.FullName()] = true
	ind := strings.Repeat("  ", depth)
	fmt.Printf("%s%s (%s)\n", ind, md.Name(), md.FullName())
	fs := md.Fields()
	for i := 0; i < fs.Len(); i++ {
		f := fs.Get(i)
		fmt.Printf("%s  #%d %s [%s]", ind, f.Number(), f.Name(), f.Kind())
		if f.Kind() == protoreflect.MessageKind || f.Kind() == protoreflect.GroupKind {
			fmt.Printf(" -> %s", f.Message().FullName())
		}
		fmt.Println()
		if f.Kind() == protoreflect.MessageKind {
			dump(f.Message(), depth+2, seen)
		}
	}
}

func main() {
	db, err := pbdesc.Load()
	if err != nil {
		fmt.Println("load:", err)
		os.Exit(1)
	}
	name := ".Next.ZoneScenePlayActsNotify"
	if len(os.Args) > 1 {
		name = os.Args[1]
	}
	md, err := db.Find(name)
	if err != nil {
		fmt.Println("find:", err)
		os.Exit(1)
	}
	dump(md, 0, map[protoreflect.FullName]bool{})
}