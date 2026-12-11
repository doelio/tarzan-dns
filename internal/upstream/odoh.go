package upstream

// Oblivious DoH (RFC 9230). The query is encrypted to the resolver's public
// key and handed to a relay run by someone else. The relay sees who is asking
// but cannot read the question; the resolver reads the question but sees it
// arrive from the relay. Neither can link a name to an address, as long as
// the two do not share their logs.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hpke"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/miekg/dns"
)

const (
	ProtoODoH = "ODoH"

	odohVersion  = 0x0001
	odohMessage  = "application/oblivious-dns-message"
	odohQuery    = 0x01
	odohResponse = 0x02
	// The one suite resolvers publish in practice, and the only one accepted
	// here: X25519, HKDF-SHA256, AES-128-GCM.
	kemX25519  = 0x0020
	kdfSHA256  = 0x0001
	aeadAES128 = 0x0001
	odohKeyLen = 16
	odohNonce  = 12
	// The key is fetched again after this long, and at once if the resolver
	// rejects a query sealed to it.
	odohKeyLife = 6 * time.Hour
)

// Relay is a server that passes sealed queries on to a resolver.
type Relay struct {
	URL       string // https://host/path
	Bootstrap []string
}

type odohKey struct {
	id      []byte
	public  hpke.PublicKey
	fetched time.Time
}

// parseODoHConfigs picks the first usable key out of a resolver's published
// ObliviousDoHConfigs and derives its identifier.
func parseODoHConfigs(b []byte) (*odohKey, error) {
	if len(b) < 2 || int(binary.BigEndian.Uint16(b)) != len(b)-2 {
		return nil, errors.New("ODoH: malformed key list")
	}
	for b = b[2:]; len(b) >= 4; {
		version, size := binary.BigEndian.Uint16(b), int(binary.BigEndian.Uint16(b[2:]))
		if len(b) < 4+size {
			break
		}
		contents := b[4 : 4+size]
		b = b[4+size:]
		if version != odohVersion || len(contents) < 8 {
			continue
		}
		kem, kdf, aead := binary.BigEndian.Uint16(contents), binary.BigEndian.Uint16(contents[2:]), binary.BigEndian.Uint16(contents[4:])
		keyLen := int(binary.BigEndian.Uint16(contents[6:]))
		if kem != kemX25519 || kdf != kdfSHA256 || aead != aeadAES128 || len(contents) != 8+keyLen {
			continue
		}
		pub, err := ecdh.X25519().NewPublicKey(contents[8:])
		if err != nil {
			continue
		}
		pk, err := hpke.NewDHKEMPublicKey(pub)
		if err != nil {
			continue
		}
		prk, err := hkdf.Extract(sha256.New, contents, nil)
		if err != nil {
			return nil, err
		}
		id, err := hkdf.Expand(sha256.New, prk, "odoh key id", sha256.Size)
		if err != nil {
			return nil, err
		}
		return &odohKey{id: id, public: pk, fetched: time.Now()}, nil
	}
	return nil, errors.New("ODoH: the resolver publishes no key this client can use")
}

// lengthPrefixed appends b to out behind its two-byte length.
func lengthPrefixed(out, b []byte) []byte {
	return append(binary.BigEndian.AppendUint16(out, uint16(len(b))), b...)
}

