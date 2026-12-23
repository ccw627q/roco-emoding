package server

import (
	"encoding/json"
	"sync"
)

// envelope 是推送给前端的统一消息封装。
type envelope struct {
	Type string `json:"type"` // pet | event | position | stars | starzones | wildpets | debug | scan
	Account string `json:"account,omitempty"` // 所属账号("" = 全局/调试,前端不按账号过滤)
	Data    any    `json:"data"`
}

// streamMsg 是投递给订阅者的一条消息:预先序列化的 JSON,外带 type/account 供订阅端过滤,
// 免得每个连接都重新反序列化。
type streamMsg struct {
	typ     string
	account string
	data    []byte
}

// Hub 管理 SSE 订阅者并广播实时消息。
type Hub struct {
	mu        sync.Mutex
	subs      map[chan streamMsg]bool // value = 是否订阅 debug/scan 调试流
	debugSubs int
}

// NewHub 创建广播中心。
func NewHub() *Hub {
	return &Hub{subs: make(map[chan streamMsg]bool)}
}

func (h *Hub) subscribe() chan streamMsg {
	return h.subscribeWithDebug(false)
}

func (h *Hub) subscribeWithDebug(wantDebug bool) chan streamMsg {
	ch := make(chan streamMsg, 64)
	h.mu.Lock()
	h.subs[ch] = wantDebug
	if wantDebug {
		h.debugSubs++
	}
	h.mu.Unlock()
	return ch
}

func (h *Hub) unsubscribe(ch chan streamMsg) {
	h.mu.Lock()
	if wantDebug, ok := h.subs[ch]; ok {
		delete(h.subs, ch)
		if wantDebug {
			h.debugSubs--
		}
		close(ch)
	}
	h.mu.Unlock()
}

// Close 关闭所有当前 SSE 订阅通道，用于服务停止时立即释放长连接。
func (h *Hub) Close() {
	h.mu.Lock()
	for ch := range h.subs {
		delete(h.subs, ch)
		close(ch)
	}
	h.debugSubs = 0
	h.mu.Unlock()
}

// Broadcast 把一条消息广播给所有订阅者(满则丢弃，避免阻塞)。account 为消息所属账号,
// 传 "" 表示全局消息(所有连接都收);订阅端按 account/type 决定是否转发(见 handleStream)。
// 无订阅者(没有页面连着)时直接返回,省去 json.Marshal；高频的 debug/scan 消息在无人打开
// 调试页时同样直接跳过序列化，避免其它页面在线时白耗 CPU/GC。
func (h *Hub) Broadcast(typ, account string, data any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs) == 0 {
		return
	}
	isDebug := typ == "debug" || typ == "scan"
	if isDebug && h.debugSubs == 0 {
		return
	}
	msg, err := json.Marshal(envelope{Type: typ, Account: account, Data: data})
	if err != nil {
		return
	}
	m := streamMsg{typ: typ, account: account, data: msg}
	for ch, wantDebug := range h.subs {
		if isDebug && !wantDebug {
			continue
		}
		select {
		case ch <- m:
		default:
		}
	}
}
