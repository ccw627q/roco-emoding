// livepcap 在指定网卡上按 BPF(tcp port) 抓一段时长的流量并落成 pcap,
// 供 cmd/pcapdump 离线回放分析。不参与线上解析路径。
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/pcap"
	"github.com/google/gopacket/pcapgo"
)

func main() {
	dev := flag.String("dev", "WLAN", "网卡名或描述子串;匹配失败则列出所有设备")
	out := flag.String("out", "", "输出 pcap 路径(必填)")
	secs := flag.Int("secs", 180, "抓包时长(秒),到点正常停止")
	port := flag.Int("port", 8195, "目标端口")
	flag.Parse()
	if *out == "" {
		flag.Usage()
		os.Exit(2)
	}

	devs, err := pcap.FindAllDevs()
	if err != nil {
		log.Fatalf("枚举网卡失败: %v", err)
	}
	lower := strings.ToLower(*dev)
	var chosen *pcap.Interface
	for i := range devs {
		d := &devs[i]
		if d.Name == *dev || strings.Contains(strings.ToLower(d.Description), lower) {
			chosen = d
			break
		}
	}
	if chosen == nil {
		fmt.Println("未匹配到网卡,可用设备:")
		for i := range devs {
			fmt.Printf("  %s  %s\n", devs[i].Name, devs[i].Description)
		}
		os.Exit(1)
	}
	fmt.Printf("抓包设备: %s (%s)\n输出: %s\n时长: %ds\n",
		chosen.Name, chosen.Description, *out, *secs)

	handle, err := pcap.OpenLive(chosen.Name, 65535, true, 500*time.Millisecond)
	if err != nil {
		log.Fatalf("打开网卡失败: %v", err)
	}
	defer handle.Close()
	filter := fmt.Sprintf("tcp and (dst port %d or src port %d)", *port, *port)
	if err := handle.SetBPFFilter(filter); err != nil {
		log.Fatalf("设置 BPF 过滤失败: %v", err)
	}

	f, err := os.Create(*out)
	if err != nil {
		log.Fatalf("创建文件失败: %v", err)
	}
	defer f.Close()
	w := pcapgo.NewWriter(f)
	if err := w.WriteFileHeader(65535, handle.LinkType()); err != nil {
		log.Fatalf("写文件头失败: %v", err)
	}

	src := gopacket.NewPacketSource(handle, handle.LinkType())
	src.NoCopy = true
	timeout := time.After(time.Duration(*secs) * time.Second)
	n := 0
loop:
	for {
		select {
		case pkt := <-src.Packets():
			if pkt == nil {
				break loop
			}
			ci := pkt.Metadata().CaptureInfo
			if err := w.WritePacket(ci, pkt.Data()); err != nil {
				log.Fatalf("写包失败: %v", err)
			}
			n++
		case <-timeout:
			break loop
		}
	}
	fmt.Printf("完成,共写入 %d 包\n", n)
}