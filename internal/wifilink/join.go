package wifilink

import (
	"errors"
	"net"
	"time"

	"teltun/internal/wire"
)

// phoneNet is the network of every Android Wi-Fi Direct group: the phone is
// always 192.168.49.1 in it.
var phoneNet = net.IPNet{IP: net.IPv4(192, 168, 49, 0).To4(), Mask: net.CIDRMask(24, 32)}

// OnPhoneWifi reports whether this PC has an address in the phone's Wi-Fi.
func OnPhoneWifi() bool {
	addrs, _ := net.InterfaceAddrs()
	return hasPhoneAddr(addrs)
}

func hasPhoneAddr(addrs []net.Addr) bool {
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && phoneNet.Contains(n.IP) {
			return true
		}
	}
	return false
}

// Rejoin asks the PC to join the phone's Wi-Fi again, unless it is on it.
func Rejoin(code string) error {
	if !validCode(code) {
		return ErrNoWifi
	}
	if OnPhoneWifi() {
		return nil
	}
	return joinOS(wire.WifiSSID, code)
}

// ErrNoWifi means the PC could not join the phone's Wi-Fi.
var ErrNoWifi = errors.New("phone Wi-Fi not joined")

// validCode reports whether code can be a Wi-Fi password: the phone app
// uses it as one, so it must be 8 digits.
func validCode(code string) bool {
	if len(code) != wire.CodeLen {
		return false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// JoinAndFind joins the phone's Wi-Fi (named wire.WifiSSID, password =
// code) and waits up to wait for the phone app to answer discovery.
// It retries the join while waiting: right after the phone opens its
// Wi-Fi, the PC may not have seen it in a scan yet.
// A close of abort stops it at once.
func JoinAndFind(code string, wait time.Duration, abort <-chan struct{}, logf func(string, ...any)) ([]Phone, error) {
	if !validCode(code) {
		return nil, ErrNoWifi
	}
	end := time.Now().Add(wait)
	var lastErr error
	for time.Now().Before(end) {
		select {
		case <-abort:
			return nil, errAborted
		default:
		}
		if err := Rejoin(code); err != nil {
			lastErr = err
		} else {
			// Getting an address takes a few seconds after joining.
			for i := 0; i < 6 && time.Now().Before(end); i++ {
				if ps, err := Discover(1500 * time.Millisecond); err == nil && len(ps) > 0 {
					return ps, nil
				}
				if !sleep(500*time.Millisecond, abort) {
					return nil, errAborted
				}
			}
			if OnPhoneWifi() {
				lastErr = errors.New("joined, but no answer from the phone app")
			} else {
				lastErr = errors.New("the phone's Wi-Fi is not in reach, or the code is wrong")
			}
		}
		if logf != nil {
			logf("wifi join: %v", lastErr)
		}
		if !sleep(2*time.Second, abort) {
			return nil, errAborted
		}
	}
	if lastErr == nil {
		lastErr = ErrNoWifi
	}
	return nil, lastErr
}

var errAborted = errors.New("cancelled")

// sleep waits d; it returns false when abort closes first.
func sleep(d time.Duration, abort <-chan struct{}) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-abort:
		return false
	}
}
