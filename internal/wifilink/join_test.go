package wifilink

import (
	"net"
	"testing"
)

func TestHasPhoneAddr(t *testing.T) {
	ip := func(s string) net.Addr {
		i, n, _ := net.ParseCIDR(s)
		n.IP = i
		return n
	}
	if !hasPhoneAddr([]net.Addr{ip("127.0.0.1/8"), ip("192.168.49.229/24")}) {
		t.Error("an address in the phone's Wi-Fi was not seen")
	}
	if hasPhoneAddr([]net.Addr{ip("192.168.1.5/24"), ip("172.19.0.1/30"), ip("fe80::1/64")}) {
		t.Error("other networks must not count as the phone's Wi-Fi")
	}
}
