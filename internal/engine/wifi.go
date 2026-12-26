package engine

import (
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/hashicorp/yamux"

	"teltun/internal/wifilink"
	"teltun/internal/wire"
)

// Wi-Fi mode: the TelTun app on the phone serves the link over Wi-Fi
// instead of adb over USB. Everything after the link (SOCKS inside yamux,
// sing-box card, watchdog) is the same.

// ConnectWifi connects to the phone app at addr ("ip:port"); with an empty
// addr, or when addr does not answer, it looks for one on the local Wi-Fi.
func (e *Engine) ConnectWifi(addr, code string, blockQUIC bool) error {
	return e.run(func() error {
		e.mu.Lock()
		e.mode, e.serial = "wifi", ""
		e.mu.Unlock()
		return e.connectWifi(addr, code, blockQUIC)
	})
}

// FindPhones lists TelTun phone apps sharing on the local Wi-Fi.
func FindPhones() ([]wifilink.Phone, error) { return wifilink.Discover(1500 * time.Millisecond) }

func (e *Engine) connectWifi(addr, code string, blockQUIC bool) error {
	if code == "" {
		return fail("errNoCode", nil)
	}
	if err := e.step("stepFind"); err != nil {
		return err
	}
	name := ""
	if addr == "" || !reachable(addr) {
		phones, err := FindPhones()
		if err != nil || len(phones) == 0 {
			// Not on the phone's Wi-Fi yet: join it, the code is its password.
			if err := e.step("stepJoin"); err != nil {
				return err
			}
			phones, err = wifilink.JoinAndFind(code, 40*time.Second, e.abortCh(), e.Logf)
			if err != nil || len(phones) == 0 {
				return fail("errNoPhoneWifi", err)
			}
		}
		addr, name = phones[0].Addr, phones[0].Name
		for _, p := range phones { // prefer the phone we used last time
			if wifilink.PhoneIP(p.Addr) == wifilink.PhoneIP(addr) {
				addr, name = p.Addr, p.Name
			}
		}
	}
	if name == "" {
		name = wifilink.PhoneIP(addr)
	}
	e.Logf("phone app: %s at %s", name, addr)
	// Keep the Wi-Fi card on the phone's channel (no background scans).
	if err := wifilink.LowLatency(); err != nil {
		e.Logf("wifi low latency: %v", err)
	}
	e.setStatus(func(s *Status) { s.Device, s.Mode, s.Addr = name, "wifi", addr })

	if err := e.step("stepLink"); err != nil {
		return err
	}
	sess, err := dialWifi(addr, code)
	if err != nil {
		if errors.Is(err, wifilink.ErrWrongCode) {
			return fail("errWrongCode", nil)
		}
		return fail("errWifiLink", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		sess.Close()
		return fail("errLink", err)
	}
	l := &link{sess: sess, ln: ln}
	l.wg.Add(1)
	go l.serve()
	e.mu.Lock()
	e.link, e.wifiAddr, e.wifiCode = l, addr, code
	e.mu.Unlock()

	if err := e.step("stepTest"); err != nil {
		return err
	}
	ip, err := e.selfTest()
	if err != nil {
		return fail("errTest", err)
	}
	e.Logf("internet via phone OK")
	e.setStatus(func(s *Status) { s.PublicIP = ip })

	if err := e.step("stepTun"); err != nil {
		return err
	}
	// The phone's own address must stay outside the card, or the link
	// would be routed into the tunnel it carries.
	tun, err := startTun(l.ln.Addr().(*net.TCPAddr).Port, blockQUIC, wifilink.PhoneIP(addr))
	if err != nil {
		var se *StepError
		if errors.As(err, &se) {
			return err
		}
		return fail("errTun", err)
	}
	e.mu.Lock()
	e.tun = tun
	e.stop = make(chan struct{})
	e.mu.Unlock()
	go e.watch(l, e.stop)
	e.Logf("tunnel up (Wi-Fi)")
	e.setStatus(func(s *Status) { s.State = Connected; s.Step = ""; s.Since = time.Now().Unix() })
	return nil
}

func reachable(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 1500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func dialWifi(addr, code string) (*yamux.Session, error) {
	c, err := wifilink.Dial(addr, code, 5*time.Second)
	if err != nil {
		return nil, err
	}
	sess, err := yamux.Client(c, wire.Config())
	if err != nil {
		c.Close()
		return nil, err
	}
	if _, err := sess.Ping(); err != nil {
		sess.Close()
		return nil, err
	}
	return sess, nil
}

// Wi-Fi heal timing: how long a dropped link is retried before the PC gets
// its normal network back, and how often the Wi-Fi is asked to join again.
var (
	wifiHealFor  = 25 * time.Second
	wifiRejoinIn = 8 * time.Second
)

// healWifi opens a fresh link to the phone app; there is no helper to
// restart, the app on the phone keeps running. When the Wi-Fi itself
// dropped (out of reach for a moment, the phone opened it again) the PC
// joins it again first; the tunnel stays up meanwhile.
func (e *Engine) healWifi(l *link, stop <-chan struct{}) error {
	e.mu.Lock()
	addr, code := e.wifiAddr, e.wifiCode
	e.mu.Unlock()
	var sess *yamux.Session
	var lastJoin time.Time
	for end := time.Now().Add(wifiHealFor); ; {
		var err error
		if sess, err = dialWifi(addr, code); err == nil {
			break
		}
		if errors.Is(err, wifilink.ErrWrongCode) || time.Now().After(end) {
			return err
		}
		if time.Since(lastJoin) > wifiRejoinIn {
			lastJoin = time.Now()
			if jerr := wifilink.Rejoin(code); jerr != nil {
				e.Logf("wifi rejoin: %v", jerr)
			}
		}
		select {
		case <-stop:
			return errors.New("disconnected during heal")
		case <-time.After(time.Second):
		}
	}
	select {
	case <-stop:
		sess.Close()
		return errors.New("disconnected during heal")
	default:
	}
	l.swap(sess).Close()
	if err := l.probe(probeTimeout); err != nil {
		return fmt.Errorf("after reconnect: %w", err)
	}
	return nil
}
