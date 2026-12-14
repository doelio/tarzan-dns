// Package proxy is the local DNS forwarder. It answers plain DNS on the
// loopback interface and forwards every query, encrypted, to a set of
// upstream resolvers, failing over between them.
package proxy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/publicsuffix"

	"tarzandns/internal/upstream"
)

const (
	ModePriority = "priority" // use the set in order, fail over down the list
	ModeFastest  = "fastest"  // use whichever resolver is answering quickest
	// ModeSpread gives each website to one resolver of the set and keeps it
	// there, so that every resolver sees a share of the lookups and none sees
	// them all.
	ModeSpread = "spread"

	cacheMax     = 5000
	queryLimit   = 5 * time.Second
	attemptLimit = 2 * time.Second
	hedgeAfter   = 400 * time.Millisecond
)

// Upstream is one resolver in the active set.
type Upstream struct {
	Key    string
	Label  string
	Client *upstream.Client
	// Prefer names the protocol to try first. Empty means automatic: the
	// fastest one that works, measured when the set is activated.
	Prefer string

	mu        sync.Mutex
	ewma      float64 // milliseconds
	fails     int
	coolUntil time.Time
	served    uint64
	lastProto string // protocol tried first
	usedProto string // protocol that answered most recently
	lastErr   string
}

type UpstreamStats struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Served  uint64  `json:"served"`
	Ms      float64 `json:"ms"`
	Proto   string  `json:"proto"`
	Healthy bool    `json:"healthy"`
	Error   string  `json:"error"`
}

type Stats struct {
	Queries   uint64 `json:"queries"`
	CacheHits uint64 `json:"cacheHits"`
	Failures  uint64 `json:"failures"`
	// Direct counts the lookups left to the network's own DNS server.
	Direct    uint64          `json:"direct"`
	Upstreams []UpstreamStats `json:"upstreams"`
	// Active is the key of the resolver that answered most recently.
	Active string `json:"active"`
}

type cacheEntry struct {
	msg     *dns.Msg
	stored  time.Time
	expires time.Time
}

type Server struct {
	mu        sync.RWMutex
	upstreams []*Upstream
	mode      string
	secret    [16]byte // keys the split of sites over resolvers in ModeSpread
	// Lookups for the names in direct, and for anything under them, are not
	// encrypted or sent to the resolvers: they go to the DNS servers that
	// network returns, the ones the computer would use without tarzanDNS.
	direct  []string
	network func() []string

	udp, tcp     *dns.Server
	extra        []*dns.Server // IPv6 loopback listeners, where available
	loopbackOnly bool          // listening on the wildcard address; drop other sources

	cmu   sync.Mutex
	cache map[string]cacheEntry

	probes sync.Map

	smu       sync.Mutex
	queries   uint64
	cacheHits uint64
	failures  uint64
	directs   uint64
	active    string
}

// ProbeSuffix marks names the forwarder answers itself (always "no such
// name") and remembers. The app looks one up through the operating system to
// learn whether the system's lookups really arrive here.
const ProbeSuffix = ".probe.tarzandns.eu."

// SawProbe reports whether a lookup for name has arrived, and forgets it.
func (s *Server) SawProbe(name string) bool {
	_, ok := s.probes.LoadAndDelete(strings.ToLower(dns.Fqdn(name)))
	return ok
}

func New() *Server {
	s := &Server{cache: map[string]cacheEntry{}, mode: ModePriority}
	rand.Read(s.secret[:])
	return s
}

// SetSecret fixes the key that decides which resolver gets which site in
// ModeSpread. With the same key a site goes to the same resolver on every
// run, so over the months each resolver still sees only its own share.
// Without one, the split is different on every start.
func (s *Server) SetSecret(key [16]byte) {
	s.mu.Lock()
	s.secret = key
	s.mu.Unlock()
}

// ValidMode returns mode if it is one of the known ones, and ModePriority otherwise.
func ValidMode(mode string) string {
	switch mode {
	case ModeFastest, ModeSpread:
		return mode
	}
	return ModePriority
}

// SetPool replaces the active resolver set. Safe to call while serving.
func (s *Server) SetPool(ups []*Upstream, mode string) {
	mode = ValidMode(mode)
	s.mu.Lock()
	old := s.upstreams
	s.upstreams, s.mode = ups, mode
	s.mu.Unlock()
	keep := map[*upstream.Client]bool{}
	for _, u := range ups {
		keep[u.Client] = true
	}
	for _, u := range old {
		if !keep[u.Client] {
			u.Client.Close()
		}
	}
	s.cmu.Lock()
	s.cache = map[string]cacheEntry{}
	s.cmu.Unlock()
	for _, u := range ups {
		go u.warm()
	}
}

