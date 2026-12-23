// pvpfull 对一份 pcap 里的 PVP/战斗相关消息做「全字段」解码与检查:
// 不按 pvp.go 已消费的字段裁剪,而是按描述符把每条消息的整棵字段树都打出来,
// 并把「描述符里没有的未知字段」「解码失败」「边界存疑」全部显式报告。
// 抓完包跑一次,先看 SUMMARY 里有没有失败/未知字段,再看 FULL DUMP 逐条核对。
//
// 用法:
//
//	go run ./cmd/pvpfull -pcap tools\tmp\pvp_live_xxx.pcap -db tools\tmp\rocom_snapshot.db > tools\tmp\pvp_full.txt
//
// 默认只解 PVP 相关 opcode:名字含 Battle/Pvp、0x1300-0x13ff、0x146d-0x1474、0x1a66-0x1a67。
// 未被选中的 opcode 也会在汇总里按次数列出,不存在静默跳过。-all 可解全部 opcode,
// -op 可指定逗号分隔的 opcode(支持 0x131a / 4890)。
package main

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/pbdesc"
	"github.com/whoisnian/rocom-capture/internal/store"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	maxStartProbe = 16
	maxTailProbe  = 24
	startHintC2S  = 6
	startHintS2C  = 0
)

type pathStat struct {
	count  int
	sample string
}

type opReport struct {
	op        uint16
	name      string
	total     int
	ok        int
	fail      int
	omitted   int
	nonExact  int
	withUnk    int
	residual   int
	suspicious int
	unkFields  map[int]int
	failNote  string
	paths     map[string]*pathStat
}

