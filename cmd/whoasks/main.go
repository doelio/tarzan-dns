// whoasks tells a web page which DNS resolver a visitor's device uses.
//
// The page makes the browser look up a random name under a zone this program
// is authoritative for. The lookup arrives here from the visitor's resolver,
// not from the visitor, so its source address says whose resolver it is. The
// page then asks over HTTP which addresses asked for its name.
//
//	whoasks -zone ask.tarzandns.eu -ns whoasks.tarzandns.eu -dns :53 -http 127.0.0.1:8053
//
// In the parent zone: an A record for the -ns name pointing at this machine,
// and an NS record delegating -zone to it. HTTPS for the -http side is left to
// a reverse proxy.
//
// Nothing is written to disk and nothing is logged per lookup. A name and the
// resolver addresses that asked for it are held in memory for three minutes.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

const (
	keep      = 3 * time.Minute
	maxTokens = 200_000
	maxPerTok = 12
	maxNets   = 50_000
)

// The operators the site has pages about, by the network their resolvers
// answer from. Quad9 also answers from partner networks, which cannot be told
// apart from anything else hosted there.
var operators = map[int]string{
	13335: "cloudflare",
	36692: "opendns",
	19281: "quad9",
	42:    "quad9",
	715:   "quad9", // WoodyNet (PCH), which carries much of Quad9's traffic
	15169: "google",
}

// The address blocks those operators hold outright, so the common cases need
// no lookup: Cloudflare's published list, and Cisco OpenDNS's allocations.
var blocks = map[int][]netip.Prefix{
	13335: prefixes("173.245.48.0/20 103.21.244.0/22 103.22.200.0/22 103.31.4.0/22 141.101.64.0/18 108.162.192.0/18 190.93.240.0/20 188.114.96.0/20 197.234.240.0/22 198.41.128.0/17 162.158.0.0/15 104.16.0.0/13 104.24.0.0/14 172.64.0.0/13 131.0.72.0/22 2400:cb00::/32 2606:4700::/32 2803:f800::/32 2405:b500::/32 2405:8100::/32 2a06:98c0::/29 2c0f:f248::/32"),
	36692: prefixes("208.67.216.0/21 208.69.32.0/21 67.215.64.0/19 146.112.0.0/16 2a04:e4c0::/29"),
}
var blockNames = map[int]string{13335: "Cloudflare, Inc.", 36692: "Cisco OpenDNS, LLC"}

func prefixes(list string) (out []netip.Prefix) {
	for _, p := range strings.Fields(list) {
		out = append(out, netip.MustParsePrefix(p))
	}
	return
}

func known(ip netip.Addr) (Network, bool) {
	for asn, list := range blocks {
		for _, p := range list {
			if p.Contains(ip) {
				return Network{ASN: asn, Name: blockNames[asn]}, true
			}
		}
	}
	return Network{}, false
}

// Network is what is known about the network one resolver address is in.
type Network struct {
	ASN  int    `json:"asn,omitempty"`
	Name string `json:"net,omitempty"`
	CC   string `json:"cc,omitempty"`
}

type Seen struct {
	IP string `json:"ip"`
	Network
	Operator string `json:"op,omitempty"`
}

type entry struct {
	at  time.Time
	ips []netip.Addr
}

type server struct {
	zone, ns string // fully qualified, lower case
	origins  map[string]bool
	lookup   func(netip.Addr) Network

	mu     sync.Mutex
	tokens map[string]*entry
	nets   map[netip.Addr]Network
	asking map[netip.Addr]chan struct{}
}

func newServer(zone, ns string, origins []string) *server {
	s := &server{
		zone:    dns.Fqdn(strings.ToLower(zone)),
		ns:      dns.Fqdn(strings.ToLower(ns)),
		origins: map[string]bool{},
		lookup:  cymru,
		tokens:  map[string]*entry{},
		nets:    map[netip.Addr]Network{},
		asking:  map[netip.Addr]chan struct{}{},
	}
	for _, o := range origins {
		if o = strings.TrimSpace(o); o != "" {
			s.origins[o] = true
		}
	}
	return s
}

