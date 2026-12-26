// REST 封装与 SSE 订阅。

// 当前选中账号(玩家 user_id 派生的 key,如 "UID:839694713")。持久化到 localStorage,
// 带 account 的 REST 请求自动带上 ?account=;为空则由后端回退到最近活跃账号。
let currentAccount = localStorage.getItem('account') || ''
export function getCurrentAccount() { return currentAccount }
export function setCurrentAccount(a) {
  currentAccount = a || ''
  if (currentAccount) localStorage.setItem('account', currentAccount)
  else localStorage.removeItem('account')
  syncStream() // 账号变了:按新账号重连 SSE,否则仍会收到旧账号(被前端过滤掉)的消息
}

// buildQuery 把参数对象拼成查询串并附加当前 account。
function buildQuery(params) {
  const q = new URLSearchParams()
  Object.entries(params || {}).forEach(([k, v]) => {
    if (v !== undefined && v !== null && v !== '' && !(Array.isArray(v) && v.length === 0)) {
      q.set(k, Array.isArray(v) ? v.join(',') : v)
    }
  })
  if (currentAccount) q.set('account', currentAccount)
  return q.toString()
}

// getJSON 请求并解析 JSON;传了 fallback 时,非 2xx 不再解析、直接返回 fallback。
async function getJSON(url, fallback) {
  const r = await fetch(url)
  if (fallback !== undefined && !r.ok) return fallback
  return r.json()
}

// —— 按账号隔离的数据(自动带 ?account=)——

export const getPets = (params) => getJSON('/api/pets?' + buildQuery(params))

export async function getPet(gid) {
  const r = await fetch('/api/pets/' + gid + '?' + buildQuery())
  if (!r.ok) throw new Error('not found')
  return r.json()
}

// getPetPage 查询某宠物在指定筛选/排序下所处页码。
export const getPetPage = (gid, params) => getJSON('/api/pet-page?' + buildQuery({ ...params, gid }))

export const getEvents = (params) => getJSON('/api/events?' + buildQuery(params))

export async function clearEvents() {
  await fetch('/api/events?' + buildQuery(), { method: 'DELETE' })
}

// getEventCount 返回事件总数({count}),即自上次清空以来获得的宠物数(失去事件不入库)。
export const getEventCount = (params) => getJSON('/api/events/count?' + buildQuery(params))

export const getFilterOptions = () => getJSON('/api/filter-options?' + buildQuery())

export const getBoxes = () => getJSON('/api/boxes?' + buildQuery())

export const getTeams = () => getJSON('/api/teams?' + buildQuery())

// getPosition 返回当前账号最近一次实时位置(实时地图页加载即时回显);无记录返回 null。
// 形如 {sceneResId,sceneName,x,y,z,u,v,stop,ts};u,v 仅当该场景有底图时存在。
export const getPosition = () => getJSON('/api/position?' + buildQuery(), null)

// —— 全局固定数据(不随账号变化)——

export const getMedals = () => getJSON('/api/medals')

// getNameOptions 返回全量性格/特长名({nature, speciality}),供事件页高亮规则点选。
export const getNameOptions = () => getJSON('/api/name-options', { nature: [], speciality: [] })

// getIcons 返回全局固定图标(六维属性小图 stat.{hp,attack,...} + 异色/炫彩/污染标记图);
// 不随宠物/账号变化,App 启动时拉一次经 IconsContext 分发。
export const getIcons = () => getJSON('/api/icons')

// getAccounts 返回已知账号列表 [{account,name,petCount}](账号切换下拉用)。
export const getAccounts = () => getJSON('/api/accounts')

// getVersion 返回程序版本(如 "1.0.0"),供首页角标显示。
export const getVersion = () => getJSON('/api/version', { version: '' })

// getLink 返回是否连着游戏(有活跃的游戏端口连接),供账号旁的连接指示灯使用。
export const getLink = () => getJSON('/api/link', { online: false })

// getPois 返回某场景(scene_res_cfg_id)的大地图 POI 图层:
//   {kinds:[{k,n,icon,on,num}], pois:[{k,u,v,n}]}——u,v 是底图归一化坐标(后端已投影,同玩家位置)。
// 场景无底图时两者皆空。
export const getPois = (res) => getJSON('/api/pois?res=' + res, { kinds: [], pois: [] })

// getWildPets 返回当前账号最近一次野生宠物标记(异色/炫彩、污染、满声音):
//   {sceneResId, pets:[{id,n,img,kinds,u,v,lv,voice,height,weight,weightPct,mutation,glass,stale}]}
// 之后由 SSE wildpets 增量覆盖;从未收到过任何 AOI 通知时返回 null。
export const getWildPets = () => getJSON('/api/wildpets?' + buildQuery(), null)

