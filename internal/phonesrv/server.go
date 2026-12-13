// Package phonesrv is the phone side of TelTun: it accepts the PC's single
// multiplexed link and serves every stream in it as a SOCKS5 session (UDP as
// sing's UDP-over-TCP). Every outgoing connection is opened by the phone, so
// to the network the traffic looks like ordinary phone traffic.
//
// Two programs use it: the helper that runs over adb (USB, loopback only)
// and the TelTun Android app on the phone (Wi-Fi, guarded by a code).
package phonesrv

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/uot"

	"teltun/internal/wire"
)

type Server struct {
	// Code, when set, must open every link (Wi-Fi mode); see wire.AuthLine.
	Code string
	// Log receives one line per event; nil means quiet.
	Log func(format string, a ...any)

	Down, Up atomic.Uint64 // bytes from / to the internet
	Links    atomic.Int64  // PCs connected right now
	Streams  atomic.Int64  // connections open right now

	dialErrs errCount
	once     sync.Once
	badCodes atomic.Int32 // wrong codes so far; at maxBadCodes the server locks
}

// maxBadCodes wrong codes lock the server until it is started again.
const maxBadCodes = 10

func (s *Server) logf(format string, a ...any) {
	if s.Log != nil {
		s.Log(format, a...)
	}
}

// SetupResolver makes Go resolve hostnames through dns ("1.1.1.1:53"):
// Android has no /etc/resolv.conf.
func SetupResolver(dns string) {
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, dns)
		},
	}
}

// Serve accepts links on ln until it is closed.
func (s *Server) Serve(ln net.Listener) error {
	s.once.Do(func() { go s.dialErrs.report(30*time.Second, s.logf) })
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go s.serveLink(c)
	}
}

func (s *Server) serveLink(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
	}
	if s.Code != "" && !s.auth(c) {
		c.Close()
		return
	}
	sess, err := yamux.Server(c, wire.Config())
	if err != nil {
		s.logf("link: %v", err)
		c.Close()
		return
	}
	s.Links.Add(1)
	s.logf("pc connected")
	defer func() {
		s.Links.Add(-1)
		s.logf("pc disconnected")
	}()
	for {
		st, err := sess.Accept()
		if err != nil {
			return
		}
		go s.handle(st)
	}
}

// auth checks the first line of a Wi-Fi link: "TELTUN <code>".
func (s *Server) auth(c net.Conn) bool {
	if s.badCodes.Load() >= maxBadCodes {
		return false // locked: someone is guessing
	}
	c.SetDeadline(time.Now().Add(10 * time.Second))
	defer c.SetDeadline(time.Time{})
	line, err := bufio.NewReaderSize(c, 64).ReadString('\n')
	if err != nil {
		return false
	}
	code, ok := strings.CutPrefix(strings.TrimSpace(line), wire.AuthPrefix)
	if ok && subtle.ConstantTimeCompare([]byte(code), []byte(s.Code)) == 1 {
		c.Write([]byte(wire.AuthOK + "\n"))
		return true
	}
	if s.badCodes.Add(1) == maxBadCodes {
		s.logf("too many wrong codes: locked until sharing starts again")
	}
	s.logf("wrong code from %v", c.RemoteAddr())
	time.Sleep(time.Second) // slow down guessing
	c.Write([]byte(wire.AuthBad + "\n"))
	return false
}

func (s *Server) handle(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	host, port, err := handshake(c)
	if err != nil {
		return
	}
	s.Streams.Add(1)
	defer s.Streams.Add(-1)

	if host == uot.MagicAddress {
		reply(c, 0)
		c.SetDeadline(time.Time{})
		s.serveUDP(c)
		return
	}

	target := net.JoinHostPort(host, strconv.Itoa(port))
	out, err := net.DialTimeout("tcp", target, 10*time.Second)
	if err != nil {
		s.dialErrs.add(err)
		reply(c, 5) // connection refused
		return
	}
	defer out.Close()
	reply(c, 0)
	c.SetDeadline(time.Time{})
	s.pipe(c, out)
}

// handshake reads a SOCKS5 greeting and CONNECT request (no auth).
func handshake(c net.Conn) (string, int, error) {
	var h [2]byte
	if _, err := io.ReadFull(c, h[:]); err != nil || h[0] != 5 {
		return "", 0, errors.New("bad greeting")
	}
	if _, err := io.CopyN(io.Discard, c, int64(h[1])); err != nil {
		return "", 0, err
	}
	if _, err := c.Write([]byte{5, 0}); err != nil {
		return "", 0, err
	}

	var r [4]byte
	if _, err := io.ReadFull(c, r[:]); err != nil {
		return "", 0, err
	}
	if r[1] != 1 { // only CONNECT
		reply(c, 7)
		return "", 0, errors.New("unsupported command")
	}
	var host string
	switch r[3] {
	case 1:
		var a [4]byte
		if _, err := io.ReadFull(c, a[:]); err != nil {
			return "", 0, err
		}
		host = net.IP(a[:]).String()
	case 4:
		var a [16]byte
		if _, err := io.ReadFull(c, a[:]); err != nil {
			return "", 0, err
		}
		host = net.IP(a[:]).String()
	case 3:
		var n [1]byte
		if _, err := io.ReadFull(c, n[:]); err != nil {
			return "", 0, err
		}
		b := make([]byte, n[0])
		if _, err := io.ReadFull(c, b); err != nil {
			return "", 0, err
		}
		host = string(b)
	default:
		reply(c, 8)
		return "", 0, errors.New("bad address type")
	}
	var p [2]byte
	if _, err := io.ReadFull(c, p[:]); err != nil {
		return "", 0, err
	}
	return host, int(binary.BigEndian.Uint16(p[:])), nil
}

