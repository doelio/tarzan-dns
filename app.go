package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"tarzandns/internal/catalog"
	"tarzandns/internal/engine"
	"tarzandns/internal/proxy"
	"tarzandns/internal/sysdns"
	"tarzandns/internal/update"
)

// The app is a window on internal/engine, which does the work and is shared
// with the tarzand command.

type Settings = engine.Settings

type ProbeResult = engine.ProbeResult

type Status struct {
	Connected bool `json:"connected"`
	// Paused: switched on, but standing aside on this network. PausedOn is
	// the network's saved name (it may be empty) and PausedKind "wifi" or
	// "wired".
	Paused     bool   `json:"paused"`
	PausedOn   string `json:"pausedOn"`
	PausedKind string `json:"pausedKind"`
	Listen     string `json:"listen"`
	Warning    string `json:"warning"`
	Since      int64  `json:"since"` // unix seconds
	Recovered  bool   `json:"recovered"`
	// Replaced names previous DNS servers that no longer answered when the
	// settings were put back, so the system was left on automatic instead.
	Replaced string `json:"replaced"`
	Version  string `json:"version"`
	// Update is the newer version available for download, or empty.
	Update string      `json:"update"`
	OS     string      `json:"os"`
	Stats  proxy.Stats `json:"stats"`
}

type App struct {
	ctx    context.Context
	engine *engine.Engine

	mu     sync.Mutex
	lang   string
	update string // newer version found by the background check
}

// version is stamped at build time: -ldflags "-X main.version=1.2.3".
var version = "0.0.0-dev"

func NewApp() *App { return &App{engine: engine.New()} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	// Put the system resolver back first, if an earlier run left it pointing here.
	a.engine.Recover()
	update.Cleanup()
	go ensureShortcut()
	a.startTray()
	go a.watchUpdates()
	// An update that interrupted a connection picks it up again.
	if p, err := resumePath(); err == nil {
		if _, err := os.Stat(p); err == nil {
			os.Remove(p)
			go a.Connect(a.GetSettings())
		}
	}
}

func resumePath() (string, error) {
	dir, err := engine.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "resume"), nil
}

// watchUpdates looks for a newer build shortly after launch and then once a
// day. The manifest is a small static file.
func (a *App) watchUpdates() {
	time.Sleep(20 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if v, art, err := update.Check(ctx, update.ManifestURL, version); err == nil {
			a.mu.Lock()
			if art != nil {
				a.update = v
			} else {
				a.update = ""
			}
			a.mu.Unlock()
		}
		cancel()
		time.Sleep(24 * time.Hour)
	}
}

// CheckUpdate looks for a newer build now, for the button in the options. It
// returns the newer version, or an empty string when this one is the latest.
func (a *App) CheckUpdate() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	v, art, err := update.Check(ctx, update.ManifestURL, version)
	if err != nil {
		return "", errors.New("E_UPDATE_CHECK")
	}
	if art == nil {
		v = ""
	}
	a.mu.Lock()
	a.update = v
	a.mu.Unlock()
	return v, nil
}

// InstallUpdate downloads the newer build, checks its signature, swaps it in
// and restarts. If the swap is not possible it opens the download page.
func (a *App) InstallUpdate() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	v, art, err := update.Check(ctx, update.ManifestURL, version)
	if err != nil {
		return err
	}
	if art == nil {
		return nil
	}
	manual := func() error {
		wruntime.BrowserOpenURL(a.ctx, "https://tarzandns.eu/#download")
		return update.ErrManual
	}
	dir, err := update.WorkDir()
	if err != nil {
		return manual()
	}
	file, err := update.Download(ctx, update.PublicKey, v, *art, dir, false)
	if errors.Is(err, update.ErrManual) {
		return manual()
	}
	if err != nil {
		return err
	}
	st := a.GetStatus()
	wasConnected := st.Connected || st.Paused
	relaunch, err := update.Install(file)
	if errors.Is(err, update.ErrManual) {
		return manual()
	}
	if err != nil {
		return err
	}
	if wasConnected {
		if _, err := a.Disconnect(); err == nil {
			if p, err := resumePath(); err == nil {
				os.WriteFile(p, []byte("1"), 0o600)
			}
		}
	}
	relaunch.Start()
	wruntime.Quit(a.ctx)
	return nil
}

// SetLanguage tells the tray menu which language the window is using.
func (a *App) SetLanguage(lang string) {
	a.mu.Lock()
	a.lang = lang
	a.mu.Unlock()
}

func (a *App) shutdown(ctx context.Context) {
	a.Disconnect()
}

func (a *App) GetCatalog() []catalog.Provider { return catalog.All() }

// Oblivious is what the window shows for the "hide my IP address" option.
type Oblivious struct {
	Relays  []catalog.Relay  `json:"relays"`
	Targets []catalog.Target `json:"targets"`
}

func (a *App) GetOblivious() Oblivious {
	r, t := catalog.Oblivious()
	return Oblivious{Relays: r, Targets: t}
}

func (a *App) GetSettings() Settings { return engine.Load() }

// SaveSettings stores the selection and, when connected, switches the live
// resolver set to it without touching the system settings.
func (a *App) SaveSettings(s Settings) error {
	a.engine.Save(s)
	return nil
}

// Connect starts the forwarder, checks that the chosen resolvers answer, and
// only then points the system resolver at it.
func (a *App) Connect(s Settings) (Status, error) {
	s = engine.Valid(s)
	if len(s.Selection) > 0 || s.Oblivious {
		a.engine.Save(s)
	}
	err := a.engine.Connect(s)
	return a.GetStatus(), err
}

// Disconnect restores the system resolver and stops the forwarder.
func (a *App) Disconnect() (Status, error) {
	err := a.engine.Disconnect()
	return a.GetStatus(), err
}

func (a *App) GetStatus() Status {
	e := a.engine.Status()
	a.mu.Lock()
	defer a.mu.Unlock()
	st := Status{
		OS: runtime.GOOS, Version: version, Update: a.update,
		Connected: e.Connected, Listen: e.Listen, Warning: e.Warning,
		Recovered: e.Recovered, Replaced: e.Replaced, Stats: e.Stats,
		Paused: e.Paused, PausedOn: e.Network.Name, PausedKind: e.Network.Kind,
	}
	if e.Connected {
		st.Since = e.Since.Unix()
	}
	return st
}

// GetNetwork tells the window which network the computer is on, so it can
// offer to pause there.
func (a *App) GetNetwork() sysdns.Network {
	n := sysdns.CurrentNetwork()
	if n.Kind == sysdns.KindWifi {
		n.Name = sysdns.WifiName()
	}
	return n
}

// Probe measures every resolver in the catalog over each protocol it offers.
func (a *App) Probe() []ProbeResult { return engine.Probe() }

// OpenReleases shows the release notes, newest first, in the browser.
func (a *App) OpenReleases() {
	wruntime.BrowserOpenURL(a.ctx, "https://github.com/doelio/tarzan-dns/releases")
}

func (a *App) OpenURL(url string) {
	for _, p := range catalog.All() {
		if p.Website == url {
			wruntime.BrowserOpenURL(a.ctx, url)
			return
		}
	}
}

// ShowWindow brings the main window back after it was closed to the tray.
func (a *App) ShowWindow() {
	if a.ctx != nil {
		wruntime.WindowShow(a.ctx)
	}
}