// getFlowers 返回当前账号最近一次花种稀兽植物标记(炫彩):
//   {sceneResId, flowers:[{id,n,cfgId,u,v,x,y,z,lv,glass}]}
// 花种带身高体重、不可丢球,其 glass_info 即炫彩状态;花种只有「正常 / 炫彩」,没有异色。点它即可查(见 useFlowers.js)。
// 之后由 SSE flowers 增量覆盖;从未收到过任何 AOI 通知时返回 null。
export const getFlowers = () => getJSON('/api/flowers?' + buildQuery(), null)

// getPaint 返回某场景某层的涂地覆盖位图(玩家走过的地方,见 docs/data.md 3.8):
//   {res, layer, w, h, cell, corridor, safe, cells}——cells 是 w*h 位的位图 base64(每字节 8 格、低位在前);
// 无底图的场景 w=0。之后的新格子由 SSE paint 增量推来。
export const getPaint = (res, layer) => getJSON('/api/paint?' + buildQuery({ res, layer }), { w: 0, h: 0 })

// resetPaint 清空某场景某层的涂地(后端删库并广播 {reset:true},同账号其它页面一起清屏)。
export async function resetPaint(res, layer) {
  await fetch('/api/paint?' + buildQuery({ res, layer }), { method: 'DELETE' })
}

// getHome 返回当前账号最近一次家园小窝图层(不在家园时 nests 为空):
//   {sceneResId, level, roomLevel, nests:[{id,u,v,x,y,name,pet:{…},egg:{…}}]}
// 之后由 SSE home 覆盖;从未进过家园时返回 null。
export const getHome = () => getJSON('/api/home?' + buildQuery(), null)

// getMeteors 返回当前账号最近一次 S4 陨星标记(白月/紫月):
//   {sceneResId, meteors:[{id,kind,u,v,x,y,z,acted,stale}]}——kind 1=白月陨星 2=紫月陨星,
// acted=已触碰(图标置暗),stale=已离开 AOI(最后所见)。之后由 SSE meteors 覆盖;
// 从未见过陨星时返回 null。
export const getMeteors = () => getJSON('/api/meteors?' + buildQuery(), null)

// getChess 返回当前账号最近一次 S5 龙棋士标记:
//   {sceneResId, chess:[{id,lv,u,v,x,y,z,big,stale}]}——big=true 表示大模型(必掉骰子)。
// 数据来自 29401/29402 特殊 NPC 的 npc_bonus_info.chess_drop_dice,之后由 SSE chess 覆盖。
export const getChess = () => getJSON('/api/chess?' + buildQuery(), null)

// getClouds 返回当前账号最近一次 S6 奇遇云朵标记(296001~296008 各色冰淇淋云/大奇遇门):
//   {sceneResId, clouds:[{id,cfgId,kind,lv,u,v,x,y,z,acted}]}
export const getClouds = () => getJSON('/api/clouds?' + buildQuery(), null)

// getMeteorLive 返回当前账号最近一次龙棋士战斗卡(服务端快照):
// 进页面/SSE 重连时即时回显,不必等下一条广播(WKWebView 僵尸连接兜底)。
export const getMeteorLive = () => getJSON('/api/meteor-live?' + buildQuery(), null)

// getGathers 返回当前账号最近一次矿物/植物采集物标记:
//   {sceneResId, gathers:[{id,kind,n,u,v,x,y,z}]}——kind=ore|plant。
// 采集物是靠近才下发的静态实体(0x014a/0x0413/0x0414),离开 AOI 即删除;
// 之后由 SSE gathers 覆盖。从未靠近过采集物时返回 null。
export const getGathers = () => getJSON('/api/gathers?' + buildQuery(), null)

// getEggs 返回背包里的精灵蛋(库里存的就是背包现状,破壳/送人的行已删):
//   {eggs:[{gid,name,species,icon,typeName,medals,heightM,weightKg,heightPct,weightPct,
//           obtainedAt,hatching,parents,…}]}
export const getEggs = (params) => getJSON('/api/eggs?' + buildQuery(params), { eggs: [] })

// getEvolution 返回某 petbase(base_conf_id)所属进化链(按阶段升序)。
export const getEvolution = (base) => getJSON('/api/evolution?base=' + base)

// getSearchSuggest 返回搜索建议列表(名称匹配 + 进化链匹配),供搜索框下拉。
export const getSearchSuggest = (q) => getJSON('/api/search-suggest?q=' + encodeURIComponent(q))

