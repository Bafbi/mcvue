package pinger

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"
)

type managedTarget struct {
	spec   serverSpec
	cancel context.CancelFunc
	done   chan struct{}
}

// targetManager owns the long-running per-target goroutines and reconciles
// them against static canaries plus the latest lister discovery snapshot.
type targetManager struct {
	ctx       context.Context
	cfg       Config
	store     *metricsStore
	telemetry *pingerTelemetry
	resolver  srvResolver

	mu      sync.Mutex
	targets map[string]*managedTarget
	static  []serverSpec
	wg      sync.WaitGroup
}

func newTargetManager(
	ctx context.Context,
	cfg Config,
	store *metricsStore,
	telemetry *pingerTelemetry,
	resolver srvResolver,
) *targetManager {
	return &targetManager{
		ctx:       ctx,
		cfg:       cfg,
		store:     store,
		telemetry: telemetry,
		resolver:  resolver,
		targets:   make(map[string]*managedTarget),
	}
}

func (manager *targetManager) setStatic(servers []serverSpec) {
	manager.mu.Lock()
	manager.static = servers
	manager.mu.Unlock()
	manager.apply(nil)
}

// apply reconciles the desired set (static + discovered) with running loops.
// Removed targets are cancelled and their metric series are deleted; new
// targets start immediately.
func (manager *targetManager) apply(discovered []serverSpec) {
	if manager.ctx.Err() != nil {
		return
	}
	manager.mu.Lock()

	desired := make(map[string]serverSpec, len(manager.static)+len(discovered))
	for _, server := range manager.static {
		desired[serverKey(server)] = server
	}
	for _, server := range discovered {
		desired[serverKey(server)] = server
	}

	var stopping []*managedTarget
	for key, target := range manager.targets {
		if _, ok := desired[key]; !ok {
			target.cancel()
			stopping = append(stopping, target)
			delete(manager.targets, key)
		}
	}
	for key, server := range desired {
		if _, ok := manager.targets[key]; ok {
			continue
		}
		targetCtx, cancel := context.WithCancel(manager.ctx)
		target := &managedTarget{
			spec:   server,
			cancel: cancel,
			done:   make(chan struct{}),
		}
		manager.targets[key] = target
		manager.wg.Add(1)
		go func(target *managedTarget) {
			defer manager.wg.Done()
			defer close(target.done)
			runServerLoop(targetCtx, target.spec, manager.store, manager.telemetry)
		}(target)
	}

	manager.mu.Unlock()

	for _, target := range stopping {
		<-target.done
		manager.store.remove(serverKey(target.spec))
	}
	manager.updateTelemetry()
}

func (manager *targetManager) updateTelemetry() {
	manager.mu.Lock()
	total := len(manager.targets)
	discovered := 0
	for _, target := range manager.targets {
		if target.spec.Discovered {
			discovered++
		}
	}
	manager.mu.Unlock()

	if manager.telemetry != nil {
		manager.telemetry.setTargets(total, discovered)
	}
	zap.L().Info("Active targets", zap.Int("total", total), zap.Int("discovered", discovered))
}

func (manager *targetManager) runDiscovery(ctx context.Context, discovery DiscoveryConfig) {
	fetch := func() ([]serverSpec, bool) {
		payload, err := fetchDiscovery(ctx, discovery.URL, discovery.Timeout.Duration())
		if err != nil {
			zap.L().Error("Discovery failed; keeping last-known targets", zap.Error(err))
			return nil, false
		}
		targets := discoveredServers(payload, manager.cfg.Defaults, discovery.MaxTargets)
		if len(targets) == 0 {
			zap.L().Warn("Discovery returned no targets; keeping last-known targets")
			return nil, false
		}
		specs, err := resolveDiscovered(ctx, targets, manager.resolver, manager.cfg.Discovery.AllowPrivate)
		if err != nil {
			zap.L().Error("Resolving discovered servers failed; keeping last-known targets", zap.Error(err))
			return nil, false
		}
		zap.L().Info("Discovery loaded",
			zap.Int("discovered", len(specs)),
			zap.String("generated_at", payload.GeneratedAt),
			zap.Strings("sources", payload.Sources),
		)
		return specs, true
	}

	// Bootstrap: wait for lister's first successful scrape, then switch to the
	// normal polling interval. Keep running with static canaries meanwhile.
	deadline := time.Now().Add(discovery.BootstrapTimeout.Duration())
	for {
		if specs, ok := fetch(); ok {
			manager.apply(specs)
			break
		}
		if time.Now().After(deadline) {
			zap.L().Warn("Discovery bootstrap timed out; continuing with static targets")
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}

	ticker := time.NewTicker(discovery.Interval.Duration())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if specs, ok := fetch(); ok {
				manager.apply(specs)
			}
		}
	}
}

func (manager *targetManager) stop() {
	manager.mu.Lock()
	for _, target := range manager.targets {
		target.cancel()
	}
	manager.mu.Unlock()
	manager.wg.Wait()
}
