package wifilink

import (
	"fmt"
	"os/exec"
	"strings"
)

// joinOS connects to the phone's Wi-Fi with NetworkManager.
func joinOS(ssid, pass string) error {
	exec.Command("nmcli", "device", "wifi", "rescan").Run()
	out, err := exec.Command("nmcli", "device", "wifi", "connect", ssid, "password", pass).CombinedOutput()
	if err != nil {
		return fmt.Errorf("nmcli: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
