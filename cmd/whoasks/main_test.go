package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/miekg/dns"
)

func start(t *testing.T) (*server, string) {
	t.Helper()
	s := newServer("ask.example", "ns.example", []string{"https://site.example"})
	s.lookup = func(netip.Addr) Network { return Network{ASN: 13335, Name: "Cloudflare, Inc.", CC: "US"} }
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: s}
	go srv.ActivateAndServe()
	t.Cleanup(func() { srv.Shutdown() })
	return s, pc.LocalAddr().String()
}

func ask(t *testing.T, addr, name string, qtype uint16) *dns.Msg {
	t.Helper()
	m := new(dns.Msg)
	m.SetQuestion(name, qtype)
	r, _, err := new(dns.Client).Exchange(m, addr)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func seen(t *testing.T, s *server, token, origin string) (*httptest.ResponseRecorder, []Seen) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/seen/"+token, nil)
	req.Header.Set("Origin", origin)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var body struct{ Seen []Seen }
	json.Unmarshal(rec.Body.Bytes(), &body)
	return rec, body.Seen
}

func TestLookupIsRecordedAndReported(t *testing.T) {
	s, addr := start(t)
	// Asked twice, in mixed case as resolvers do: one resolver address on record.
	for _, name := range []string{"abcdef012345-0.ask.example.", "AbCdEf012345-1.ASK.example."} {
		if r := ask(t, addr, name, dns.TypeA); r.Rcode != dns.RcodeNameError || !r.Authoritative {
			t.Fatalf("%s: rcode %d, authoritative %v", name, r.Rcode, r.Authoritative)
		}
	}
	rec, got := seen(t, s, "abcdef012345", "https://site.example")
	if len(got) != 1 || got[0].IP != "127.0.0.1" || got[0].Operator != "cloudflare" || got[0].ASN != 13335 {
		t.Fatalf("seen = %+v", got)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://site.example" {
		t.Error("the site's origin was not allowed to read the result")
	}
	if rec, _ := seen(t, s, "abcdef012345", "https://elsewhere.example"); rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("another origin was allowed to read the result")
	}
	if _, got := seen(t, s, "zzzzzzzzzzzz", ""); len(got) != 0 {
		t.Errorf("a name nobody asked for has %d resolvers", len(got))
	}
}

func TestZone(t *testing.T) {
	_, addr := start(t)
	if r := ask(t, addr, "ask.example.", dns.TypeNS); len(r.Answer) != 1 || r.Answer[0].(*dns.NS).Ns != "ns.example." {
		t.Errorf("NS answer: %v", r.Answer)
	}
	if r := ask(t, addr, "ask.example.", dns.TypeSOA); len(r.Answer) != 1 {
		t.Errorf("SOA answer: %v", r.Answer)
	}
	// Not a resolver for anything else.
	if r := ask(t, addr, "example.org.", dns.TypeA); r.Rcode != dns.RcodeRefused {
		t.Errorf("a name outside the zone: rcode %d", r.Rcode)
	}
}

func TestNamesThatAreNotTokensAreNotKept(t *testing.T) {
	s, addr := start(t)
	for _, name := range []string{"short.ask.example.", "a.abcdef012345.ask.example.", "abcdef_012345.ask.example."} {
		ask(t, addr, name, dns.TypeA)
	}
	if len(s.tokens) != 0 {
		t.Errorf("kept %d names", len(s.tokens))
	}
}

func TestKnownBlocks(t *testing.T) {
	// Addresses 1.1.1.1 and OpenDNS were seen asking from, December 2026.
	for ip, want := range map[string]string{
		"172.68.185.69": "cloudflare", "2400:cb00:12:1024::a29e:1": "cloudflare",
		"208.69.34.140": "opendns", "2a04:e4c0:10::150": "opendns",
		"5.200.12.233": "", "192.0.2.1": "",
	} {
		n, _ := known(netip.MustParseAddr(ip))
		if got := operators[n.ASN]; got != want {
			t.Errorf("%s: operator %q, want %q", ip, got, want)
		}
	}
}

func TestTidy(t *testing.T) {
	for in, want := range map[string]string{
		"CLOUDFLARENET, US":                                 "CLOUDFLARENET",
		"PROXIMUS-ISP-AS - Proximus NV, BE":                 "Proximus NV",
		"I3DNET - i3D.net B.V, NL":                          "i3D.net B.V",
		"Some Name Without Country":                         "Some Name Without Country",
		"SYNLINQ - Oliver Horscht trading as _SYNLINQ_, DE": "SYNLINQ",
	} {
		if got := tidy(in); got != want {
			t.Errorf("tidy(%q) = %q, want %q", in, got, want)
		}
	}
}
