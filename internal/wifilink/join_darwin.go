package wifilink

import (
	"bufio"
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// joinOS connects the Mac's Wi-Fi port to the phone's Wi-Fi.
func joinOS(ssid, pass string) error {
	dev := "en0"
	if out, err := exec.Command("networksetup", "-listallhardwareports").Output(); err == nil {
		sc := bufio.NewScanner(bytes.NewReader(out))
		wifi := false
		for sc.Scan() {
			l := sc.Text()
			if strings.HasPrefix(l, "Hardware Port:") {
				wifi = strings.Contains(l, "Wi-Fi") || strings.Contains(l, "AirPort")
			} else if wifi && strings.HasPrefix(l, "Device:") {
				dev = strings.TrimSpace(strings.TrimPrefix(l, "Device:"))
				break
			}
		}
	}
	out, err := exec.Command("networksetup", "-setairportnetwork", dev, ssid, pass).CombinedOutput()
	if err != nil || strings.Contains(string(out), "Failed") || strings.Contains(string(out), "Error") {
		return fmt.Errorf("networksetup: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
