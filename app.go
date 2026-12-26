package main

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	goruntime "runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"teltun/internal/autostart"
	"teltun/internal/engine"
	"teltun/internal/hotspot"
	"teltun/internal/settings"
)

// App is what the web UI can call (bound by Wails).
type App struct {
	ctx      context.Context
	eng      *engine.Engine
	tray     *tray
	quitting atomic.Bool // set when TelTun should really exit, not hide

	mu       sync.Mutex
	settings settings.Settings
	devices  []engine.Device
	manual   bool // user pressed Disconnect; do not auto-reconnect
	retry    int  // connects tried since a Wi-Fi link dropped
	lost     bool // link dropped by itself; reconnect when phone is back
}

type Snapshot struct {
	Version   string            `json:"version"`
	OS        string            `json:"os"`
	Status    engine.Status     `json:"status"`
	Settings  settings.Settings `json:"settings"`
	Autostart bool              `json:"autostart"`
	Devices   []engine.Device   `json:"devices"`
	Logs      []string          `json:"logs"`
}

func NewApp() *App {
	return &App{eng: engine.New(), settings: settings.Load()}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	// Logout, shutdown, kill or Ctrl+C: really quit instead of hiding.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		a.Quit()
	}()
	a.eng.OnStatus = func(s engine.Status) {
		runtime.EventsEmit(ctx, "status", s)
		a.tray.update(s.State, a.lang())
	}
	a.eng.OnStats = func(s engine.Stats) { runtime.EventsEmit(ctx, "stats", s) }
	a.eng.OnLog = func(l string) { runtime.EventsEmit(ctx, "log", l) }
	a.eng.OnLost = func() {
		a.mu.Lock()
		a.lost = true
		a.mu.Unlock()
		runtime.EventsEmit(ctx, "lost")
	}
	a.eng.Logf("TelTun %s started", version)
	go a.deviceLoop()
}

func (a *App) shutdown(ctx context.Context) {
	a.eng.Shutdown()
}

// beforeClose hides to tray instead of quitting, if the user wants that.
func (a *App) beforeClose(ctx context.Context) bool {
	// No visible tray icon (macOS, GNOME without AppIndicator): hiding
	// would leave no way back, so close for real.
	if a.quitting.Load() || !a.Settings().CloseToTray || a.tray == nil || !trayVisible() {
		return false
	}
	runtime.WindowHide(ctx)
	return true
}

func (a *App) lang() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings.Language
}

// deviceLoop watches for phones and handles auto connect / reconnect.
func (a *App) deviceLoop() {
	first := true
	for {
		if a.eng.Status().State == engine.Idle && a.Settings().Mode == "wifi" {
			a.wifiLoopStep(first)
			first = false
		} else if a.eng.Status().State == engine.Idle {
			devs, err := a.eng.Devices()
			if err == nil {
				a.mu.Lock()
				a.devices = devs
				s := a.settings
				manual := a.manual
				a.mu.Unlock()
				runtime.EventsEmit(a.ctx, "devices", devs)

				// Any ready phone will do: Connect falls back to it when the
				// preferred one is not plugged in.
				ready := false
				for _, d := range devs {
					if d.State == "device" {
						ready = true
					}
				}
				want := (first && s.AutoConnect) || (s.AutoReconnect && !manual && a.peekLost())
				if ready && want {
					a.wasLost()
					a.Connect()
				}
			}
			first = false
		}
		time.Sleep(3 * time.Second)
	}
}

// wifiLoopStep looks for phone apps sharing on the Wi-Fi and, like the USB
// loop, connects on start or after a drop when the user wants that.
func (a *App) wifiLoopStep(first bool) {
	phones, err := engine.FindPhones()
	if err != nil {
		return
	}
	runtime.EventsEmit(a.ctx, "phones", phones)
	s := a.Settings()
	a.mu.Lock()
	manual := a.manual
	a.mu.Unlock()
	want := (first && s.AutoConnect) || (s.AutoReconnect && !manual && a.peekLost())
	// No phone in sight is fine: Connect joins the phone's Wi-Fi by itself.
	if s.WifiCode != "" && want {
		if a.wasLost() {
			a.mu.Lock()
			a.retry++
			a.mu.Unlock()
		}
		a.Connect()
	}
}

// wifiRetries is how often a dropped Wi-Fi link is tried again. Each try
// takes the PC off its own Wi-Fi for a moment, so it must end.
const wifiRetries = 3

