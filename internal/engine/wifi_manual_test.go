//go:build manual && linux

// End-to-end test of Wi-Fi mode on Linux (Docker): another container plays
// the phone ("teltun-phone -listen 0.0.0.0:47101 -code 482913 -discover").
// This container finds it by broadcast, connects with the code, creates the
// real TelTun card (we are root) and checks HTTPS and DNS go through it.
package engine

import (
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestWifiEndToEnd(t *testing.T) {
	e := New()
	e.OnLog = func(l string) { t.Log(l) }

	if err := e.ConnectWifi("", "000000", true); err == nil || !strings.Contains(err.Error(), "errWrongCode") {
		t.Fatalf("wrong code: got %v", err)
	}
	if err := e.ConnectWifi("", "482913", true); err != nil {
		t.Fatal(err)
	}
	defer e.Disconnect()
	st := e.Status()
	t.Logf("status: %+v", st)
	if st.State != Connected || st.Mode != "wifi" || st.Addr == "" {
		t.Fatalf("status %+v", st)
	}

	r, err := (&http.Client{Timeout: 15 * time.Second}).Get("https://1.1.1.1/cdn-cgi/trace")
	if err != nil {
		t.Fatal("https through the card:", err)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatalf("http %d", r.StatusCode)
	}
	ips, err := net.LookupHost("example.com")
	if err != nil || len(ips) == 0 {
		t.Fatal("dns through the card:", err)
	}
	if e.link.down.Load() == 0 {
		t.Fatal("no bytes counted on the link: traffic did not use the tunnel")
	}
	t.Logf("ok: https 200, example.com=%v, down=%d bytes", ips, e.link.down.Load())
}