func main() {
	// capture 包内部日志走 stderr,避免污染 stdout 的全字段报告
	log.SetOutput(io.Discard)

	pcapPath := flag.String("pcap", "", "pcap 文件路径(必填;其后位置参数也会当成同一条流连续读)")
	dbPath := flag.String("db", "tools/tmp/rocom_snapshot.db", "缓存了 sessions 密钥的 rocom.db 副本")
	opFilter := flag.String("op", "", "只全量解这些 opcode(逗号分隔,支持 0x131a / 4890)")
	allOps := flag.Bool("all", false, "解全部 opcode(默认只解 PVP/战斗相关)")
	limit := flag.Int("limit", 0, "每个 opcode 最多详细打印多少条(0=无限制;超出的计入 omitted 并在汇总报告)")
	flag.Parse()
	if *pcapPath == "" {
		flag.Usage()
		os.Exit(2)
	}
	paths := append([]string{*pcapPath}, flag.Args()...)

	gd, err := gamedata.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gamedata:", err)
		os.Exit(1)
	}
	st, err := store.New(*dbPath, gd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "store:", err)
		os.Exit(1)
	}
	db, err := pbdesc.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "pbdesc:", err)
		os.Exit(1)
	}

	var explicit map[uint16]bool
	if *opFilter != "" {
		explicit = map[uint16]bool{}
		for _, tok := range strings.Split(*opFilter, ",") {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			v, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimPrefix(tok, "0x"), "0X"), 10, 16)
			if err != nil {
				v, err = strconv.ParseUint(tok, 16, 16)
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "invalid -op %q: %v\n", tok, err)
				os.Exit(2)
			}
			explicit[uint16(v)] = true
		}
	}

	eng := capture.NewEngine(8195)
	eng.Keys = st
	errCh := make(chan error, 1)
	go func() {
		errCh <- eng.RunOfflineFiles(paths...)
	}()

	out := bufio.NewWriterSize(os.Stdout, 1<<20)
	defer out.Flush()
	fmt.Fprintf(out, "# pvpfull 全字段检查\n# 输入: %s\n# key库: %s\n", strings.Join(paths, " "), *dbPath)

	selected := func(op uint16) bool {
		if explicit != nil {
			return explicit[op]
		}
		if *allOps {
			return true
		}
		raw := db.MessageName(op)
		name := strings.ToLower(raw)
		if name == "" {
			// opmsg.json 里没有的新 opcode:在战斗段内就照样解,保证新版本字段不漏
			return (op >= 0x1300 && op <= 0x13ff) || (op >= 0x146d && op <= 0x1474) || (op >= 0x1a66 && op <= 0x1a67)
		}
		if strings.Contains(name, "battlepass") {
			return false
		}
		return strings.Contains(name, "battle") || strings.Contains(name, "pvp")
	}

	reports := map[uint16]*opReport{}
	allCounts := map[uint16]int{}
	skipped := map[uint16]int{}
	seq := 0

	for m := range eng.Out {
		allCounts[m.Opcode]++
		if !selected(m.Opcode) {
			skipped[m.Opcode]++
			continue
		}
		r := reports[m.Opcode]
		if r == nil {
			r = &opReport{
				op:        m.Opcode,
				name:      db.MessageName(m.Opcode),
				unkFields: map[int]int{},
				paths:     map[string]*pathStat{},
			}
			reports[m.Opcode] = r
		}
		r.total++
		seq++
		if *limit > 0 && r.total > *limit {
			r.omitted++
			continue
		}

		md := db.FindOp(m.Opcode)
		dir := m.Direction.String()
		hint := startHintS2C
		if dir == "c2s" {
			hint = startHintC2S
		}

		fmt.Fprintf(out, "\n===== #%d op=0x%04x %s [%s] t=%s len=%d =====\n",
			seq, m.Opcode, r.name, dir, m.Time.Format("15:04:05.000"), len(m.AppBody))

		if md == nil {
			r.fail++
			r.nonExact++
			if r.failNote == "" {
				r.failNote = "无描述符(opmsg.json 未映射或描述符缺失)"
			}
			fmt.Fprintf(out, "  !! 无描述符(%s),退回 wire 级全字段:\n", r.failNote)
			renderWireFallback(out, m.AppBody)
			continue
		}

		res := decodeTypedLoose(md, m.AppBody, hint)
		if res == nil {
			r.fail++
			r.nonExact++
			if r.failNote == "" {
				r.failNote = fmt.Sprintf("解码失败 len=%d", len(m.AppBody))
			}
			fmt.Fprintf(out, "  !! %s 解码失败,退回 wire 级全字段(head=%s):\n", md.FullName(), hex.EncodeToString(m.AppBody[:min(24, len(m.AppBody))]))
			renderWireFallback(out, m.AppBody)
			continue
		}

		r.ok++
		unk := res.msg.GetUnknown()
		if len(unk) > 0 {
			r.withUnk++
		}
		if !res.exact {
			r.nonExact++
		}
		fmt.Fprintf(out, "  %s start=%d trailer=%d exact=%v unknown=%dB\n",
			md.FullName(), res.start, res.trailer, res.exact, len(unk))
		// 消息体与 tsf4g 标记之间的残余字节:协议尾部有随机长度的校验/填充。
		// 正常残余解不成合法 protobuf;若恰好是合法字段序列,必须报出来,可能是描述符外的新字段。
		consumed := len(m.AppBody) - res.start - res.trailer
		if tailIdx := indexOfBytes(m.AppBody, []byte("tsf4g")); tailIdx >= res.start+consumed {
			if extra := m.AppBody[res.start+consumed : tailIdx]; len(extra) > 0 {
				if looksLikeProto(extra) {
					r.suspicious++
					fmt.Fprintf(out, "  !! 尾部残余 %dB 疑似描述符外字段: %s\n", len(extra), hex.EncodeToString(extra))
					if fs, _ := scanProto(extra); len(fs) > 0 {
						var wb strings.Builder
						renderFields(fs, 2, &wb)
						out.WriteString(wb.String())
					}
				} else {
					r.residual++
					fmt.Fprintf(out, "  尾部残余 %dB(tsf4g 前,校验/填充,不按字段解): %s\n", len(extra), hex.EncodeToString(extra))
				}
			}
		}

		var sb strings.Builder
		renderMsg(res.msg, 1, "", &sb, r.paths)
		if len(unk) > 0 {
			fmt.Fprintf(&sb, "  # 未知字段(%dB,描述符里没有):\n", len(unk))
			fields, _ := scanProto([]byte(unk))
			for _, f := range fields {
				r.unkFields[f.num]++
			}
			renderFields(fields, 2, &sb)
		}
		out.WriteString(sb.String())
	}

	if err := <-errCh; err != nil {
		fmt.Fprintf(out, "\n# 回放错误: %v\n", err)
	}
	out.Flush()

	// ---------------- 汇总 ----------------
	fmt.Fprintf(out, "\n\n# ==================== SUMMARY ====================\n")
	ops := make([]uint16, 0, len(reports))
	for op := range reports {
		ops = append(ops, op)
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i] < ops[j] })

	totalOK, totalFail, totalUnk, totalNonExact, totalOmitted := 0, 0, 0, 0, 0
	for _, op := range ops {
		r := reports[op]
		totalOK += r.ok
		totalFail += r.fail
		totalUnk += r.withUnk
		totalNonExact += r.nonExact
		totalOmitted += r.omitted
	}
	totalResidual, totalSuspicious := 0, 0
	for _, op := range ops {
		totalResidual += reports[op].residual
		totalSuspicious += reports[op].suspicious
	}
	fmt.Fprintf(out, "选中 opcode=%d 条  ok=%d  fail=%d  含未知字段=%d  非exact=%d  omitted=%d  尾部残余(正常校验/填充)=%d  疑似漏字段=%d\n",
		len(reports), totalOK, totalFail, totalUnk, totalNonExact, totalOmitted, totalResidual, totalSuspicious)

	fmt.Fprintf(out, "\n%-8s %-8s %-34s %6s %6s %6s %6s %6s %6s\n",
		"opcode", "state", "message", "total", "ok", "fail", "unk", "nonEx", "omit")
	for _, op := range ops {
		r := reports[op]
		state := "OK"
		if r.fail > 0 || r.withUnk > 0 || r.nonExact > 0 || r.omitted > 0 || r.suspicious > 0 {
			state = "CHECK"
		}
		fmt.Fprintf(out, "0x%04x   %-8s %-34s %6d %6d %6d %6d %6d %6d\n",
			op, state, r.name, r.total, r.ok, r.fail, r.withUnk, r.nonExact, r.omitted)
	}

	if totalFail > 0 || totalUnk > 0 || totalNonExact > 0 || totalOmitted > 0 || totalSuspicious > 0 {
		fmt.Fprintf(out, "\n!! 需要人工检查:\n")
		for _, op := range ops {
			r := reports[op]
			if r.fail > 0 {
				fmt.Fprintf(out, "  0x%04x %s: 解码失败 %d 条 (%s)\n", op, r.name, r.fail, r.failNote)
			}
			if r.suspicious > 0 {
				fmt.Fprintf(out, "  0x%04x %s: %d 条尾部残余疑似未识别 protobuf 字段\n", op, r.name, r.suspicious)
			}
			if r.withUnk > 0 {
				nums := make([]int, 0, len(r.unkFields))
				for n := range r.unkFields {
					nums = append(nums, n)
				}
				sort.Ints(nums)
				parts := make([]string, 0, len(nums))
				for _, n := range nums {
					parts = append(parts, fmt.Sprintf("#%d x%d", n, r.unkFields[n]))
				}
				fmt.Fprintf(out, "  0x%04x %s: %d 条含未知字段 [%s]\n", op, r.name, r.withUnk, strings.Join(parts, ", "))
			}
			if r.nonExact > 0 {
				fmt.Fprintf(out, "  0x%04x %s: %d 条边界非 exact(长度对不上,可能截断/拼接)\n", op, r.name, r.nonExact)
			}
			if r.omitted > 0 {
				fmt.Fprintf(out, "  0x%04x %s: %d 条因 -limit 未详细打印\n", op, r.name, r.omitted)
			}
		}
	} else {
		fmt.Fprintf(out, "\n全量解码: 全部成功,无未知字段,边界全部 exact。\n")
	}

	// 每个 opcode 的字段路径覆盖:已出现 vs 描述符有但本次抓包没出现
	fmt.Fprintf(out, "\n# ---------------- 字段路径覆盖(按 opcode) ----------------\n")
	for _, op := range ops {
		r := reports[op]
		md := db.FindOp(op)
		if md == nil {
			fmt.Fprintf(out, "\n### 0x%04x %s: 无描述符,无 schema 可对\n", op, r.name)
			continue
		}
		schemaPaths := map[string]bool{}
		collectSchemaPaths(md, "", 0, map[protoreflect.FullName]bool{}, schemaPaths)
		fmt.Fprintf(out, "\n### 0x%04x %s (%s) — 描述符字段 %d 条\n", op, r.name, md.FullName(), len(schemaPaths))
		seen := make([]string, 0, len(r.paths))
		for p := range r.paths {
			seen = append(seen, p)
		}
		sort.Strings(seen)
		for _, p := range seen {
			st := r.paths[p]
			fmt.Fprintf(out, "  [seen] %-60s x%-5d 首值=%s\n", p, st.count, st.sample)
		}
		miss := make([]string, 0)
		for p := range schemaPaths {
			if _, ok := r.paths[p]; !ok {
				miss = append(miss, p)
			}
		}
		sort.Strings(miss)
		const maxMissPrint = 200
		for i, p := range miss {
			if i >= maxMissPrint {
				fmt.Fprintf(out, "  [miss] ... 其余 %d 条描述符字段本次未出现(略)\n", len(miss)-maxMissPrint)
				break
			}
			fmt.Fprintf(out, "  [miss] %s\n", p)
		}
	}

	// 未选中(非 PVP)的 opcode 也列出来,证明没有静默丢包
	if len(skipped) > 0 {
		fmt.Fprintf(out, "\n# ---------------- 未选中的 opcode(共 %d 种,仅统计) ----------------\n", len(skipped))
		ops2 := make([]uint16, 0, len(skipped))
		for op := range skipped {
			ops2 = append(ops2, op)
		}
		sort.Slice(ops2, func(i, j int) bool {
			if skipped[ops2[i]] != skipped[ops2[j]] {
				return skipped[ops2[i]] > skipped[ops2[j]]
			}
			return ops2[i] < ops2[j]
		})
		for _, op := range ops2 {
			fmt.Fprintf(out, "  0x%04x x%-6d %s\n", op, skipped[op], db.MessageName(op))
		}
	}
	fmt.Fprintf(out, "\n# 全部 opcode 种数=%d 总消息=%d\n", len(allCounts), func() int {
		n := 0
		for _, c := range allCounts {
			n += c
		}
		return n
	}())
}