// connected notes how a connect ended: after a drop, a failed try is
// followed by another one until wifiRetries is reached.
func (a *App) connected(err error, wifi bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err == nil || a.manual || !wifi {
		a.retry = 0
		return
	}
	if a.retry > 0 && a.retry < wifiRetries && !strings.Contains(err.Error(), "errWrongCode") {
		a.lost = true
	} else {
		a.retry = 0
	}
}

func (a *App) peekLost() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lost
}

func (a *App) wasLost() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := a.lost
	a.lost = false
	return v
}

// ---- bound methods ----

func (a *App) Snapshot() Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return Snapshot{
		Version:   version,
		OS:        goruntime.GOOS,
		Status:    a.eng.Status(),
		Settings:  a.settings,
		Autostart: autostart.Enabled(),
		Devices:   a.devices,
		Logs:      a.eng.Logs(),
	}
}

func (a *App) Settings() settings.Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

func (a *App) SaveSettings(s settings.Settings) error {
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
	a.tray.update(a.eng.Status().State, s.Language)
	return settings.Save(s)
}

func (a *App) SetAutostart(on bool) error {
	if on {
		return autostart.Enable()
	}
	return autostart.Disable()
}

func (a *App) Devices() ([]engine.Device, error) { return a.eng.Devices() }

// Connect starts the tunnel in the background; progress comes as events.
func (a *App) Connect() {
	a.mu.Lock()
	a.manual = false
	s := a.settings
	a.mu.Unlock()
	go func() {
		var err error
		if s.Mode == "wifi" {
			// The PC hotspot shares the Wi-Fi card: it must be off to join the phone.
			if i, _ := hotspot.Status(); i.State == "On" {
				a.HotspotStop()
			}
			err = a.eng.ConnectWifi(s.WifiAddr, s.WifiCode, s.BlockQUIC)
			if addr := a.eng.Status().Addr; err == nil && addr != "" && addr != s.WifiAddr {
				a.mu.Lock()
				a.settings.WifiAddr = addr
				saved := a.settings
				a.mu.Unlock()
				settings.Save(saved)
			}
		} else {
			err = a.eng.Connect(s.Device, s.BlockQUIC)
		}
		a.connected(err, s.Mode == "wifi")
		// In Wi-Fi mode the PC's Wi-Fi card holds the link to the phone; its
		// own hotspot would move the card's channel and drop that link.
		if err == nil && s.HotspotWithTun && s.Mode != "wifi" {
			a.HotspotStart()
		}
	}()
}

func (a *App) Disconnect() {
	a.mu.Lock()
	a.manual = true
	a.mu.Unlock()
	go a.eng.Disconnect()
}

// Cancel stops a connect that is still running.
func (a *App) Cancel() {
	a.mu.Lock()
	a.manual = true
	a.mu.Unlock()
	go a.eng.Cancel()
}

func (a *App) Toggle() {
	switch a.eng.Status().State {
	case engine.Connected:
		a.Disconnect()
	case engine.Connecting:
		a.Cancel()
	case engine.Idle:
		a.Connect()
	}
}

func (a *App) HotspotStatus() (hotspot.Info, error) { return hotspot.Status() }

func (a *App) HotspotStart() (hotspot.Info, error) {
	s := a.Settings()
	i, err := hotspot.Start(s.HotspotSSID, s.HotspotPass)
	a.emitHotspot(i, err)
	return i, err
}

func (a *App) HotspotStop() (hotspot.Info, error) {
	i, err := hotspot.Stop()
	a.emitHotspot(i, err)
	return i, err
}

func (a *App) emitHotspot(i hotspot.Info, err error) {
	if err != nil {
		a.eng.Logf("hotspot: %v", err)
	} else {
		a.eng.Logf("hotspot: %s %s", i.State, i.SSID)
	}
	runtime.EventsEmit(a.ctx, "hotspot", i)
}

func (a *App) OpenLogFolder() {
	opener := map[string]string{"windows": "explorer.exe", "darwin": "open"}[goruntime.GOOS]
	if opener == "" {
		opener = "xdg-open"
	}
	exec.Command(opener, engine.DataDir()).Start()
}

func (a *App) OpenURL(u string) { runtime.BrowserOpenURL(a.ctx, u) }

func (a *App) Show() {
	runtime.WindowShow(a.ctx)
	runtime.WindowUnminimise(a.ctx)
}

// Hide sends the window to the tray, or quits when no tray icon can be seen.
func (a *App) Hide() {
	if a.tray == nil || !trayVisible() {
		a.Quit()
		return
	}
	runtime.WindowHide(a.ctx)
}
func (a *App) Minimise() { runtime.WindowMinimise(a.ctx) }

func (a *App) Quit() {
	a.quitting.Store(true)
	runtime.Quit(a.ctx)
}
