package pinger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"go.minekube.com/gate/pkg/edition/java/netmc"
	"go.minekube.com/gate/pkg/edition/java/proto/packet"
	"go.minekube.com/gate/pkg/edition/java/proto/state"
	javaVersion "go.minekube.com/gate/pkg/edition/java/proto/version"
	"go.minekube.com/gate/pkg/gate/proto"
	"go.uber.org/zap"
)

type ServerConnectionInfo struct {
	Version *proto.Version
	Address string
	Port    int
}

var DefaultServer = ServerConnectionInfo{
	Version: javaVersion.Minecraft_1_21_9,
	Address: "localhost",
	Port:    25565,
}

type statusPayload struct {
	Version struct {
		Name     string `json:"name"`
		Protocol int    `json:"protocol"`
	} `json:"version"`
	Players struct {
		Online int `json:"online"`
		Max    int `json:"max"`
	} `json:"players"`
}

type serverSpec struct {
	Name         string
	Host         string // original address hostname, used in the handshake
	Port         int    // original port, used in the handshake
	DialHost     string // resolved host for dialing (after SRV, if any)
	DialPort     int    // resolved port for dialing
	Config       ServerConfig
	Discovered   bool
	Optional     bool
	AllowPrivate bool
}

// Run starts the pinger using the given runtime configuration and returns an
// error when the service fails to start or, in --once mode, when any target
// failed. A nil return means the process is healthy.
func Run(core CoreConfig) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Configure a console logger first so configuration and telemetry errors
	// are visible even when OTLP logging cannot start.
	configureLogging(newConsoleLogger(core.Verbosity))

	cfg, err := loadConfig(core.ConfigPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	serviceName := resolveServiceName(cfg.Service.Name)
	otlp := resolveOTLP(core.OtlpEndpoint)

	logProvider, otelLogger, err := setupLogging(ctx, serviceName, otlp, core.Verbosity)
	if err != nil {
		zap.L().Error("OpenTelemetry logging setup failed; using console logging only", zap.Error(err))
	} else {
		configureLogging(otelLogger)
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := logProvider.Shutdown(shutdownCtx); err != nil {
				zap.L().Error("OpenTelemetry logging shutdown failed", zap.Error(err))
			}
		}()
	}

	zap.L().Info("Starting pinger service", zap.String("service", serviceName))

	staticServers, err := resolveServers(ctx, cfg, netResolver{})
	if err != nil {
		return fmt.Errorf("resolving servers: %w", err)
	}
	if len(staticServers) == 0 && cfg.Discovery.URL == "" {
		return errors.New("no servers configured and no discovery URL set")
	}
	zap.L().Info("Resolved static servers", zap.Int("count", len(staticServers)))

	meterProvider, err := setupMetrics(ctx, serviceName, otlp)
	if err != nil {
		zap.L().Error("OpenTelemetry metrics setup failed; telemetry disabled", zap.Error(err))
	} else {
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := meterProvider.Shutdown(shutdownCtx); err != nil {
				zap.L().Error("OpenTelemetry metrics shutdown failed", zap.Error(err))
			}
		}()
	}

	store := newMetricsStore()
	var telemetry *pingerTelemetry
	if meterProvider != nil {
		telemetry, err = newPingerTelemetry(len(staticServers))
		if err != nil {
			zap.L().Error("OpenTelemetry internal telemetry setup failed", zap.Error(err))
			telemetry = nil
		}
		if err := registerMetrics(store); err != nil {
			zap.L().Error("OpenTelemetry metrics registration failed", zap.Error(err))
		}
	}

	if core.Once {
		servers, err := onceServers(ctx, cfg, staticServers)
		if err != nil {
			return err
		}
		return runOnce(ctx, servers, store, telemetry)
	}

	manager := newTargetManager(ctx, cfg, store, telemetry, netResolver{})
	manager.setStatic(staticServers)
	if cfg.Discovery.URL != "" {
		go manager.runDiscovery(ctx, cfg.Discovery)
	}

	<-ctx.Done()
	manager.stop()
	return nil
}