func reply(c net.Conn, code byte) {
	c.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
}

// halfIdle closes a connection once one direction has ended and the other
// has been silent this long. Without it, a server that closed while the PC
// app keeps its side open would hold a phone socket (and a slot in the
// operator's NAT) for hours.
const halfIdle = 60 * time.Second

// pipe copies between the PC stream c and the internet connection out.
func (s *Server) pipe(c, out net.Conn) {
	var wg sync.WaitGroup
	var half atomic.Bool
	wg.Add(2)
	cp := func(dst, src net.Conn, n *atomic.Uint64) {
		defer wg.Done()
		b := make([]byte, 64*1024)
		for {
			if half.Load() {
				src.SetReadDeadline(time.Now().Add(halfIdle))
			}
			k, err := src.Read(b)
			if k > 0 {
				if _, werr := dst.Write(b[:k]); werr != nil {
					break
				}
				n.Add(uint64(k))
			}
			if err != nil {
				break
			}
		}
		if !half.Swap(true) { // first side done: start the idle clock on the other
			c.SetReadDeadline(time.Now().Add(halfIdle))
			out.SetReadDeadline(time.Now().Add(halfIdle))
		}
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			cw.CloseWrite()
		} else {
			dst.Close()
		}
	}
	go cp(out, c, &s.Up)
	go cp(c, out, &s.Down)
	wg.Wait()
}

// serveUDP handles sing-box "UDP over TCP" v2: UDP packets framed inside
// the stream. The phone sends them out from a real UDP socket.
func (s *Server) serveUDP(c net.Conn) {
	req, err := uot.ReadRequest(c)
	if err != nil {
		return
	}
	uc := uot.NewConn(c, *req)
	pc, err := net.ListenUDP("udp", nil)
	if err != nil {
		return
	}
	defer pc.Close()

	const idle = 2 * time.Minute
	done := make(chan struct{})
	go func() {
		defer close(done)
		b := make([]byte, 65535)
		for {
			pc.SetReadDeadline(time.Now().Add(idle))
			n, from, err := pc.ReadFromUDP(b)
			if err != nil {
				c.Close()
				return
			}
			s.Down.Add(uint64(n))
			if _, err := uc.WriteTo(b[:n], from); err != nil {
				return
			}
		}
	}()

	resolved := map[string]*net.UDPAddr{}
	for {
		b := buf.NewPacket()
		dst, err := uc.ReadPacket(b)
		if err != nil {
			b.Release()
			break
		}
		if addr := udpAddr(dst, resolved); addr != nil {
			s.Up.Add(uint64(b.Len()))
			pc.WriteToUDP(b.Bytes(), addr)
		}
		b.Release()
	}
	pc.Close()
	<-done
}

func udpAddr(d M.Socksaddr, cache map[string]*net.UDPAddr) *net.UDPAddr {
	if d.IsIP() {
		return d.UDPAddr()
	}
	key := d.String()
	if a, ok := cache[key]; ok {
		return a
	}
	a, err := net.ResolveUDPAddr("udp", key)
	if err != nil {
		return nil
	}
	cache[key] = a
	return a
}

// errCount counts failed outgoing connections and logs a summary, so the
// log shows why the phone could not reach a site (timeout, no route...).
type errCount struct {
	mu   sync.Mutex
	n    int
	last string
}

func (c *errCount) add(err error) {
	c.mu.Lock()
	c.n++
	c.last = err.Error()
	c.mu.Unlock()
}

func (c *errCount) report(every time.Duration, logf func(string, ...any)) {
	for range time.Tick(every) {
		c.mu.Lock()
		n, last := c.n, c.last
		c.n = 0
		c.mu.Unlock()
		if n > 0 {
			logf("dial errors in %v: %d (last: %s)", every, n, last)
		}
	}
}

// Answer replies to Wi-Fi discovery probes on pc until it is closed: a PC
// that sends wire.DiscoverAsk gets "TELTUN <port> <version> <name>".
func Answer(pc net.PacketConn, tcpPort int, name string) error {
	b := make([]byte, 64)
	for {
		n, from, err := pc.ReadFrom(b)
		if err != nil {
			return err
		}
		if string(b[:n]) == wire.DiscoverAsk {
			msg := fmt.Sprintf("%s %d %s %s", wire.DiscoverReply, tcpPort, wire.Version, name)
			pc.WriteTo([]byte(msg), from)
		}
	}
}
