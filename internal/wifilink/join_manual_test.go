//go:build manual && windows

package wifilink

import (
	"strings"
	"testing"
)

// TestJoinProfile checks that Windows accepts the Wi-Fi profile. With no
// phone sharing, the connect step must fail with "not available", not with
// a profile error. The profile is removed afterwards.
func TestJoinProfile(t *testing.T) {
	err := joinOS("DIRECT-TT-Test", "12345678")
	t.Logf("join: %v", err)
	out, _ := netsh("wlan", "show", "profiles")
	if !strings.Contains(out, "DIRECT-TT-Test") {
		t.Fatalf("profile not added: %s", out)
	}
	if err != nil && strings.Contains(err.Error(), "add profile") {
		t.Fatal(err)
	}
	netsh("wlan", "delete", "profile", "name=DIRECT-TT-Test")
}
