package mobile

import (
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"time"

	"teltun/internal/phonesrv"
	"teltun/internal/wire"
)

// Share mode: this phone serves a PC over Wi-Fi (the phone's local hotspot,
// its normal hotspot, or a Wi-Fi both are on). The PC finds it by
// broadcast and must send the code shown on the phone.

// ShareLog receives log lines from share mode.
type ShareLog interface {
	OnShareLog(line string)
}

var (
	shareMu  sync.Mutex
	shareSrv *phonesrv.Server
	shareTCP net.Listener
	shareUDP net.PacketConn
)

// StartShare listens on every interface (the code guards it).
func StartShare(code, name string, l ShareLog) error {
	shareMu.Lock()
	defer shareMu.Unlock()
	if shareSrv != nil {
		return nil
	}
	logf := func(format string, a ...any) {
		if l != nil {
			l.OnShareLog(time.Now().Format("15:04:05") + "  " + fmt.Sprintf(format, a...))
		}
	}
	phonesrv.SetupResolver("1.1.1.1:53")
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", wire.WifiPort))
	if err != nil {
		return err
	}
	pc, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", wire.DiscoveryPort))
	if err != nil {
		ln.Close()
		return err
	}
	srv := &phonesrv.Server{Code: code, Log: logf}
	go srv.Serve(ln)
	go phonesrv.Answer(pc, wire.WifiPort, name)
	shareSrv, shareTCP, shareUDP = srv, ln, pc
	logf("sharing on port %d", wire.WifiPort)
	return nil
}

// StopShare closes the listeners; open links end when the PC drops them.
func StopShare() {
	shareMu.Lock()
	defer shareMu.Unlock()
	if shareSrv == nil {
		return
	}
	shareTCP.Close()
	shareUDP.Close()
	shareSrv, shareTCP, shareUDP = nil, nil, nil
}

// ShareStats returns {"on":bool,"links":n,"streams":n,"down":bytes,"up":bytes}.
func ShareStats() string {
	shareMu.Lock()
	s := shareSrv
	shareMu.Unlock()
	st := map[string]any{"on": s != nil}
	if s != nil {
		st["links"] = s.Links.Load()
		st["streams"] = s.Streams.Load()
		st["down"] = s.Down.Load()
		st["up"] = s.Up.Load()
	}
	b, _ := json.Marshal(st)
	return string(b)
}

// LocalIPs lists this device's IPv4 addresses on Wi-Fi-like interfaces,
// for the screen ("connect to 192.168.x.x").
func LocalIPs() string {
	var out []string
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && ipn.IP.IsPrivate() {
				out = append(out, ifc.Name+"="+ipn.IP.String())
			}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}