// A page's name is one label: a random token, then optionally a dash and a
// counter so one check can ask several times without hitting a cache.
var label = regexp.MustCompile(`^([a-z0-9]{12,32})(-[a-z0-9]{1,4})?$`)

func (s *server) note(token string, from netip.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.tokens[token]
	if e == nil {
		if len(s.tokens) >= maxTokens {
			// Full: make room by dropping a tenth, whichever the map gives up first.
			n := maxTokens / 10
			for k := range s.tokens {
				delete(s.tokens, k)
				if n--; n == 0 {
					break
				}
			}
		}
		e = &entry{at: time.Now()}
		s.tokens[token] = e
	}
	for _, ip := range e.ips {
		if ip == from {
			return
		}
	}
	if len(e.ips) < maxPerTok {
		e.ips = append(e.ips, from)
	}
}

func (s *server) sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := time.Now().Add(-keep)
	for k, e := range s.tokens {
		if e.at.Before(old) {
			delete(s.tokens, k)
		}
	}
}

func (s *server) soa() dns.RR {
	return &dns.SOA{
		Hdr: dns.RR_Header{Name: s.zone, Rrtype: dns.TypeSOA, Class: dns.ClassINET, Ttl: 60},
		Ns:  s.ns, Mbox: "hostmaster." + s.zone,
		Serial: 1, Refresh: 3600, Retry: 600, Expire: 86400, Minttl: 5,
	}
}

func (s *server) ServeDNS(w dns.ResponseWriter, r *dns.Msg) {
	m := new(dns.Msg)
	m.SetReply(r)
	if r.Opcode != dns.OpcodeQuery || len(r.Question) != 1 || r.Question[0].Qclass != dns.ClassINET {
		m.Rcode = dns.RcodeRefused
		w.WriteMsg(m)
		return
	}
	q := r.Question[0]
	name := strings.ToLower(q.Name)
	if !dns.IsSubDomain(s.zone, name) {
		m.Rcode = dns.RcodeRefused
		w.WriteMsg(m)
		return
	}
	m.Authoritative = true
	if name == s.zone {
		switch q.Qtype {
		case dns.TypeSOA:
			m.Answer = []dns.RR{s.soa()}
		case dns.TypeNS:
			m.Answer = []dns.RR{&dns.NS{Hdr: dns.RR_Header{Name: s.zone, Rrtype: dns.TypeNS, Class: dns.ClassINET, Ttl: 3600}, Ns: s.ns}}
		default:
			m.Ns = []dns.RR{s.soa()}
		}
		w.WriteMsg(m)
		return
	}
	// Every name below the zone does not exist. The answer is the same
	// whatever was asked, and no larger than a referral, so there is nothing
	// here to aim at a third party.
	if got := label.FindStringSubmatch(strings.TrimSuffix(name, "."+s.zone)); got != nil {
		if ap, err := netip.ParseAddrPort(w.RemoteAddr().String()); err == nil {
			s.note(got[1], ap.Addr().Unmap())
		}
	}
	m.Rcode = dns.RcodeNameError
	m.Ns = []dns.RR{s.soa()}
	w.WriteMsg(m)
}

// network returns what is known about ip's network. An address outside the
// known blocks is looked up once, in the background: the caller waits a
// moment for it and otherwise gets nothing yet, and the page's next poll
// finds the answer waiting.
func (s *server) network(ip netip.Addr) Network {
	if n, ok := known(ip); ok {
		return n
	}
	s.mu.Lock()
	n, ok := s.nets[ip]
	wait := s.asking[ip]
	if !ok && wait == nil {
		wait = make(chan struct{})
		s.asking[ip] = wait
		go func() {
			n := s.lookup(ip)
			s.mu.Lock()
			if len(s.nets) >= maxNets {
				s.nets = map[netip.Addr]Network{}
			}
			if n.ASN != 0 { // a failed lookup is tried again next time
				s.nets[ip] = n
			}
			delete(s.asking, ip)
			s.mu.Unlock()
			close(wait)
		}()
	}
	s.mu.Unlock()
	if ok {
		return n
	}
	select {
	case <-wait:
	case <-time.After(1200 * time.Millisecond):
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nets[ip]
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); s.origins[o] {
		w.Header().Set("Access-Control-Allow-Origin", o)
		w.Header().Set("Vary", "Origin")
	}
	w.Header().Set("Cache-Control", "no-store")
	token, ok := strings.CutPrefix(r.URL.Path, "/seen/")
	if r.Method != http.MethodGet || !ok || !label.MatchString(token) || strings.Contains(token, "-") {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	var ips []netip.Addr
	if e := s.tokens[token]; e != nil {
		ips = append(ips, e.ips...)
	}
	s.mu.Unlock()

	seen := make([]Seen, len(ips))
	var wg sync.WaitGroup
	for i, ip := range ips {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n := s.network(ip)
			seen[i] = Seen{IP: ip.String(), Network: n, Operator: operators[n.ASN]}
		}()
	}
	wg.Wait()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"seen": seen})
}

