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
