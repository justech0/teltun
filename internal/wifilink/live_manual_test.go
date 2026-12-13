//go:build manual

// Live test against a real TelTun phone app sharing over Wi-Fi:
//
//	ADDR=192.168.x.y:47101 CODE=123456 go test -tags manual -run TestLive -v ./internal/wifilink
package wifilink

import (
	"io"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
	"golang.org/x/net/proxy"

	"teltun/internal/wire"
)

type sessDialer struct{ s *yamux.Session }

func (d sessDialer) Dial(_, _ string) (net.Conn, error) { return d.s.Open() }

func TestLive(t *testing.T) {
	addr, code := os.Getenv("ADDR"), os.Getenv("CODE")
	if _, err := Dial(addr, "000000", 5*time.Second); err != ErrWrongCode {
		t.Fatalf("wrong code: got %v", err)
	}
	c, err := Dial(addr, code, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := yamux.Client(c, wire.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	d, _ := proxy.SOCKS5("tcp", "phone", nil, sessDialer{sess})
	hc := &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{DialContext: d.(proxy.ContextDialer).DialContext}}
	r, err := hc.Get("https://api.ipify.org")
	if err != nil {
		t.Fatal(err)
	}
	ip, _ := io.ReadAll(r.Body)
	r.Body.Close()
	t.Logf("public ip via phone app: %s", ip)

	t0 := time.Now()
	r, err = hc.Get("https://speed.cloudflare.com/__down?bytes=20000000")
	if err != nil {
		t.Fatal(err)
	}
	n, _ := io.Copy(io.Discard, r.Body)
	r.Body.Close()
	sec := time.Since(t0).Seconds()
	t.Logf("download %.1f MB in %.1fs = %.0f Mbps", float64(n)/1e6, sec, float64(n)*8/1e6/sec)
}
