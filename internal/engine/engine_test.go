package engine

import (
	"errors"
	"reflect"
	"testing"

	"tarzandns/internal/proxy"
	"tarzandns/internal/sysdns"
)

func TestCleanDomain(t *testing.T) {
	for in, want := range map[string]string{
		"Example.COM":                  "example.com",
		" *.corp.example. ":            "corp.example",
		".lan":                         "lan",
		"https://intra.example/wiki?x": "intra.example",
		"münchen.example":              "xn--mnchen-3ya.example",
		"fritz.box":                    "fritz.box",
	} {
		if got, ok := CleanDomain(in); !ok || got != want {
			t.Errorf("CleanDomain(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", ".", "*", "two words.example", "a..b", "user@example.com", "192.168.1.1:53"} {
		if got, ok := CleanDomain(in); ok {
			t.Errorf("CleanDomain(%q) = %q, want it refused", in, got)
		}
	}
}

func TestValidTidiesDirectAndNetworks(t *testing.T) {
	s := Valid(Settings{
		Direct: []string{"Corp.Example", "*.corp.example", "not a domain", "lan"},
		Pause: Pause{Networks: []SavedNetwork{
			{ID: "AA:BB:CC:00:11:22", Name: "  Home ", Kind: "wifi"},
			{ID: "aa:bb:cc:00:11:22", Name: "again"},
			{ID: "", Name: "no router"},
			{ID: "00:11:22:33:44:55", Kind: "wired"},
		}},
	})
	if want := []string{"corp.example", "lan"}; !reflect.DeepEqual(s.Direct, want) {
		t.Errorf("Direct = %v, want %v", s.Direct, want)
	}
	want := []SavedNetwork{{ID: "aa:bb:cc:00:11:22", Name: "Home", Kind: "wifi"}, {ID: "00:11:22:33:44:55", Kind: "wired"}}
	if !reflect.DeepEqual(s.Pause.Networks, want) {
		t.Errorf("Networks = %+v, want %+v", s.Pause.Networks, want)
	}
	// Settings saved by an older version have neither; the window expects lists.
	old := Valid(Settings{})
	if old.Direct == nil || old.Pause.Networks == nil {
		t.Error("Valid left a nil list")
	}
}

func TestDecide(t *testing.T) {
	home := SavedNetwork{ID: "aa:bb:cc:00:11:22", Name: "Home", Kind: "wifi"}
	wifi := func(id string) sysdns.Network { return sysdns.Network{Kind: sysdns.KindWifi, ID: id} }
	cable := sysdns.Network{Kind: sysdns.KindWired, ID: "00:11:22:33:44:55"}
	for _, c := range []struct {
		what         string
		p            Pause
		n            sysdns.Network
		pause, known bool
	}{
		{"no rules", Pause{}, wifi(home.ID), false, true},
		{"all Wi-Fi, on Wi-Fi", Pause{Wifi: true}, wifi(""), true, true},
		{"all Wi-Fi, on a cable", Pause{Wifi: true}, cable, false, true},
		{"all wired, on a cable", Pause{Wired: true}, cable, true, true},
		{"saved network", Pause{Networks: []SavedNetwork{home}}, wifi(home.ID), true, true},
		{"another network", Pause{Networks: []SavedNetwork{home}}, wifi("de:ad:be:ef:00:01"), false, true},
		{"router not heard from yet", Pause{Networks: []SavedNetwork{home}}, wifi(""), false, false},
		{"no network, or a tunnel", Pause{Wifi: true, Wired: true}, sysdns.Network{}, false, false},
	} {
		if pause, known := decide(c.p, c.n); pause != c.pause || known != c.known {
			t.Errorf("%s: decide = %v, %v; want %v, %v", c.what, pause, known, c.pause, c.known)
		}
	}
}

// The watcher's turns, with the system calls stood in for: it gives the
// resolver back on a network to pause on, sits still when it cannot tell
// where it is, and takes the resolver again elsewhere.
func TestStepPausesAndComesBack(t *testing.T) {
	restored, started := 0, 0
	failStart := false
	defer func(r func(func([]string) bool) ([]string, error), s func(*Engine) error) {
		restoreDNS, startAgain = r, s
	}(restoreDNS, startAgain)
	restoreDNS = func(func([]string) bool) ([]string, error) { restored++; return nil, nil }
	startAgain = func(e *Engine) error {
		started++
		if failStart {
			return errors.New("E_NO_ANSWER")
		}
		e.server = proxy.New()
		return nil
	}
	home := sysdns.Network{Kind: sysdns.KindWifi, ID: "aa:bb:cc:00:11:22"}
	cafe := sysdns.Network{Kind: sysdns.KindWifi, ID: "de:ad:be:ef:00:01"}

	e := New()
	e.on, e.watch, e.server = true, 1, proxy.New()
	e.settings = Valid(Settings{Selection: Default().Selection, Pause: Pause{Networks: []SavedNetwork{{ID: home.ID, Name: "Home"}}}})

	e.step(1, cafe)
	if st := e.Status(); st.Paused || !st.Connected || restored != 0 {
		t.Fatalf("on another network: %+v, restored %d times", st, restored)
	}
	e.step(1, home)
	if st := e.Status(); !st.Paused || st.Connected || restored != 1 || st.Network.Name != "Home" {
		t.Fatalf("on the saved network: %+v, restored %d times", st, restored)
	}
	e.step(1, home)
	e.step(1, sysdns.Network{})                      // no network at all
	e.step(1, sysdns.Network{Kind: sysdns.KindWifi}) // router not heard from yet
	if st := e.Status(); !st.Paused || restored != 1 || started != 0 {
		t.Fatalf("it should have stayed paused: %+v, restored %d, started %d", st, restored, started)
	}
	failStart = true
	e.step(1, cafe)
	if st := e.Status(); !st.Paused || started != 1 {
		t.Fatalf("resolvers not answering yet: %+v, started %d", st, started)
	}
	failStart = false
	e.step(1, cafe)
	if st := e.Status(); st.Paused || !st.Connected || started != 2 {
		t.Fatalf("back on another network: %+v, started %d", st, started)
	}
	if e.step(2, cafe) {
		t.Error("a watcher from an earlier Connect should stop")
	}
	if err := e.Disconnect(); err != nil { // not e.system, so nothing is restored
		t.Fatal(err)
	}
	if e.step(1, home) {
		t.Error("the watcher should stop after Disconnect")
	}
}
