package wifilink

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/yamux"

	"teltun/internal/phonesrv"
	"teltun/internal/wire"
)

// A phone server with a code, and a local echo server standing in for
// "the internet".
func setup(t *testing.T) (phoneAddr, echoAddr string, srv *phonesrv.Server) {
	t.Helper()
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { echo.Close() })
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	srv = &phonesrv.Server{Code: "482913"}
	go srv.Serve(ln)
	return ln.Addr().String(), echo.Addr().String(), srv
}

func socksConnect(t *testing.T, s net.Conn, addr string) {
	t.Helper()
	h, p, _ := net.SplitHostPort(addr)
	ip := net.ParseIP(h).To4()
	req := []byte{5, 1, 0, 5, 1, 0, 1, ip[0], ip[1], ip[2], ip[3]}
	var port uint16
	for _, ch := range p {
		port = port*10 + uint16(ch-'0')
	}
	req = binary.BigEndian.AppendUint16(req, port)
	s.Write(req)
	resp := make([]byte, 12)
	if _, err := io.ReadFull(s, resp); err != nil || resp[3] != 0 {
		t.Fatalf("socks: %v %v", err, resp)
	}
}

func TestDialAndUseLink(t *testing.T) {
	phone, echo, srv := setup(t)
	c, err := Dial(phone, "482913", 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := yamux.Client(c, wire.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	s, err := sess.Open()
	if err != nil {
		t.Fatal(err)
	}
	socksConnect(t, s, echo)
	s.Write([]byte("merhaba"))
	got := make([]byte, 7)
	if _, err := io.ReadFull(s, got); err != nil || string(got) != "merhaba" {
		t.Fatalf("echo: %q %v", got, err)
	}
	if srv.Links.Load() != 1 || srv.Up.Load() == 0 {
		t.Fatalf("counters: links=%d up=%d", srv.Links.Load(), srv.Up.Load())
	}
}

func TestWrongCode(t *testing.T) {
	phone, _, _ := setup(t)
	if _, err := Dial(phone, "000000", 3*time.Second); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("got %v, want ErrWrongCode", err)
	}
}

func TestDiscoveryAnswer(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go phonesrv.Answer(pc, wire.WifiPort, "Redmi Note 13 Pro 5G")

	c, _ := net.Dial("udp4", pc.LocalAddr().String())
	defer c.Close()
	c.Write([]byte(wire.DiscoverAsk))
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	b := make([]byte, 128)
	n, err := c.Read(b)
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(string(b[:n]))
	if len(f) < 4 || f[0] != wire.DiscoverReply || f[1] != "47101" || strings.Join(f[3:], " ") != "Redmi Note 13 Pro 5G" {
		t.Fatalf("reply %q", b[:n])
	}
}
