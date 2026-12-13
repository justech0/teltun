package wifilink

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procSetInterface = wlanapi.NewProc("WlanSetInterface")

// wlan_intf_opcode values.
const (
	opBackgroundScan = 2
	opMediaStreaming = 3
)

var (
	lowMu sync.Mutex
	lowH  windows.Handle
)

// LowLatency turns off the Wi-Fi card's background scans and turns on its
// streaming mode, so it stays on the phone's channel instead of hopping
// away every few seconds (that is what makes ping jump to 100-300 ms).
// Windows keeps these only while our handle is open: Normal closes it and
// the card goes back to its usual behaviour.
func LowLatency() error {
	lowMu.Lock()
	defer lowMu.Unlock()
	if lowH != 0 {
		return nil
	}
	h, ifs, err := wlanSession()
	if err != nil {
		return err
	}
	off, on := uint32(0), uint32(1)
	for i := range ifs {
		g := uintptr(unsafe.Pointer(&ifs[i]))
		procSetInterface.Call(uintptr(h), g, opBackgroundScan, 4, uintptr(unsafe.Pointer(&off)), 0)
		procSetInterface.Call(uintptr(h), g, opMediaStreaming, 4, uintptr(unsafe.Pointer(&on)), 0)
	}
	lowH = h
	return nil
}

// Normal undoes LowLatency.
func Normal() {
	lowMu.Lock()
	defer lowMu.Unlock()
	if lowH != 0 {
		procCloseHandle.Call(uintptr(lowH), 0)
		lowH = 0
	}
}
