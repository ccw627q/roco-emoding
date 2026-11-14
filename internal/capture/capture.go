// Package capture 负责读取数据包(实时 afpacket / 离线 pcap)、按 TCP 流重组，
// 并经 GCP 分帧、密钥提取、0x4013 解密后，产出应用层消息。
package capture

import (
	"fmt"
	"log"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcapgo"
	"github.com/google/gopacket/reassembly"
	"github.com/whoisnian/rocom-capture/internal/gcp"
)

// Message 是一条解密后的应用层消息。
type Message struct {
	Time      time.Time
	Direction gcp.Direction
	Opcode    uint16
	Session   string // GCP 连接标识 "server:port|client:port"(client 侧为游戏客户端设备,供按设备/账号归属)
	Plain     []byte // 解密后完整明文(含 internal header)
	AppBody   []byte // 剥离 internal header 后的 protobuf body
}

// session 对应一个 GCP 连接，持有会话 AES 密钥(双向共享)。
type session struct {
	mu        sync.Mutex
	key       []byte
	fromCache bool // key 来自持久化缓存(重启恢复),正确性待首个 DATA 的明文校验确认
	confirmed bool // 缓存 key 已被 ValidPlain 确认有效(仅用于避免重复日志)
}

// setKey 记录 ACK 新协商的密钥:权威且即时生效,清除缓存态。
func (s *session) setKey(k []byte) {
	s.mu.Lock()
	s.key, s.fromCache, s.confirmed = k, false, false
	s.mu.Unlock()
}
func (s *session) getKey() []byte { s.mu.Lock(); defer s.mu.Unlock(); return s.key }

// loadCachedKey 预热重启前缓存的密钥,标记为待确认。
func (s *session) loadCachedKey(k []byte) {
	s.mu.Lock()
	s.key, s.fromCache, s.confirmed = k, true, false
	s.mu.Unlock()
}

// clearKey 清除已判定失效的缓存密钥,回退到"无密钥"状态等待新 ACK。
func (s *session) clearKey() {
	s.mu.Lock()
	s.key, s.fromCache, s.confirmed = nil, false, false
	s.mu.Unlock()
}

// cacheState 返回 (来自缓存, 已确认)。
func (s *session) cacheState() (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fromCache, s.confirmed
}
func (s *session) markConfirmed() { s.mu.Lock(); s.confirmed = true; s.mu.Unlock() }

// KeyStore 持久化连接会话密钥,供抓包服务重启后继续解密仍存活的连接。
// 由 store.Store 实现;Engine.Keys 为 nil 时退化为纯内存(重启即丢密钥)。
type KeyStore interface {
	LoadKey(connID string) ([]byte, bool) // 连接首次出现时预热;无/过期返回 false
	SaveKey(connID string, key []byte)    // 收到 ACK 提取到密钥时落盘
}

// Engine 是抓包解析引擎。
type Engine struct {
	Port int
	Out  chan Message
	Keys KeyStore // 可选:会话密钥持久化(见 KeyStore)

	mu       sync.Mutex
	sessions map[string]*session
	noKey    int
	badKey   int

	// conns 是流式抓包源(Consume)创建的长连接解析状态,按 connID 复用缓冲。
	connMu sync.Mutex
	conns  map[string]*conn

	// stopFn 由各平台的 RunLive 设置,Stop 调用以关闭底层抓包句柄,使 RunLive 返回。
	stopMu sync.Mutex
	stopFn func()

	// OnKeyParsed 在首次从某连接提取到 AES 会话密钥时回调(GUI 可据此更新状态)。
	OnKeyParsed func()

	// skipIPs:凡 src 或 dst 命中即整包丢弃。用于单臂网关去重——网关对转发流量做
	// SNAT 后从同一网卡再发一次,该副本的客户端侧地址是网关本机 IP;忽略本机 IP 即只
	// 保留 NAT 前的真实客户端会话,避免同一游戏流被解析两次(见 RunLive 自动填充)。
	skipIPs map[netip.Addr]bool
}

// NewEngine 创建引擎，port 为游戏服务器端口(8195)。
func NewEngine(port int) *Engine {
	return &Engine{
		Port:     port,
		Out:      make(chan Message, 4096),
		sessions: make(map[string]*session),
		conns:    make(map[string]*conn),
		skipIPs:  make(map[netip.Addr]bool),
	}
}

// Stop 关闭底层抓包句柄,使正在阻塞的 RunLive 返回。可安全并发调用。
func (e *Engine) Stop() {
	e.stopMu.Lock()
	fn := e.stopFn
	e.stopFn = nil
	e.stopMu.Unlock()
	if fn != nil {
		fn()
	}
}

