package wire

import "testing"

func TestReadyLine(t *testing.T) {
	cases := map[string]bool{
		"09:24:36 ready 127.0.0.1:1081 (v2)":                                       true,
		"09:25:56 listen: listen tcp 127.0.0.1:1081: bind: address already in use": false,
		"ready": false,
		"":      false,
	}
	for line, want := range cases {
		if got := ReadyLine(line); got != want {
			t.Errorf("%q: got %v, want %v", line, got, want)
		}
	}
}
