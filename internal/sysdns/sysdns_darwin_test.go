package sysdns

import "testing"

// Read-only: checks that the current settings can be read. Nothing is changed.
func TestSnapshotReadsServices(t *testing.T) {
	b, err := snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range b.Entries {
		t.Logf("service %q servers %v", e.Name, e.Servers)
	}
	t.Logf("effective: %v", effective())
	t.Logf("check(127.0.0.1): %q", check("127.0.0.1"))
}

// Read-only as well.
func TestCurrentNetwork(t *testing.T) {
	n := currentNetwork()
	t.Logf("network: %+v, name %q, servers %v", n, wifiName(), networkServers())
	if n.Kind != "" && n.ID != "" && hardware(n.ID) != n.ID {
		t.Errorf("router address %q is not in its plain form", n.ID)
	}
}

func TestHardware(t *testing.T) {
	for in, want := range map[string]string{
		"0:20:6b:4c:b1:60":  "00:20:6b:4c:b1:60",
		"B4-FB-E4-29-E5-A1": "b4:fb:e4:29:e5:a1",
		"(incomplete)":      "",
		"00:00:00:00:00:00": "",
		"zz:20:6b:4c:b1:60": "",
	} {
		if got := hardware(in); got != want {
			t.Errorf("hardware(%q) = %q, want %q", in, got, want)
		}
	}
}