func (e *Engine) setStopFn(fn func()) {
	e.stopMu.Lock()
	e.stopFn = fn
	e.stopMu.Unlock()
}
func (e *Engine) clearStopFn() {
	e.stopMu.Lock()
	e.stopFn = nil
	e.stopMu.Unlock()
}

// AddSkipIP 登记一个需忽略的 IP(见 skipIPs)。非并发安全,须在 Run* 前调用。
func (e *Engine) AddSkipIP(ip netip.Addr) { e.skipIPs[ip.Unmap()] = true }

// NoKeyDropped 返回因尚无会话密钥而丢弃的 DATA 包数。
func (e *Engine) NoKeyDropped() int { e.mu.Lock(); defer e.mu.Unlock(); return e.noKey }

// BadKeyDropped 返回因密钥错误(明文校验不通过,多为缓存密钥失效)而丢弃的 DATA 包数。
func (e *Engine) BadKeyDropped() int { e.mu.Lock(); defer e.mu.Unlock(); return e.badKey }

func (e *Engine) incNoKey()  { e.mu.Lock(); e.noKey++; e.mu.Unlock() }
func (e *Engine) incBadKey() { e.mu.Lock(); e.badKey++; e.mu.Unlock() }

func (e *Engine) getSession(id string) *session {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.sessions[id]
	if s == nil {
		s = &session{}
		if e.Keys != nil {
			if k, ok := e.Keys.LoadKey(id); ok {
				s.loadCachedKey(k)
				log.Printf("从缓存恢复会话密钥 [%s]", id)
			}
		}
		e.sessions[id] = s
	}
	return s
}

func (e *Engine) emit(m Message) { e.Out <- m }

// RunOffline 离线回放 pcap 文件，处理完毕后关闭 Out。
func (e *Engine) RunOffline(pcapPath string) error {
	f, err := os.Open(pcapPath)
	if err != nil {
		return err
	}
	defer f.Close()
	r, err := pcapgo.NewReader(f)
	if err != nil {
		return err
	}
	src := gopacket.NewPacketSource(r, r.LinkType())
	e.process(src)
	close(e.Out)
	return nil
}

// RunOfflineFiles 按给定顺序回放多份 pcap,当成一条连续的流处理。
//
// 轮转出来的抓包必须这样读:会话密钥只在第一份的 0x1002 ACK 里,而要看的高位包序号在最后
// 几份——单独喂任何一份都拿不到完整信息。汇编器与会话表跨文件保留,只在最后 FlushAll。
// 文件边界上会丢掉跨界的一点 TCP 分段,gcp.Deframe 靠 magic 重新同步,代价是漏一两条消息。
func (e *Engine) RunOfflineFiles(paths ...string) error {
	asm := newAssembler(e)
	var st loopState
	for _, path := range paths {
		if err := func() error {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			r, err := pcapgo.NewReader(f)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			e.packetLoop(asm, gopacket.NewPacketSource(r, r.LinkType()), &st)
			return nil
		}(); err != nil {
			asm.FlushAll()
			close(e.Out)
			return err
		}
	}
	asm.FlushAll()
	close(e.Out)
	return nil
}

// flush 参数:阈值一律用抓包时钟(最新包时间戳)而非墙钟——实时流里墙钟永远追不上
// "活跃连接"的数据时间,会导致中段接入时被缓冲等待缺失分段的起始数据一直不下推。
const (
	flushEvery = 200             // 每处理这么多包尝试一次 flush
	flushLag   = time.Second     // 跨间隙滞留数据超过此时长即下推(不再等缺失分段),近实时
	closeIdle  = 2 * time.Minute // 连接空闲超过此时长才关闭,不误关活跃连接
)

// newAssembler 建一个以 streamFactory 为流的汇编器。
func newAssembler(e *Engine) *reassembly.Assembler {
	return reassembly.NewAssembler(reassembly.NewStreamPool(&streamFactory{e: e}))
}

// loopState 是跨包源保留的处理状态(多份轮转抓包要当成一条流,见 RunOfflineFiles)。
type loopState struct {
	lastTS time.Time
	count  int
}

// process 是抓包/离线共用的处理循环。
func (e *Engine) process(src *gopacket.PacketSource) {
	asm := newAssembler(e)
	var st loopState
	e.packetLoop(asm, src, &st)
	asm.FlushAll()
}

