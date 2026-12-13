// teltun-phone runs on the Android device, started over `adb shell`.
//
// It listens on loopback only. The PC reaches it through `adb forward`,
// opens one multiplexed link, and sends SOCKS5 sessions inside it (see
// internal/phonesrv). Every outgoing connection is made by the phone, so to
// the network the traffic looks like ordinary phone traffic.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"

	"teltun/internal/phonesrv"
	"teltun/internal/wire"
)

func main() {
	listen := flag.String("listen", fmt.Sprintf("127.0.0.1:%d", wire.PhonePort), "listen address")
	dns := flag.String("dns", "1.1.1.1:53", "DNS server the phone uses for hostnames")
	code := flag.String("code", "", "require this code first (for non-loopback listeners)")
	discover := flag.Bool("discover", false, "answer Wi-Fi discovery on UDP 47102 (testing the Wi-Fi mode)")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(wire.Version)
		return
	}
	log.SetFlags(log.Ltime)
	log.SetOutput(os.Stdout)
	phonesrv.SetupResolver(*dns)

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	s := &phonesrv.Server{Code: *code, Log: log.Printf}
	if *discover {
		pc, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", wire.DiscoveryPort))
		if err != nil {
			log.Fatalf("discovery: %v", err)
		}
		host, _ := os.Hostname()
		go phonesrv.Answer(pc, ln.Addr().(*net.TCPAddr).Port, host)
	}
	log.Printf("ready %s (v%s)", *listen, wire.Version)
	log.Fatalf("accept: %v", s.Serve(ln))
}