// ---------------- 轻微宽松的精确解码 ----------------

type typedResult struct {
	msg     protoreflect.Message
	start   int
	trailer int
	exact   bool
	hinted  bool
}

// decodeTypedLoose 和 pcapdump.decodeTyped 同思路搜索边界,但**不因未知字段丢弃候选**:
// 描述符落后于游戏版本时,新字段会进 unknown;这里照样解出来并交给上层显式报告。
//
// 但消息尾、tsf4g 标记之前常有一段随机校验/填充字节,若把它当 unknown 字段解进去,
// 会得到「字段号巨大、wire 非法」的假候选并压过真正的干净解码。因此分档:
//   1) 干净且有已知字段的候选(unknown=0) — 正常消息
//   2) 有已知字段 + 未知字段的候选 — 可能是描述符落后,显式报告 unknown
//   3) 完全空消息 — 空请求的正常解
//   4) 只有未知字段的候选 — 仅当 1-3 都不存在时才采用
func decodeTypedLoose(md protoreflect.MessageDescriptor, body []byte, hint int) *typedResult {
	tail := indexOfBytes(body, []byte("tsf4g"))
	ends := []int{}
	if tail >= 0 {
		for e := tail; e >= tail-maxTailProbe && e >= 0; e-- {
			ends = append(ends, e)
		}
	} else {
		ends = append(ends, len(body))
	}
	var bestCleanKnown, bestUncleanKnown, bestEmpty, bestUnkOnly *typedResult
	for s := 0; s <= min(maxStartProbe, len(body)); s++ {
		for _, e := range ends {
			if e < s {
				continue
			}
			seg := body[s:e]
			m := pbdesc.New(md)
			if err := proto.Unmarshal(seg, m.Interface()); err != nil {
				continue
			}
			out, err := proto.Marshal(m.Interface())
			exact := err == nil && len(out) == len(seg)
			cur := &typedResult{msg: m, start: s, trailer: len(body) - e, exact: exact, hinted: s == hint}
			switch {
			case hasKnownField(m):
				if len(m.GetUnknown()) == 0 {
					if bestCleanKnown == nil || betterLoose(cur, bestCleanKnown, body) {
						bestCleanKnown = cur
					}
				} else if bestUncleanKnown == nil || betterLoose(cur, bestUncleanKnown, body) {
					bestUncleanKnown = cur
				}
			case len(m.GetUnknown()) == 0:
				if bestEmpty == nil || betterEmpty(cur, bestEmpty) {
					bestEmpty = cur
				}
			default:
				if bestUnkOnly == nil || betterLoose(cur, bestUnkOnly, body) {
					bestUnkOnly = cur
				}
			}
		}
	}
	if bestCleanKnown != nil {
		return bestCleanKnown
	}
	if bestUncleanKnown != nil {
		return bestUncleanKnown
	}
	if bestEmpty != nil {
		return bestEmpty
	}
	return bestUnkOnly
}

