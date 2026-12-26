// Package engine runs the tunnel: phone server over adb, the USB link,
// and the virtual network card (sing-box TUN).
package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"sync"
	"teltun/internal/wifilink"
	"time"

	"github.com/hashicorp/yamux"
	"golang.org/x/net/proxy"

	"teltun/internal/wire"
)

const phonePath = "/data/local/tmp/teltun"

type State string

const (
	Idle          State = "idle"
	Connecting    State = "connecting"
	Connected     State = "connected"
	Disconnecting State = "disconnecting"
)

// Status is sent to the UI. Step and Error are i18n keys; Detail is raw text.
type Status struct {
	State    State  `json:"state"`
	Step     string `json:"step"`
	Error    string `json:"error"`
	Detail   string `json:"detail"`
	Device   string `json:"device"`
	PublicIP string `json:"publicIp"`
	Mode     string `json:"mode"` // "usb" or "wifi"
	Addr     string `json:"addr"` // Wi-Fi: the phone app it connected to
	Since    int64  `json:"since"`
}

type Stats struct {
	Down      float64 `json:"down"` // bytes per second
	Up        float64 `json:"up"`
	TotalDown uint64  `json:"totalDown"`
	TotalUp   uint64  `json:"totalUp"`
	Streams   int64   `json:"streams"`
}

type Device struct {
	Serial string `json:"serial"`
	State  string `json:"state"` // device, unauthorized, offline
	Model  string `json:"model"`
}

// StepError carries an i18n key for the UI plus the raw cause.
type StepError struct {
	Key string
	Err error
}

func (e *StepError) Error() string {
	if e.Err == nil {
		return e.Key
	}
	return e.Key + ": " + e.Err.Error()
}

func fail(key string, err error) error { return &StepError{Key: key, Err: err} }

type Engine struct {
	OnStatus func(Status)
	OnStats  func(Stats)
	OnLog    func(string)
	// OnLost fires when a live tunnel drops by itself (cable out, phone off).
	OnLost func()

	mu      sync.Mutex
	status  Status
	adbPath string
	runDir  string
	serial  string

	phone *exec.Cmd
	fwd   int // local adb forward port

	mode     string // "usb" or "wifi"
	wifiAddr string
	wifiCode string
	link     *link
	tun      io.Closer // the TelTun virtual network card
	stop     chan struct{}

	abort    chan struct{} // closed by Cancel while a connect runs
	aborting bool

	logMu   sync.Mutex
	logs    []string
	logFile *os.File
}

func New() *Engine {
	e := &Engine{status: Status{State: Idle}}
	os.MkdirAll(DataDir(), 0o755)
	e.logFile, _ = os.OpenFile(filepath.Join(DataDir(), "teltun.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	return e
}

func (e *Engine) Logf(format string, a ...any) {
	line := time.Now().Format("15:04:05") + "  " + fmt.Sprintf(format, a...)
	e.logMu.Lock()
	e.logs = append(e.logs, line)
	if len(e.logs) > 500 {
		e.logs = e.logs[len(e.logs)-500:]
	}
	if e.logFile != nil {
		e.logFile.WriteString(line + "\r\n")
	}
	e.logMu.Unlock()
	if e.OnLog != nil {
		e.OnLog(line)
	}
}

func (e *Engine) Logs() []string {
	e.logMu.Lock()
	defer e.logMu.Unlock()
	return append([]string(nil), e.logs...)
}

func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.status
}

func (e *Engine) setStatus(f func(*Status)) {
	e.mu.Lock()
	f(&e.status)
	s := e.status
	e.mu.Unlock()
	if e.OnStatus != nil {
		e.OnStatus(s)
	}
}

// errCancelled ends a connect the user stopped with Cancel.
var errCancelled = errors.New("cancelled")

// step shows the next connect step. It fails once Cancel was called, so
// the connect stops at the next step instead of running to the end.
func (e *Engine) step(key string) error {
	if e.cancelled() {
		return errCancelled
	}
	e.Logf("» %s", key)
	e.setStatus(func(s *Status) { s.Step = key })
	return nil
}

func (e *Engine) cancelled() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.aborting
}

