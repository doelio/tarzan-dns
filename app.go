package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"tarzandns/internal/catalog"
	"tarzandns/internal/proxy"
	"tarzandns/internal/sysdns"
	"tarzandns/internal/update"
	"tarzandns/internal/upstream"
)

type Settings struct {
	// Selection is an ordered list of "provider:variant" keys.
	Selection []string `json:"selection"`
	Mode      string   `json:"mode"`
	// Protocol is "auto", "DoH", "DoT" or "DoQ". A named protocol is tried
	// first; the others stay as fallbacks.
	Protocol string `json:"protocol"`
}

type Status struct {
	Connected bool   `json:"connected"`
	Listen    string `json:"listen"`
	Warning   string `json:"warning"`
	Since     int64  `json:"since"` // unix seconds
	Recovered bool   `json:"recovered"`
	// Replaced names previous DNS servers that no longer answered when the
	// settings were put back, so the system was left on automatic instead.
	Replaced string `json:"replaced"`
	Version  string `json:"version"`
	// Update is the newer version available for download, or empty.
	Update string      `json:"update"`
	OS     string      `json:"os"`
	Stats  proxy.Stats `json:"stats"`
}

type ProbeResult struct {
	Key   string `json:"key"`
	DoH   int    `json:"doh"` // milliseconds, -1 if unavailable or failed
	DoT   int    `json:"dot"`
	DoQ   int    `json:"doq"`
	Error string `json:"error"`
}

type App struct {
	ctx context.Context

	mu        sync.Mutex
	server    *proxy.Server
	listen    string
	warning   string
	since     time.Time
	recovered bool
	replaced  string
	lang      string
	update    string // newer version found by the background check
}

// version is stamped at build time: -ldflags "-X main.version=1.2.3".
var version = "0.0.0-dev"

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	// A leftover backup means an earlier run ended without restoring the
	// system resolver. Put it back before doing anything else, unless a
	// forwarder is answering right now: then another copy is live and the
	// settings are in use.
	if sysdns.Pending() && !forwarderAnswering() {
		if dropped, err := sysdns.Restore(deadCheck(nil)); err == nil {
			a.recovered = true
			a.replaced = strings.Join(dropped, ", ")
		}
	}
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
	p, err := settingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "resume"), nil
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
	wasConnected := a.GetStatus().Connected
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

// forwarderAnswering reports whether something answers DNS on the loopback
// address tarzanDNS uses.
func forwarderAnswering() bool {
	c := &dns.Client{Timeout: 1500 * time.Millisecond}
	for _, addr := range []string{"127.0.0.1:53", "127.0.0.1:5354"} {
		if r, _, err := c.Exchange(testQuery(), addr); err == nil && r != nil {
			return true
		}
	}
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.Disconnect()
}

func defaultSettings() Settings {
	return Settings{
		Selection: []string{"dnssb:unfiltered", "ffmuc:unfiltered", "ledns:unfiltered"},
		Mode:      proxy.ModePriority,
		Protocol:  "auto",
	}
}

func settingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "tarzanDNS")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

func (a *App) GetCatalog() []catalog.Provider { return catalog.All() }

func (a *App) GetSettings() Settings {
	s := defaultSettings()
	p, err := settingsPath()
	if err != nil {
		return s
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return s
	}
	var loaded Settings
	if json.Unmarshal(data, &loaded) != nil {
		return s
	}
	loaded.Selection = validKeys(loaded.Selection)
	if loaded.Mode != proxy.ModeFastest {
		loaded.Mode = proxy.ModePriority
	}
	loaded.Protocol = validProtocol(loaded.Protocol)
	return loaded
}

func validProtocol(p string) string {
	switch p {
	case upstream.ProtoDoH, upstream.ProtoDoT, upstream.ProtoDoQ:
		return p
	}
	return "auto"
}

