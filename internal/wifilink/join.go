package wifilink

import (
	"errors"
	"time"

	"teltun/internal/wire"
)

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
func JoinAndFind(code string, wait time.Duration, logf func(string, ...any)) ([]Phone, error) {
	if !validCode(code) {
		return nil, ErrNoWifi
	}
	end := time.Now().Add(wait)
	var lastErr error
	for time.Now().Before(end) {
		if err := joinOS(wire.WifiSSID, code); err != nil {
			lastErr = err
		} else {
			// Getting an address takes a few seconds after joining.
			for i := 0; i < 6 && time.Now().Before(end); i++ {
				if ps, err := Discover(1500 * time.Millisecond); err == nil && len(ps) > 0 {
					return ps, nil
				}
				time.Sleep(500 * time.Millisecond)
			}
			lastErr = errors.New("joined, but no answer from the phone app")
		}
		if logf != nil {
			logf("wifi join: %v", lastErr)
		}
		time.Sleep(2 * time.Second)
	}
	if lastErr == nil {
		lastErr = ErrNoWifi
	}
	return nil, lastErr
}