// abortCh is closed when the running connect is cancelled.
func (e *Engine) abortCh() <-chan struct{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.abort
}

// Cancel stops a connect that is still running; the PC gets its normal
// network back as soon as the current step ends.
func (e *Engine) Cancel() {
	e.mu.Lock()
	if e.status.State != Connecting || e.abort == nil || e.aborting {
		e.mu.Unlock()
		return
	}
	e.aborting = true
	// Set before the connect can end: later it would overwrite its Idle and
	// leave the button stuck on "disconnecting".
	e.status.State = Disconnecting
	close(e.abort)
	e.mu.Unlock()
	e.Logf("cancel")
	e.setStatus(func(*Status) {})
}

func (e *Engine) prepare() error {
	if e.adbPath != "" {
		return nil
	}
	dir, err := unpack()
	if err != nil {
		return fail("errPrepare", err)
	}
	e.runDir = dir
	e.adbPath = filepath.Join(dir, "adb", goruntime.GOOS, adbName)
	return nil
}

// Devices lists phones adb can see.
func (e *Engine) Devices() ([]Device, error) {
	if err := e.prepare(); err != nil {
		return nil, err
	}
	out, err := e.runAdb("", 20*time.Second, "devices", "-l")
	if err != nil {
		return nil, fail("errAdb", fmt.Errorf("%v: %s", err, out))
	}
	var list []Device
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Fields(ln)
		if len(f) < 2 || strings.HasPrefix(ln, "List of") || strings.HasPrefix(ln, "*") {
			continue
		}
		d := Device{Serial: f[0], State: f[1]}
		if f[1] == "no" { // "no permissions": Linux without udev rules
			d.State = "nopermission"
		}
		for _, kv := range f[2:] {
			if m, ok := strings.CutPrefix(kv, "model:"); ok {
				d.Model = strings.ReplaceAll(m, "_", " ")
			}
		}
		list = append(list, d)
	}
	return list, nil
}

// Connect brings the tunnel up. serial may be empty to pick the only phone.
func (e *Engine) Connect(serial string, blockQUIC bool) error {
	return e.run(func() error {
		e.mu.Lock()
		e.mode = "usb"
		e.mu.Unlock()
		return e.connect(serial, blockQUIC)
	})
}

// run does one connect attempt and turns its error into the idle status.
func (e *Engine) run(connect func() error) error {
	e.mu.Lock()
	if e.status.State != Idle {
		e.mu.Unlock()
		return errors.New("busy")
	}
	e.status = Status{State: Connecting}
	e.abort, e.aborting = make(chan struct{}), false
	e.mu.Unlock()
	e.setStatus(func(*Status) {})

	err := connect()
	e.mu.Lock()
	cancelled := e.aborting
	e.abort, e.aborting = nil, false
	e.mu.Unlock()
	if cancelled {
		e.teardown()
		e.Logf("connect cancelled")
		e.setStatus(func(s *Status) { *s = Status{State: Idle} })
		return errCancelled
	}
	if err != nil {
		e.Logf("error: %v", err)
		e.teardown()
		key, detail := "errUnknown", err.Error()
		var se *StepError
		if errors.As(err, &se) {
			key = se.Key
			if se.Err != nil {
				detail = se.Err.Error()
			} else {
				detail = ""
			}
		}
		e.setStatus(func(s *Status) { *s = Status{State: Idle, Error: key, Detail: detail} })
		return err
	}
	return nil
}