// onceServers loads the static canaries plus one discovery snapshot. A
// discovery failure or an empty snapshot is fatal in --once mode, preserving
// the cluster validation gate.
func onceServers(ctx context.Context, cfg Config, static []serverSpec) ([]serverSpec, error) {
	if cfg.Discovery.URL == "" {
		return static, nil
	}

	payload, err := fetchDiscovery(ctx, cfg.Discovery.URL, cfg.Discovery.Timeout.Duration())
	if err != nil {
		return nil, fmt.Errorf("discovery: %w", err)
	}
	targets := discoveredServers(payload, cfg.Defaults, cfg.Discovery.MaxTargets)
	if len(targets) == 0 {
		return nil, errors.New("discovery returned no targets")
	}
	discovered, err := resolveDiscovered(ctx, targets, netResolver{}, cfg.Discovery.AllowPrivate)
	if err != nil {
		return nil, fmt.Errorf("resolving discovered servers: %w", err)
	}
	zap.L().Info("Discovery loaded",
		zap.Int("discovered", len(discovered)),
		zap.String("generated_at", payload.GeneratedAt),
		zap.Strings("sources", payload.Sources),
	)

	merged := make([]serverSpec, 0, len(static)+len(discovered))
	seen := make(map[string]struct{}, len(static)+len(discovered))
	for _, server := range append(static, discovered...) {
		key := serverKey(server)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		merged = append(merged, server)
	}
	return merged, nil
}

// resolveServiceName picks the telemetry service name, honoring
// OTEL_SERVICE_NAME over the configured service.name.
func resolveServiceName(configName string) string {
	if name := os.Getenv("OTEL_SERVICE_NAME"); name != "" {
		return name
	}
	if configName != "" {
		return configName
	}
	return "pinger"
}

func resolveServers(ctx context.Context, cfg Config, resolver srvResolver) ([]serverSpec, error) {
	servers := make([]serverSpec, 0, len(cfg.Servers))
	for _, server := range cfg.Servers {
		host, port, hasPort, err := splitAddress(server.Address, server.Port)
		if err != nil {
			return nil, fmt.Errorf("server %q: %w", server.Name, err)
		}

		dialHost, dialPort := host, port
		if !hasPort && net.ParseIP(host) == nil {
			dialHost, dialPort = resolveTarget(ctx, resolver, host)
			if dialHost != host || dialPort != port {
				zap.L().Debug("Resolved SRV target",
					zap.String("server", server.Name),
					zap.String("original", net.JoinHostPort(host, strconv.Itoa(port))),
					zap.String("target", net.JoinHostPort(dialHost, strconv.Itoa(dialPort))),
				)
			}
		}

		servers = append(servers, serverSpec{
			Name:         server.Name,
			Host:         host,
			Port:         port,
			DialHost:     dialHost,
			DialPort:     dialPort,
			Config:       server,
			AllowPrivate: true,
		})
	}
	return servers, nil
}

// splitAddress parses a server address into a hostname, port, and whether the
// address carried an explicit port. A bracketed IPv6 host:port is handled via
// net.SplitHostPort; a bare IPv6 literal is treated as a hostname.
func splitAddress(address string, port int) (host string, resolvedPort int, hasPort bool, err error) {
	if address == "" {
		return "", 0, false, errors.New("server address is required")
	}
	if host, portStr, splitErr := net.SplitHostPort(address); splitErr == nil {
		parsed, convErr := strconv.Atoi(portStr)
		if convErr != nil {
			return "", 0, false, fmt.Errorf("invalid port %q: %w", portStr, convErr)
		}
		return host, parsed, true, nil
	}
	if port == 0 {
		return address, DefaultServer.Port, false, nil
	}
	return address, port, true, nil
}

const onceConcurrency = 8

// pingOutcome records the result of a single target ping.
type pingOutcome struct {
	name     string
	err      error
	optional bool
}

