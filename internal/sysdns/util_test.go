package sysdns

import (
	"reflect"
	"testing"
)

func TestUsable(t *testing.T) {
	got := usable([]string{
		"192.168.1.1", "192.168.1.1", "127.0.0.1", "::1", "0.0.0.0", "nonsense",
		"9.9.9.9#dns.quad9.net", "fe80::1%eth0", "fe80::1", "2001:db8::1",
	})
	want := []string{"192.168.1.1", "9.9.9.9", "fe80::1%eth0", "2001:db8::1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestNotLocal(t *testing.T) {
	got := notLocal([]string{"127.0.0.1", "192.168.1.1", "::1", "127.0.0.1:5354", "[::1]:53", "9.9.9.9#dns.quad9.net", "fe80::1%eth0"})
	want := []string{"192.168.1.1", "9.9.9.9#dns.quad9.net", "fe80::1%eth0"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