// SetDirect names the domains whose lookups skip the resolver set and go, as
// plain DNS, to the servers that network returns. The names are lower case
// without a trailing dot, as engine.Valid leaves them. Safe to call while
// serving.
func (s *Server) SetDirect(domains []string, network func() []string) {
	s.mu.Lock()
	s.direct, s.network = append([]string{}, domains...), network
	s.mu.Unlock()
}

// isDirect reports whether name is one of the direct domains or under one.
func (s *Server) isDirect(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.direct) == 0 {
		return false
	}
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	for _, d := range s.direct {
		if name == d || strings.HasSuffix(name, "."+d) {
			return true
		}
	}
	return false
}

// resolveDirect passes the query on as it came to the network's own DNS
// servers, in turn, and returns the first answer. Nothing is cached: the
// answer belongs to the network the computer is on at that moment.
func (s *Server) resolveDirect(r *dns.Msg) (*dns.Msg, string) {
	s.mu.RLock()
	network := s.network
	s.mu.RUnlock()
	var servers []string
	if network != nil {
		servers = network()
	}
	var resp *dns.Msg
	for i, server := range servers {
		if i == 3 {
			break
		}
		addr := server
		if _, _, err := net.SplitHostPort(addr); err != nil {
			addr = net.JoinHostPort(addr, "53")
		}
		c := &dns.Client{Timeout: attemptLimit}
		m, _, err := c.Exchange(r.Copy(), addr)
		if err == nil && m != nil && m.Truncated {
			c.Net = "tcp"
			m, _, err = c.Exchange(r.Copy(), addr)
		}
		if err == nil && m != nil {
			resp = m
			break
		}
	}
	s.smu.Lock()
	s.queries++
	s.directs++
	if resp == nil {
		s.failures++
	}
	s.smu.Unlock()
	if resp == nil {
		return nil, "failed"
	}
	return resp, "network"
}

// warm settles which protocol the resolver is used over: the preferred one,
// or in automatic mode the quickest that answers. Until it finishes, queries
// simply try the protocols in their default order.
func (u *Upstream) warm() {
	protos := u.Client.Protocols()
	if u.Prefer != "" {
		for _, p := range protos {
			if p == u.Prefer {
				u.mu.Lock()
				u.lastProto = p
				u.mu.Unlock()
				return
			}
		}
	}
	type timing struct {
		proto string
		took  time.Duration
	}
	results := make(chan timing, len(protos))
	for _, p := range protos {
		go func(p string) {
			m := new(dns.Msg)
			m.SetQuestion("example.com.", dns.TypeA)
			ctx, cancel := context.WithTimeout(context.Background(), 2*attemptLimit)
			defer cancel()
			if _, err := u.Client.Exchange(ctx, m, p); err != nil { // handshake
				results <- timing{p, -1}
				return
			}
			start := time.Now()
			if _, err := u.Client.Exchange(ctx, m, p); err != nil {
				results <- timing{p, -1}
				return
			}
			results <- timing{p, time.Since(start)}
		}(p)
	}
	best := timing{"", -1}
	for range protos {
		if t := <-results; t.took >= 0 && (best.took < 0 || t.took < best.took) {
			best = t
		}
	}
	if best.proto != "" {
		u.mu.Lock()
		u.lastProto = best.proto
		u.mu.Unlock()
	}
}

// Start binds the listener and returns the address the system resolver
// should point at. Port 53 on loopback is tried first; where the OS forbids
// that without privileges it falls back to something it allows.
func (s *Server) Start() (ip string, port int, err error) {
	attempts := []attempt{{"127.0.0.1:53", false}}
	switch runtime.GOOS {
	case "darwin":
		// macOS lets an unprivileged process bind low ports only on the
		// wildcard address. Non-loopback senders are dropped in the handler.
		attempts = append(attempts, attempt{"0.0.0.0:53", true})
	case "linux":
		// systemd-resolved accepts a custom port, so no privileges needed.
		attempts = append(attempts, attempt{"127.0.0.1:5354", false})
	}
	return s.listen(attempts)
}

