// Package server 提供 REST API、SSE 实时推送,并 embed 前端静态资源。
// 文件划分:api_pets(宠物/事件/筛选)/ api_map(实时地图)/ stream(SSE)/ hub(广播中心)。
package server

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ccw627q/roco-emoding/internal/build"
	"github.com/ccw627q/roco-emoding/internal/gamedata"
	"github.com/ccw627q/roco-emoding/internal/store"
)

//go:embed all:web
var webFS embed.FS

// Server 聚合存储、广播中心与路由。
type Server struct {
	store       *store.Store
	hub         *Hub
	mux         *http.ServeMux
	db          *gamedata.DB
	opcodeNames map[uint16]string
	medals      []gamedata.MedalEntry
	medalIDs    map[string][]uint32 // 奖牌名 -> id 列表(同名多枚时全含),用于把筛选名解析为 id
	icons       iconMeta

	// statusFn 报告是否连着游戏(有活跃的游戏端口连接),由入口注入,供连接指示灯用。
	statusFn func() bool

	posMu           sync.Mutex                // 保护 lastPos / lastWild / lastFlowers
	lastPos         map[string]map[string]any // 账号 -> 最近一次位置(实时地图页加载时即时回显,不必等下一次移动)
	lastWild        map[string]any            // 账号 -> 最近一次野生宠物标记(同上,免得进页面要等下一条 AOI 通知)
	lastHome        map[string]any            // 账号 -> 最近一次家园小窝图层(同上;不在家园时为空列表)
	lastFlowers     map[string]any            // 账号 -> 最近一次花种稀兽植物标记(同上;点它查炫彩)
	lastFlowerSeeds map[string]any            // 账号 -> 最近一次花种稀兽植物目录(跨场景累积;供 /flower-seed)
	lastMeteors     map[string]any            // 账号 -> 最近一次 S4 陨星标记(同上,免得进页面要等下一条 AOI 通知)
	lastGathers     map[string]any            // 账号 -> 最近一次矿物/植物采集物标记(同上)
	lastChess       map[string]any            // 账号 -> 最近一次 S5 龙棋士标记(大/小模型,同上)
	lastClouds      map[string]any            // 账号 -> 最近一次 S6 奇遇云朵标记(各色冰淇淋云/大奇遇门,同上)
	lastMeteorLive  map[string]any            // 账号 -> 最近一次龙棋士战斗卡(进页面/重连即回显,不必等下一条广播)

	paint paintState // 涂地覆盖位图(自带锁,见 paint.go)
}

// iconMeta 是全局固定图标(每只宠物都一样,不随宠物下发):六维属性小图 + 异色/炫彩/污染标记图。
// 前端一次性拉取(GET /api/icons),供六维栏与标记徽标渲染。
type iconMeta struct {
	Stat          map[string]string `json:"stat"` // hp/attack/spAttack/defense/spDefense/speed -> 相对路径
	Type          map[string]string `json:"type"` // 系别中文名 -> 图标路径(筛选按钮用)
	Shiny         string            `json:"shiny,omitempty"`
	Colorful      string            `json:"colorful,omitempty"`
	ShinyColorful string            `json:"shinyColorful,omitempty"`
	Pollution     string            `json:"pollution,omitempty"`
	PartnerFrame  string            `json:"partnerFrame,omitempty"` // 搭档标记徽章橙色外框底(img_collect)
}

// New 创建 HTTP 服务。
func New(st *store.Store, hub *Hub, db *gamedata.DB) *Server {
	s := &Server{store: st, hub: hub, mux: http.NewServeMux(), db: db, opcodeNames: db.OpcodeNames(), medals: db.AllMedals()}
	s.lastPos = map[string]map[string]any{}
	s.lastWild = map[string]any{}
	s.lastHome = map[string]any{}
	s.lastFlowers = map[string]any{}
	s.lastFlowerSeeds = map[string]any{}
	s.lastMeteors = map[string]any{}
	s.lastGathers = map[string]any{}
	s.lastMeteorLive = map[string]any{}
	s.lastChess = map[string]any{}
	s.lastClouds = map[string]any{}
	s.medalIDs = map[string][]uint32{}
	for _, m := range s.medals {
		s.medalIDs[m.Name] = append(s.medalIDs[m.Name], m.ID)
	}
	// 六维编号 1-6:1生命 2物攻 3魔攻 4物防 5魔防 6速度(与 pet.ToPet 六维顺序一致)。
	s.icons = iconMeta{
		Stat: map[string]string{
			"hp":        db.AttributeTypeIcon(1),
			"attack":    db.AttributeTypeIcon(2),
			"spAttack":  db.AttributeTypeIcon(3),
			"defense":   db.AttributeTypeIcon(4),
			"spDefense": db.AttributeTypeIcon(5),
			"speed":     db.AttributeTypeIcon(6),
		},
		Type:          db.SkillDamTypeIcons(),
		Shiny:         db.StaticIcon("shiny"),
		Colorful:      db.StaticIcon("colorful"),
		ShinyColorful: db.StaticIcon("shiny_colorful"),
		Pollution:     db.StaticIcon("pollution"),
		PartnerFrame:  db.StaticIcon("partner_frame"),
	}
	s.routes()
	return s
}

