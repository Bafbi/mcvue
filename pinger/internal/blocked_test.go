package pinger

import (
	"net"
	"testing"
)

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"::1",
		"fc00::1",
		"fe80::1",
		"0.0.0.0",
	}
	for _, raw := range blocked {
		if !isBlockedIP(net.ParseIP(raw)) {
			t.Errorf("isBlockedIP(%s) = false, want true", raw)
		}
	}

	allowed := []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"}
	for _, raw := range allowed {
		if isBlockedIP(net.ParseIP(raw)) {
			t.Errorf("isBlockedIP(%s) = true, want false", raw)
		}
	}
}

func TestBlockPrivateControl(t *testing.T) {
	if err := blockPrivateControl("tcp", "127.0.0.1:25565", nil); err == nil {
		t.Fatal("expected loopback to be blocked")
	}
	if err := blockPrivateControl("tcp", "169.254.169.254:80", nil); err == nil {
		t.Fatal("expected metadata address to be blocked")
	}
	if err := blockPrivateControl("tcp", "1.1.1.1:25565", nil); err != nil {
		t.Fatalf("public address blocked: %v", err)
	}
}
