// Package wire holds what the PC and the phone must agree on.
//
// The PC talks to the phone over ONE TCP connection that adb forwards
// through USB. Many adb streams at once stall, so every connection the PC
// makes is a yamux stream inside that single link. Each stream carries a
// plain SOCKS5 session; the phone side dials the real target.
package wire

import (
	"io"
	"strings"
	"time"

	"github.com/hashicorp/yamux"
)

// Version is bumped when the PC <-> phone protocol changes.
const Version = "2"

// PhonePort is the loopback port the phone server listens on.
const PhonePort = 1081

// Config returns the yamux settings used on both ends.
func Config() *yamux.Config {
	c := yamux.DefaultConfig()
	c.AcceptBacklog = 1024
	c.MaxStreamWindowSize = 16 << 20 // big window keeps the single USB link full
	c.KeepAliveInterval = 10 * time.Second
	c.ConnectionWriteTimeout = 30 * time.Second
	c.StreamOpenTimeout = 15 * time.Second
	c.StreamCloseTimeout = 2 * time.Minute
	c.LogOutput = io.Discard
	return c
}

// ReadyLine reports whether a phone helper log line is its "ready" line
// ("15:04:05 ready 127.0.0.1:1081 (v2)"). A plain substring check would
// also match "address already in use".
func ReadyLine(line string) bool {
	f := strings.Fields(line)
	return len(f) >= 2 && f[1] == "ready"
}

// Wi-Fi mode: the TelTun app on the phone listens on its Wi-Fi side.
const (
	WifiPort      = 47101 // TCP: the link
	DiscoveryPort = 47102 // UDP: "where is the phone?"

	DiscoverAsk   = "TELTUN?"
	DiscoverReply = "TELTUN"

	// A Wi-Fi link starts with "TELTUN <code>\n"; the phone answers
	// "OK\n" (then yamux starts) or "NO\n" (wrong code, link closed).
	AuthPrefix = "TELTUN "
	AuthOK     = "OK"
	AuthBad    = "NO"
)

// The phone app opens a Wi-Fi Direct group with this name, and the code
// (8 digits) is both its Wi-Fi password and the TelTun code. The PC needs
// only the code: it joins this Wi-Fi by itself.
const (
	WifiSSID = "DIRECT-TT-TelTun"
	CodeLen  = 8
)