// packetLoop 把一个包源喂给汇编器。多份抓包共用一个汇编器时按顺序调用,中间不 FlushAll。
func (e *Engine) packetLoop(asm *reassembly.Assembler, src *gopacket.PacketSource, st *loopState) {
	for pkt := range src.Packets() {
		netLayer := pkt.NetworkLayer()
		tcpLayer := pkt.Layer(layers.LayerTypeTCP)
		if netLayer == nil || tcpLayer == nil {
			continue
		}
		tcp, _ := tcpLayer.(*layers.TCP)
		if int(tcp.SrcPort) != e.Port && int(tcp.DstPort) != e.Port {
			continue
		}
		if len(e.skipIPs) > 0 {
			nf := netLayer.NetworkFlow()
			if ip, ok := netip.AddrFromSlice(nf.Src().Raw()); ok && e.skipIPs[ip.Unmap()] {
				continue // SNAT 后的重复副本(源为本机/网关 IP)
			}
			if ip, ok := netip.AddrFromSlice(nf.Dst().Raw()); ok && e.skipIPs[ip.Unmap()] {
				continue
			}
		}
		ci := pkt.Metadata().CaptureInfo
		if ci.Timestamp.After(st.lastTS) {
			st.lastTS = ci.Timestamp
		}
		asm.AssembleWithContext(netLayer.NetworkFlow(), tcp, &assyContext{ci: ci})
		st.count++
		if st.count%flushEvery == 0 {
			// T: 下推 seen 时间早于 lastTS-flushLag 的滞留数据(含中段接入的起始 backlog);
			// TC: 仅关闭 lastTS-closeIdle 前无活动的连接,活跃连接保持存活。
			asm.FlushWithOptions(reassembly.FlushOptions{
				T:  st.lastTS.Add(-flushLag),
				TC: st.lastTS.Add(-closeIdle),
			})
		}
	}
}

// assyContext 为 reassembly 提供包的捕获信息(时间戳)。
type assyContext struct{ ci gopacket.CaptureInfo }

func (c *assyContext) GetCaptureInfo() gopacket.CaptureInfo { return c.ci }

// conn 是单条 GCP 连接的解析状态:双向待分帧缓冲 + 会话密钥。
// 报文路径(stream)与流式路径(Consume)共用这一层。
type conn struct {
	e      *Engine
	sess   *session
	connID string

	mu     sync.Mutex
	bufC2S []byte
	bufS2C []byte
}

func (e *Engine) newConn(connID string) *conn {
	return &conn{e: e, sess: e.getSession(connID), connID: connID}
}

// feed 追加一段按序到达的原始字节,分帧并解密出应用层消息。
func (c *conn) feed(dir gcp.Direction, data []byte, ts time.Time) {
	if len(data) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	buf := &c.bufS2C
	if dir == gcp.C2S {
		buf = &c.bufC2S
	}
	*buf = append(*buf, data...)
	pkts, rest := gcp.Deframe(*buf)
	*buf = rest
	for _, p := range pkts {
		switch p.Command {
		case gcp.CmdACK:
			if k, ok := gcp.ExtractKey(p.HeaderExtra); ok {
				if c.sess.getKey() == nil {
					log.Printf("会话密钥就绪 [%s]", c.connID)
					if c.e.OnKeyParsed != nil {
						c.e.OnKeyParsed()
					}
				}
				c.sess.setKey(k)
				if c.e.Keys != nil {
					c.e.Keys.SaveKey(c.connID, k)
				}
			}
		case gcp.CmdData:
			key := c.sess.getKey()
			if key == nil {
				c.e.incNoKey()
				continue
			}
			plain, err := gcp.DecryptData(key, p.Body)
			if err != nil {
				continue
			}
			// 校验明文结构:密钥错误时解出乱码。s2c 明文标记 0x55aa 恒定,正确密钥必过校验,
			// 故任一 s2c 校验失败即判定密钥错误(常见于缓存密钥失效:连接在停机期间已重连)。
			if !gcp.ValidPlain(dir, plain) {
				c.e.incBadKey()
				if fc, _ := c.sess.cacheState(); fc {
					log.Printf("缓存密钥校验失败,已清除(连接可能在服务停机期间重连;需在游戏内重新登录以捕获新密钥) [%s]", c.connID)
					c.sess.clearKey()
				}
				continue
			}
			// 缓存密钥经首个 s2c 校验通过即确认有效,给出明确日志(与"疑似失效"区分)。
			if fc, cf := c.sess.cacheState(); fc && !cf && dir == gcp.S2C {
				c.sess.markConfirmed()
				log.Printf("缓存密钥已确认有效,继续解析 [%s]", c.connID)
			}
			op, ok := gcp.AppOpcode(dir, plain)
			if !ok {
				continue
			}
			c.e.emit(Message{
				Time:      ts,
				Direction: dir,
				Opcode:    op,
				Session:   c.connID,
				Plain:     plain,
				AppBody:   gcp.AppBody(dir, plain),
			})
		}
	}
}