// StartAt binds the listener on one given address, such as 127.0.0.1:5353 or
// 0.0.0.0:53, and answers whoever can reach it.
func (s *Server) StartAt(addr string) (ip string, port int, err error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, err
	}
	_, port, err = s.listen([]attempt{{addr, false}})
	return host, port, err
}

type attempt struct {
	addr         string
	loopbackOnly bool
}

func (s *Server) listen(attempts []attempt) (ip string, port int, err error) {
	var errs []string
	for _, a := range attempts {
		pc, uerr := net.ListenPacket("udp4", a.addr)
		if uerr != nil {
			errs = append(errs, uerr.Error())
			continue
		}
		ln, terr := net.Listen("tcp4", a.addr)
		if terr != nil {
			pc.Close()
			errs = append(errs, terr.Error())
			continue
		}
		s.loopbackOnly = a.loopbackOnly
		h := dns.HandlerFunc(s.handle)
		s.udp = &dns.Server{PacketConn: pc, Handler: h}
		s.tcp = &dns.Server{Listener: ln, Handler: h}
		go s.udp.ActivateAndServe()
		go s.tcp.ActivateAndServe()
		_, p6, _ := net.SplitHostPort(a.addr)
		if !a.loopbackOnly {
			// Best effort: also answer on ::1, for systems that list an
			// IPv6 resolver alongside the IPv4 one.
			if pc6, err := net.ListenPacket("udp6", "[::1]:"+p6); err == nil {
				srv := &dns.Server{PacketConn: pc6, Handler: h}
				s.extra = append(s.extra, srv)
				go srv.ActivateAndServe()
			}
			if ln6, err := net.Listen("tcp6", "[::1]:"+p6); err == nil {
				srv := &dns.Server{Listener: ln6, Handler: h}
				s.extra = append(s.extra, srv)
				go srv.ActivateAndServe()
			}
		}
		_, p, _ := net.SplitHostPort(a.addr)
		fmt.Sscanf(p, "%d", &port)
		return "127.0.0.1", port, nil
	}
	return "", 0, fmt.Errorf("could not open a local DNS port: %s", strings.Join(errs, "; "))
}

func (s *Server) Stop() {
	if s.udp != nil {
		s.udp.Shutdown()
		s.udp = nil
	}
	if s.tcp != nil {
		s.tcp.Shutdown()
		s.tcp = nil
	}
	for _, e := range s.extra {
		e.Shutdown()
	}
	s.extra = nil
	s.mu.Lock()
	ups := s.upstreams
	s.upstreams = nil
	s.mu.Unlock()
	for _, u := range ups {
		u.Client.Close()
	}
}

func isLoopback(a net.Addr) bool {
	host, _, err := net.SplitHostPort(a.String())
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) handle(w dns.ResponseWriter, r *dns.Msg) {
	defer w.Close()
	if s.loopbackOnly && !isLoopback(w.RemoteAddr()) {
		return
	}
	if len(r.Question) != 1 {
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeFormatError)
		w.WriteMsg(m)
		return
	}
	resp, _ := s.Resolve(r)
	if resp == nil {
		resp = new(dns.Msg)
		resp.SetRcode(r, dns.RcodeServerFailure)
	}
	resp.Id = r.Id
	if _, isUDP := w.RemoteAddr().(*net.UDPAddr); isUDP {
		size := dns.MinMsgSize
		if opt := r.IsEdns0(); opt != nil && int(opt.UDPSize()) > size {
			size = int(opt.UDPSize())
		}
		resp.Truncate(size)
	}
	w.WriteMsg(resp)
}

// Reaches reports whether any resolver in the set answers r right now,
// without consulting or filling the cache.
func (s *Server) Reaches(r *dns.Msg) bool {
	ctx, cancel := context.WithTimeout(context.Background(), queryLimit)
	defer cancel()
	resp, _, err := s.forward(ctx, r)
	return err == nil && resp != nil
}