// hasKnownField 判断消息里是否至少有一个描述符认识的已置位字段。
func hasKnownField(m protoreflect.Message) bool {
	found := false
	m.Range(func(protoreflect.FieldDescriptor, protoreflect.Value) bool {
		found = true
		return false
	})
	return found
}

func betterEmpty(a, b *typedResult) bool {
	if a.exact != b.exact {
		return a.exact
	}
	if a.hinted != b.hinted {
		return a.hinted
	}
	return a.start < b.start
}

func betterLoose(a, b *typedResult, body []byte) bool {
	al, bl := len(body)-a.start-a.trailer, len(body)-b.start-b.trailer
	if (al == 0) != (bl == 0) {
		return bl == 0
	}
	if a.exact != b.exact {
		return a.exact
	}
	if al != bl {
		return al > bl
	}
	if a.hinted != b.hinted {
		return a.hinted
	}
	if len(a.msg.GetUnknown()) != len(b.msg.GetUnknown()) {
		return len(a.msg.GetUnknown()) < len(b.msg.GetUnknown())
	}
	return a.start < b.start
}

// indexOfBytes 查找子串(避开 bytes 包以和现有工具保持一致风格)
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

// ---------------- 字段树渲染 + 路径统计 ----------------

func renderMsg(m protoreflect.Message, depth int, prefix string, sb *strings.Builder, paths map[string]*pathStat) {
	ind := strings.Repeat("  ", depth)
	fields := m.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		if !m.Has(fd) {
			continue
		}
		v := m.Get(fd)
		path := string(fd.Name())
		if prefix != "" {
			path = prefix + "." + path
		}
		switch {
		case fd.IsMap():
			v.Map().Range(func(k protoreflect.MapKey, mv protoreflect.Value) bool {
				fmt.Fprintf(sb, "%s%s[%s]%s", ind, fd.Name(), k.String(), sep(fd.MapValue()))
				renderValue(fd.MapValue(), mv, depth, path, sb, paths)
				return true
			})
		case fd.IsList():
			l := v.List()
			for j := 0; j < l.Len(); j++ {
				fmt.Fprintf(sb, "%s%s%s", ind, fd.Name(), sep(fd))
				renderValue(fd, l.Get(j), depth, path, sb, paths)
			}
		default:
			fmt.Fprintf(sb, "%s%s%s", ind, fd.Name(), sep(fd))
			renderValue(fd, v, depth, path, sb, paths)
		}
	}
	if unk := m.GetUnknown(); len(unk) > 0 {
		fmt.Fprintf(sb, "%s# 未知字段(%dB):\n", ind, len(unk))
		f, _ := scanProto([]byte(unk))
		renderFields(f, depth+1, sb)
	}
}

