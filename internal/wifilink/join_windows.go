package wifilink

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Windows Wi-Fi API (wlanapi.dll). netsh is not used: on Windows 11
// 24H2+ "netsh wlan connect" needs Location turned on, the API calls below
// do not.
var (
	wlanapi            = windows.NewLazySystemDLL("wlanapi.dll")
	procOpenHandle     = wlanapi.NewProc("WlanOpenHandle")
	procCloseHandle    = wlanapi.NewProc("WlanCloseHandle")
	procEnumInterfaces = wlanapi.NewProc("WlanEnumInterfaces")
	procSetProfile     = wlanapi.NewProc("WlanSetProfile")
	procScan           = wlanapi.NewProc("WlanScan")
	procConnect        = wlanapi.NewProc("WlanConnect")
	procDeleteProfile  = wlanapi.NewProc("WlanDeleteProfile")
	procFreeMemory     = wlanapi.NewProc("WlanFreeMemory")
)

type wlanInterfaceInfo struct {
	Guid        windows.GUID
	Description [256]uint16
	State       uint32
}

type wlanConnectionParams struct {
	Mode      uint32 // wlan_connection_mode_profile = 0
	Profile   *uint16
	Ssid      uintptr
	BssidList uintptr
	BssType   uint32 // dot11_BSS_type_infrastructure = 1
	Flags     uint32
}

func wlanErr(name string, r uintptr) error {
	if r == 0 {
		return nil
	}
	return fmt.Errorf("%s: %w", name, windows.Errno(r))
}

// wlanSession opens the API and lists the Wi-Fi cards.
func wlanSession() (h windows.Handle, ifs []windows.GUID, err error) {
	if err := wlanapi.Load(); err != nil {
		return 0, nil, errors.New("no Wi-Fi service on this PC")
	}
	var ver uint32
	if err := wlanErr("WlanOpenHandle", r1(procOpenHandle.Call(2, 0, uintptr(unsafe.Pointer(&ver)), uintptr(unsafe.Pointer(&h))))); err != nil {
		return 0, nil, err
	}
	var list unsafe.Pointer
	if err := wlanErr("WlanEnumInterfaces", r1(procEnumInterfaces.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&list))))); err != nil {
		procCloseHandle.Call(uintptr(h), 0)
		return 0, nil, err
	}
	defer procFreeMemory.Call(uintptr(list))
	n := *(*uint32)(list)
	for i := uint32(0); i < n; i++ {
		info := (*wlanInterfaceInfo)(unsafe.Add(list, 8+uintptr(i)*unsafe.Sizeof(wlanInterfaceInfo{}))) // after dwNumberOfItems, dwIndex
		ifs = append(ifs, info.Guid)
	}
	if len(ifs) == 0 {
		procCloseHandle.Call(uintptr(h), 0)
		return 0, nil, errors.New("no Wi-Fi card")
	}
	return h, ifs, nil
}

func r1(r uintptr, _ uintptr, _ error) uintptr { return r }

// profileXML is "manual": only TelTun joins this Wi-Fi. With "auto" Windows
// left the user's own Wi-Fi for the phone's whenever the phone was sharing,
// and had no internet there until TelTun connected.
func profileXML(ssid, pass string) string {
	return `<?xml version="1.0"?>
<WLANProfile xmlns="http://www.microsoft.com/networking/WLAN/profile/v1">
<name>` + ssid + `</name>
<SSIDConfig><SSID><name>` + ssid + `</name></SSID></SSIDConfig>
<connectionType>ESS</connectionType>
<connectionMode>manual</connectionMode>
<MSM><security>
<authEncryption><authentication>WPA2PSK</authentication><encryption>AES</encryption><useOneX>false</useOneX></authEncryption>
<sharedKey><keyType>passPhrase</keyType><protected>false</protected><keyMaterial>` + pass + `</keyMaterial></sharedKey>
</security></MSM>
</WLANProfile>`
}

// joinOS saves a Wi-Fi profile for ssid with the code as its password and
// asks Windows to connect to it, on every Wi-Fi card.
func joinOS(ssid, pass string) error {
	h, ifs, err := wlanSession()
	if err != nil {
		return err
	}
	defer procCloseHandle.Call(uintptr(h), 0)
	name, _ := windows.UTF16PtrFromString(ssid)
	var lastErr error
	for i := range ifs {
		g := &ifs[i]
		if err := saveProfile(h, g, ssid, pass); err != nil {
			lastErr = err
			continue
		}
		procScan.Call(uintptr(h), uintptr(unsafe.Pointer(g)), 0, 0, 0)
		p := wlanConnectionParams{Mode: 0, Profile: name, BssType: 1}
		if err := wlanErr("WlanConnect", r1(procConnect.Call(uintptr(h), uintptr(unsafe.Pointer(g)), uintptr(unsafe.Pointer(&p)), 0))); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	return lastErr
}

func saveProfile(h windows.Handle, g *windows.GUID, ssid, pass string) error {
	xml, _ := windows.UTF16PtrFromString(profileXML(ssid, pass))
	var reason uint32
	if err := wlanErr("WlanSetProfile", r1(procSetProfile.Call(uintptr(h), uintptr(unsafe.Pointer(g)), 0,
		uintptr(unsafe.Pointer(xml)), 0, 1, 0, uintptr(unsafe.Pointer(&reason))))); err != nil {
		return fmt.Errorf("%v (reason %d)", err, reason)
	}
	return nil
}

// deleteProfile removes a saved Wi-Fi profile (tests).
func deleteProfile(ssid string) {
	h, ifs, err := wlanSession()
	if err != nil {
		return
	}
	defer procCloseHandle.Call(uintptr(h), 0)
	name, _ := windows.UTF16PtrFromString(ssid)
	for i := range ifs {
		procDeleteProfile.Call(uintptr(h), uintptr(unsafe.Pointer(&ifs[i])), uintptr(unsafe.Pointer(name)), 0)
	}
}
