package proxy

import (
	"fmt"
	"testing"
	"time"
)

func TestSpread(t *testing.T) {
	s := New()
	ups := []*Upstream{{Key: "a"}, {Key: "b"}, {Key: "c"}}
	s.upstreams, s.mode = ups, ModeSpread
	first := func(name string) string { return s.order(name)[0].Key }

	// One website stays with one resolver, whatever the host name.
	if first("www.example.co.uk.") != first("cdn.assets.example.co.uk.") || first("example.co.uk.") != first("EXAMPLE.co.uk.") {
		t.Error("lookups for one site went to different resolvers")
	}

	// Every resolver gets a share, and none gets everything.
	share := map[string]int{}
	before := map[string]string{}
	for i := 0; i < 300; i++ {
		name := fmt.Sprintf("site%d.example.", i)
		before[name] = first(name)
		share[before[name]]++
	}
	for _, u := range ups {
		if share[u.Key] < 50 || share[u.Key] > 150 {
			t.Errorf("resolver %s got %d of 300 sites", u.Key, share[u.Key])
		}
	}

	// When a resolver goes down, only the sites it had move.
	ups[1].coolUntil = time.Now().Add(time.Minute)
	for name, was := range before {
		now := first(name)
		if was != "b" && now != was {
			t.Fatalf("%s moved from %s to %s although %s is still up", name, was, now, was)
		}
		if now == "b" {
			t.Fatalf("%s was sent to a resolver that is down", name)
		}
	}

	// Another run splits the sites differently.
	other := New()
	other.upstreams, other.mode = ups, ModeSpread
	ups[1].coolUntil = time.Time{}
	same := 0
	for name, was := range before {
		if other.order(name)[0].Key == was {
			same++
		}
	}
	if same > 200 {
		t.Errorf("a second run made the same choice for %d of 300 sites", same)
	}
}
