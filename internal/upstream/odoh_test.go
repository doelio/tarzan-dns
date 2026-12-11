package upstream

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hpke"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestPrepare(t *testing.T) {
	for _, name := range []string{"a.example.", "a-rather-longer-name-than-most.subdomain.example.org."} {
		m := new(dns.Msg)
		m.SetQuestion(name, dns.TypeAAAA)
		m.SetEdns0(4096, true)
		m.IsEdns0().Option = append(m.IsEdns0().Option, &dns.EDNS0_COOKIE{Code: dns.EDNS0COOKIE, Cookie: "0123456789abcdef"})
		q := prepare(m)
		wire, err := q.Pack()
		if err != nil {
			t.Fatal(err)
		}
		if len(wire)%padBlock != 0 {
			t.Errorf("%s: %d bytes, not a multiple of %d", name, len(wire), padBlock)
		}
		opt := q.IsEdns0()
		if opt == nil || !opt.Do() {
			t.Fatalf("%s: the DNSSEC flag was lost", name)
		}
		var subnet *dns.EDNS0_SUBNET
		for _, o := range opt.Option {
			switch v := o.(type) {
			case *dns.EDNS0_SUBNET:
				subnet = v
			case *dns.EDNS0_COOKIE:
				t.Errorf("%s: the asking program's cookie was passed on", name)
			}
		}
		if subnet == nil || subnet.SourceNetmask != 0 {
			t.Errorf("%s: no client-subnet opt-out", name)
		}
	}
}

func TestTidy(t *testing.T) {
	answer := func() *dns.Msg {
		m := new(dns.Msg)
		m.SetEdns0(1232, false)
		m.IsEdns0().Option = []dns.EDNS0{&dns.EDNS0_PADDING{Padding: make([]byte, 20)}, &dns.EDNS0_NSID{Code: dns.EDNS0NSID}}
		return m
	}
	m := answer()
	tidy(m, false)
	if m.IsEdns0() != nil {
		t.Error("options record left in an answer to a query that had none")
	}
	m = answer()
	tidy(m, true)
	if opt := m.IsEdns0(); opt == nil || len(opt.Option) != 1 {
		t.Errorf("want the options record with padding removed, got %v", opt)
	}
}

// The seal and the opening of the reply, against a key made here, with the
// resolver's half of RFC 9230 played by the test.
func TestODoHRoundTrip(t *testing.T) {
	priv, _ := ecdh.X25519().GenerateKey(rand.Reader)
	contents := binary.BigEndian.AppendUint16(nil, kemX25519)
	contents = binary.BigEndian.AppendUint16(contents, kdfSHA256)
	contents = binary.BigEndian.AppendUint16(contents, aeadAES128)
	contents = lengthPrefixed(contents, priv.PublicKey().Bytes())
	config := lengthPrefixed(binary.BigEndian.AppendUint16(nil, odohVersion), contents)
	key, err := parseODoHConfigs(lengthPrefixed(nil, config))
	if err != nil {
		t.Fatal(err)
	}

	query := []byte("a question")
	msg, open, err := sealODoH(key, query)
	if err != nil {
		t.Fatal(err)
	}

	// The resolver: open the query, seal an answer to it.
	if msg[0] != odohQuery || !bytes.Equal(msg[3:3+len(key.id)], key.id) {
		t.Fatal("the query does not name the key it is sealed to")
	}
	sealed := msg[3+len(key.id)+2:]
	hk, _ := hpke.NewDHKEMPrivateKey(priv)
	rcpt, err := hpke.NewRecipient(sealed[:32], hk, hpke.HKDFSHA256(), hpke.AES128GCM(), []byte("odoh query"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := rcpt.Open(msg[:3+len(key.id)], sealed[32:])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(plain[2:2+len(query)], query) {
		t.Fatalf("the resolver read %q", plain)
	}
	secret, _ := rcpt.Export("odoh response", odohKeyLen)
	nonce := make([]byte, 16)
	rand.Read(nonce)
	prk, _ := hkdf.Extract(sha256.New, secret, lengthPrefixed(append([]byte{}, plain...), nonce))
	k, _ := hkdf.Expand(sha256.New, prk, "odoh key", odohKeyLen)
	iv, _ := hkdf.Expand(sha256.New, prk, "odoh nonce", odohNonce)
	block, _ := aes.NewCipher(k)
	gcm, _ := cipher.NewGCM(block)
	aad := lengthPrefixed([]byte{odohResponse}, nonce)
	answer := lengthPrefixed(lengthPrefixed(nil, []byte("an answer")), nil)
	reply := lengthPrefixed(append([]byte{}, aad...), gcm.Seal(nil, iv, answer, aad))

	got, err := open(reply)
	if err != nil || string(got) != "an answer" {
		t.Fatalf("opened %q, %v", got, err)
	}
	reply[len(reply)-1] ^= 1
	if _, err := open(reply); err == nil {
		t.Error("a tampered reply was accepted")
	}
	if _, err := parseODoHConfigs([]byte{0, 1, 2}); err == nil {
		t.Error("a malformed key list was accepted")
	}
}

func TestODoHLive(t *testing.T) {
	if testing.Short() {
		t.Skip("needs the network")
	}
	relays := []Relay{
		{URL: "https://odoh-relay.numa.rs/relay", Bootstrap: []string{"178.104.229.30"}},
		{URL: "https://odoh-relay.sh2o.link/proxy", Bootstrap: []string{"161.22.44.208"}},
	}
	targets := map[string][]string{
		"https://fra01.dnscry.pt/dns-query": {"45.82.120.61"},
		"https://ams01.dnscry.pt/dns-query": {"198.140.141.46"},
	}
	for target, boot := range targets {
		for _, relay := range relays {
			c := New(Spec{ODoH: target, Bootstrap: boot, Relays: []Relay{relay}}, nil)
			m := new(dns.Msg)
			m.SetQuestion("example.com.", dns.TypeA)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			start := time.Now()
			out, err := c.Exchange(ctx, m, ProtoODoH)
			first := time.Since(start)
			start = time.Now()
			if err == nil {
				out, err = c.Exchange(ctx, m, ProtoODoH)
			}
			cancel()
			c.Close()
			if err != nil {
				t.Errorf("%s via %s: %v", target, relay.URL, err)
				continue
			}
			t.Logf("%s via %s: %d answers, first %v, then %v", target, relay.URL, len(out.Answer), first.Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
		}
	}
}
