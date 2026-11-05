package pinger

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestRunOnceOptionalFailureDoesNotFail(t *testing.T) {
	servers := []serverSpec{
		{Name: "canary", DialHost: "canary", DialPort: 25565},
		{Name: "discovered", DialHost: "discovered", DialPort: 25565, Optional: true},
	}
	pingFn := func(_ context.Context, server serverSpec) (pingResult, error) {
		if server.Name == "discovered" {
			return pingResult{}, errors.New("down")
		}
		return pingResult{LatencyMs: 1}, nil
	}
	if err := runOnceWithPinger(context.Background(), servers, newMetricsStore(), nil, pingFn); err != nil {
		t.Fatalf("optional failure should not fail --once: %v", err)
	}
}

func TestRunOnceBoundedConcurrency(t *testing.T) {
	const targets = 24
	var inFlight int32
	var peak int32

	pingFn := func(context.Context, serverSpec) (pingResult, error) {
		current := atomic.AddInt32(&inFlight, 1)
		for {
			seen := atomic.LoadInt32(&peak)
			if current <= seen || atomic.CompareAndSwapInt32(&peak, seen, current) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		atomic.AddInt32(&inFlight, -1)
		return pingResult{LatencyMs: 1}, nil
	}

	servers := make([]serverSpec, 0, targets)
	for i := 0; i < targets; i++ {
		servers = append(servers, serverSpec{Name: "srv", DialHost: "127.0.0.1", DialPort: 1})
	}

	if err := runOnceWithPinger(context.Background(), servers, newMetricsStore(), nil, pingFn); err != nil {
		t.Fatalf("runOnceWithPinger = %v, want nil", err)
	}
	if peak > onceConcurrency {
		t.Fatalf("peak concurrency = %d, want <= %d", peak, onceConcurrency)
	}
	if peak < 2 {
		t.Fatalf("peak concurrency = %d, want a concurrent run", peak)
	}
}

func TestRecordPingResultLevels(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	previous := zap.L()
	zap.ReplaceGlobals(zap.New(core))
	t.Cleanup(func() { zap.ReplaceGlobals(previous) })

	recordPingResult(context.Background(), serverSpec{Name: "bad", DialHost: "bad", DialPort: 1}, pingResult{}, errors.New("boom"), nil, nil)
	recordPingResult(context.Background(), serverSpec{Name: "good", DialHost: "good", DialPort: 25565}, pingResult{LatencyMs: 12}, nil, nil, nil)

	failures := logs.FilterMessage("Ping failed").All()
	if len(failures) != 1 {
		t.Fatalf("Ping failed entries = %d, want 1", len(failures))
	}
	if failures[0].Level != zapcore.ErrorLevel {
		t.Fatalf("Ping failed level = %s, want error", failures[0].Level)
	}

	successes := logs.FilterMessage("Ping success").All()
	if len(successes) != 1 {
		t.Fatalf("Ping success entries = %d, want 1", len(successes))
	}
	if successes[0].Level != zapcore.InfoLevel {
		t.Fatalf("Ping success level = %s, want info", successes[0].Level)
	}
}
