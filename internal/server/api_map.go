package server

import (
	"maps"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// posFresh 是缓存位置仍可用于外推的时限(客户端移动中最长 3s 一个心跳包,留些余量)。
const posFresh = 4 * time.Second

// SetLastPosition 缓存某账号最近一次实时位置(由抓包消费循环在广播 position 时调用),
// 供实时地图页加载时经 GET /api/position 即时回显,不必等玩家下一次移动。
func (s *Server) SetLastPosition(account string, pos map[string]any) {
	if account == "" {
		return
	}
	s.posMu.Lock()
	s.lastPos[account] = pos
	s.posMu.Unlock()
}

// handlePosition 返回当前账号最近一次位置(实时地图页初始定位);无记录返回 null。
// 缓存位置可能已是很久以前的(玩家早已停下/离线),前端据 vu/vv 外推会一路飘走,
// 故过期(超过 posFresh)就抹掉速度:页面加载先静态回显,下一个移动包到达后自然接管。
func (s *Server) handlePosition(w http.ResponseWriter, r *http.Request) {
	acc := s.acct(r)
	s.posMu.Lock()
	pos := s.lastPos[acc]
	s.posMu.Unlock()
	if ts, ok := pos["tsMs"].(int64); ok && time.Since(time.UnixMilli(ts)) > posFresh {
		stale := make(map[string]any, len(pos))
		maps.Copy(stale, pos)
		delete(stale, "vu")
		delete(stale, "vv")
		delete(stale, "path") // 陈旧轨迹不该再回放一遍
		pos = stale
	}
	writeJSON(w, pos) // pos 为 nil 时输出 null
}

// SetLastWildPets 缓存某账号最近一次野生宠物标记(由消费管线在广播 wildpets 时调用),
// 供实时地图页加载时经 GET /api/wildpets 即时回显。
func (s *Server) SetLastWildPets(account string, payload any) {
	if account == "" {
		return
	}
	s.posMu.Lock()
	s.lastWild[account] = payload
	s.posMu.Unlock()
}

// handleWildPets 返回当前账号最近一次野生宠物标记(异色/炫彩、污染、满声音);无记录返回 null。
// 与位置不同,这里不做过期抹除:标记本身已带 stale 标志(实体离开 AOI 后由管线置位并限时保留)。
func (s *Server) handleWildPets(w http.ResponseWriter, r *http.Request) {
	s.posMu.Lock()
	v := s.lastWild[s.acct(r)]
	s.posMu.Unlock()
	writeJSON(w, v)
}

// handleDebugWildPets 是调试页面:以表格形式展示当前视野内所有野生宠物的原始字段,
// 方便排查草丛异色/污染/炫彩的判定问题。只显示 kinds 不止 wild 的稀有个体。
func (s *Server) handleDebugWildPets(w http.ResponseWriter, r *http.Request) {
	s.posMu.Lock()
	_ = s.lastWild[s.acct(r)] // 确保锁被持有(页面前端自行调 /api/wildpets 拿数据)
	s.posMu.Unlock()

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>野生宠物调试</title>
<style>
body{font-family:system-ui,-apple-system,sans-serif;margin:20px;background:#1a1a2e;color:#eee}
h1{font-size:18px;margin-bottom:12px}
table{border-collapse:collapse;width:100%;font-size:13px}
th,td{border:1px solid #333;padding:6px 8px;text-align:left;white-space:nowrap}
th{background:#2a2a4a;position:sticky;top:0}
tr:hover{background:#252540}
.rare{color:#7ad3ff;font-weight:bold}
.pollution{color:#c792ea;font-weight:bold}
.colorful{color:#ffb74d;font-weight:bold}
.shiny{color:#7ad3ff;font-weight:bold}
.stale{opacity:.5}
.mut-bits{font-family:monospace;font-size:12px;color:#aaa}
.refresh{color:#8bc34a}
</style></head><body>
<h1>野生宠物调试面板 <span style="font-size:12px;color:#888;font-weight:normal">(自动刷新:3秒)</span></h1>
<div style="margin-bottom:10px">
  <label style="cursor:pointer;font-size:13px"><input type="checkbox" id="showAll" onchange="load()"> 显示全部野生宠(含普通)</label>
</div>
<div id="info" style="margin-bottom:10px;color:#888;font-size:13px">加载中...</div>
<table id="tbl"><thead><tr>
<th>#</th><th>名称</th><th>等级</th><th>kinds</th>
<th>mutation</th><th>各位含义</th>
<th>glassType</th><th>glassValue</th>
<th>cfgId</th><th>refreshId</th>
<th>坐标</th><th>状态</th><th>原始字段(全部)</th>
</tr></thead><tbody id="body"></tbody></table>
<script>
function mutBits(m){
  const bits=[];
  if(m&1) bits.push('<span class="shiny">1=异色</span>');
  if(m&2) bits.push('<span class="pollution">2=污染一型</span>');
  if(m&4) bits.push('<span class="pollution">4=污染二型</span>');
  if(m&8) bits.push('<span class="colorful">8=炫彩</span>');
  if(m&32) bits.push('<span class="pollution">32=噩梦(id掩码)</span>');
  if(m&64) bits.push('64=草丛(VACANT)');
  if(m&128) bits.push('<span class="pollution">128=太初噩梦</span>');
  return bits.length?bits.join(' + '):'<span style="color:#666">0(普通)</span>';
}
function rawFieldsHtml(rf){
  if(!rf) return '(无)';
  const keys=Object.keys(rf).sort((a,b)=>parseInt(a)-parseInt(b));
  if(keys.length===0) return '(空)';
  return keys.map(k=>'f'+k+'='+rf[k]).join(' ');
}
function load(){
  fetch('/api/wildpets')
    .then(r=>r.json())
    .then(d=>{
      const pets=d&&d.pets?d.pets:[];
      const rare=pets.filter(p=>p.kinds&&p.kinds.length>1);
      const showAll=document.getElementById('showAll').checked;
      const list=showAll?pets:rare;
      const label=showAll?'全部':'稀有';
      document.getElementById('info').innerHTML=
        '共 '+pets.length+' 只野生宠,其中稀有 '+rare.length+' 只 — 当前显示: <b>'+label+'</b>';
      const tbody=document.getElementById('body');
      tbody.innerHTML='';
      if(list.length===0){
        tbody.innerHTML='<tr><td colspan="12" style="text-align:center;color:#666;padding:20px">当前视野内没有精灵,去草丛多转转~</td></tr>';
        return;
      }
      list.forEach((p,i)=>{
        const tr=document.createElement('tr');
        if(p.stale) tr.className='stale';
        const kinds=(p.kinds||[]).map(k=>{
          if(k==='shiny') return '<span class="shiny">异色</span>';
          if(k==='colorful') return '<span class="colorful">炫彩</span>';
          if(k==='pollution') return '<span class="pollution">污染</span>';
          return k;
        }).join(' ');
        tr.innerHTML=
          '<td>'+(i+1)+'</td>'+
          '<td>'+(p.n||'(空)')+'</td>'+
          '<td>'+(p.lv||'')+'</td>'+
          '<td>'+kinds+'</td>'+
          '<td class="mut-bits">'+(p.mutation||0)+'</td>'+
          '<td>'+mutBits(p.mutation||0)+'</td>'+
          '<td>'+(p.glassType||0)+'</td>'+
          '<td>'+(p.glassValue||0)+'</td>'+
          '<td>'+(p.cfgId||'')+'</td>'+
          '<td class="refresh">'+(p.refreshId||'')+'</td>'+
          '<td>X:'+(p.x||0)+' Y:'+(p.y||0)+'</td>'+
          '<td>'+(p.stale?'<span style="color:#888">已离开</span>':'<span style="color:#4caf50">在视野</span>')+'</td>'+
          '<td style="font-family:monospace;font-size:11px;color:#aaa;max-width:200px;white-space:normal">'+rawFieldsHtml(p.rawFields)+'</td>';
        tbody.appendChild(tr);
      });
    })
    .catch(e=>{document.getElementById('info').textContent='加载失败:'+e});
}
load();
setInterval(load,3000);
</script>
</body></html>`))
}

// SetLastFlowers 缓存某账号最近一次花种稀兽植物标记(由消费管线在广播 flowers 时调用),
// 供实时地图页加载时经 GET /api/flowers 即时回显(点它即可查是否炫彩)。
func (s *Server) SetLastFlowers(account string, payload any) {
	if account == "" {
		return
	}
	s.posMu.Lock()
	s.lastFlowers[account] = payload
	s.posMu.Unlock()
}

// handleFlowers 返回当前账号最近一次花种稀兽植物标记(炫彩);无记录返回 null。
func (s *Server) handleFlowers(w http.ResponseWriter, r *http.Request) {
	s.posMu.Lock()
	v := s.lastFlowers[s.acct(r)]
	s.posMu.Unlock()
	writeJSON(w, v)
}

// SetLastFlowerSeeds 缓存某账号最近一次花种稀兽植物目录(由消费管线在广播 flowerseed 时调用),
// 供 /flower-seed 页面加载时经 GET /api/flower-seed 即时回显(跨场景累积的全部已发现花种)。
func (s *Server) SetLastFlowerSeeds(account string, payload any) {
	if account == "" {
		return
	}
	s.posMu.Lock()
	s.lastFlowerSeeds[account] = payload
	s.posMu.Unlock()
}

// handleFlowerSeeds 返回花种稀兽植物目录(跨场景累积,带名称/头像/炫彩/可见性)。
// 默认返回当前账号的数据;带 ?all=1 则返回所有账号,格式 {accounts:{acc:{seeds:[...]}}}。
// 无记录返回 null。
func (s *Server) handleFlowerSeeds(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("all") == "1" {
		s.posMu.Lock()
		all := make(map[string]any, len(s.lastFlowerSeeds))
		for acc, v := range s.lastFlowerSeeds {
			all[acc] = v
		}
		s.posMu.Unlock()
		writeJSON(w, map[string]any{"accounts": all})
		return
	}
	s.posMu.Lock()
	v := s.lastFlowerSeeds[s.acct(r)]
	s.posMu.Unlock()
	writeJSON(w, v)
}

// SetLastHome 缓存某账号最近一次家园小窝图层(由消费管线在广播 home 时调用),
// 供实时地图页加载时经 GET /api/home 即时回显。玩家不在家园时缓存的是空列表。
func (s *Server) SetLastHome(account string, payload any) {
	if account == "" {
		return
	}
	s.posMu.Lock()
	s.lastHome[account] = payload
	s.posMu.Unlock()
}

// handleHome 返回当前账号最近一次家园小窝图层(空窝也在内);无记录返回 null。
func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	s.posMu.Lock()
	v := s.lastHome[s.acct(r)]
	s.posMu.Unlock()
	writeJSON(w, v)
}

// SetLastMeteors 缓存某账号最近一次 S4 陨星标记(由消费管线在广播 meteors 时调用),
// 供实时地图页加载时经 GET /api/meteors 即时回显,不必等陨星再次进入 AOI。
func (s *Server) SetLastMeteors(account string, payload any) {
	if account == "" {
		return
	}
	s.posMu.Lock()
	s.lastMeteors[account] = payload
	s.posMu.Unlock()
}

// handleMeteors 返回当前账号最近一次陨星标记(白月/紫月,带坐标与触碰置暗标志);无记录返回 null。
func (s *Server) handleMeteors(w http.ResponseWriter, r *http.Request) {
	s.posMu.Lock()
	v := s.lastMeteors[s.acct(r)]
	s.posMu.Unlock()
	writeJSON(w, v)
}

// SetLastChess 缓存某账号最近一次 S5 龙棋士标记(由消费管线在广播 chess 时调用),
// 供实时地图页加载时经 GET /api/chess 即时回显。
func (s *Server) SetLastChess(account string, payload any) {
	if account == "" {
		return
	}
	s.posMu.Lock()
	s.lastChess[account] = payload
	s.posMu.Unlock()
}

// handleChess 返回当前账号最近一次龙棋士标记(位置、等级、大/小模型);无记录返回 null。
func (s *Server) handleChess(w http.ResponseWriter, r *http.Request) {
	s.posMu.Lock()
	v := s.lastChess[s.acct(r)]
	s.posMu.Unlock()
	writeJSON(w, v)
}

// SetLastClouds 缓存某账号最近一次 S6 奇遇云朵标记(由消费管线在广播 clouds 时调用)。
func (s *Server) SetLastClouds(account string, payload any) {
	if account == "" {
		return
	}
	s.posMu.Lock()
	s.lastClouds[account] = payload
	s.posMu.Unlock()
}

// handleClouds 返回当前账号最近一次 S6 奇遇云朵标记(白/双色/莓果/彩虹/新年/大奇遇门等);无记录返回 null。
func (s *Server) handleClouds(w http.ResponseWriter, r *http.Request) {
	s.posMu.Lock()
	v := s.lastClouds[s.acct(r)]
	s.posMu.Unlock()
	writeJSON(w, v)
}

// SetLastMeteorLive 缓存某账号最近一次龙棋士战斗卡(由消费管线在广播 meteor 时调用),
// 供龙棋页加载/SSE 重连时经 GET /api/meteor-live 即时回显,不必等下一条广播。
func (s *Server) SetLastMeteorLive(account string, payload any) {
	if account == "" {
		return
	}
	s.posMu.Lock()
	s.lastMeteorLive[account] = payload
	s.posMu.Unlock()
}

// handleMeteorLive 返回当前账号最近一次龙棋士战斗卡;无记录返回 null。
func (s *Server) handleMeteorLive(w http.ResponseWriter, r *http.Request) {
	s.posMu.Lock()
	v := s.lastMeteorLive[s.acct(r)]
	s.posMu.Unlock()
	writeJSON(w, v)
}

// SetLastGathers 缓存某账号最近一次矿物/植物采集物标记(由消费管线在广播 gathers 时调用),
// 供实时地图页加载时经 GET /api/gathers 即时回显。
func (s *Server) SetLastGathers(account string, payload any) {
	if account == "" {
		return
	}
	s.posMu.Lock()
	s.lastGathers[account] = payload
	s.posMu.Unlock()
}

// handleGathers 返回当前账号最近一次采集物标记(矿物/植物,带坐标);无记录返回 null。
func (s *Server) handleGathers(w http.ResponseWriter, r *http.Request) {
	s.posMu.Lock()
	v := s.lastGathers[s.acct(r)]
	s.posMu.Unlock()
	writeJSON(w, v)
}

// poiKind 是一个 POI 图层(前端的一个开关):图层键、中文名、图标路径、是否默认开启。
type poiKind struct {
	K       string `json:"k"`
	N       string `json:"n"`
	Icon    string `json:"icon"`    // /img/<此路径>
	On      bool   `json:"on"`      // 默认开启(魔力之源、炼金釜)
	Num     int    `json:"num"`     // 本场景该图层的点数(前端显示,0 则该层置灰)
	Collect bool   `json:"collect"` // 可收集图层(眠枭之星/不咕钟零件):前端「收集模式」覆盖这些层
}

// poiPoint 是一个 POI 标记:底图归一化坐标(与玩家位置同一投影)+ 名称。
// 眠枭之星另带刷新点 id、候选区域与收集状态(见 docs/data.md 3.4)。
type poiPoint struct {
	K    string  `json:"k"`
	U    float64 `json:"u"`
	V    float64 `json:"v"`
	N    string  `json:"n"`
	R    int32   `json:"r,omitempty"`    // 刷新点 id(星星:前端据此接收状态增量)
	Zone []int32 `json:"zone,omitempty"` // 候选区域营地 id 列表;全部收满才可隐藏(重叠带语义见 docs/data.md 3.4)
	St   int     `json:"st,omitempty"`   // 收集状态:0 未确认 / 1 未收集 / 2 已收集
}

// zoneProgress 是某区域的眠枭之星收集进度(服务器口径,合并同区域的独立星/光点/石像)。
type zoneProgress struct {
	Camp int32  `json:"camp"` // 区域键(营地 id),与 poiPoint.Zone 的元素对应
	Name string `json:"name"` // 区域名(商店街周边…)
	Got  int32  `json:"got"`
	Tot  int32  `json:"tot"`
}

// handlePois 返回某场景(?res=scene_res_cfg_id)的大地图 POI:图层清单 + 已投影到底图归一化坐标
// 的标记点。投影复用 db.Project(与玩家位置同一套),故前端不需要知道 ox/oy/side。
// 无底图的场景没有 POI(投影无从谈起),返回空列表。数据来源见 docs/data.md 3.3。
func (s *Server) handlePois(w http.ResponseWriter, r *http.Request) {
	res64, err := strconv.ParseUint(r.URL.Query().Get("res"), 10, 32)
	if err != nil {
		http.Error(w, "bad res", http.StatusBadRequest)
		return
	}
	res := uint32(res64)
	acc := s.acct(r)
	states := s.store.StarStates(acc) // 刷新点 -> 收集状态(逐点确认的结果)
	pts := []poiPoint{}
	num := map[string]int{}
	for _, p := range s.db.POIs(res) {
		u, v, ok := s.db.Project(res, p.X, p.Y)
		if !ok {
			continue
		}
		pt := poiPoint{K: p.K, U: u, V: v, N: p.N}
		if s.db.CollectibleKind(p.K) {
			pt.R, pt.Zone, pt.St = p.R, p.Zone, states[p.R]
		}
		pts = append(pts, pt)
		num[p.K]++
	}
	kinds := []poiKind{}
	for _, k := range s.db.POIKinds() {
		kinds = append(kinds, poiKind{K: k.K, N: k.N, Icon: s.db.POIIcon(k), On: k.On, Num: num[k.K], Collect: k.Collect})
	}
	// 按区域的收集进度(服务器口径):点的候选区域全部收满 ⇒ 可隐藏(见 poiPoint.Z)。
	agg := map[int32]*zoneProgress{}
	for _, z := range s.store.StarZones(acc) {
		e := agg[z.Camp]
		if e == nil {
			e = &zoneProgress{Camp: z.Camp, Name: s.db.ZoneName(z.Camp)}
			agg[z.Camp] = e
		}
		e.Got += z.Got
		e.Tot += z.Total
	}
	zones := []zoneProgress{}
	for _, z := range agg {
		zones = append(zones, *z)
	}
	sort.Slice(zones, func(i, j int) bool { return zones[i].Camp < zones[j].Camp })
	writeJSON(w, map[string]any{"kinds": kinds, "pois": pts, "zones": zones})
}