func validKeys(keys []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, k := range keys {
		if _, _, ok := catalog.Find(k); ok && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// SaveSettings stores the selection and, when connected, switches the live
// resolver set to it without touching the system settings.
func (a *App) SaveSettings(s Settings) error {
	s.Selection = validKeys(s.Selection)
	s.Protocol = validProtocol(s.Protocol)
	if p, err := settingsPath(); err == nil {
		data, _ := json.MarshalIndent(s, "", "  ")
		os.WriteFile(p, data, 0o600)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.server != nil && len(s.Selection) > 0 {
		a.server.SetPool(buildPool(s), s.Mode)
	}
	return nil
}

func buildPool(s Settings) []*proxy.Upstream {
	keys := s.Selection
	prefer := ""
	if s.Protocol != "auto" {
		prefer = s.Protocol
	}
	fallback := upstream.PlainResolver(sysdns.OriginalServers())
	var ups []*proxy.Upstream
	for _, k := range keys {
		p, v, ok := catalog.Find(k)
		if !ok {
			continue
		}
		label := p.Name
		if len(p.Variants) > 1 {
			label += " · " + v.Name
		}
		ups = append(ups, &proxy.Upstream{
			Key:    k,
			Label:  label,
			Prefer: prefer,
			Client: upstream.New(upstream.Spec{DoH: v.DoH, DoTHost: v.DoTHost, DoQ: v.DoQ, Bootstrap: v.Bootstrap}, fallback),
		})
	}
	return ups
}

func testQuery() *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion("example.com.", dns.TypeA)
	m.SetEdns0(1232, false)
	return m
}

// answers reports whether any of the plain DNS servers gives a usable answer.
func answers(servers []string) bool {
	cl := &dns.Client{Timeout: 1500 * time.Millisecond}
	found := make(chan bool, len(servers))
	for _, s := range servers {
		go func(s string) {
			r, _, err := cl.Exchange(testQuery(), net.JoinHostPort(s, "53"))
			found <- err == nil && r != nil && r.Rcode == dns.RcodeSuccess && len(r.Answer) > 0
		}(s)
	}
	for range servers {
		if <-found {
			return true
		}
	}
	return false
}

// deadCheck builds the test sysdns.Restore applies to the DNS servers it is
// about to put back (on macOS and Windows): true when they no longer answer although the network is
// up. A resolver switched off for this country (1.1.1.1 in Belgium, Quad9 in
// France) looks exactly like that, and restoring it would leave the computer
// without working DNS. The network counts as up when the encrypted resolvers
// answer: through srv if it is running, otherwise through a fresh set built
// from the saved selection.
func deadCheck(srv *proxy.Server) func([]string) bool {
	// Linux hands the link back to the system's own configuration, whatever
	// that holds; there is nothing here to replace.
	if runtime.GOOS == "linux" {
		return nil
	}
	online := -1
	return func(servers []string) bool {
		if answers(servers) {
			return false
		}
		if online < 0 {
			online = 0
			if srv != nil {
				if srv.Reaches(testQuery()) {
					online = 1
				}
			} else {
				tmp := proxy.New()
				tmp.SetPool(buildPool(NewApp().GetSettings()), proxy.ModePriority)
				if tmp.Reaches(testQuery()) {
					online = 1
				}
				tmp.SetPool(nil, proxy.ModePriority)
			}
		}
		return online == 1
	}
}

// Connect starts the forwarder, checks that the chosen resolvers answer, and
// only then points the system resolver at it.
func (a *App) Connect(s Settings) (Status, error) {
	s.Selection = validKeys(s.Selection)
	s.Protocol = validProtocol(s.Protocol)
	if len(s.Selection) == 0 {
		return a.GetStatus(), errors.New("E_PICK_ONE")
	}
	a.SaveSettings(s)

	a.mu.Lock()
	if a.server != nil {
		a.mu.Unlock()
		return a.GetStatus(), nil
	}
	srv := proxy.New()
	srv.SetPool(buildPool(s), s.Mode)
	ip, port, err := srv.Start()
	if err != nil {
		a.mu.Unlock()
		return a.GetStatus(), err
	}
	if resp, _ := srv.Resolve(testQuery()); resp == nil {
		srv.Stop()
		a.mu.Unlock()
		return a.GetStatus(), errors.New("E_NO_ANSWER")
	}
	if err := sysdns.Apply(ip, port); err != nil {
		srv.Stop()
		a.mu.Unlock()
		return a.GetStatus(), err
	}
	a.server = srv
	a.replaced = ""
	a.listen = fmt.Sprintf("%s:%d", ip, port)
	a.since = time.Now()
	a.warning = sysdns.Check(ip)
	a.mu.Unlock()
	go a.watchBypass(srv, ip)
	return a.GetStatus(), nil
}

// reaches reports whether a lookup made through the operating system arrives
// at the forwarder. The name is random, so nothing answers it from a cache,
// and the forwarder answers it itself, so it leaves this computer only when
// something else is handling DNS.
func reaches(srv *proxy.Server) bool {
	var b [6]byte
	rand.Read(b[:])
	name := hex.EncodeToString(b[:]) + strings.TrimSuffix(proxy.ProbeSuffix, ".")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	net.DefaultResolver.LookupHost(ctx, name)
	return srv.SawProbe(name)
}

// watchBypass keeps checking, while srv is the live forwarder, that the
// system's lookups reach it, and warns when another program (a VPN or another
// DNS tool) has taken them over.
func (a *App) watchBypass(srv *proxy.Server, ip string) {
	wait := 3 * time.Second
	for {
		time.Sleep(wait)
		wait = 20 * time.Second
		a.mu.Lock()
		live := a.server == srv
		a.mu.Unlock()
		if !live {
			return
		}
		ok := reaches(srv) || reaches(srv)
		warning := sysdns.Check(ip)
		if !ok && warning == "" {
			warning = "W_BYPASS"
		}
		a.mu.Lock()
		if a.server == srv {
			a.warning = warning
		}
		a.mu.Unlock()
	}
}

// Disconnect restores the system resolver and stops the forwarder.
func (a *App) Disconnect() (Status, error) {
	a.mu.Lock()
	srv := a.server
	if srv == nil {
		a.mu.Unlock()
		return a.GetStatus(), nil
	}
	dropped, err := sysdns.Restore(deadCheck(srv))
	if err != nil {
		// Keep forwarding: the system still points at us.
		a.mu.Unlock()
		return a.GetStatus(), err
	}
	a.server = nil
	a.listen, a.warning = "", ""
	a.replaced = strings.Join(dropped, ", ")
	a.mu.Unlock()
	srv.Stop()
	return a.GetStatus(), nil
}

func (a *App) GetStatus() Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := Status{OS: runtime.GOOS, Recovered: a.recovered, Replaced: a.replaced, Version: version, Update: a.update}
	st.Stats.Upstreams = []proxy.UpstreamStats{}
	if a.server != nil {
		st.Connected = true
		st.Listen = a.listen
		st.Warning = a.warning
		st.Since = a.since.Unix()
		st.Stats = a.server.Snapshot()
	}
	return st
}

// Probe measures every resolver in the catalog over each protocol it offers.
func (a *App) Probe() []ProbeResult {
	return probeAll(upstream.PlainResolver(sysdns.OriginalServers()))
}

func probeAll(fallback upstream.Resolver) []ProbeResult {
	var keys []string
	var specs []upstream.Spec
	for _, p := range catalog.All() {
		for _, v := range p.Variants {
			keys = append(keys, p.ID+":"+v.ID)
			specs = append(specs, upstream.Spec{DoH: v.DoH, DoTHost: v.DoTHost, DoQ: v.DoQ, Bootstrap: v.Bootstrap})
		}
	}
	out := make([]ProbeResult, len(keys))
	var wg sync.WaitGroup
	for i := range keys {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c := upstream.New(specs[i], fallback)
			defer c.Close()
			r := ProbeResult{Key: keys[i], DoH: -1, DoT: -1, DoQ: -1}
			for _, proto := range c.Protocols() {
				ms, err := timeExchange(c, proto)
				if err != nil {
					r.Error = proto + ": " + err.Error()
					continue
				}
				switch proto {
				case upstream.ProtoDoH:
					r.DoH = ms
				case upstream.ProtoDoT:
					r.DoT = ms
				case upstream.ProtoDoQ:
					r.DoQ = ms
				}
			}
			if r.DoH >= 0 || r.DoT >= 0 || r.DoQ >= 0 {
				r.Error = ""
			}
			out[i] = r
		}(i)
	}
	wg.Wait()
	return out
}

// timeExchange warms the connection up, then times one query on it, so the
// figure reflects steady-state lookups rather than the TLS handshake.
func timeExchange(c *upstream.Client, proto string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if _, err := c.Exchange(ctx, testQuery(), proto); err != nil {
		return -1, err
	}
	start := time.Now()
	if _, err := c.Exchange(ctx, testQuery(), proto); err != nil {
		return -1, err
	}
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, nil
}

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