// cymru asks Team Cymru's IP-to-ASN service, over DNS, which network an
// address is announced by and what that network is called. It sends the
// resolver's address, never the visitor's.
func cymru(ip netip.Addr) Network {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	rev, err := dns.ReverseAddr(ip.String())
	if err != nil {
		return Network{}
	}
	zone := "origin.asn.cymru.com"
	if ip.Is6() {
		rev, zone = strings.TrimSuffix(rev, "ip6.arpa."), "origin6.asn.cymru.com"
	} else {
		rev = strings.TrimSuffix(rev, "in-addr.arpa.")
	}
	// "13335 | 172.68.185.0/24 | US | arin | 2015-02-25"
	origin := txtFields(ctx, rev+zone)
	if len(origin) < 3 {
		return Network{}
	}
	asn, err := strconv.Atoi(strings.Fields(origin[0] + " x")[0])
	if err != nil {
		return Network{}
	}
	n := Network{ASN: asn, CC: origin[2]}
	// "13335 | US | arin | 2010-07-14 | CLOUDFLARENET, US"
	if as := txtFields(ctx, fmt.Sprintf("AS%d.asn.cymru.com", asn)); len(as) >= 5 {
		n.Name = tidy(as[4])
	}
	return n
}

func txtFields(ctx context.Context, name string) []string {
	txt, err := net.DefaultResolver.LookupTXT(ctx, name)
	if err != nil || len(txt) == 0 {
		return nil
	}
	f := strings.Split(txt[0], "|")
	for i := range f {
		f[i] = strings.TrimSpace(f[i])
	}
	return f
}

// tidy turns a registry name such as "PROXIMUS-ISP-AS - Proximus NV, BE" into
// the part a person would recognise: "Proximus NV".
func tidy(s string) string {
	if i := strings.LastIndex(s, ","); i > 0 && len(s)-i <= 4 {
		s = s[:i]
	}
	if _, after, ok := strings.Cut(s, " - "); ok {
		s = after
	}
	// "Jane Doe trading as _ACME_" is the registry's way of writing ACME.
	if _, after, ok := strings.Cut(s, " trading as "); ok {
		s = strings.Trim(after, "_ ")
	}
	return strings.TrimSpace(s)
}

func main() {
	zone := flag.String("zone", "ask.tarzandns.eu", "the zone this server answers for")
	ns := flag.String("ns", "whoasks.tarzandns.eu", "this server's own name, as the parent zone's NS record gives it")
	dnsAddr := flag.String("dns", ":53", "address for DNS, UDP and TCP")
	httpAddr := flag.String("http", "127.0.0.1:8053", "address for the HTTP side")
	origins := flag.String("origins", "https://tarzandns.eu", "comma-separated web origins allowed to read results")
	flag.Parse()

	s := newServer(*zone, *ns, strings.Split(*origins, ","))
	go func() {
		for range time.Tick(30 * time.Second) {
			s.sweep()
		}
	}()
	for _, proto := range []string{"udp", "tcp"} {
		srv := &dns.Server{Addr: *dnsAddr, Net: proto, Handler: s}
		go func() { log.Fatal(srv.ListenAndServe()) }()
	}
	log.Printf("whoasks: %s on %s, results on http://%s/seen/<token>", s.zone, *dnsAddr, *httpAddr)
	web := &http.Server{Addr: *httpAddr, Handler: s, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(web.ListenAndServe())
}