// sealODoH wraps a DNS query for the holder of key. It returns the message to
// send and a function that opens the reply to it.
func sealODoH(key *odohKey, query []byte) ([]byte, func(reply []byte) ([]byte, error), error) {
	// No padding here: the query arrives already padded (see prepare).
	plain := lengthPrefixed(nil, query)
	plain = lengthPrefixed(plain, nil)

	enc, sender, err := hpke.NewSender(key.public, hpke.HKDFSHA256(), hpke.AES128GCM(), []byte("odoh query"))
	if err != nil {
		return nil, nil, err
	}
	aad := lengthPrefixed([]byte{odohQuery}, key.id)
	ct, err := sender.Seal(aad, plain)
	if err != nil {
		return nil, nil, err
	}
	msg := lengthPrefixed(append([]byte{}, aad...), append(enc, ct...))

	open := func(reply []byte) ([]byte, error) {
		// message_type, then the response nonce where a query carries the key id, then the sealed answer.
		if len(reply) < 5 || reply[0] != odohResponse {
			return nil, errors.New("ODoH: not a response")
		}
		n := int(binary.BigEndian.Uint16(reply[1:]))
		if len(reply) < 3+n+2 {
			return nil, errors.New("ODoH: short response")
		}
		nonce := reply[3 : 3+n]
		rest := reply[3+n:]
		if int(binary.BigEndian.Uint16(rest)) != len(rest)-2 {
			return nil, errors.New("ODoH: malformed response")
		}
		secret, err := sender.Export("odoh response", odohKeyLen)
		if err != nil {
			return nil, err
		}
		salt := lengthPrefixed(append([]byte{}, plain...), nonce)
		prk, err := hkdf.Extract(sha256.New, secret, salt)
		if err != nil {
			return nil, err
		}
		k, err := hkdf.Expand(sha256.New, prk, "odoh key", odohKeyLen)
		if err != nil {
			return nil, err
		}
		iv, err := hkdf.Expand(sha256.New, prk, "odoh nonce", odohNonce)
		if err != nil {
			return nil, err
		}
		block, err := aes.NewCipher(k)
		if err != nil {
			return nil, err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		out, err := gcm.Open(nil, iv, rest[2:], lengthPrefixed([]byte{odohResponse}, nonce))
		if err != nil {
			return nil, fmt.Errorf("ODoH: could not open the response: %w", err)
		}
		if len(out) < 2 || int(binary.BigEndian.Uint16(out)) > len(out)-2 {
			return nil, errors.New("ODoH: malformed answer")
		}
		return out[2 : 2+int(binary.BigEndian.Uint16(out))], nil
	}
	return msg, open, nil
}

// odohKeyFor returns the resolver's current key, fetching it when there is
// none or it has aged out. That one request goes to the resolver directly: it
// sees this computer's address a few times a day, and no question with it.
func (c *Client) odohKeyFor(ctx context.Context, fresh bool) (*odohKey, error) {
	c.omu.Lock()
	defer c.omu.Unlock()
	if !fresh && c.okey != nil && time.Since(c.okey.fetched) < odohKeyLife {
		return c.okey, nil
	}
	target, err := url.Parse(c.spec.ODoH)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+target.Host+"/.well-known/odohconfigs", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ODoH key: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return nil, err
	}
	key, err := parseODoHConfigs(body)
	if err != nil {
		return nil, err
	}
	c.okey = key
	return key, nil
}

func (c *Client) exchangeODoH(ctx context.Context, m *dns.Msg) (*dns.Msg, error) {
	if c.spec.ODoH == "" || len(c.spec.Relays) == 0 {
		return nil, errors.New("ODoH not supported")
	}
	q := m.Copy()
	q.Id = 0
	wire, err := q.Pack()
	if err != nil {
		return nil, err
	}
	target, err := url.Parse(c.spec.ODoH)
	if err != nil {
		return nil, err
	}
	var lastErr error
	// One retry with a newly fetched key: resolvers rotate theirs.
	for attempt := 0; attempt < 2; attempt++ {
		key, err := c.odohKeyFor(ctx, attempt > 0)
		if err != nil {
			return nil, err
		}
		msg, open, err := sealODoH(key, wire)
		if err != nil {
			return nil, err
		}
		relay := c.relay()
		via := relay.URL + "?targethost=" + url.QueryEscape(target.Host) + "&targetpath=" + url.QueryEscape(target.Path)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, via, bytes.NewReader(msg))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", odohMessage)
		req.Header.Set("Accept", odohMessage)
		req.Header.Set("User-Agent", "")
		resp, err := c.http.Do(req)
		if err != nil {
			c.relayFailed(relay)
			return nil, err
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 65535))
		resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusBadRequest {
			lastErr = fmt.Errorf("ODoH HTTP %d", resp.StatusCode)
			continue // most likely a rotated key
		}
		if resp.StatusCode != http.StatusOK {
			c.relayFailed(relay)
			return nil, fmt.Errorf("ODoH HTTP %d", resp.StatusCode)
		}
		if rerr != nil {
			return nil, rerr
		}
		answer, err := open(body)
		if err != nil {
			lastErr = err
			continue
		}
		out := new(dns.Msg)
		if err := out.Unpack(answer); err != nil {
			return nil, fmt.Errorf("ODoH reply: %w", err)
		}
		out.Id = m.Id
		return out, nil
	}
	return nil, lastErr
}

// relay returns the relay in use. It stays the same until it fails, so that
// one relay, not all of them, learns this computer's address.
func (c *Client) relay() Relay {
	c.omu.Lock()
	defer c.omu.Unlock()
	return c.spec.Relays[c.orelay%len(c.spec.Relays)]
}

func (c *Client) relayFailed(r Relay) {
	c.omu.Lock()
	defer c.omu.Unlock()
	if c.spec.Relays[c.orelay%len(c.spec.Relays)].URL == r.URL {
		c.orelay++
	}
}