func sep(fd protoreflect.FieldDescriptor) string {
	switch fd.Kind() {
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return " "
	}
	return ": "
}

func renderValue(fd protoreflect.FieldDescriptor, v protoreflect.Value, depth int, path string, sb *strings.Builder, paths map[string]*pathStat) {
	switch fd.Kind() {
	case protoreflect.MessageKind, protoreflect.GroupKind:
		sample := "{...}"
		addPath(paths, path, sample)
		sb.WriteString("{\n")
		renderMsg(v.Message(), depth+1, path, sb, paths)
		fmt.Fprintf(sb, "%s}\n", strings.Repeat("  ", depth))
	case protoreflect.EnumKind:
		n := v.Enum()
		if ev := fd.Enum().Values().ByNumber(n); ev != nil {
			addPath(paths, path, fmt.Sprintf("%s(%d)", ev.Name(), n))
			fmt.Fprintf(sb, "%s(%d)\n", ev.Name(), n)
		} else {
			addPath(paths, path, fmt.Sprintf("%d", n))
			fmt.Fprintf(sb, "%d\n", n)
		}
	case protoreflect.StringKind:
		s := v.String()
		addPath(paths, path, strconv.Quote(s))
		fmt.Fprintf(sb, "%q\n", s)
	case protoreflect.BytesKind:
		b := v.Bytes()
		if utf8Text(b) {
			addPath(paths, path, strconv.Quote(string(b)))
			fmt.Fprintf(sb, "%q\n", string(b))
		} else {
			addPath(paths, path, hexPreview(b, 16))
			fmt.Fprintf(sb, "%s (%dB)\n", hexPreview(b, 64), len(b))
		}
	default:
		s := v.String()
		addPath(paths, path, s)
		fmt.Fprintf(sb, "%s\n", s)
	}
}

