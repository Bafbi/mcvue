package pinger

import (
	"context"
	"errors"
	"testing"
)

func TestValidateVerbosity(t *testing.T) {
	for _, valid := range []int{0, 1, 2, 3, 4} {
		if err := ValidateVerbosity(valid); err != nil {
			t.Fatalf("ValidateVerbosity(%d) = %v, want nil", valid, err)
		}
	}

	for _, invalid := range []int{-1, 5, 99} {
		if err := ValidateVerbosity(invalid); err == nil {
			t.Fatalf("ValidateVerbosity(%d) = nil, want error", invalid)
		}
	}
}

func TestCountOutcomes(t *testing.T) {
	outcomes := []pingOutcome{
		{name: "a", err: nil},
		{name: "b", err: errors.New("down")},
		{name: "c", err: nil},
		{name: "d", err: errors.New("timeout"), optional: true},
	}

	succeeded, failed, optionalFailed := countOutcomes(outcomes)
	if succeeded != 2 {
		t.Fatalf("succeeded = %d, want 2", succeeded)
	}
	if failed != 1 {
		t.Fatalf("failed = %d, want 1", failed)
	}
	if optionalFailed != 1 {
		t.Fatalf("optionalFailed = %d, want 1", optionalFailed)
	}
}

func TestCountOutcomesEmpty(t *testing.T) {
	succeeded, failed, optionalFailed := countOutcomes(nil)
	if succeeded != 0 || failed != 0 || optionalFailed != 0 {
		t.Fatalf("countOutcomes(nil) = (%d, %d, %d), want (0, 0, 0)", succeeded, failed, optionalFailed)
	}
}

func TestRunOnceExitStatus(t *testing.T) {
	ctx := context.Background()

	allSuccess := func(context.Context, serverSpec) (pingResult, error) {
		return pingResult{LatencyMs: 1}, nil
	}
	oneFailure := func(ctx context.Context, s serverSpec) (pingResult, error) {
		if s.Name == "bad" {
			return pingResult{}, errors.New("connection refused")
		}
		return pingResult{LatencyMs: 1}, nil
	}

	t.Run("all success returns nil", func(t *testing.T) {
		servers := []serverSpec{
			{Name: "a", DialHost: "a", DialPort: 25565},
			{Name: "b", DialHost: "b", DialPort: 25565},
		}
		if err := runOnceWithPinger(ctx, servers, newMetricsStore(), nil, allSuccess); err != nil {
			t.Fatalf("runOnceWithPinger = %v, want nil", err)
		}
	})

	t.Run("any failure returns error", func(t *testing.T) {
		servers := []serverSpec{
			{Name: "good", DialHost: "good", DialPort: 25565},
			{Name: "bad", DialHost: "bad", DialPort: 1},
		}
		err := runOnceWithPinger(ctx, servers, newMetricsStore(), nil, oneFailure)
		if err == nil {
			t.Fatalf("runOnceWithPinger = nil, want error")
		}
	})

	t.Run("failure updates store", func(t *testing.T) {
		servers := []serverSpec{
			{Name: "bad", DialHost: "bad", DialPort: 1},
		}
		store := newMetricsStore()
		_ = runOnceWithPinger(ctx, servers, store, nil, oneFailure)

		snap := store.snapshot()[serverKey(servers[0])]
		if snap.Up {
			t.Fatalf("store snapshot Up = true, want false")
		}
		if snap.ServerName != "bad" {
			t.Fatalf("store snapshot ServerName = %q, want %q", snap.ServerName, "bad")
		}
	})
}