func (e *Engine) connect(serial string, blockQUIC bool) error {
	if err := e.step("stepPrepare"); err != nil {
		return err
	}
	if err := e.prepare(); err != nil {
		return err
	}

	if err := e.step("stepDevice"); err != nil {
		return err
	}
	devs, err := e.Devices()
	if err != nil {
		return err
	}
	dev := pickDevice(devs, serial)
	switch {
	case dev == nil:
		return fail("errNoDevice", nil)
	case dev.State == "unauthorized":
		return fail("errUnauthorized", nil)
	case dev.State == "nopermission":
		return fail("errNoPermission", nil)
	case dev.State != "device":
		return fail("errOffline", errors.New(dev.State))
	}
	e.mu.Lock()
	e.serial = dev.Serial
	e.mu.Unlock()
	name := dev.Model
	if name == "" {
		name = dev.Serial
	}
	e.setStatus(func(s *Status) { s.Device = name })
	e.Logf("device: %s (%s)", name, dev.Serial)

	if err := e.step("stepPush"); err != nil {
		return err
	}
	arch, _ := e.adb(10*time.Second, "shell", "uname -m")
	bin := "teltun-arm64"
	switch {
	case strings.Contains(arch, "aarch64"), strings.Contains(arch, "arm64"):
	case strings.HasPrefix(arch, "arm"):
		bin = "teltun-arm"
	case arch == "x86_64": // emulators
		bin = "teltun-amd64"
	}
	e.Logf("phone cpu: %s -> %s", arch, bin)
	e.adb(10*time.Second, "shell", "pkill -9 -f "+phonePath)
	if out, err := e.adb(60*time.Second, "push", filepath.Join(e.runDir, "phone", bin), phonePath); err != nil {
		return fail("errPush", fmt.Errorf("%v: %s", err, out))
	}
	if out, err := e.adb(10*time.Second, "shell", "chmod 755 "+phonePath); err != nil {
		return fail("errPush", fmt.Errorf("%v: %s", err, out))
	}

	if err := e.step("stepPhone"); err != nil {
		return err
	}
	if err := e.startPhone(); err != nil {
		return err
	}

	if err := e.step("stepLink"); err != nil {
		return err
	}
	out, err := e.adb(10*time.Second, "forward", "tcp:0", fmt.Sprintf("tcp:%d", wire.PhonePort))
	if err != nil {
		return fail("errForward", fmt.Errorf("%v: %s", err, out))
	}
	fwd, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return fail("errForward", fmt.Errorf("bad port %q", out))
	}
	e.mu.Lock()
	e.fwd = fwd
	e.mu.Unlock()
	e.Logf("adb forward 127.0.0.1:%d -> phone:%d", fwd, wire.PhonePort)
	if err := e.openLink(fwd); err != nil {
		return err
	}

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
	tun, err := startTun(e.link.ln.Addr().(*net.TCPAddr).Port, blockQUIC)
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

	go e.watch(e.link, e.stop)
	e.Logf("tunnel up")
	e.setStatus(func(s *Status) { s.State = Connected; s.Step = ""; s.Since = time.Now().Unix() })
	return nil
}

func (e *Engine) startPhone() error {
	args := []string{"-s", e.serial, "shell", "exec " + phonePath}
	cmd := hidden(exec.Command(e.adbPath, args...))
	pr, pw, _ := os.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pw.Close()
		return fail("errPhone", err)
	}
	pw.Close()
	e.mu.Lock()
	e.phone = cmd
	e.mu.Unlock()

	ready := make(chan struct{}, 1)
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			e.Logf("phone: %s", line)
			if wire.ReadyLine(line) {
				select {
				case ready <- struct{}{}:
				default:
				}
			}
		}
	}()
	select {
	case <-ready:
		return nil
	case <-time.After(10 * time.Second):
		return fail("errPhone", errors.New("phone server did not start"))
	}
}

// dialSession opens the yamux link through the adb forward on port.
func dialSession(port int) (*yamux.Session, error) {
	var lastErr error
	for i := 0; i < 5; i++ {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 5*time.Second)
		if err != nil {
			lastErr = err
			time.Sleep(500 * time.Millisecond)
			continue
		}
		c.(*net.TCPConn).SetNoDelay(true)
		sess, err := yamux.Client(c, wire.Config())
		if err != nil {
			c.Close()
			lastErr = err
			continue
		}
		if _, err := sess.Ping(); err != nil {
			sess.Close()
			lastErr = err
			time.Sleep(500 * time.Millisecond)
			continue
		}
		return sess, nil
	}
	return nil, lastErr
}

