//go:build !windows

package wifilink

// LowLatency and Normal only do something on Windows.
func LowLatency() error { return nil }
func Normal()           {}
