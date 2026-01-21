package pinger

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.minekube.com/gate/pkg/edition/java/netmc"
	"go.minekube.com/gate/pkg/edition/java/proto/packet"
	"go.minekube.com/gate/pkg/edition/java/proto/state"
	javaVersion "go.minekube.com/gate/pkg/edition/java/proto/version"
	"go.minekube.com/gate/pkg/gate/proto"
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
	Description any `json:"description"`
}

type serverSpec struct {
	Name   string
	Host   string
	Port   int
	Config ServerConfig
}

type stringList []string

func (list *stringList) String() string {
	return strings.Join(*list, ",")
}

func (list *stringList) Set(value string) error {
	*list = append(*list, value)
	return nil
}

func Run() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	configPath := flag.String("config", "pinger.toml", "Path to pinger config")
	otlpEndpoint := flag.String("otlp-endpoint", "", "OTLP collector endpoint")
	once := flag.Bool("once", false, "Run one ping iteration and exit")
	var cliServers stringList
	flag.Var(&cliServers, "server", "Server to ping (host:port). Can be repeated")

	verboseCount, filteredArgs := parseVerboseArgs(os.Args[1:])
	if err := flag.CommandLine.Parse(filteredArgs); err != nil {
		os.Exit(2)
	}

	log.Println("Loading config from:", *configPath)
	cfg, err := loadConfig(*configPath)
	if err != nil {
		log.Println("Failed to load config:", err)
		os.Exit(1)
	}
	log.Println("Config loaded successfully")

	endpoint := normalizeEndpoint(*otlpEndpoint)
	logProvider, logger, err := setupLogging(ctx, cfg.Service.Name, endpoint, verboseCount)
	if err != nil {
		log.Println("OpenTelemetry logging setup failed:", err)
	} else {
		configureLogging(logger)
		defer func() {
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer shutdownCancel()
			if err := logProvider.Shutdown(shutdownCtx); err != nil {
				log.Println("OpenTelemetry logging shutdown failed:", err)
			}
		}()
	}

	log.Println("Starting pinger service...")

	servers, err := resolveServers(cfg, cliServers)
	if err != nil {
		log.Println("Failed to resolve servers:", err)
		os.Exit(1)
	}
	log.Printf("Resolved %d servers\n", len(servers))

	meterProvider, err := setupMetrics(ctx, cfg.Service.Name, endpoint)
	if err != nil {
		log.Println("OpenTelemetry setup failed:", err)
		os.Exit(1)
	}
	log.Println("OpenTelemetry setup complete")
	defer func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := meterProvider.Shutdown(shutdownCtx); err != nil {
			log.Println("OpenTelemetry shutdown failed:", err)
		}
	}()

	store := newMetricsStore()
	telemetry, err := newPingerTelemetry(len(servers))
	if err != nil {
		log.Println("OpenTelemetry internal telemetry setup failed:", err)
		os.Exit(1)
	}
	if err := registerMetrics(store); err != nil {
		log.Println("OpenTelemetry metrics registration failed:", err)
		os.Exit(1)
	}

	if *once {
		runOnce(ctx, servers, store, telemetry)
		return
	}

	var wg sync.WaitGroup
	for _, server := range servers {
		wg.Add(1)
		go func(target serverSpec) {
			defer wg.Done()
			runServerLoop(ctx, target, store, telemetry)
		}(server)
	}

	<-ctx.Done()
	wg.Wait()
}

func resolveServers(cfg Config, cliServers []string) ([]serverSpec, error) {
	if len(cliServers) > 0 {
		servers := make([]serverSpec, 0, len(cliServers))
		for _, entry := range cliServers {
			host, port, err := splitAddress(entry, 0)
			if err != nil {
				return nil, err
			}
			server := ServerConfig{
				Name:              fmt.Sprintf("%s:%d", host, port),
				Address:           host,
				Port:              port,
				Interval:          cfg.Defaults.Interval,
				Timeout:           cfg.Defaults.Timeout,
				BackoffInitial:    cfg.Defaults.BackoffInitial,
				BackoffMax:        cfg.Defaults.BackoffMax,
				BackoffMultiplier: cfg.Defaults.BackoffMultiplier,
			}
			servers = append(servers, serverSpec{
				Name:   server.Name,
				Host:   host,
				Port:   port,
				Config: server,
			})
		}
		return servers, nil
	}

	if len(cfg.Servers) == 0 {
		return nil, errors.New("no servers configured")
	}

	servers := make([]serverSpec, 0, len(cfg.Servers))
	for _, server := range cfg.Servers {
		host, port, err := splitAddress(server.Address, server.Port)
		if err != nil {
			return nil, err
		}
		servers = append(servers, serverSpec{
			Name:   server.Name,
			Host:   host,
			Port:   port,
			Config: server,
		})
	}
	return servers, nil
}