func runOnce(ctx context.Context, servers []serverSpec, store *metricsStore, telemetry *pingerTelemetry) error {
	return runOnceWithPinger(ctx, servers, store, telemetry, pingServer)
}

// runOnceWithPinger pings every target through pingFn using a bounded worker
// pool, records the results, and returns an error when any target failed.
func runOnceWithPinger(ctx context.Context, servers []serverSpec, store *metricsStore, telemetry *pingerTelemetry, pingFn func(context.Context, serverSpec) (pingResult, error)) error {
	total := len(servers)
	outcomes := make(chan pingOutcome, total)

	var wg sync.WaitGroup
	sem := make(chan struct{}, onceConcurrency)
	for _, server := range servers {
		wg.Add(1)
		go func(target serverSpec) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			status, err := pingFn(ctx, target)
			recordPingResult(ctx, target, status, err, store, telemetry)
			outcomes <- pingOutcome{name: target.Name, err: err, optional: target.Optional}
		}(server)
	}
	wg.Wait()
	close(outcomes)

	results := make([]pingOutcome, 0, total)
	for outcome := range outcomes {
		results = append(results, outcome)
	}

	succeeded, failed, optionalFailed := countOutcomes(results)
	zap.L().Info("Ping run complete",
		zap.Int("succeeded", succeeded),
		zap.Int("failed", failed),
		zap.Int("optional_failed", optionalFailed),
		zap.Int("total", total),
	)

	if failed > 0 {
		return fmt.Errorf("%d of %d required targets failed", failed, total)
	}
	return nil
}

// countOutcomes tallies successful, required-failed, and optional-failed
// outcomes. Optional discovered servers do not fail --once runs.
func countOutcomes(outcomes []pingOutcome) (succeeded, failed, optionalFailed int) {
	for _, outcome := range outcomes {
		switch {
		case outcome.err == nil:
			succeeded++
		case outcome.optional:
			optionalFailed++
		default:
			failed++
		}
	}
	return succeeded, failed, optionalFailed
}

// recordPingResult logs and stores a single ping result for both the one-shot
// and long-running loop paths. Failures are logged at ERROR level so they are
// visible at the default verbosity.
func recordPingResult(ctx context.Context, server serverSpec, status pingResult, err error, store *metricsStore, telemetry *pingerTelemetry) {
	key := serverKey(server)
	address := net.JoinHostPort(server.DialHost, strconv.Itoa(server.DialPort))
	if err != nil {
		zap.L().Error("Ping failed", zap.String("server", server.Name), zap.String("address", address), zap.Error(err))
		if store != nil {
			store.update(key, statusSnapshot{Up: false, ServerName: server.Name, ServerAddress: address})
		}
		if telemetry != nil {
			telemetry.recordPing(ctx, server.Name, address, false)
		}
		return
	}

	zap.L().Info("Ping success", zap.String("server", server.Name), zap.String("address", address), zap.Int64("latency_ms", int64(status.LatencyMs)))
	if store != nil {
		store.update(key, statusSnapshot{
			LatencyMs:       status.LatencyMs,
			PlayersOnline:   status.PlayersOnline,
			PlayersMax:      status.PlayersMax,
			VersionName:     status.VersionName,
			VersionProtocol: status.VersionProtocol,
			Up:              true,
			ServerName:      server.Name,
			ServerAddress:   address,
		})
	}
	if telemetry != nil {
		telemetry.recordPing(ctx, server.Name, address, true)
	}
}

func runServerLoop(ctx context.Context, server serverSpec, store *metricsStore, telemetry *pingerTelemetry) {
	zap.L().Info("Starting loop for server",
		zap.String("server", server.Name),
		zap.String("address", net.JoinHostPort(server.DialHost, strconv.Itoa(server.DialPort))),
	)

	backoff := server.Config.BackoffInitial.Duration()
	if backoff <= 0 {
		backoff = server.Config.Interval.Duration()
	}
	if backoff <= 0 {
		backoff = 30 * time.Second
	}

	// Spread the initial ping so many targets do not stampede at startup.
	if !sleep(ctx, initialJitter()) {
		return
	}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		status, err := pingServer(ctx, server)
		recordPingResult(ctx, server, status, err, store, telemetry)

		if err != nil {
			backoff = nextBackoff(backoff, server.Config)
			if !sleep(ctx, backoff) {
				return
			}
			continue
		}

		backoff = server.Config.Interval.Duration()
		if !sleep(ctx, backoff) {
			return
		}
	}
}

