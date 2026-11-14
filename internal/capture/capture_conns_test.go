package capture

import (
	"net"
	"testing"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
)

// pcap/live 抓包路径的 stream 也要登记进 conns,否则 /api/link 的 ActiveConns
// 恒 0、抓包中指示灯仍红(2026-11-14 实测 bug)。
func TestActiveConnsRegistersStream(t *testing.T) {
	e := NewEngine(8195)
	f := streamFactory{e: e}
	netFlow := gopacket.NewFlow(layers.EndpointIPv4,
		net.IPv4(192, 168, 1, 2).To4(), net.IPv4(36, 155, 183, 142).To4())
	tpFlow := gopacket.NewFlow(layers.EndpointTCPPort, []byte{0x16, 0x31}, []byte{0x20, 0x03})
	tcp := &layers.TCP{SrcPort: 5681, DstPort: 8195}

	s := f.New(netFlow, tpFlow, tcp, nil)
	if got := e.ActiveConns(); got != 1 {
		t.Fatalf("建流后 ActiveConns = %d, want 1", got)
	}
	s.ReassemblyComplete(nil)
	if got := e.ActiveConns(); got != 0 {
		t.Fatalf("连接结束后 ActiveConns = %d, want 0", got)
	}
}