func (e *Engine) openLink(port int) error {
	sess, err := dialSession(port)
	if err != nil {
		return fail("errLink", err)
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
	e.link = l
	e.mu.Unlock()
	return nil
}

// heal restarts the phone helper and swaps in a new link session, keeping
// the TelTun card and its routes. This is what Disconnect + Connect did by
// hand when the link was up but the phone could no longer open connections.
func (e *Engine) heal(l *link, stop <-chan struct{}) error {
	e.mu.Lock()
	wifi := e.mode == "wifi"
	e.mu.Unlock()
	if wifi {
		return e.healWifi(l, stop)
	}
	e.mu.Lock()
	old, fwd := e.phone, e.fwd
	e.phone = nil
	e.mu.Unlock()
	if old != nil && old.Process != nil {
		old.Process.Kill()
		old.Wait()
	}
	// -9: a stuck or stopped helper ignores a normal kill and keeps the port.
	var err error
	for try := 0; try < 2; try++ {
		e.adb(10*time.Second, "shell", "pkill -9 -f "+phonePath)
		time.Sleep(500 * time.Millisecond) // let the old helper free its port
		if err = e.startPhone(); err == nil {
			break
		}
	}
	if err != nil {
		return err
	}
	sess, err := dialSession(fwd)
	if err != nil {
		return err
	}
	e.mu.Lock()
	connected := e.status.State == Connected
	e.mu.Unlock()
	if !connected { // the user disconnected meanwhile; teardown handles the helper
		sess.Close()
		return errors.New("disconnected during heal")
	}
	l.swap(sess).Close()
	if err := l.probe(probeTimeout); err != nil {
		return fmt.Errorf("after restart: %w", err)
	}
	return nil
}

// selfTest checks the phone can reach the internet before we take over
// the PC's routes. It also learns the public IP for the UI.
func (e *Engine) selfTest() (string, error) {
	d, err := proxy.SOCKS5("tcp", e.link.ln.Addr().String(), nil, proxy.Direct)
	if err != nil {
		return "", err
	}
	cd := d.(proxy.ContextDialer)
	client := &http.Client{
		Timeout:   15 * time.Second,
		Transport: &http.Transport{DialContext: cd.DialContext},
	}
	var lastErr error
	for _, u := range []string{"http://connectivitycheck.gstatic.com/generate_204", "http://cp.cloudflare.com/generate_204"} {
		resp, err := client.Get(u)
		if err != nil {
			lastErr = err
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == 204 || resp.StatusCode == 200 {
			lastErr = nil
			break
		}
		lastErr = fmt.Errorf("%s: http %d", u, resp.StatusCode)
	}
	if lastErr != nil {
		return "", lastErr
	}
	ip := ""
	if resp, err := client.Get("https://api.ipify.org"); err == nil {
		b := make([]byte, 64)
		n, _ := resp.Body.Read(b)
		resp.Body.Close()
		ip = strings.TrimSpace(string(b[:n]))
	}
	return ip, nil
}

// watch reports speed every second and notices when the link dies.
var (
	probeEvery   = 15 * time.Second
	probeRetry   = 5 * time.Second // next probe after a failed one
	probeTimeout = 10 * time.Second
	probeFails   = 2                // failed probes in a row before healing
	healGap      = 90 * time.Second // at most one heal per gap while the phone is offline
)

// watch reports speed every second, and keeps the link working: it probes
// the phone every probeEvery and restarts the phone helper (heal) when the
// link is up but the phone stops opening connections, or when the helper
// dies. Only when healing fails for good (cable out) is the link lost.
func (e *Engine) watch(l *link, stop chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	pt := time.NewTicker(probeEvery)
	defer pt.Stop()
	var lastD, lastU uint64
	last := time.Now()
	fails := 0
	var lastHeal time.Time

	stopped := func() bool {
		select {
		case <-stop:
			return true
		default:
			return false
		}
	}
	tryHeal := func(why string) bool {
		if time.Since(lastHeal) < healGap {
			return true // the phone is offline; wait before trying again
		}
		lastHeal = time.Now()
		e.Logf("%s: opening the link again", why)
		err := e.heal(l, stop)
		if err == nil {
			e.Logf("link healed")
			fails = 0
			return true
		}
		e.Logf("heal: %v", err)
		// A live new session means the helper runs but the phone itself has
		// no internet (no signal): keep the tunnel and keep probing.
		return !l.session().IsClosed()
	}
	lost := func() {
		if stopped() {
			return // the user disconnected while we were healing
		}
		e.Logf("link lost (cable or phone)")
		go func() {
			// Only this tunnel: the user may have opened a new one by now.
			if e.disconnect(stop) && e.OnLost != nil {
				e.OnLost()
			}
		}()
	}

	for {
		// Checked first: after a disconnect the closed link would look like
		// a drop, and this watcher would fight the next tunnel.
		if stopped() {
			return
		}
		select {
		case <-stop:
			return
		case <-pt.C:
			if err := l.probe(probeTimeout); err != nil {
				if stopped() {
					return
				}
				fails++
				e.Logf("probe %d failed: %v", fails, err)
				pt.Reset(probeRetry)
			} else {
				if fails > 0 {
					pt.Reset(probeEvery)
				}
				fails = 0
			}
			if fails >= probeFails && !tryHeal("phone stopped opening connections") {
				lost()
				return
			}
		case now := <-t.C:
			if l.session().IsClosed() {
				if stopped() {
					return
				}
				lastHeal = time.Time{} // a dead helper is always worth one restart
				if !tryHeal("link closed") {
					lost()
					return
				}
			}
			d, u := l.down.Load(), l.up.Load()
			sec := now.Sub(last).Seconds()
			if e.OnStats != nil {
				e.OnStats(Stats{
					Down: float64(d-lastD) / sec, Up: float64(u-lastU) / sec,
					TotalDown: d, TotalUp: u, Streams: l.streams.Load(),
				})
			}
			lastD, lastU, last = d, u, now
		}
	}
}

// Disconnect tears everything down and gives the PC its normal network back.
func (e *Engine) Disconnect() { e.disconnect(nil) }

// disconnect ends the tunnel; with only set, just the tunnel whose stop
// channel that is. It reports whether it ended one.
func (e *Engine) disconnect(only chan struct{}) bool {
	e.mu.Lock()
	if e.status.State != Connected || (only != nil && e.stop != only) {
		e.mu.Unlock()
		return false
	}
	e.status.State = Disconnecting
	e.mu.Unlock()
	e.setStatus(func(*Status) {})
	e.teardown()
	e.Logf("tunnel down")
	e.setStatus(func(s *Status) { *s = Status{State: Idle} })
	return true
}

func (e *Engine) teardown() {
	e.mu.Lock()
	b, l, ph, stop, fwd := e.tun, e.link, e.phone, e.stop, e.fwd
	e.tun, e.link, e.phone, e.stop, e.fwd = nil, nil, nil, nil, 0
	e.mu.Unlock()

	if stop != nil {
		close(stop)
	}
	wifilink.Normal()
	if b != nil {
		b.Close() // removes the TelTun card and its routes
	}
	if l != nil {
		l.close()
	}
	if ph != nil && ph.Process != nil {
		ph.Process.Kill()
		ph.Wait()
	}
	if e.adbPath != "" && e.serial != "" {
		if fwd != 0 {
			e.adb(5*time.Second, "forward", "--remove", fmt.Sprintf("tcp:%d", fwd))
		}
		e.adb(5*time.Second, "shell", "pkill -9 -f "+phonePath)
	}
}

// Shutdown is called when the app quits.
func (e *Engine) Shutdown() {
	e.Disconnect()
	if e.adbPath != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hidden(exec.CommandContext(ctx, e.adbPath, "kill-server")).Run()
	}
	if e.logFile != nil {
		e.logFile.Close()
	}
}

// pickDevice returns the preferred phone if it is plugged in. Otherwise it
// takes a ready phone, then any phone (so its state can be reported): a
// preferred phone that is not here must not hide the one that is.
func pickDevice(devs []Device, preferred string) *Device {
	for i := range devs {
		if preferred != "" && devs[i].Serial == preferred {
			return &devs[i]
		}
	}
	for i := range devs {
		if devs[i].State == "device" {
			return &devs[i]
		}
	}
	if len(devs) > 0 {
		return &devs[0]
	}
	return nil
}
