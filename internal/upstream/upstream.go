// Package upstream talks to one encrypted DNS resolver over DoH, DoT or DoQ.
//
// Connections are dialled straight to known IP addresses, with the TLS
// certificate checked against the resolver's hostname. That keeps the client
// working while the system resolver points at tarzanDNS itself.
package upstream

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/miekg/dns"
	"github.com/quic-go/quic-go"
)

const (
	ProtoDoH = "DoH"
	ProtoDoT = "DoT"
	ProtoDoQ = "DoQ"
)

// Resolver looks up a hostname without using the system resolver. It is the
// fallback when every bootstrap address fails.
type Resolver func(ctx context.Context, host string) ([]string, error)

type Spec struct {
	DoH       string // full URL, empty if unsupported
	DoTHost   string // hostname, empty if unsupported
	DoQ       string // host:port, empty if unsupported
	Bootstrap []string
}

type Client struct {
	spec     Spec
	fallback Resolver
	http     *http.Client
	dotPool  chan *dns.Conn

	mu       sync.Mutex
	resolved []string // addresses found through the fallback resolver

	qmu   sync.Mutex
	qconn *quic.Conn
	qgood string // bootstrap address that last completed a QUIC handshake
}

func New(spec Spec, fallback Resolver) *Client {
	c := &Client{spec: spec, fallback: fallback, dotPool: make(chan *dns.Conn, 4)}
	if spec.DoH != "" {
		c.http = &http.Client{
			Timeout: 6 * time.Second,
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
					host, port, err := net.SplitHostPort(addr)
					if err != nil {
						return nil, err
					}
					return c.dial(ctx, host, port)
				},
				ForceAttemptHTTP2:   true,
				MaxIdleConnsPerHost: 4,
				IdleConnTimeout:     90 * time.Second,
				TLSHandshakeTimeout: 5 * time.Second,
				TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			},
		}
	}
	return c
}

// Protocols lists what this resolver supports, preferred first.
func (c *Client) Protocols() []string {
	var p []string
	if c.spec.DoH != "" {
		p = append(p, ProtoDoH)
	}
	if c.spec.DoTHost != "" {
		p = append(p, ProtoDoT)
	}
	if c.spec.DoQ != "" {
		p = append(p, ProtoDoQ)
	}
	return p
}

// Exchange sends the query over the given protocol.
func (c *Client) Exchange(ctx context.Context, m *dns.Msg, proto string) (*dns.Msg, error) {
	switch proto {
	case ProtoDoH:
		return c.exchangeDoH(ctx, m)
	case ProtoDoT:
		return c.exchangeDoT(ctx, m)
	case ProtoDoQ:
		return c.exchangeDoQ(ctx, m)
	}
	return nil, fmt.Errorf("unknown protocol %q", proto)
}

func (c *Client) Close() {
	if c.http != nil {
		c.http.CloseIdleConnections()
	}
	c.qmu.Lock()
	if c.qconn != nil {
		c.qconn.CloseWithError(0, "")
		c.qconn = nil
	}
	c.qmu.Unlock()
	for {
		select {
		case conn := <-c.dotPool:
			conn.Close()
		default:
			return
		}
	}
}

func (c *Client) exchangeDoH(ctx context.Context, m *dns.Msg) (*dns.Msg, error) {
	if c.http == nil {
		return nil, errors.New("DoH not supported")
	}
	q := m.Copy()
	q.Id = 0 // RFC 8484: cache-friendly
	wire, err := q.Pack()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.spec.DoH, bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("DoH HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65535))
	if err != nil {
		return nil, err
	}
	out := new(dns.Msg)
	if err := out.Unpack(body); err != nil {
		return nil, fmt.Errorf("DoH reply: %w", err)
	}
	out.Id = m.Id
	return out, nil
}

func (c *Client) exchangeDoT(ctx context.Context, m *dns.Msg) (*dns.Msg, error) {
	if c.spec.DoTHost == "" {
		return nil, errors.New("DoT not supported")
	}
	// A pooled connection may have been closed by the server while idle, so a
	// failure on one is retried once on a fresh connection.
	select {
	case conn := <-c.dotPool:
		if out, err := c.roundTrip(ctx, conn, m); err == nil {
			return out, nil
		}
	default:
	}
	conn, err := c.dialDoT(ctx)
	if err != nil {
		return nil, err
	}
	return c.roundTrip(ctx, conn, m)
}

func (c *Client) roundTrip(ctx context.Context, conn *dns.Conn, m *dns.Msg) (*dns.Msg, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(5 * time.Second)
	}
	conn.SetDeadline(deadline)
	if err := conn.WriteMsg(m); err != nil {
		conn.Close()
		return nil, err
	}
	out, err := conn.ReadMsg()
	if err != nil {
		conn.Close()
		return nil, err
	}
	if out.Id != m.Id {
		conn.Close()
		return nil, errors.New("DoT reply id mismatch")
	}
	select {
	case c.dotPool <- conn:
	default:
		conn.Close()
	}
	return out, nil
}