// Consume 把一条连接上按序到达的原始字节喂进解析引擎。
//
// 供拿不到 IP 包的抓包源使用:Android 的 VpnService 走用户态转发后只能拿到 TCP 字节流,
// 由调用方负责按序拼接。connID 形如 "server:port|client:port"(client 为游戏设备),
// dir 表示这段数据的方向,ts 为到达时间。可安全并发调用。
func (e *Engine) Consume(connID string, dir gcp.Direction, data []byte, ts time.Time) {
	e.connMu.Lock()
	c := e.conns[connID]
	if c == nil {
		c = e.newConn(connID)
		e.conns[connID] = c
		log.Printf("检测到新连接: %s", connID)
	}
	e.connMu.Unlock()
	c.feed(dir, data, ts)
}

// CloseConn 丢弃一条连接的待分帧缓冲(连接断开时调用;会话密钥仍留在 Engine.sessions)。
func (e *Engine) CloseConn(connID string) {
	e.connMu.Lock()
	_, ok := e.conns[connID]
	delete(e.conns, connID)
	e.connMu.Unlock()
	if ok {
		log.Printf("连接断开 [%s]", connID)
	}
}

// ActiveConns 返回当前仍在解析的连接数,供页面上的连接指示灯使用。
func (e *Engine) ActiveConns() int {
	e.connMu.Lock()
	defer e.connMu.Unlock()
	return len(e.conns)
}

// streamFactory 为每个 TCP 单向流创建 stream，并关联到同一 GCP 会话。
type streamFactory struct{ e *Engine }

func (f *streamFactory) New(netFlow, tpFlow gopacket.Flow, tcp *layers.TCP, _ reassembly.AssemblerContext) reassembly.Stream {
	// reassembly 每个连接只创建一个 Stream，双向数据都进同一 Stream，
	// 方向由 ReassembledSG 的 sg.Info() 给出。
	// initiatorIsDevice: reassembly 的 “client” 是连接发起方(第一个包的 src)。
	// 触发包若 DstPort==8195(c2s)，则发起方是游戏客户端设备(手机/平板/PC)。
	initiatorIsDevice := int(tcp.DstPort) == f.e.Port
	// 规范化 connID 为 "server|client"(client 侧为游戏客户端设备)。
	var connID string
	if int(tcp.SrcPort) == f.e.Port {
		connID = netFlow.Src().String() + ":" + tpFlow.Src().String() + "|" + netFlow.Dst().String() + ":" + tpFlow.Dst().String()
	} else {
		connID = netFlow.Dst().String() + ":" + tpFlow.Dst().String() + "|" + netFlow.Src().String() + ":" + tpFlow.Src().String()
	}
	server, client, _ := strings.Cut(connID, "|")
	log.Printf("检测到新连接: 客户端 %s → 服务器 %s", client, server)
	c := f.e.newConn(connID)
	// 登记进 conns:连接指示灯(/api/link)靠 ActiveConns 计数;此前只有 Consume
	// (Android/iOS 字节流)登记,pcap/ live 抓包路径漏登记导致抓包中仍红灯。
	f.e.connMu.Lock()
	f.e.conns[connID] = c
	f.e.connMu.Unlock()
	return &stream{conn: c, initiatorIsDevice: initiatorIsDevice}
}

// stream 处理单个 TCP 连接的双向数据，各方向独立累积、分帧、解密。
type stream struct {
	*conn
	initiatorIsDevice bool
}

func (s *stream) Accept(_ *layers.TCP, _ gopacket.CaptureInfo, _ reassembly.TCPFlowDirection, _ reassembly.Sequence, _ *bool, _ reassembly.AssemblerContext) bool {
	return true
}

func (s *stream) ReassembledSG(sg reassembly.ScatterGather, ac reassembly.AssemblerContext) {
	l, _ := sg.Lengths()
	if l == 0 {
		return
	}
	rdir, _, _, _ := sg.Info()
	// 把 reassembly 方向映射为 c2s/s2c。
	dir := gcp.S2C
	if (rdir == reassembly.TCPDirClientToServer) == s.initiatorIsDevice {
		dir = gcp.C2S
	}
	s.feed(dir, sg.Fetch(l), ac.GetCaptureInfo().Timestamp)
}

func (s *stream) ReassemblyComplete(_ reassembly.AssemblerContext) bool {
	s.e.connMu.Lock()
	delete(s.e.conns, s.connID)
	s.e.connMu.Unlock()
	log.Printf("连接断开 [%s]", s.connID)
	return false
}
