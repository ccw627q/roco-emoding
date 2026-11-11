package main

import (
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"runtime"
	"strings"

	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/pipeline"
	"github.com/whoisnian/rocom-capture/internal/server"
	"github.com/whoisnian/rocom-capture/internal/store"
)

func main() {
	pcapPath := flag.String("pcap", "", "离线 pcap 文件路径(回放模式)")
	iface := flag.String("iface", "", "实时抓包网卡名")
	ignoreIPs := flag.String("ignore-ip", "", "额外忽略的 IP(逗号分隔;两端命中即丢包)。实时抓包已自动忽略网卡自身 IP,此项用于离线回放或多网关等场景")
	port := flag.Int("port", 8195, "游戏服务器端口")
	addr := flag.String("addr", ":4939", "Web 服务监听地址")
	dbPath := flag.String("db", "rocom.db", "SQLite 数据库路径")
	useTLS := flag.Bool("tls", false, "启用 HTTPS(自签证书;手机经局域网访问以满足屏幕常亮等需 secure context 的 API)")
	certPath := flag.String("cert", "rocom-cert.pem", "TLS 证书路径(-tls 时不存在则自动生成自签证书)")
	keyPath := flag.String("key", "rocom-key.pem", "TLS 私钥路径(-tls 时不存在则自动生成)")
	flag.Parse()

	// Windows GUI 模式:无参数时显示图形界面,非 Windows 回退到 autoStart
	if *pcapPath == "" && *iface == "" {
		if runtime.GOOS == "windows" {
			runGUI(*port, *dbPath, *certPath, *keyPath)
			return
		}
		autoIface, autoName, err := autoStart()
		if err != nil {
			fmt.Fprintf(os.Stderr, "启动失败: %v\n", err)
			fmt.Fprintln(os.Stderr, "按回车键退出...")
			fmt.Scanln()
			os.Exit(1)
		}
		*iface = autoIface
		fmt.Printf("自动选择网卡: %s (%s)\n", autoName, autoIface)
	}

	db, err := gamedata.Load()
	if err != nil {
		log.Fatalf("加载名称库失败: %v", err)
	}
	st, err := store.New(*dbPath, db)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	srv := server.New(st, server.NewHub(), db)
	eng := capture.NewEngine(*port)
	srv.SetStatusFn(func() bool { return eng.ActiveConns() > 0 }) // 页面上的连接指示灯
	eng.Keys = st // 会话密钥持久化:抓包服务重启后继续解密仍存活的连接
	for s := range strings.SplitSeq(*ignoreIPs, ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		ip, err := netip.ParseAddr(s)
		if err != nil {
			log.Fatalf("-ignore-ip 无效地址 %q: %v", s, err)
		}
		eng.AddSkipIP(ip)
	}

	pl := pipeline.New(st, db, srv)
	go pl.Run(eng)
	hs, err := serveWeb(*addr, srv.Handler(), *useTLS, *certPath, *keyPath)
	if err != nil {
		log.Fatalf("%v", err)
	}
	_ = hs

	switch {
	case *pcapPath != "":
		log.Printf("离线回放: %s", *pcapPath)
		if err := eng.RunOffline(*pcapPath); err != nil {
			log.Fatalf("回放失败: %v", err)
		}
		// 涂地是攒批落盘的(见 server/paint.go),而回放几秒就跑完一整份 pcap、一次都攒不到,
		// 故这里补一次落盘,否则回放出来的覆盖图重启就没了。
		srv.FlushPaint()
		log.Printf("回放完成，%d 个账号共宠物 %d 只。Web 服务保持运行(Ctrl-C 退出)", pl.AccountCount(), pl.PetTotal())
		if d := eng.NoKeyDropped(); d > 0 {
			log.Printf("提示: %d 个数据包因尚无会话密钥被丢弃(抓包晚于密钥协商时属正常)", d)
		}
		if d := eng.BadKeyDropped(); d > 0 {
			log.Printf("提示: %d 个数据包因密钥错误(明文校验失败)被丢弃(缓存密钥失效时会出现)", d)
		}
		select {}
	case *iface != "":
		log.Printf("实时抓包: 网卡=%s 端口=%d", *iface, *port)
		if err := eng.RunLive(*iface); err != nil {
			log.Fatalf("抓包失败(需 root): %v", err)
		}
	default:
		log.Println("用法: -pcap <文件> 或 -iface <网卡>")
	}
}

// serveWeb 启动 Web 服务(-tls 时用自签证书起 HTTPS,证书不存在则生成,见 tls.go)。
// 返回 *http.Server 以便调用方可通过 Shutdown 停止服务。
// 端口监听在调用时同步完成:失败(如端口被占用)直接返回 error,不会杀进程。
// webURLAddr 把监听地址转成浏览器可用的地址:全接口(0.0.0.0/:)显示为 127.0.0.1。
func webURLAddr(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "127.0.0.1" + addr
	}
	if strings.HasPrefix(addr, "0.0.0.0:") {
		return "127.0.0.1:" + strings.TrimPrefix(addr, "0.0.0.0:")
	}
	return addr
}

func serveWeb(addr string, h http.Handler, useTLS bool, certPath, keyPath string) (*http.Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("监听 %s 失败(端口可能被占用): %w", addr, err)
	}

	if useTLS {
		cert, err := loadOrCreateCert(certPath, keyPath)
		if err != nil {
			ln.Close()
			return nil, fmt.Errorf("准备 TLS 证书失败: %w", err)
		}
		hs := &http.Server{
			Handler:   h,
			TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}},
		}
		log.Printf("Web 界面: https://%s (自签证书,浏览器首次访问需手动信任)", webURLAddr(addr))
		go func() {
			if err := hs.ServeTLS(ln, "", ""); err != nil && err != http.ErrServerClosed {
				log.Printf("HTTPS 服务异常: %v", err)
			}
		}()
		return hs, nil
	}

	log.Printf("Web 界面: http://%s", webURLAddr(addr))
	hs := &http.Server{Handler: h}
	go func() {
		if err := hs.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP 服务异常: %v", err)
		}
	}()
	return hs, nil
}