// Resolve answers one query from cache or the resolver set. The second value
// names where the answer came from; the message is nil if every resolver failed.
func (s *Server) Resolve(r *dns.Msg) (*dns.Msg, string) {
	if len(r.Question) == 1 && strings.HasSuffix(strings.ToLower(r.Question[0].Name), ProbeSuffix) {
		s.probes.Store(strings.ToLower(r.Question[0].Name), true)
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeNameError)
		return m, ""
	}
	if len(r.Question) == 1 && s.isDirect(r.Question[0].Name) {
		return s.resolveDirect(r)
	}
	key := cacheKey(r)
	if m := s.cacheGet(key); m != nil {
		s.smu.Lock()
		s.queries++
		s.cacheHits++
		s.smu.Unlock()
		return m, "cache"
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryLimit)
	defer cancel()
	resp, up, err := s.forward(ctx, r)
	s.smu.Lock()
	s.queries++
	if err != nil {
		s.failures++
	}
	s.smu.Unlock()
	if err != nil {
		return nil, "failed"
	}
	s.cachePut(key, resp)
	s.smu.Lock()
	s.active = up.Key
	s.smu.Unlock()
	return resp, up.Label
}

// site is the part of a name that one website's lookups share: the registered
// domain, so www.example.co.uk and cdn.example.co.uk both give example.co.uk.
func site(name string) string {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	if d, err := publicsuffix.EffectiveTLDPlusOne(name); err == nil {
		return d
	}
	return name
}

// order returns the resolvers to try for a name: healthy ones first (by
// position, by speed, or by the name's own ranking of them), then
// cooling-down ones as a last resort.
func (s *Server) order(name string) []*Upstream {
	s.mu.RLock()
	ups := append([]*Upstream{}, s.upstreams...)
	mode, secret := s.mode, s.secret
	s.mu.RUnlock()
	now := time.Now()
	var healthy, cooling []*Upstream
	for _, u := range ups {
		u.mu.Lock()
		ok := now.After(u.coolUntil)
		u.mu.Unlock()
		if ok {
			healthy = append(healthy, u)
		} else {
			cooling = append(cooling, u)
		}
	}
	switch mode {
	case ModeFastest:
		sort.SliceStable(healthy, func(i, j int) bool { return healthy[i].speed() < healthy[j].speed() })
	case ModeSpread:
		// Each site ranks the resolvers in its own fixed order (rendezvous
		// hashing). Its lookups go to the first; if that one is down they move
		// to the second, and only that site's lookups move.
		d := site(name)
		rank := func(u *Upstream) uint64 {
			h := sha256.New()
			h.Write(secret[:])
			h.Write([]byte(d))
			h.Write([]byte{0})
			h.Write([]byte(u.Key))
			return binary.BigEndian.Uint64(h.Sum(nil))
		}
		for _, list := range [][]*Upstream{healthy, cooling} {
			sort.SliceStable(list, func(i, j int) bool { return rank(list[i]) > rank(list[j]) })
		}
	}
	return append(healthy, cooling...)
}

func (u *Upstream) speed() float64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.ewma // zero until measured, so new resolvers get tried
}

// forward asks the resolvers in order. If the current one has not answered
// within hedgeAfter, the next is asked as well and the first good answer
// wins, so a slow or dead resolver costs a fraction of a second, not a
// timeout. Attempts that lose are left to finish, which is how a dead
// resolver gets noticed and put on cool-down.
func (s *Server) forward(ctx context.Context, r *dns.Msg) (*dns.Msg, *Upstream, error) {
	name := ""
	if len(r.Question) > 0 {
		name = r.Question[0].Name
	}
	ups := s.order(name)
	if len(ups) == 0 {
		return nil, nil, errors.New("no resolvers selected")
	}
	type result struct {
		msg *dns.Msg
		up  *Upstream
		err error
	}
	results := make(chan result, len(ups))
	launched, pending := 0, 0
	launch := func() {
		u := ups[launched]
		launched++
		pending++
		go func() {
			m, err := u.exchange(r)
			results <- result{m, u, err}
		}()
	}
	launch()
	hedge := time.NewTimer(hedgeAfter)
	defer hedge.Stop()
	var lastErr error
	for {
		select {
		case res := <-results:
			pending--
			if res.err == nil {
				return res.msg, res.up, nil
			}
			lastErr = res.err
			if launched < len(ups) {
				launch()
			} else if pending == 0 {
				return nil, nil, lastErr
			}
		case <-hedge.C:
			if launched < len(ups) {
				launch()
				hedge.Reset(hedgeAfter)
			}
		case <-ctx.Done():
			if lastErr == nil {
				lastErr = ctx.Err()
			}
			return nil, nil, lastErr
		}
	}
}