func nextBackoff(current time.Duration, cfg ServerConfig) time.Duration {
	next := time.Duration(float64(current) * cfg.BackoffMultiplier)
	if next < current {
		next = current
	}
	maxBackoff := cfg.BackoffMax.Duration()
	if maxBackoff > 0 && next > maxBackoff {
		return maxBackoff
	}
	return next
}

func sleep(ctx context.Context, duration time.Duration) bool {
	if duration <= 0 {
		return true
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

const initialJitterMax = time.Second

// initialJitter returns a short random duration used to stagger the first ping
// of each long-running loop.
func initialJitter() time.Duration {
	return time.Duration(rand.Int64N(int64(initialJitterMax)))
}

type pingResult struct {
	LatencyMs       float64
	PlayersOnline   int64
	PlayersMax      int64
	VersionName     string
	VersionProtocol int64
}

func pingServer(ctx context.Context, server serverSpec) (pingResult, error) {
	timeout := server.Config.Timeout.Duration()
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	address := net.JoinHostPort(server.DialHost, strconv.Itoa(server.DialPort))
	zap.L().Debug("Dialing server", zap.String("server", server.Name), zap.String("address", address))

	dialer := &net.Dialer{Timeout: timeout}
	if server.Discovered && !server.AllowPrivate {
		dialer.Control = blockPrivateControl
	}
	conn, err := dialer.DialContext(pingCtx, "tcp", address)
	if err != nil {
		return pingResult{}, err
	}
	defer func() { _ = conn.Close() }()

	mcConn, startReadLoop := netmc.NewMinecraftConn(pingCtx, conn, proto.ClientBound, timeout, timeout, 0)
	if mcConn == nil {
		return pingResult{}, errors.New("minecraft connection is nil")
	}
	// Status pings read the response synchronously via Reader().ReadPacket, so
	// the asynchronous read loop is intentionally not started.
	_ = startReadLoop
	mcConn.SetAutoReading(false)

	handshake := packet.Handshake{
		ProtocolVersion: int(DefaultServer.Version.Protocol),
		ServerAddress:   server.Host,
		Port:            server.Port,
		NextStatus:      int(packet.StatusHandshakeIntent),
	}

	mcConn.SetProtocol(DefaultServer.Version.Protocol)
	mcConn.SetState(state.Handshake)

	if err := mcConn.WritePacket(&handshake); err != nil {
		return pingResult{}, err
	}

	mcConn.SetProtocol(DefaultServer.Version.Protocol)
	mcConn.SetState(state.Status)

	statusRequest := packet.StatusRequest{}
	if err := mcConn.WritePacket(&statusRequest); err != nil {
		return pingResult{}, err
	}

	pc, err := mcConn.Reader().ReadPacket()
	if err != nil {
		return pingResult{}, err
	}
	if pc == nil {
		return pingResult{}, errors.New("received nil packet")
	}
	if !pc.KnownPacket() {
		return pingResult{}, errors.New("received unknown packet")
	}

	resp, ok := pc.Packet.(*packet.StatusResponse)
	if !ok {
		return pingResult{}, errors.New("unexpected packet type")
	}

	var payload statusPayload
	if err := json.Unmarshal([]byte(resp.Status), &payload); err != nil {
		return pingResult{}, err
	}

	return pingResult{
		LatencyMs:       float64(time.Since(start).Milliseconds()),
		PlayersOnline:   int64(payload.Players.Online),
		PlayersMax:      int64(payload.Players.Max),
		VersionName:     payload.Version.Name,
		VersionProtocol: int64(payload.Version.Protocol),
	}, nil
}
