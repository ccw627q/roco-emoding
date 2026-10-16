package main

import (
	"fmt"

	"github.com/google/gopacket/pcap"
)

func main() {
	devs, err := pcap.FindAllDevs()
	if err != nil {
		fmt.Printf("Error: %v\n", err)
		return
	}
	fmt.Println("Available pcap devices:")
	for i, d := range devs {
		fmt.Printf("  [%d] %s\n      %s\n", i+1, d.Name, d.Description)
		for _, a := range d.Addresses {
			if a.IP.To4() != nil {
				fmt.Printf("      IPv4: %v\n", a.IP)
			}
		}
	}
}
