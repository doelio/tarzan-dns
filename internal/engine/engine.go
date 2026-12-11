// Package engine is tarzanDNS without a window: it reads the saved settings,
// runs the forwarder, points the system resolver at it and puts the previous
// settings back. The desktop app and the tarzand command both drive it.
package engine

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

	"tarzandns/internal/catalog"
	"tarzandns/internal/proxy"
	"tarzandns/internal/sysdns"
	"tarzandns/internal/upstream"
)

type Settings struct {
	// Selection is an ordered list of "provider:variant" keys.
	Selection []string `json:"selection"`
	Mode      string   `json:"mode"`
	// Protocol is "auto", "DoH", "DoT" or "DoQ". A named protocol is tried
	// first; the others stay as fallbacks.
	Protocol string `json:"protocol"`
	// Oblivious sends every lookup through an Oblivious DoH relay to the
	// resolvers behind it, in place of Selection.
	Oblivious bool `json:"oblivious,omitempty"`
}

// Status is what the engine knows about itself; the app adds its own fields.
type Status struct {
	Connected bool
	Listen    string
	Warning   string
	Since     time.Time
	Recovered bool
	// Replaced names previous DNS servers that no longer answered when the
	// settings were put back, so the system was left on automatic instead.
	Replaced string
	Stats    proxy.Stats
}

type ProbeResult struct {
	Key   string `json:"key"`
	DoH   int    `json:"doh"` // milliseconds, -1 if unavailable or failed
	DoT   int    `json:"dot"`
	DoQ   int    `json:"doq"`
	Error string `json:"error"`
}

type Engine struct {
	mu        sync.Mutex
	server    *proxy.Server
	system    bool // the system resolver points at server
	listen    string
	warning   string
	since     time.Time
	recovered bool
	replaced  string
}

func New() *Engine { return &Engine{} }

// Dir is where settings and the DNS backup are kept.
func Dir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "tarzanDNS")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func settingsPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

func Default() Settings {
	return Settings{
		Selection: []string{"dnssb:unfiltered", "ffmuc:unfiltered", "ledns:unfiltered"},
		Mode:      proxy.ModePriority,
		Protocol:  "auto",
	}
}

