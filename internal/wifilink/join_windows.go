package wifilink

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// joinOS adds a Wi-Fi profile for ssid with the code as its password and
// asks Windows to connect to it (netsh, no window).
func joinOS(ssid, pass string) error {
	xml := `<?xml version="1.0"?>
<WLANProfile xmlns="http://www.microsoft.com/networking/WLAN/profile/v1">
<name>` + ssid + `</name>
<SSIDConfig><SSID><name>` + ssid + `</name></SSID></SSIDConfig>
<connectionType>ESS</connectionType>
<connectionMode>auto</connectionMode>
<MSM><security>
<authEncryption><authentication>WPA2PSK</authentication><encryption>AES</encryption><useOneX>false</useOneX></authEncryption>
<sharedKey><keyType>passPhrase</keyType><protected>false</protected><keyMaterial>` + pass + `</keyMaterial></sharedKey>
</security></MSM>
</WLANProfile>`
	dir, err := os.MkdirTemp("", "teltun-wifi")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	f := filepath.Join(dir, "profile.xml")
	if err := os.WriteFile(f, []byte(xml), 0o600); err != nil {
		return err
	}
	if out, err := netsh("wlan", "add", "profile", "filename="+f); err != nil {
		return fmt.Errorf("add profile: %v %s", err, out)
	}
	if out, err := netsh("wlan", "connect", "name="+ssid, "ssid="+ssid); err != nil {
		return fmt.Errorf("connect: %v %s", err, out)
	}
	return nil
}

func netsh(args ...string) (string, error) {
	cmd := exec.Command("netsh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}