// —— SSE:全站共用一条连接 ——
// 一个页面往往有好几处要实时数据(地图页就有位置、POI、野生宠、家园小窝、涂地五处,再开个
// 宠物详情弹窗就是六处)。每处各开一条 EventSource 会撞上浏览器「同域 6 条 HTTP/1.1 连接」
// 的上限——连接全被 SSE 占住,底图 webp 与后续 API 都排不上队(实测过:地图一片空白)。
// 故全局只开一条,收到的消息分发给所有订阅者;各订阅者本来就按 msg.type 过滤,分发多余的无妨。
let es = null
let esKey = '' // 当前连接的 URL("" = 没连);账号/调试位/all 模式一变就重连
let lastMsgAt = 0 // 最近一条 SSE 消息(含服务端 ping)到达时间,供看门狗判定连接是否已成僵尸
let watchdog = null
const subs = new Set()
const subsAll = new Set() // 要求全账号消息的订阅者
let debugSubs = 0 // 高频 debug 流只在调试页订阅时才请求

// syncStream 让实际连接与「当前该连什么」保持一致:没人订阅就断开,URL 变了就重连。
function syncStream() {
  const wantAll = subsAll.size > 0
  const params = { debug: debugSubs > 0 ? 1 : undefined }
  if (wantAll) {
    params.all = 1
  }
  const q = wantAll
    ? new URLSearchParams(Object.entries(params).filter(([,v]) => v !== undefined)).toString()
    : buildQuery(params)
  const want = subs.size > 0 ? '/api/stream' + (q ? '?' + q : '') : ''
  if (want === esKey) return
  if (es) { es.close(); es = null } // 断开后服务端随之停止推送
  esKey = want
  if (!want) return
  es = new EventSource(want)
  lastMsgAt = Date.now()
  startWatchdog()
  const created = es
  es.onerror = () => {
    // 网络断开时浏览器会自己重试;但服务端返回非 200 / 内容类型不对时 EventSource 会进入
    // CLOSED 且不再重试,只能手动重建,否则页面永远收不到新消息(表现为「不刷新,要重启程序」)。
    if (!es || es !== created || es.readyState !== EventSource.CLOSED) return
    try { es.close() } catch { /* ignore */ }
    es = null
    esKey = ''
    setTimeout(() => { if (subs.size > 0) syncStream() }, 1200)
  }
  // 连上/重连都通知订阅者:断线期间广播的增量已永久丢失,各页面据此重新拉一次全量,
  // 否则「捕获了新宠物 / 放生了老宠物」要等到下一次手动刷新才看得见。
  es.onopen = () => {
    for (const fn of [...subs]) {
      try { fn({ type: 'open' }) } catch { /* 同上 */ }
    }
  }
  es.onmessage = (e) => {
    lastMsgAt = Date.now()
    let msg
    try { msg = JSON.parse(e.data) } catch { return }
    const curAcc = getCurrentAccount()
    for (const fn of [...subs]) {
      try {
        // 全账号订阅者收所有消息;普通订阅者只收当前账号或全局消息
        if (!subsAll.has(fn) && msg.account && msg.account !== curAcc) continue
        fn(msg)
      } catch { /* 单个订阅者出错不牵连其它 */ }
    }
  }
}

// 僵尸连接兜底:服务端每 25s 发一条 ping。浏览器对「TCP 还在、但永远不再有数据」的半开连接
// (代理/NAT 空闲回收、设备休眠)既不报错也不重连,页面就一直停在旧数据上。
// 超过 70s 一条消息都没收到就主动重建,重建后各页会收到 'open' 并重新拉一次全量。
function startWatchdog() {
  if (watchdog) return
  watchdog = setInterval(() => {
    if (!es || document.visibilityState === 'hidden') return
    if (Date.now() - lastMsgAt > 70000) reviveStream()
  }, 15000)
}

// subscribe 订阅 SSE，onMsg 收到 {type, account, data}。返回取消函数(幂等)。
// 默认只收当前账号的消息(服务端过滤)。opts.allAccounts=true 时接收所有账号的消息
// (用于多账号汇总页面,如花种目录),此时会自动切换 SSE 到 all=1 模式。
export function subscribe(onMsg, opts = {}) {
  subs.add(onMsg)
  if (opts.debug) debugSubs++
  if (opts.allAccounts) subsAll.add(onMsg)
  syncStream()
  let done = false
  return () => {
    if (done) return // React StrictMode 会把 effect 的清理跑两遍,别把计数减穿
    done = true
    subs.delete(onMsg)
    if (opts.debug) debugSubs--
    if (opts.allAccounts) subsAll.delete(onMsg)
    syncStream()
  }
}

// WKWebView(iOS 壳)切后台/锁屏会挂起网络,回前台后 EventSource 可能是僵尸连接
// (不报错也不收消息),表现为 app 里实时卡停住而同一服务的浏览器正常。
// 回前台/从 bfcache 恢复时强制重建连接,配合各页的 'open' 补拉兜底。
function reviveStream() {
  if (es) { es.close(); es = null }
  esKey = ''
  lastMsgAt = Date.now()
  syncStream()
}
if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') reviveStream()
  })
  window.addEventListener('pageshow', (e) => { if (e.persisted) reviveStream() })
}
