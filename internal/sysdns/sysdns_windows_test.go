package sysdns

import "testing"

func TestCurrentNetwork(t *testing.T) {
	n := currentNetwork()
	t.Logf("network: %+v, name %q, servers %v", n, wifiName(), networkServers())
	if n.Kind != "" && n.ID != "" && hardware(n.ID) != n.ID {
		t.Errorf("router address %q is not in its plain form", n.ID)
	}
}

func TestAdapters(t *testing.T) {
	list, err := adapters()
	if err != nil {
		t.Skip(err)
	}
	for _, a := range list {
		t.Logf("%+v", a)
	}
}
