package server

import (
	"fmt"
	"net/http"
	"time"
)

// handleStream 是 SSE 端点:把 Hub 广播的实时消息转发给前端。
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "stream unsupported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	// 该连接只接收当前账号(?account=,缺省回退最近活跃账号)的消息;account 为空的全局消息始终放行。
	// 带 ?all=1 时不过滤账号,所有账号的消息都推送(供多账号汇总页面使用)。
	account := s.acct(r)
	allAccounts := r.URL.Query().Get("all") == "1"
	// 高频的 debug(逐条 opcode)流量默认不推送,仅调试页显式 ?debug=1 时才发,避免其它页面白拉。
	wantDebug := r.URL.Query().Get("debug") == "1"

	ch := s.hub.subscribeWithDebug(wantDebug)
	defer s.hub.unsubscribe(ch)
	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	// 心跳:一条静默的 SSE 死了浏览器也不会察觉(代理/NAT 空闲回收后 TCP 半开),前端就此
	// 永远收不到增量,表现为「新宠物/放生不刷新」。定期写一条 ping 数据帧(而不是注释帧:
	// 注释不会暴露给 JS,前端无法据此判断连接是否还活着),写失败即退出触发浏览器重连。
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()

	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				return
			}
			if !allAccounts && msg.account != "" && msg.account != account {
				continue // 非当前账号
			}
			if (msg.typ == "debug" || msg.typ == "scan") && !wantDebug {
				continue // 未订阅调试流
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", msg.data); err != nil {
				return
			}
			flusher.Flush()
		case <-ping.C:
			if _, err := fmt.Fprint(w, "data: {\"type\":\"ping\"}\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}