func addPath(paths map[string]*pathStat, path, sample string) {
	if path == "" {
		return
	}
	st := paths[path]
	if st == nil {
		st = &pathStat{sample: sample}
		paths[path] = st
	}
	st.count++
}

// collectSchemaPaths 枚举描述符里的全部字段路径(含嵌套消息),用于和抓包实际出现字段对账。
func collectSchemaPaths(md protoreflect.MessageDescriptor, prefix string, depth int, seen map[protoreflect.FullName]bool, out map[string]bool) {
	if depth > 8 {
		return
	}
	fs := md.Fields()
	for i := 0; i < fs.Len(); i++ {
		fd := fs.Get(i)
		path := string(fd.Name())
		if prefix != "" {
			path = prefix + "." + path
		}
		out[path] = true
		if fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind {
			sub := fd.Message()
			if seen[sub.FullName()] {
				continue
			}
			seen[sub.FullName()] = true
			collectSchemaPaths(sub, path, depth+1, seen, out)
			delete(seen, sub.FullName())
		}
	}
}

// ---------------- 通用 wire 级兜底(解码失败/无描述符时保证字段不丢) ----------------

type wireField struct {
	num  int
	wire int
	v    uint64
	data []byte
}

func scanProto(b []byte) ([]wireField, int) {
	var out []wireField
	i := 0
	for i < len(b) {
		key, n := binary.Uvarint(b[i:])
		if n <= 0 {
			break
		}
		num, wire := int(key>>3), int(key&7)
		if num == 0 {
			break
		}
		j := i + n
		switch wire {
		case 0:
			v, m := binary.Uvarint(b[j:])
			if m <= 0 {
				return out, i
			}
			out = append(out, wireField{num, wire, v, nil})
			j += m
		case 1:
			if j+8 > len(b) {
				return out, i
			}
			out = append(out, wireField{num, wire, binary.LittleEndian.Uint64(b[j:]), nil})
			j += 8
		case 2:
			ln, m := binary.Uvarint(b[j:])
			if m <= 0 || j+m+int(ln) > len(b) {
				return out, i
			}
			j += m
			out = append(out, wireField{num, wire, 0, b[j : j+int(ln)]})
			j += int(ln)
		case 5:
			if j+4 > len(b) {
				return out, i
			}
			out = append(out, wireField{num, wire, uint64(binary.LittleEndian.Uint32(b[j:])), nil})
			j += 4
		default:
			return out, i
		}
		i = j
	}
	return out, i
}

