// Command probe checks every resolver in the catalog over DoH and DoT using
// only its bootstrap addresses, and optionally runs the local forwarder on a
// high port for testing with dig.
//
//	go run ./cmd/probe                      # check the catalog
//	go run ./cmd/probe -serve 127.0.0.1:5399 -set dnssb:unfiltered,ffmuc:unfiltered
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"

	"tarzandns/internal/catalog"
	"tarzandns/internal/proxy"
	"tarzandns/internal/upstream"
)

func query() *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion("example.com.", dns.TypeA)
	return m
}

func try(c *upstream.Client, proto string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if _, err := c.Exchange(ctx, query(), proto); err != nil {
		return "FAIL " + err.Error()
	}
	start := time.Now()
	r, err := c.Exchange(ctx, query(), proto)
	if err != nil {
		return "FAIL " + err.Error()
	}
	return fmt.Sprintf("ok %3d ms, %d answers", time.Since(start).Milliseconds(), len(r.Answer))
}

// short trims a result to its status and timing for the table.
func short(s string) string {
	if i := strings.Index(s, ","); i > 0 {
		return strings.TrimPrefix(s[:i], "ok ")
	}
	return s
}

func main() {
	serve := flag.String("serve", "", "run the forwarder on this address instead of probing")
	set := flag.String("set", "dnssb:unfiltered", "comma-separated provider:variant keys for -serve")
	mode := flag.String("mode", proxy.ModePriority, "priority or fastest")
	flag.Parse()

	if *serve != "" {
		runServer(*serve, strings.Split(*set, ","), *mode)
		return
	}

	type row struct{ key, doh, dot, doq string }
	var rows []row
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := false
	for _, p := range catalog.All() {
		for _, v := range p.Variants {
			wg.Add(1)
			go func(p catalog.Provider, v catalog.Variant) {
				defer wg.Done()
				c := upstream.New(upstream.Spec{DoH: v.DoH, DoTHost: v.DoTHost, DoQ: v.DoQ, Bootstrap: v.Bootstrap}, nil)
				defer c.Close()
				r := row{key: p.ID + ":" + v.ID, doh: "-", dot: "-", doq: "-"}
				for _, proto := range c.Protocols() {
					res := try(c, proto)
					switch proto {
					case upstream.ProtoDoH:
						r.doh = res
					case upstream.ProtoDoT:
						r.dot = res
					default:
						r.doq = res
					}
					if strings.HasPrefix(res, "FAIL") {
						mu.Lock()
						failed = true
						mu.Unlock()
					}
				}
				mu.Lock()
				rows = append(rows, r)
				mu.Unlock()
			}(p, v)
		}
	}
	wg.Wait()
	for _, p := range catalog.All() {
		for _, v := range p.Variants {
			for _, r := range rows {
				if r.key == p.ID+":"+v.ID {
					fmt.Printf("%-26s DoH: %-9s DoT: %-9s DoQ: %s\n", r.key, short(r.doh), short(r.dot), short(r.doq))
				}
			}
		}
	}
	if failed {
		os.Exit(1)
	}
}

// runServer is a test harness: the same forwarding logic as the app, on an
// unprivileged address, without touching system settings.
func runServer(addr string, keys []string, mode string) {
	var ups []*proxy.Upstream
	for _, k := range keys {
		p, v, ok := catalog.Find(strings.TrimSpace(k))
		if !ok {
			fmt.Fprintln(os.Stderr, "unknown key:", k)
			os.Exit(2)
		}
		ups = append(ups, &proxy.Upstream{
			Key: k, Label: p.Name + " · " + v.Name,
			Client: upstream.New(upstream.Spec{DoH: v.DoH, DoTHost: v.DoTHost, DoQ: v.DoQ, Bootstrap: v.Bootstrap}, nil),
		})
	}
	s := proxy.New()
	s.SetPool(ups, mode)
	h := dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		defer w.Close()
		resp, src := s.Resolve(r)
		if resp == nil {
			resp = new(dns.Msg)
			resp.SetRcode(r, dns.RcodeServerFailure)
		}
		resp.Id = r.Id
		fmt.Printf("%-30s %-5s via %s\n", r.Question[0].Name, dns.TypeToString[r.Question[0].Qtype], src)
		w.WriteMsg(resp)
	})
	pc, err := net.ListenPacket("udp4", addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("forwarding on", addr)
	(&dns.Server{PacketConn: pc, Handler: h}).ActivateAndServe()
}