func splitAddress(address string, port int) (string, int, error) {
	if address == "" {
		return "", 0, errors.New("server address is required")
	}
	if strings.Contains(address, ":") {
		host, portStr, err := net.SplitHostPort(address)
		if err != nil {
			return "", 0, err
		}
		parsed, err := strconv.Atoi(portStr)
		if err != nil {
			return "", 0, err
		}
		return host, parsed, nil
	}
	if port == 0 {
		port = DefaultServer.Port
	}
	return address, port, nil
}

func runOnce(ctx context.Context, servers []serverSpec, store *metricsStore, telemetry *pingerTelemetry) {
	for _, server := range servers {
		status, err := pingServer(ctx, server)
		if err != nil {
			log.Printf("Ping failed for %s: %v", server.Name, err)
			store.update(server.Name, statusSnapshot{
				Up:         false,
				ServerName: server.Name,
			})
			telemetry.recordPing(ctx, server.Name, false)
			continue
		}
		log.Printf("Ping success for %s: %dms", server.Name, int64(status.LatencyMs))
		store.update(server.Name, statusSnapshot{
			LatencyMs:       status.LatencyMs,
			PlayersOnline:   status.PlayersOnline,
			PlayersMax:      status.PlayersMax,
			VersionName:     status.VersionName,
			VersionProtocol: status.VersionProtocol,
			Description:     status.Description,
			Up:              true,
			ServerName:      server.Name,
		})
		telemetry.recordPing(ctx, server.Name, true)
	}
}

func parseVerboseArgs(args []string) (int, []string) {
	verboseCount := 0
	filtered := make([]string, 0, len(args))
	for _, arg := range args {
		switch arg {
		case "-v", "--v":
			verboseCount++
		case "-vv":
			verboseCount += 2
		case "-vvv":
			verboseCount += 3
		case "-vvvv":
			verboseCount += 4
		default:
			if strings.HasPrefix(arg, "-v") && len(arg) > 2 {
				verboseCount += strings.Count(arg[1:], "v")
				continue
			}
			filtered = append(filtered, arg)
		}
	}
	return verboseCount, filtered
}

func runServerLoop(ctx context.Context, server serverSpec, store *metricsStore, telemetry *pingerTelemetry) {
	fmt.Printf("Starting loop for server: %s (%s:%d)\n", server.Name, server.Host, server.Port)
	backoff := server.Config.BackoffInitial.Duration()
	if backoff <= 0 {
		backoff = server.Config.Interval.Duration()
	}
	if backoff <= 0 {
		backoff = 30 * time.Second
	}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		status, err := pingServer(ctx, server)
		if err != nil {
			// Log the error but keep running
			log.Printf("Ping failed for %s: %v", server.Name, err)

			store.update(server.Name, statusSnapshot{
				Up:         false,
				ServerName: server.Name,
			})
			telemetry.recordPing(ctx, server.Name, false)
			backoff = nextBackoff(backoff, server.Config)
			if !sleep(ctx, backoff) {
				return
			}
			continue
		}

		// Log success occasionally or at debug level if we had one.
		// For now, logging every success might be too noisy in production,
		// but useful for confirmation that it works.
		log.Printf("Ping success for %s: %dms", server.Name, int64(status.LatencyMs))

		store.update(server.Name, statusSnapshot{
			LatencyMs:       status.LatencyMs,
			PlayersOnline:   status.PlayersOnline,
			PlayersMax:      status.PlayersMax,
			VersionName:     status.VersionName,
			VersionProtocol: status.VersionProtocol,
			Description:     status.Description,
			Up:              true,
			ServerName:      server.Name,
		})
		telemetry.recordPing(ctx, server.Name, true)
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

type pingResult struct {
	LatencyMs       float64
	PlayersOnline   int64
	PlayersMax      int64
	VersionName     string
	VersionProtocol int64
	Description     string
}

func pingServer(ctx context.Context, server serverSpec) (pingResult, error) {
	timeout := server.Config.Timeout.Duration()
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(server.Host, strconv.Itoa(server.Port)), timeout)
	if err != nil {
		return pingResult{}, err
	}
	defer func() { _ = conn.Close() }()

	readTimeout := timeout
	writeTimeout := timeout
	mcConn, _ := netmc.NewMinecraftConn(pingCtx, conn, proto.ClientBound, readTimeout, writeTimeout, 0)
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
		Description:     normalizeDescription(payload.Description),
	}, nil
}

func normalizeDescription(desc any) string {
	switch value := desc.(type) {
	case string:
		return value
	default:
		bytes, err := json.Marshal(value)
		if err != nil {
			return fmt.Sprintf("%v", value)
		}
		return string(bytes)
	}
}
