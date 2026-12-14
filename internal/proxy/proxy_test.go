package proxy

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"

	"tarzandns/internal/catalog"
	"tarzandns/internal/upstream"
)

func live(t *testing.T, key string) *Upstream {
	t.Helper()
	p, v, ok := catalog.Find(key)
	if !ok {
		t.Fatalf("unknown key %s", key)
	}
	return &Upstream{Key: key, Label: p.Name, Client: upstream.New(
		upstream.Spec{DoH: v.DoH, DoTHost: v.DoTHost, DoQ: v.DoQ, Bootstrap: v.Bootstrap}, nil)}
}

// dead is a resolver whose only address refuses connections.
func dead() *Upstream {
	return &Upstream{Key: "dead", Label: "dead", Client: upstream.New(
		upstream.Spec{DoH: "https://dead.invalid/dns-query", DoTHost: "dead.invalid", Bootstrap: []string{"192.0.2.1"}}, nil)}
}

func ask(name string) *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), dns.TypeA)
	return m
}

func TestCatalogKeysUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range catalog.All() {
		for _, v := range p.Variants {
			k := p.ID + ":" + v.ID
			if seen[k] {
				t.Errorf("duplicate key %s", k)
			}
			seen[k] = true
			if v.DoH == "" && v.DoTHost == "" {
				t.Errorf("%s has no encrypted endpoint", k)
			}
			if len(v.Bootstrap) == 0 {
				t.Errorf("%s has no bootstrap address", k)
			}
		}
	}
}

// A dead first resolver must not stop answers, and must not cost a timeout.
func TestFailoverPastDeadResolver(t *testing.T) {
	if testing.Short() {
		t.Skip("needs network")
	}
	s := New()
	d := dead()
	s.SetPool([]*Upstream{d, live(t, "dnssb:unfiltered")}, ModePriority)

	start := time.Now()
	resp, src := s.Resolve(ask("example.com"))
	if resp == nil || len(resp.Answer) == 0 {
		t.Fatalf("no answer through failover (source %q)", src)
	}
	if src != "DNS.SB" {
		t.Errorf("answer came from %q, want DNS.SB", src)
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Errorf("failover took %v, hedging should keep it well under 2s", el)
	}

	// Once the dead resolver's attempt has failed it goes on cool-down and
	// later queries skip it without the hedge delay.
	time.Sleep(attemptLimit*2 + 500*time.Millisecond)
	if st := s.Snapshot(); st.Upstreams[0].Healthy {
		t.Errorf("dead resolver still marked healthy: %+v", st.Upstreams[0])
	}
	start = time.Now()
	if resp, _ := s.Resolve(ask("example.org")); resp == nil {
		t.Fatal("no answer on second query")
	}
	if el := time.Since(start); el > hedgeAfter {
		t.Errorf("second query took %v, expected the dead resolver to be skipped", el)
	}
}

func TestAllDeadFails(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	s := New()
	s.SetPool([]*Upstream{dead()}, ModePriority)
	if resp, src := s.Resolve(ask("example.com")); resp != nil || src != "failed" {
		t.Errorf("expected failure, got %v from %q", resp, src)
	}
	if st := s.Snapshot(); st.Failures != 1 {
		t.Errorf("failures = %d, want 1", st.Failures)
	}
}

func TestCacheServesRepeat(t *testing.T) {
	if testing.Short() {
		t.Skip("needs network")
	}
	s := New()
	s.SetPool([]*Upstream{live(t, "ffmuc:unfiltered")}, ModePriority)
	if resp, _ := s.Resolve(ask("wikipedia.org")); resp == nil {
		t.Fatal("no answer")
	}
	if _, src := s.Resolve(ask("WIKIPEDIA.org")); src != "cache" {
		t.Errorf("repeat came from %q, want cache", src)
	}
}

// The real listener: binds the port the system resolver will use and
// answers a plain DNS query on loopback over UDP and TCP.
func TestStartServesOnLoopback(t *testing.T) {
	if testing.Short() {
		t.Skip("needs network and a free DNS port")
	}
	s := New()
	s.SetPool([]*Upstream{live(t, "ledns:unfiltered")}, ModePriority)
	ip, port, err := s.Start()
	if err != nil && strings.Contains(err.Error(), "address already in use") {
		t.Skip("DNS port is taken, probably by a running tarzanDNS")
	}
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer s.Stop()
	t.Logf("listening on %s:%d (loopback-only filter: %v)", ip, port, s.loopbackOnly)
	addr := net.JoinHostPort(ip, fmt.Sprint(port))
	for _, network := range []string{"udp", "tcp"} {
		c := &dns.Client{Net: network, Timeout: 5 * time.Second}
		r, _, err := c.Exchange(ask("example.com"), addr)
		if err != nil {
			t.Fatalf("%s query: %v", network, err)
		}
		if len(r.Answer) == 0 {
			t.Errorf("%s query returned no answers", network)
		}
	}
	if st := s.Snapshot(); st.Queries != 2 || st.Active != "ledns:unfiltered" {
		t.Errorf("stats: %d queries, active %q; want 2 and ledns:unfiltered", st.Queries, st.Active)
	}
}

