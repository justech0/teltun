package engine

import (
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hashicorp/yamux"
)

// link is the PC end of the tunnel. It accepts local SOCKS connections
// (from sing-box) and sends each one as a stream over the single USB link.
// The yamux session can be swapped for a fresh one (see Engine.heal) while
// sing-box and the local port stay up.
type link struct {
	mu      sync.Mutex
	sess    *yamux.Session
	ln      net.Listener
	down    atomic.Uint64 // phone -> PC bytes
	up      atomic.Uint64 // PC -> phone bytes
	streams atomic.Int64
	wg      sync.WaitGroup
}

func (l *link) session() *yamux.Session {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sess
}

// swap puts a new session in place and returns the old one.
func (l *link) swap(s *yamux.Session) *yamux.Session {
	l.mu.Lock()
	defer l.mu.Unlock()
	old := l.sess
	l.sess = s
	return old
}

func (l *link) serve() {
	defer l.wg.Done()
	for {
		c, err := l.ln.Accept()
		if err != nil {
			return
		}
		go l.handle(c)
	}
}

func (l *link) handle(c net.Conn) {
	defer c.Close()
	s, err := l.session().Open()
	if err != nil {
		return
	}
	defer s.Close()
	l.streams.Add(1)
	defer l.streams.Add(-1)

	done := make(chan struct{}, 2)
	go func() {
		io.Copy(&counter{w: s, n: &l.up}, c)
		s.Close()
		done <- struct{}{}
	}()
	go func() {
		io.Copy(&counter{w: c, n: &l.down}, s)
		if tc, ok := c.(*net.TCPConn); ok {
			tc.CloseWrite()
		}
		done <- struct{}{}
	}()
	<-done
	<-done
}

// probeTargets are tried in turn: one blocked address is not an outage.
var probeTargets = [][4]byte{{1, 1, 1, 1}, {8, 8, 8, 8}}

// probe asks the phone to open TCP connections to well-known addresses.
// It fails when the link is up but the phone cannot reach the internet.
func (l *link) probe(timeout time.Duration) error {
	var err error
	for _, ip := range probeTargets {
		if err = l.probeOne(ip, timeout/time.Duration(len(probeTargets))); err == nil {
			return nil
		}
	}
	return err
}

func (l *link) probeOne(ip [4]byte, timeout time.Duration) error {
	s, err := l.session().Open()
	if err != nil {
		return err
	}
	defer s.Close()
	s.SetDeadline(time.Now().Add(timeout))
	// SOCKS5 greeting + CONNECT ip:443, sent together.
	req := []byte{5, 1, 0, 5, 1, 0, 1, ip[0], ip[1], ip[2], ip[3], 0x01, 0xbb}
	if _, err := s.Write(req); err != nil {
		return err
	}
	resp := make([]byte, 2+10)
	if _, err := io.ReadFull(s, resp); err != nil {
		return err
	}
	if resp[3] != 0 {
		return fmt.Errorf("phone could not reach %d.%d.%d.%d:443", ip[0], ip[1], ip[2], ip[3])
	}
	return nil
}

func (l *link) close() {
	l.ln.Close()
	l.session().Close()
	l.wg.Wait()
}

type counter struct {
	w io.Writer
	n *atomic.Uint64
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n.Add(uint64(n))
	return n, err
}