// Hub 返回广播中心。
func (s *Server) Hub() *Hub { return s.hub }

// SetStatusFn 注入「是否连着游戏」的判断,供 GET /api/link 使用。
func (s *Server) SetStatusFn(fn func() bool) { s.statusFn = fn }

// OpcodeName 返回 opcode 的可读名称。
func (s *Server) OpcodeName(op uint16) string {
	if n, ok := s.opcodeNames[op]; ok {
		return n
	}
	return fmt.Sprintf("UNKNOWN_0x%04X", op)
}

// Handler 返回 http.Handler。
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/pets", s.handlePets)
	s.mux.HandleFunc("GET /api/pets/{gid}", s.handlePet)
	s.mux.HandleFunc("GET /api/events", s.handleEvents)
	s.mux.HandleFunc("GET /api/events/count", s.handleEventCount)
	s.mux.HandleFunc("DELETE /api/events", s.handleClearEvents)
	s.mux.HandleFunc("GET /api/filter-options", s.handleFilterOptions)
	s.mux.HandleFunc("GET /api/stats", s.handleStats)
	s.mux.HandleFunc("GET /api/medals", s.handleMedals)
	s.mux.HandleFunc("GET /api/name-options", s.handleNameOptions)
	s.mux.HandleFunc("GET /api/icons", s.handleIcons)
	s.mux.HandleFunc("GET /api/boxes", s.handleBoxes)
	s.mux.HandleFunc("GET /api/teams", s.handleTeams)
	s.mux.HandleFunc("GET /api/evolution", s.handleEvolution)
	s.mux.HandleFunc("GET /api/search-suggest", s.handleSearchSuggest)
	s.mux.HandleFunc("GET /api/pet-page", s.handlePetPage)
	s.mux.HandleFunc("GET /api/accounts", s.handleAccounts)
	s.mux.HandleFunc("GET /api/position", s.handlePosition)
	s.mux.HandleFunc("GET /api/pois", s.handlePois)
	s.mux.HandleFunc("GET /api/wildpets", s.handleWildPets)
	s.mux.HandleFunc("GET /debug/wildpets", s.handleDebugWildPets)
	s.mux.HandleFunc("GET /api/flowers", s.handleFlowers)
	s.mux.HandleFunc("GET /api/flower-seed", s.handleFlowerSeeds)
	s.mux.HandleFunc("GET /api/paint", s.handlePaint)
	s.mux.HandleFunc("DELETE /api/paint", s.handlePaintReset)
	s.mux.HandleFunc("GET /api/home", s.handleHome)
	s.mux.HandleFunc("GET /api/meteors", s.handleMeteors)
	s.mux.HandleFunc("GET /api/chess", s.handleChess)
	s.mux.HandleFunc("GET /api/clouds", s.handleClouds)
	s.mux.HandleFunc("GET /api/meteor-live", s.handleMeteorLive)
	s.mux.HandleFunc("GET /api/gathers", s.handleGathers)
	s.mux.HandleFunc("GET /api/eggs", s.handleEggs)
	s.mux.HandleFunc("GET /api/version", s.handleVersion)
	s.mux.HandleFunc("GET /api/link", s.handleLink)
	s.mux.HandleFunc("GET /api/stream", s.handleStream)
	// 宠物图片/大地图底图(embed 的 webp):使用进程启动 ETag + no-cache，同一次运行内命中 304 零流量，
	// 更新版本重启后浏览器立即刷新到新图，不再受 24h 强缓存影响。
	imgFS := http.FileServerFS(gamedata.ImageFS())
	s.mux.Handle("GET /img/", http.StripPrefix("/img/", etagNoCache(imgFS)))
	s.mux.HandleFunc("/", s.handleStatic)
}

// etagNoCache 给嵌入静态资源加进程级 ETag 与 no-cache 头。
func etagNoCache(h http.Handler) http.Handler {
	tag := fmt.Sprintf(`"%x"`, time.Now().UnixNano())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", tag)
		if r.Header.Get("If-None-Match") == tag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// acct 返回请求指向的账号:优先 ?account=,缺省回退最近活跃账号(库空则空串)。
func (s *Server) acct(r *http.Request) string {
	if a := r.URL.Query().Get("account"); a != "" {
		return a
	}
	if accs, err := s.store.ListAccounts(); err == nil && len(accs) > 0 {
		return accs[0].Account // ListAccounts 按 updated_at 倒序,取最近
	}
	return ""
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}

// handleVersion 返回程序版本(internal/build.Version),供首页角标显示。
func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]string{"version": build.Version})
}

// handleLink 返回是否连着游戏:有活跃的游戏端口连接就算在线,页面据此点亮账号旁的小灯。
func (s *Server) handleLink(w http.ResponseWriter, _ *http.Request) {
	online := s.statusFn != nil && s.statusFn()
	writeJSON(w, map[string]bool{"online": online})
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	sub, _ := fs.Sub(webFS, "web")
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	if f, err := sub.Open(path); err == nil {
		f.Close()
		if path == "index.html" {
			w.Header().Set("Cache-Control", "no-cache") // 发版后浏览器必须重新取带新 hash 的入口
		}
		http.ServeFileFS(w, r, sub, path)
		return
	}
	// SPA fallback
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFileFS(w, r, sub, "index.html")
}
