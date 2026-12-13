//go:build manual && windows

package wifilink

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

// TestJoinProfile checks that Windows accepts the profile through the Wi-Fi
// API. The profile is removed afterwards.
func TestJoinProfile(t *testing.T) {
	h, ifs, err := wlanSession()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("wifi cards: %d", len(ifs))
	procCloseHandle.Call(uintptr(h), 0)
	deleteProfile("DIRECT-TT-Test")
}

// TestJoinPhone joins the real phone: CODE=12345678 go test -tags manual -run TestJoinPhone
func TestJoinPhone(t *testing.T) {
	code := os.Getenv("CODE")
	if code == "" {
		t.Skip("CODE not set")
	}
	ps, err := JoinAndFind(code, 40*time.Second, nil, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("phones: %+v", ps)
}

// TestLowLatency pings the phone with the low-latency mode on.
func TestLowLatency(t *testing.T) {
	if err := LowLatency(); err != nil {
		t.Fatal(err)
	}
	defer Normal()
	out, _ := exec.Command("ping", "-n", "30", "192.168.49.1").CombinedOutput()
	t.Logf("%s", out)
}