// A preferred protocol is the one actually used.
func TestPreferredProtocolIsUsed(t *testing.T) {
	if testing.Short() {
		t.Skip("needs network")
	}
	for _, proto := range []string{upstream.ProtoDoQ, upstream.ProtoDoT, upstream.ProtoDoH} {
		s := New()
		u := live(t, "adguard:unfiltered")
		u.Prefer = proto
		u.warm() // SetPool does this in the background; run it first here
		s.SetPool([]*Upstream{u}, ModePriority)
		if resp, _ := s.Resolve(ask("example.net")); resp == nil || len(resp.Answer) == 0 {
			t.Fatalf("%s: no answer", proto)
		}
		if got := s.Snapshot().Upstreams[0].Proto; got != proto {
			t.Errorf("answered over %q, want %q", got, proto)
		}
		s.Stop()
	}
}

// Automatic mode settles on some working protocol.
func TestAutomaticProtocolSettles(t *testing.T) {
	if testing.Short() {
		t.Skip("needs network")
	}
	u := live(t, "dnsbunker:default")
	u.warm()
	u.mu.Lock()
	got := u.lastProto
	u.mu.Unlock()
	if got == "" {
		t.Fatal("no protocol settled")
	}
	t.Logf("settled on %s", got)
}

func TestProbeIsAnsweredLocally(t *testing.T) {
	s := New()
	q := new(dns.Msg)
	q.SetQuestion("AbC123"+ProbeSuffix, dns.TypeA)
	resp, _ := s.Resolve(q)
	if resp == nil || resp.Rcode != dns.RcodeNameError {
		t.Fatalf("probe got %v, want NXDOMAIN", resp)
	}
	if !s.SawProbe("abc123.probe.tarzandns.eu") {
		t.Fatal("probe was not recorded")
	}
	if s.SawProbe("abc123.probe.tarzandns.eu") {
		t.Fatal("probe was not forgotten after being read")
	}
}

// plain is a DNS server on a loopback port that answers every A question
// with addr and counts what it is asked.
func plain(t *testing.T, addr string) (server string, asked func() []string) {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var names []string
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		mu.Lock()
		names = append(names, r.Question[0].Name)
		mu.Unlock()
		m := new(dns.Msg)
		m.SetReply(r)
		rr, _ := dns.NewRR(fmt.Sprintf("%s 60 IN A %s", r.Question[0].Name, addr))
		m.Answer = append(m.Answer, rr)
		w.WriteMsg(m)
	})}
	go srv.ActivateAndServe()
	t.Cleanup(func() { srv.Shutdown() })
	return pc.LocalAddr().String(), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string{}, names...)
	}
}

// Names on the direct list, and names under them, go to the network's own
// server and nowhere else; every other name goes to the resolver set.
func TestDirectNamesGoToTheNetwork(t *testing.T) {
	server, asked := plain(t, "10.1.2.3")
	s := New()
	s.SetPool([]*Upstream{dead()}, ModePriority)
	s.SetDirect([]string{"corp.example", "lan"}, func() []string { return []string{"127.0.0.1:1", server} })
	defer s.Stop()

	for _, name := range []string{"wiki.corp.example", "CORP.example", "printer.lan"} {
		resp, from := s.Resolve(ask(name))
		if resp == nil || from != "network" || len(resp.Answer) != 1 {
			t.Fatalf("%s: answer %v from %q, want one from the network", name, resp, from)
		}
	}
	if got := len(asked()); got != 3 {
		t.Errorf("the network's server was asked %d times, want 3", got)
	}
	// Not under a listed name, although it ends in the same letters.
	if resp, from := s.Resolve(ask("notcorp.example")); resp != nil || from == "network" {
		t.Errorf("notcorp.example was answered from %q, want it left to the (dead) resolvers", from)
	}
	if got := len(asked()); got != 3 {
		t.Errorf("the network's server saw a name that is not on the list: %v", asked())
	}
	if st := s.Snapshot(); st.Direct != 3 {
		t.Errorf("Direct = %d, want 3", st.Direct)
	}
}

func TestDirectWithoutNetworkServerFails(t *testing.T) {
	s := New()
	s.SetDirect([]string{"lan"}, func() []string { return nil })
	if resp, from := s.Resolve(ask("printer.lan")); resp != nil || from != "failed" {
		t.Errorf("got %v from %q, want a failure", resp, from)
	}
}
