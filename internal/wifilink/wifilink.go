// Package wifilink is the PC side of TelTun over Wi-Fi: find the TelTun
// app on a phone in the same Wi-Fi (usually the phone's own hotspot) and
// open the link to it with the code the phone shows.
package wifilink

import (
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"teltun/internal/wire"
)

// Phone is a TelTun app that answered discovery.
type Phone struct {
	Addr    string `json:"addr"` // ip:port of the link
	Name    string `json:"name"`
	Version string `json:"version"`
}

// ErrWrongCode means the phone refused the code.
var ErrWrongCode = errors.New("wrong code")

// Discover asks every local IPv4 network (by broadcast) for TelTun phones
// and collects the answers that arrive within wait.
func Discover(wait time.Duration) ([]Phone, error) {
	pc, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil, err
	}
	defer pc.Close()

	targets := map[string]bool{"255.255.255.255": true}
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil {
				continue
			}
			ip, mask := ipn.IP.To4(), ipn.Mask
			if len(mask) == 16 {
				mask = mask[12:]
			}
			b := make(net.IP, 4)
			for i := range b {
				b[i] = ip[i] | ^mask[i]
			}
			targets[b.String()] = true
		}
	}
	for t := range targets {
		pc.WriteTo([]byte(wire.DiscoverAsk), &net.UDPAddr{IP: net.ParseIP(t), Port: wire.DiscoveryPort})
	}

	found := map[string]Phone{}
	buf := make([]byte, 256)
	pc.SetReadDeadline(time.Now().Add(wait))
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			break
		}
		f := strings.Fields(string(buf[:n]))
		if len(f) < 3 || f[0] != wire.DiscoverReply {
			continue
		}
		port, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		ip := from.(*net.UDPAddr).IP.String()
		p := Phone{Addr: net.JoinHostPort(ip, strconv.Itoa(port)), Version: f[2]}
		if len(f) > 3 {
			p.Name = strings.Join(f[3:], " ")
		}
		found[p.Addr] = p
	}
	list := make([]Phone, 0, len(found))
	for _, p := range found {
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Addr < list[j].Addr })
	return list, nil
}

// Dial opens a TCP connection to a phone and passes the code check. The
// returned connection is ready for yamux.
func Dial(addr, code string, timeout time.Duration) (net.Conn, error) {
	c, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, err
	}
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
	}
	c.SetDeadline(time.Now().Add(timeout))
	if _, err := fmt.Fprintf(c, "%s%s\n", wire.AuthPrefix, code); err != nil {
		c.Close()
		return nil, err
	}
	// Read the answer byte by byte: nothing after the newline belongs to us.
	var line []byte
	b := make([]byte, 1)
	for len(line) < 16 {
		if _, err := c.Read(b); err != nil {
			c.Close()
			return nil, err
		}
		if b[0] == '\n' {
			break
		}
		line = append(line, b[0])
	}
	c.SetDeadline(time.Time{})
	switch string(line) {
	case wire.AuthOK:
		return c, nil
	case wire.AuthBad:
		c.Close()
		return nil, ErrWrongCode
	default:
		c.Close()
		return nil, fmt.Errorf("unexpected answer %q", line)
	}
}

// PhoneIP returns the IP part of a phone address.
func PhoneIP(addr string) string {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return h
}
