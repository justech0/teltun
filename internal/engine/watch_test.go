package engine

import (
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"teltun/internal/phonesrv"
)

// fakePhone serves links on addr like the phone app; stop drops it all.
func fakePhone(t *testing.T, addr, code string) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	tl := &trackLn{Listener: ln}
	go (&phonesrv.Server{Code: code}).Serve(tl)
	return ln.Addr().String(), tl.drop
}

type trackLn struct {
	net.Listener
	mu sync.Mutex
	cs []net.Conn
}

func (l *trackLn) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.mu.Lock()
		l.cs = append(l.cs, c)
		l.mu.Unlock()
	}
	return c, err
}

func (l *trackLn) drop() {
	l.Close()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.cs {
		c.Close()
	}
}

// wifiEngine is an engine with a live link to addr and no network card.
func wifiEngine(t *testing.T, addr, code string) (*Engine, *link, *[]string, *sync.Mutex) {
	t.Helper()
	sess, err := dialWifi(addr, code)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &link{sess: sess, ln: ln}
	l.wg.Add(1)
	go l.serve()
	var mu sync.Mutex
	var log []string
	e := &Engine{status: Status{State: Connected}, mode: "wifi", wifiAddr: addr, wifiCode: code, link: l, stop: make(chan struct{})}
	e.OnLog = func(s string) { mu.Lock(); log = append(log, s); mu.Unlock() }
	return e, l, &log, &mu
}

// The code is not 8 digits, so the heal never touches this PC's Wi-Fi.
const testCode = "test"

// The phone goes away for a moment: the link must come back by itself.
func TestWifiHealsAfterDrop(t *testing.T) {
	addr, drop := fakePhone(t, "127.0.0.1:0", testCode)
	e, l, _, _ := wifiEngine(t, addr, testCode)
	defer e.Disconnect()
	old := l.session()
	done := make(chan error, 1)
	drop()
	go func() { done <- e.healWifi(l, e.stop) }()
	time.Sleep(1500 * time.Millisecond)
	_, drop2 := fakePhone(t, addr, testCode)
	defer drop2()
	select {
	case <-done: // its last step probes the internet: not judged here
	case <-time.After(20 * time.Second):
		t.Fatal("heal did not finish")
	}
	if s := l.session(); s == old || s.IsClosed() {
		t.Fatal("no new session after the phone came back")
	}
}

// After a disconnect the old watcher must end quietly: no "lost", and a
// tunnel opened meanwhile must stay up.
func TestOldWatcherLeavesNewTunnel(t *testing.T) {
	addr, drop := fakePhone(t, "127.0.0.1:0", testCode)
	defer drop()
	e, l, log, mu := wifiEngine(t, addr, testCode)
	lost := make(chan struct{}, 1)
	e.OnLost = func() { lost <- struct{}{} }
	ended := make(chan struct{})
	go func() { e.watch(l, e.stop); close(ended) }()
	time.Sleep(1200 * time.Millisecond)
	e.Disconnect()

	// A new tunnel right away.
	e2, _, _, _ := wifiEngine(t, addr, testCode)
	e.mu.Lock()
	e.link, e.stop, e.status = e2.link, make(chan struct{}), Status{State: Connected}
	e.mu.Unlock()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("old watcher still runs")
	}
	select {
	case <-lost:
		t.Fatal("a disconnect was reported as a lost link")
	case <-time.After(500 * time.Millisecond):
	}
	if e.Status().State != Connected {
		t.Fatal("the old watcher closed the new tunnel")
	}
	mu.Lock()
	for _, s := range *log {
		if strings.Contains(s, "link closed") || strings.Contains(s, "link lost") {
			t.Fatalf("old watcher logged %q", s)
		}
	}
	mu.Unlock()
	e.Disconnect()
}

// disconnect(only) must not touch another tunnel.
func TestDisconnectOnlyOwnTunnel(t *testing.T) {
	e := &Engine{status: Status{State: Connected}, stop: make(chan struct{})}
	if e.disconnect(make(chan struct{})) || e.Status().State != Connected {
		t.Fatal("closed a tunnel that is not its own")
	}
	if !e.disconnect(e.stop) || e.Status().State != Idle {
		t.Fatal("did not close its own tunnel")
	}
}
