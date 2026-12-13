//go:build manual

// Manual test of the link watchdog against an emulator (no TUN, so it can
// run next to a live TelTun): freeze the phone helper, then kill it, and
// check that the watchdog heals the link both times.
//
//	emulator -avd <name> -port 5554   (then)
//	go test -tags "manual with_gvisor" -run TestHeal -v ./internal/engine
package engine

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHeal(t *testing.T) {
	probeEvery, probeRetry, probeTimeout, healGap = 2*time.Second, time.Second, 4*time.Second, 0

	e := New()
	var mu sync.Mutex
	var log []string
	e.OnLog = func(l string) { mu.Lock(); log = append(log, l); mu.Unlock(); t.Log(l) }
	waitLog := func(want string, d time.Duration) bool {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			mu.Lock()
			for _, l := range log {
				if strings.Contains(l, want) {
					log = nil
					mu.Unlock()
					return true
				}
			}
			mu.Unlock()
		}
		return false
	}
	if err := e.prepare(); err != nil {
		t.Fatal(err)
	}
	e.serial = "emulator-5554"
	e.adb(10*time.Second, "shell", "pkill -9 -f "+phonePath)
	if out, err := e.adb(60*time.Second, "push", e.runDir+"/phone/teltun-amd64", phonePath); err != nil {
		t.Fatal(out, err)
	}
	e.adb(10*time.Second, "shell", "chmod 755 "+phonePath)
	if err := e.startPhone(); err != nil {
		t.Fatal(err)
	}
	out, err := e.adb(10*time.Second, "forward", "tcp:0", "tcp:1081")
	if err != nil {
		t.Fatal(out, err)
	}
	e.fwd, _ = strconv.Atoi(strings.TrimSpace(out))
	if err := e.openLink(e.fwd); err != nil {
		t.Fatal(err)
	}
	e.status.State = Connected
	e.stop = make(chan struct{})
	defer e.teardown()
	if err := e.link.probe(5 * time.Second); err != nil {
		t.Fatal("first probe:", err)
	}
	go e.watch(e.link, e.stop)

	// 1) helper frozen: link stays up, nothing gets through (the bug).
	e.adb(10*time.Second, "shell", "pkill -STOP -f "+phonePath)
	if !waitLog("link healed", 45*time.Second) {
		t.Fatal("frozen helper was not healed")
	}
	if err := e.link.probe(5 * time.Second); err != nil {
		t.Fatal("probe after heal 1:", err)
	}

	// 2) helper killed: the link closes.
	e.adb(10*time.Second, "shell", "pkill -9 -f "+phonePath)
	if !waitLog("link healed", 45*time.Second) {
		t.Fatal("killed helper was not healed")
	}
	if err := e.link.probe(5 * time.Second); err != nil {
		t.Fatal("probe after heal 2:", err)
	}
	fmt.Println("heal test OK")
}