func (c *Client) dialDoT(ctx context.Context) (*dns.Conn, error) {
	raw, err := c.dial(ctx, c.spec.DoTHost, "853")
	if err != nil {
		return nil, err
	}
	tc := tls.Client(raw, &tls.Config{ServerName: c.spec.DoTHost, MinVersion: tls.VersionTLS12})
	hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := tc.HandshakeContext(hctx); err != nil {
		raw.Close()
		return nil, err
	}
	return &dns.Conn{Conn: tc}, nil
}

// exchangeDoQ sends the query on its own stream of a shared QUIC connection
// (RFC 9250): message id zero, two-byte length prefix, send side closed.
func (c *Client) exchangeDoQ(ctx context.Context, m *dns.Msg) (*dns.Msg, error) {
	if c.spec.DoQ == "" {
		return nil, errors.New("DoQ not supported")
	}
	q := m.Copy()
	q.Id = 0
	wire, err := q.Pack()
	if err != nil {
		return nil, err
	}
	framed := append([]byte{byte(len(wire) >> 8), byte(len(wire))}, wire...)

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ { // a stale connection gets one redial
		conn, err := c.quicConn(ctx)
		if err != nil {
			return nil, err
		}
		out, err := doqRoundTrip(ctx, conn, framed)
		if err == nil {
			out.Id = m.Id
			return out, nil
		}
		lastErr = err
		c.qmu.Lock()
		if c.qconn == conn {
			c.qconn = nil
		}
		c.qmu.Unlock()
		conn.CloseWithError(0, "")
		if ctx.Err() != nil {
			break
		}
	}
	return nil, lastErr
}

func doqRoundTrip(ctx context.Context, conn *quic.Conn, framed []byte) (*dns.Msg, error) {
	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	defer stream.CancelRead(0)
	if deadline, ok := ctx.Deadline(); ok {
		stream.SetDeadline(deadline)
	}
	if _, err := stream.Write(framed); err != nil {
		return nil, err
	}
	stream.Close() // done sending; the reply still arrives
	var size [2]byte
	if _, err := io.ReadFull(stream, size[:]); err != nil {
		return nil, err
	}
	body := make([]byte, int(size[0])<<8|int(size[1]))
	if _, err := io.ReadFull(stream, body); err != nil {
		return nil, err
	}
	out := new(dns.Msg)
	if err := out.Unpack(body); err != nil {
		return nil, fmt.Errorf("DoQ reply: %w", err)
	}
	return out, nil
}

// quicConn returns the live QUIC connection, dialling one if needed.
func (c *Client) quicConn(ctx context.Context) (*quic.Conn, error) {
	c.qmu.Lock()
	defer c.qmu.Unlock()
	if c.qconn != nil && c.qconn.Context().Err() == nil {
		return c.qconn, nil
	}
	host, port, err := net.SplitHostPort(c.spec.DoQ)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	addrs := append(append([]string{}, c.spec.Bootstrap...), c.resolved...)
	c.mu.Unlock()
	if c.qgood != "" {
		addrs = append([]string{c.qgood}, addrs...)
	}
	conn, good, err := c.quicDial(ctx, addrs, host, port)
	if err != nil && c.fallback != nil {
		if found, ferr := c.fallback(ctx, host); ferr == nil && len(found) > 0 {
			c.mu.Lock()
			c.resolved = found
			c.mu.Unlock()
			conn, good, err = c.quicDial(ctx, found, host, port)
		}
	}
	if err != nil {
		return nil, err
	}
	c.qconn, c.qgood = conn, good
	return conn, nil
}