// exchange tries the resolver's protocols in order, each with its own short
// time limit, and records the outcome for health tracking.
func (u *Upstream) exchange(r *dns.Msg) (*dns.Msg, error) {
	protos := u.Client.Protocols()
	u.mu.Lock()
	for i, p := range protos { // the settled protocol goes first
		if p == u.lastProto && i > 0 {
			copy(protos[1:i+1], protos[:i])
			protos[0] = p
		}
	}
	u.mu.Unlock()
	var lastErr error
	for _, p := range protos {
		actx, cancel := context.WithTimeout(context.Background(), attemptLimit)
		start := time.Now()
		resp, err := u.Client.Exchange(actx, r.Copy(), p)
		cancel()
		if err == nil {
			ms := float64(time.Since(start).Microseconds()) / 1000
			u.mu.Lock()
			if u.ewma == 0 {
				u.ewma = ms
			} else {
				u.ewma = 0.8*u.ewma + 0.2*ms
			}
			u.fails, u.lastErr = 0, ""
			if u.lastProto == "" {
				u.lastProto = p
			}
			u.usedProto = p
			u.coolUntil = time.Time{}
			u.served++
			u.mu.Unlock()
			return resp, nil
		}
		lastErr = err
	}
	u.mu.Lock()
	u.fails++
	u.coolUntil = time.Now().Add(time.Duration(1<<min(u.fails, 5)) * time.Second)
	u.lastErr = lastErr.Error()
	u.mu.Unlock()
	return nil, lastErr
}

func cacheKey(r *dns.Msg) string {
	q := r.Question[0]
	do := "0"
	if opt := r.IsEdns0(); opt != nil && opt.Do() {
		do = "1"
	}
	return fmt.Sprintf("%s|%d|%d|%s", strings.ToLower(q.Name), q.Qtype, q.Qclass, do)
}

func (s *Server) cacheGet(key string) *dns.Msg {
	s.cmu.Lock()
	e, ok := s.cache[key]
	if ok && time.Now().After(e.expires) {
		delete(s.cache, key)
		ok = false
	}
	s.cmu.Unlock()
	if !ok {
		return nil
	}
	m := e.msg.Copy()
	age := uint32(time.Since(e.stored).Seconds())
	for _, section := range [][]dns.RR{m.Answer, m.Ns, m.Extra} {
		for _, rr := range section {
			h := rr.Header()
			if h.Rrtype == dns.TypeOPT {
				continue
			}
			if h.Ttl > age {
				h.Ttl -= age
			} else {
				h.Ttl = 1
			}
		}
	}
	return m
}

func (s *Server) cachePut(key string, m *dns.Msg) {
	if m.Truncated || (m.Rcode != dns.RcodeSuccess && m.Rcode != dns.RcodeNameError) {
		return
	}
	ttl := uint32(3600)
	seen := false
	for _, section := range [][]dns.RR{m.Answer, m.Ns} {
		for _, rr := range section {
			seen = true
			if t := rr.Header().Ttl; t < ttl {
				ttl = t
			}
		}
	}
	if !seen {
		ttl = 30
	}
	if len(m.Answer) == 0 && ttl > 300 {
		ttl = 300 // keep negative answers short-lived
	}
	if ttl == 0 {
		return
	}
	now := time.Now()
	s.cmu.Lock()
	if len(s.cache) >= cacheMax {
		for k := range s.cache { // drop an arbitrary tenth
			delete(s.cache, k)
			if len(s.cache) < cacheMax*9/10 {
				break
			}
		}
	}
	s.cache[key] = cacheEntry{msg: m.Copy(), stored: now, expires: now.Add(time.Duration(ttl) * time.Second)}
	s.cmu.Unlock()
}

func (s *Server) Snapshot() Stats {
	s.smu.Lock()
	st := Stats{Queries: s.queries, CacheHits: s.cacheHits, Failures: s.failures, Direct: s.directs, Active: s.active}
	s.smu.Unlock()
	s.mu.RLock()
	ups := append([]*Upstream{}, s.upstreams...)
	s.mu.RUnlock()
	now := time.Now()
	st.Upstreams = []UpstreamStats{}
	for _, u := range ups {
		u.mu.Lock()
		st.Upstreams = append(st.Upstreams, UpstreamStats{
			Key: u.Key, Label: u.Label, Served: u.served, Ms: u.ewma,
			Proto: u.usedProto, Healthy: now.After(u.coolUntil), Error: u.lastErr,
		})
		u.mu.Unlock()
	}
	return st
}