func renderWireFallback(w io.Writer, body []byte) {
	start, fields, consumed := decodeAuto(body)
	fmt.Fprintf(w, "  wire (start=%d 已解 %d/%dB):\n", start, consumed, len(body))
	var sb strings.Builder
	renderFields(fields, 2, &sb)
	io.WriteString(w, sb.String())
	if start+consumed < len(body) {
		fmt.Fprintf(w, "  trailer(%dB): %s\n", len(body)-start-consumed, hexPreview(body[start+consumed:], 48))
	}
}

func decodeAuto(b []byte) (int, []wireField, int) {
	limit := min(16, len(b))
	tail := indexOfBytes(b, []byte("tsf4g"))
	bestStart, bestConsumed := 0, 0
	var bestFields []wireField
	bestQ, bestEnd, bestNF := -1<<30, -1, -1
	for s := 0; s <= limit; s++ {
		f, c := scanProto(b[s:])
		if len(f) == 0 {
			continue
		}
		q := wireQuality(f)
		end := s + c
		nearTail := tail >= 0 && end <= tail
		better := q > bestQ ||
			(q == bestQ && nearTail && end > bestEnd) ||
			(q == bestQ && end == bestEnd && len(f) > bestNF)
		if better {
			bestStart, bestConsumed, bestFields, bestQ, bestEnd, bestNF = s, c, f, q, end, len(f)
		}
	}
	return bestStart, bestFields, bestConsumed
}

func wireQuality(fields []wireField) int {
	clean, blob := 0, 0
	for _, f := range fields {
		if f.wire != 2 {
			clean++
			continue
		}
		if sub, c := scanProto(f.data); c == len(f.data) && len(sub) > 0 {
			clean++
		} else if utf8Text(f.data) {
			clean++
		} else {
			blob++
		}
	}
	return clean - 2*blob
}

func renderFields(fields []wireField, depth int, sb *strings.Builder) {
	ind := strings.Repeat("  ", depth)
	for _, f := range fields {
		switch f.wire {
		case 0:
			fmt.Fprintf(sb, "%s#%d: %d\n", ind, f.num, f.v)
		case 1:
			fmt.Fprintf(sb, "%s#%d: 0x%016x (64bit)\n", ind, f.num, f.v)
		case 5:
			fmt.Fprintf(sb, "%s#%d: 0x%08x (32bit)\n", ind, f.num, uint32(f.v))
		case 2:
			if sub, c := scanProto(f.data); c == len(f.data) && len(sub) > 0 {
				fmt.Fprintf(sb, "%s#%d: {  (msg %dB)\n", ind, f.num, len(f.data))
				renderFields(sub, depth+1, sb)
				fmt.Fprintf(sb, "%s}\n", ind)
			} else if utf8Text(f.data) {
				fmt.Fprintf(sb, "%s#%d: %q\n", ind, f.num, string(f.data))
			} else {
				fmt.Fprintf(sb, "%s#%d: %s (%dB)\n", ind, f.num, hexPreview(f.data, 48), len(f.data))
			}
		}
	}
}

// looksLikeProto 判断一段残余字节是否像完整的 protobuf 字段序列(字段号合理、恰好解完)。
func looksLikeProto(b []byte) bool {
	fields, consumed := scanProto(b)
	if len(fields) == 0 || consumed != len(b) {
		return false
	}
	for _, f := range fields {
		if f.num <= 0 || f.num > 4096 {
			return false
		}
	}
	return true
}

func utf8Text(b []byte) bool {
	if len(b) == 0 || !utf8.Valid(b) {
		return false
	}
	for _, r := range string(b) {
		if r < 0x20 && r != '\n' && r != '\t' {
			return false
		}
	}
	return true
}

func hexPreview(b []byte, n int) string {
	if len(b) > n {
		return hex.EncodeToString(b[:n]) + "..."
	}
	return hex.EncodeToString(b)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
