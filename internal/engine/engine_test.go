package engine

import (
	"strings"
	"testing"

	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
)

func TestPickDevice(t *testing.T) {
	samsung := Device{Serial: "R58", State: "device", Model: "SM A165F"}
	redmi := Device{Serial: "fec04109", State: "device"}
	locked := Device{Serial: "X1", State: "unauthorized"}

	cases := []struct {
		name      string
		devs      []Device
		preferred string
		want      string
	}{
		{"none", nil, "", ""},
		{"no preference", []Device{samsung}, "", "R58"},
		{"preferred not plugged in", []Device{samsung}, "fec04109", "R58"},
		{"preferred plugged in", []Device{samsung, redmi}, "fec04109", "fec04109"},
		{"ready before locked", []Device{locked, samsung}, "", "R58"},
		{"only locked, report it", []Device{locked}, "", "X1"},
	}
	for _, c := range cases {
		got := ""
		if d := pickDevice(c.devs, c.preferred); d != nil {
			got = d.Serial
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// The sing-box config must still parse with the Wi-Fi exclude list.
func TestBoxConfigParses(t *testing.T) {
	for _, excl := range [][]string{nil, {"192.168.43.1"}} {
		ctx := boxContext()
		if _, err := json.UnmarshalExtendedContext[option.Options](ctx, []byte(boxConfig(1080, true, excl...))); err != nil {
			t.Fatalf("exclude %v: %v", excl, err)
		}
	}
	if !strings.Contains(boxConfig(1080, false, "10.1.2.3"), `"10.1.2.3/32"`) {
		t.Fatal("exclude address missing from config")
	}
}