func (c *Client) quicDial(ctx context.Context, addrs []string, host, port string) (*quic.Conn, string, error) {
	tlsConf := &tls.Config{ServerName: host, NextProtos: []string{"doq"}, MinVersion: tls.VersionTLS13}
	quicConf := &quic.Config{HandshakeIdleTimeout: 1200 * time.Millisecond, MaxIdleTimeout: 30 * time.Second, KeepAlivePeriod: 15 * time.Second}
	var lastErr error = errors.New("no addresses to dial")
	for i, a := range addrs {
		if i >= 3 || ctx.Err() != nil {
			break
		}
		dctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
		conn, err := quic.DialAddr(dctx, net.JoinHostPort(a, port), tlsConf, quicConf)
		cancel()
		if err == nil {
			return conn, a, nil
		}
		lastErr = err
	}
	return nil, "", lastErr
}

// dial connects to the resolver's host on the given port, using bootstrap
// addresses first and the fallback resolver only if all of them fail.
func (c *Client) dial(ctx context.Context, host, port string) (net.Conn, error) {
	if ip := net.ParseIP(host); ip != nil {
		return race(ctx, []string{host}, port)
	}
	if !c.ownHost(host) {
		return nil, fmt.Errorf("refusing to dial unexpected host %q", host)
	}
	c.mu.Lock()
	addrs := append(append([]string{}, c.spec.Bootstrap...), c.resolved...)
	c.mu.Unlock()
	conn, err := race(ctx, addrs, port)
	if err == nil || c.fallback == nil {
		return conn, err
	}
	found, ferr := c.fallback(ctx, host)
	if ferr != nil || len(found) == 0 {
		return nil, err
	}
	c.mu.Lock()
	c.resolved = found
	c.mu.Unlock()
	return race(ctx, found, port)
}

func (c *Client) ownHost(host string) bool {
	if host == c.spec.DoTHost {
		return true
	}
	if h, _, err := net.SplitHostPort(c.spec.DoQ); err == nil && h == host {
		return true
	}
	if c.spec.DoH != "" {
		if u, err := url.Parse(c.spec.DoH); err == nil && u.Hostname() == host {
			return true
		}
	}
	return false
}

// race dials the addresses in order, starting the next one 250 ms after the
// previous, and returns the first connection to succeed.
func race(ctx context.Context, addrs []string, port string) (net.Conn, error) {
	if len(addrs) == 0 {
		return nil, errors.New("no addresses to dial")
	}
	ctx, cancel := context.WithCancel(ctx)
	type result struct {
		conn net.Conn
		err  error
	}
	results := make(chan result, len(addrs))
	d := net.Dialer{Timeout: 4 * time.Second}
	for i, a := range addrs {
		go func(i int, a string) {
			select {
			case <-time.After(time.Duration(i) * 250 * time.Millisecond):
			case <-ctx.Done():
				results <- result{nil, ctx.Err()}
				return
			}
			conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(a, port))
			results <- result{conn, err}
		}(i, a)
	}
	var firstErr error
	for n := 0; n < len(addrs); n++ {
		r := <-results
		if r.err == nil {
			cancel()
			// Close any connection that lost the race.
			go func(left int) {
				for ; left > 0; left-- {
					if l := <-results; l.conn != nil {
						l.conn.Close()
					}
				}
			}(len(addrs) - n - 1)
			return r.conn, nil
		}
		if firstErr == nil {
			firstErr = r.err
		}
	}
	cancel()
	return nil, firstErr
}

// PlainResolver returns a Resolver that asks the given plain DNS servers
// (host or host:port) for A and AAAA records.
func PlainResolver(servers []string) Resolver {
	return func(ctx context.Context, host string) ([]string, error) {
		cl := &dns.Client{Timeout: 3 * time.Second}
		var out []string
		var lastErr error
		for _, s := range servers {
			if _, _, err := net.SplitHostPort(s); err != nil {
				s = net.JoinHostPort(s, "53")
			}
			for _, t := range []uint16{dns.TypeA, dns.TypeAAAA} {
				m := new(dns.Msg)
				m.SetQuestion(dns.Fqdn(host), t)
				r, _, err := cl.ExchangeContext(ctx, m, s)
				if err != nil {
					lastErr = err
					continue
				}
				for _, rr := range r.Answer {
					switch v := rr.(type) {
					case *dns.A:
						out = append(out, v.A.String())
					case *dns.AAAA:
						out = append(out, v.AAAA.String())
					}
				}
			}
			if len(out) > 0 {
				return out, nil
			}
		}
		if lastErr == nil {
			lastErr = errors.New("no addresses found")
		}
		return nil, lastErr
	}
}
