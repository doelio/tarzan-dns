// Command tarzand is tarzanDNS without a window, for servers, routers and
// anything else that has no screen.
//
//	tarzand up                         # saved settings (or the defaults); Ctrl-C puts DNS back
//	tarzand up -set dnssb:unfiltered,ffmuc:unfiltered -mode spread
//	tarzand up -oblivious              # every lookup through an Oblivious DoH relay
//	tarzand up -listen 0.0.0.0:53      # answer for the network; system DNS is left alone
//	tarzand list                       # the resolvers there are to choose from
//	tarzand restore                    # put the system DNS back after a crash
//
// It links none of the desktop app's window libraries.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"tarzandns/internal/catalog"
	"tarzandns/internal/engine"
	"tarzandns/internal/proxy"
)

// version is stamped at build time: -ldflags "-X main.version=1.2.3".
var version = "0.0.0-dev"

const usage = `tarzand runs tarzanDNS without a window.

  tarzand up [flags]   encrypt this machine's DNS lookups until stopped
  tarzand list         list the resolvers
  tarzand restore      put the system DNS settings back after a crash
  tarzand version

Flags for "up":
  -set a,b,c     resolvers to use, as listed by "tarzand list"
                 (default: the saved selection)
  -mode m        priority: the first resolver, the next when it fails
                 fastest:  whichever answers quickest
                 spread:   each website goes to one resolver of the set,
                           so none of them sees all your lookups
  -oblivious     send every lookup through an Oblivious DoH relay, so the
                 resolver never sees your address
  -listen addr   answer DNS on addr (for example 0.0.0.0:53) and leave the
                 system DNS settings alone
  -direct a,b    domains to leave to the network's own DNS server, with
                 everything under them (for example lan,corp.example)
  -save          keep these choices as the saved settings
  -quiet         print errors only
`

func explain(err error) string {
	switch err.Error() {
	case "E_PICK_ONE":
		return "no resolver chosen: pass -set, or -oblivious"
	case "E_NO_ANSWER":
		return "none of the chosen resolvers answered; the system DNS settings were not touched"
	case "E_DENIED":
		return "changing the DNS settings needs administrator rights; run tarzand as administrator (or with sudo)"
	case "E_NO_RESOLVED":
		return "this system does not run systemd-resolved, so tarzand cannot change its DNS settings.\n" +
			"Run it with -listen 127.0.0.1:53 and put \"nameserver 127.0.0.1\" in /etc/resolv.conf yourself."
	}
	return err.Error()
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "tarzand:", explain(err))
	os.Exit(1)
}

func list() {
	for _, p := range catalog.All() {
		for _, v := range p.Variants {
			var protos []string
			if v.DoH != "" {
				protos = append(protos, "DoH")
			}
			if v.DoTHost != "" {
				protos = append(protos, "DoT")
			}
			if v.DoQ != "" {
				protos = append(protos, "DoQ")
			}
			fmt.Printf("%-28s %s  %-16s %-11s %s\n", p.ID+":"+v.ID, p.CC, p.Name, strings.Join(protos, " "), strings.Join(v.Filters, ", "))
		}
	}
	relays, targets := catalog.Oblivious()
	fmt.Println("\nWith -oblivious, lookups go through one of these relays:")
	for _, r := range relays {
		fmt.Printf("  %-22s %s\n", r.Name, r.Where)
	}
	fmt.Println("to one of these resolvers:")
	for _, t := range targets {
		fmt.Printf("  %s\n", t.Name)
	}
}

func up(args []string) {
	fs := flag.NewFlagSet("up", flag.ExitOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	set := fs.String("set", "", "")
	mode := fs.String("mode", "", "")
	oblivious := fs.Bool("oblivious", false, "")
	listen := fs.String("listen", "", "")
	direct := fs.String("direct", "", "")
	save := fs.Bool("save", false, "")
	quiet := fs.Bool("quiet", false, "")
	fs.Parse(args)

	s := engine.Load()
	if *set != "" {
		want := strings.Split(*set, ",")
		s.Selection = want
		s.Oblivious = false
		if got := engine.Valid(s).Selection; len(got) != len(want) {
			fail(fmt.Errorf("unknown resolver in -set %q; see \"tarzand list\"", *set))
		}
	}
	if *mode != "" {
		if proxy.ValidMode(*mode) != *mode {
			fail(fmt.Errorf("unknown mode %q: use priority, fastest or spread", *mode))
		}
		s.Mode = *mode
	}
	if *oblivious {
		s.Oblivious = true
	}
	if *direct != "" {
		s.Direct = nil
		for _, d := range strings.Split(*direct, ",") {
			clean, ok := engine.CleanDomain(d)
			if !ok {
				fail(fmt.Errorf("-direct %q is not a domain", d))
			}
			s.Direct = append(s.Direct, clean)
		}
	}
	s = engine.Valid(s)

	e := engine.New()
	if e.Recover() && !*quiet {
		fmt.Println("An earlier run ended without putting the DNS settings back. They are back now.")
	}
	if *save {
		e.Save(s)
	}
	var err error
	if *listen != "" {
		err = e.Serve(s, *listen)
	} else {
		err = e.Connect(s)
	}
	if err != nil {
		fail(err)
	}
	st := e.Status()
	if !*quiet {
		var names []string
		for _, u := range st.Stats.Upstreams {
			names = append(names, u.Label)
		}
		how := "in mode " + s.Mode
		if s.Oblivious {
			how += ", through an Oblivious DoH relay"
		}
		if len(s.Direct) > 0 {
			how += ", leaving " + strings.Join(s.Direct, ", ") + " to the network's own DNS"
		}
		switch {
		case st.Paused:
			fmt.Println("The saved settings say to pause on this network, so the system DNS was left alone. tarzand starts when the network changes.")
		case *listen != "":
			fmt.Printf("Answering DNS on %s, %s, using %s.\n", st.Listen, how, strings.Join(names, ", "))
			fmt.Println("The system DNS settings were not changed.")
		default:
			fmt.Printf("Answering DNS on %s, %s, using %s.\n", st.Listen, how, strings.Join(names, ", "))
			fmt.Println("The system DNS now points here. Stop with Ctrl-C to put the previous settings back.")
		}
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	warned := ""
	for {
		select {
		case <-stop:
			st = e.Status()
			if err := e.Disconnect(); err != nil {
				fail(fmt.Errorf("could not put the DNS settings back: %w. Run \"tarzand restore\"", err))
			}
			if !*quiet {
				after := e.Status()
				fmt.Printf("\nStopped after %d lookups.", st.Stats.Queries)
				if *listen == "" && !st.Paused {
					fmt.Print(" The previous DNS settings are back.")
				}
				fmt.Println()
				if after.Replaced != "" {
					fmt.Printf("%s no longer answered, so DNS was left on automatic.\n", after.Replaced)
				}
			}
			return
		case <-tick.C:
			st = e.Status()
			if st.Warning != warned {
				warned = st.Warning
				switch {
				case warned == "W_BYPASS":
					fmt.Fprintln(os.Stderr, "Warning: another program (a VPN or another DNS tool) is answering this machine's lookups.")
				case warned != "":
					fmt.Fprintln(os.Stderr, "Warning:", warned)
				}
			}
		}
	}
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "up":
		up(os.Args[2:])
	case "list":
		list()
	case "restore":
		if engine.New().Recover() {
			fmt.Println("The previous DNS settings are back.")
		} else {
			fmt.Println("Nothing to put back.")
		}
	case "version", "-v", "--version":
		fmt.Println(version)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}