// Valid returns s with anything unknown removed or set to its default.
func Valid(s Settings) Settings {
	out := []string{}
	seen := map[string]bool{}
	for _, k := range s.Selection {
		if _, _, ok := catalog.Find(k); ok && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	s.Selection = out
	s.Mode = proxy.ValidMode(s.Mode)
	switch s.Protocol {
	case upstream.ProtoDoH, upstream.ProtoDoT, upstream.ProtoDoQ:
	default:
		s.Protocol = "auto"
	}
	return s
}

// Load returns the saved settings, or the defaults when there are none.
func Load() Settings {
	p, err := settingsPath()
	if err != nil {
		return Default()
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return Default()
	}
	var loaded Settings
	if json.Unmarshal(data, &loaded) != nil {
		return Default()
	}
	return Valid(loaded)
}

// Save stores the settings and, when connected, switches the live resolver
// set to them without touching the system settings.
func (e *Engine) Save(s Settings) {
	s = Valid(s)
	if p, err := settingsPath(); err == nil {
		data, _ := json.MarshalIndent(s, "", "  ")
		os.WriteFile(p, data, 0o600)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.server != nil && usable(s) {
		e.server.SetPool(buildPool(s), s.Mode)
	}
}

// spreadKey returns the key that decides which resolver gets which site in
// spread mode. It is made once and kept, so the split stays the same from
// one run to the next. It never leaves this computer.
func spreadKey() (key [16]byte) {
	dir, err := Dir()
	if err != nil {
		rand.Read(key[:])
		return key
	}
	p := filepath.Join(dir, "spread.key")
	if data, err := os.ReadFile(p); err == nil && len(data) == len(key) {
		copy(key[:], data)
		return key
	}
	rand.Read(key[:])
	os.WriteFile(p, key[:], 0o600)
	return key
}

func usable(s Settings) bool { return s.Oblivious || len(s.Selection) > 0 }

func buildPool(s Settings) []*proxy.Upstream {
	fallback := upstream.PlainResolver(sysdns.OriginalServers())
	var ups []*proxy.Upstream
	if s.Oblivious {
		relays, targets := catalog.Oblivious()
		var via []upstream.Relay
		for _, r := range relays {
			via = append(via, upstream.Relay{URL: r.URL, Bootstrap: r.Bootstrap})
		}
		for _, t := range targets {
			ups = append(ups, &proxy.Upstream{
				Key:    "oblivious:" + t.ID,
				Label:  t.Name,
				Client: upstream.New(upstream.Spec{ODoH: t.ODoH, Bootstrap: t.Bootstrap, Relays: via}, fallback),
			})
		}
		return ups
	}
	prefer := ""
	if s.Protocol != "auto" {
		prefer = s.Protocol
	}
	for _, k := range s.Selection {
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
				tmp.SetPool(buildPool(Load()), proxy.ModePriority)
				if tmp.Reaches(testQuery()) {
					online = 1
				}
				tmp.SetPool(nil, proxy.ModePriority)
			}
		}
		return online == 1
	}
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

// Recover puts the system resolver back if an earlier run ended without
// doing so. A leftover backup means exactly that, unless a forwarder is
// answering right now: then another copy is live and the settings are in use.
// It reports whether there was anything to put back.
func (e *Engine) Recover() bool {
	if !sysdns.Pending() || forwarderAnswering() {
		return false
	}
	dropped, err := sysdns.Restore(deadCheck(nil))
	if err != nil {
		return false
	}
	e.mu.Lock()
	e.recovered = true
	e.replaced = strings.Join(dropped, ", ")
	e.mu.Unlock()
	return true
}

// Connect starts the forwarder, checks that the chosen resolvers answer, and
// only then points the system resolver at it.
func (e *Engine) Connect(s Settings) error {
	return e.start(s, "")
}

// Serve starts the forwarder on addr and leaves the system resolver alone:
// for a machine whose DNS is set by hand, or one that answers for others.
func (e *Engine) Serve(s Settings, addr string) error {
	return e.start(s, addr)
}

func (e *Engine) start(s Settings, addr string) error {
	s = Valid(s)
	if !usable(s) {
		return errors.New("E_PICK_ONE")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.server != nil {
		return nil
	}
	srv := proxy.New()
	srv.SetSecret(spreadKey())
	srv.SetPool(buildPool(s), s.Mode)
	var ip string
	var port int
	var err error
	if addr != "" {
		ip, port, err = srv.StartAt(addr)
	} else {
		ip, port, err = srv.Start()
	}
	if err != nil {
		return err
	}
	if resp, _ := srv.Resolve(testQuery()); resp == nil {
		srv.Stop()
		return errors.New("E_NO_ANSWER")
	}
	if addr == "" {
		if err := sysdns.Apply(ip, port); err != nil {
			srv.Stop()
			return err
		}
		e.warning = sysdns.Check(ip)
		go e.watchBypass(srv, ip)
	}
	e.server = srv
	e.system = addr == ""
	e.replaced = ""
	e.listen = net.JoinHostPort(ip, fmt.Sprint(port))
	e.since = time.Now()
	return nil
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
func (e *Engine) watchBypass(srv *proxy.Server, ip string) {
	wait := 3 * time.Second
	for {
		time.Sleep(wait)
		wait = 20 * time.Second
		e.mu.Lock()
		live := e.server == srv
		e.mu.Unlock()
		if !live {
			return
		}
		ok := reaches(srv) || reaches(srv)
		warning := sysdns.Check(ip)
		if !ok && warning == "" {
			warning = "W_BYPASS"
		}
		e.mu.Lock()
		if e.server == srv {
			e.warning = warning
		}
		e.mu.Unlock()
	}
}

// Disconnect restores the system resolver and stops the forwarder.
func (e *Engine) Disconnect() error {
	e.mu.Lock()
	srv := e.server
	if srv == nil {
		e.mu.Unlock()
		return nil
	}
	if e.system {
		dropped, err := sysdns.Restore(deadCheck(srv))
		if err != nil {
			// Keep forwarding: the system still points at us.
			e.mu.Unlock()
			return err
		}
		e.replaced = strings.Join(dropped, ", ")
	}
	e.server = nil
	e.listen, e.warning = "", ""
	e.mu.Unlock()
	srv.Stop()
	return nil
}

func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := Status{Recovered: e.recovered, Replaced: e.replaced}
	st.Stats.Upstreams = []proxy.UpstreamStats{}
	if e.server != nil {
		st.Connected = true
		st.Listen = e.listen
		st.Warning = e.warning
		st.Since = e.since
		st.Stats = e.server.Snapshot()
	}
	return st
}

// Probe measures every resolver in the catalog over each protocol it offers.
func Probe() []ProbeResult {
	fallback := upstream.PlainResolver(sysdns.OriginalServers())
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
