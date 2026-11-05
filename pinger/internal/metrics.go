package pinger

import (
	"context"
	"crypto/tls"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"google.golang.org/grpc/credentials"
)

type statusSnapshot struct {
	LatencyMs       float64
	PlayersOnline   int64
	PlayersMax      int64
	VersionName     string
	VersionProtocol int64
	Up              bool
	ServerName      string
	ServerAddress   string
}

type pingerTelemetry struct {
	startTime  time.Time
	targets    int64
	discovered int64
	pingsTotal metric.Int64Counter
}

func newPingerTelemetry(targets int) (*pingerTelemetry, error) {
	meter := otel.Meter("pinger")
	pingsTotal, err := meter.Int64Counter("pinger_pings_total")
	if err != nil {
		return nil, err
	}
	uptimeGauge, err := meter.Float64ObservableGauge("pinger_uptime_seconds")
	if err != nil {
		return nil, err
	}
	activeTargetsGauge, err := meter.Int64ObservableGauge("pinger_active_targets")
	if err != nil {
		return nil, err
	}
	discoveredTargetsGauge, err := meter.Int64ObservableGauge("pinger_discovered_targets")
	if err != nil {
		return nil, err
	}

	telemetry := &pingerTelemetry{
		startTime:  time.Now(),
		targets:    int64(targets),
		pingsTotal: pingsTotal,
	}

	_, err = meter.RegisterCallback(func(ctx context.Context, observer metric.Observer) error {
		observer.ObserveFloat64(uptimeGauge, time.Since(telemetry.startTime).Seconds())
		observer.ObserveInt64(activeTargetsGauge, atomic.LoadInt64(&telemetry.targets))
		observer.ObserveInt64(discoveredTargetsGauge, atomic.LoadInt64(&telemetry.discovered))
		return nil
	}, uptimeGauge, activeTargetsGauge, discoveredTargetsGauge)
	if err != nil {
		return nil, err
	}

	return telemetry, nil
}

func (telemetry *pingerTelemetry) setTargets(total, discovered int) {
	if telemetry == nil {
		return
	}
	atomic.StoreInt64(&telemetry.targets, int64(total))
	atomic.StoreInt64(&telemetry.discovered, int64(discovered))
}

func (telemetry *pingerTelemetry) recordPing(ctx context.Context, serverName, serverAddress string, success bool) {
	if telemetry == nil {
		return
	}
	status := "error"
	if success {
		status = "success"
	}
	telemetry.pingsTotal.Add(ctx, 1, metric.WithAttributes(
		attribute.String("server_name", serverName),
		attribute.String("server_address", serverAddress),
		attribute.String("status", status),
	))
}

type metricsStore struct {
	mu       sync.RWMutex
	statuses map[string]statusSnapshot
}

func newMetricsStore() *metricsStore {
	return &metricsStore{statuses: make(map[string]statusSnapshot)}
}

func (store *metricsStore) update(key string, snapshot statusSnapshot) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.statuses[key] = snapshot
}

func (store *metricsStore) remove(key string) {
	store.mu.Lock()
	defer store.mu.Unlock()
	delete(store.statuses, key)
}

func (store *metricsStore) snapshot() map[string]statusSnapshot {
	store.mu.RLock()
	defer store.mu.RUnlock()
	copy := make(map[string]statusSnapshot, len(store.statuses))
	for key, value := range store.statuses {
		copy[key] = value
	}
	return copy
}

func setupMetrics(
	ctx context.Context,
	serviceName string,
	otlp otlpConfig,
) (*sdkmetric.MeterProvider, error) {
	opts := []otlpmetricgrpc.Option{otlpmetricgrpc.WithEndpoint(otlp.endpoint)}
	if otlp.insecure {
		opts = append(opts, otlpmetricgrpc.WithInsecure())
	} else {
		opts = append(opts, otlpmetricgrpc.WithTLSCredentials(credentials.NewTLS(&tls.Config{})))
	}

	exporter, err := otlpmetricgrpc.New(ctx, opts...)
	if err != nil {
		return nil, err
	}

	resource, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceNameKey.String(serviceName),
		),
	)
	if err != nil {
		return nil, err
	}

	meterProvider := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exporter)),
		sdkmetric.WithResource(resource),
	)
	otel.SetMeterProvider(meterProvider)
	return meterProvider, nil
}

func registerMetrics(store *metricsStore) error {
	meter := otel.Meter("pinger")
	latencyGauge, err := meter.Float64ObservableGauge("pinger_ping_latency_ms")
	if err != nil {
		return err
	}
	playersOnlineGauge, err := meter.Int64ObservableGauge("pinger_players_online")
	if err != nil {
		return err
	}
	playersMaxGauge, err := meter.Int64ObservableGauge("pinger_players_max")
	if err != nil {
		return err
	}
	versionProtocolGauge, err := meter.Int64ObservableGauge("pinger_version_protocol")
	if err != nil {
		return err
	}
	upGauge, err := meter.Int64ObservableGauge("pinger_up")
	if err != nil {
		return err
	}

	_, err = meter.RegisterCallback(func(ctx context.Context, observer metric.Observer) error {
		for _, status := range store.snapshot() {
			// Keep one consistent, bounded attribute set per server. Version is
			// intentionally not an attribute: it is mutable and would split the
			// up/down series on every server upgrade.
			attrs := []attribute.KeyValue{
				attribute.String("server_name", status.ServerName),
				attribute.String("server_address", status.ServerAddress),
			}
			latency, playersOnline, playersMax, versionProtocol := 0.0, int64(0), int64(0), int64(0)
			upValue := int64(0)
			if status.Up {
				latency = status.LatencyMs
				playersOnline = status.PlayersOnline
				playersMax = status.PlayersMax
				versionProtocol = status.VersionProtocol
				upValue = 1
			}
			observer.ObserveFloat64(latencyGauge, latency, metric.WithAttributes(attrs...))
			observer.ObserveInt64(playersOnlineGauge, playersOnline, metric.WithAttributes(attrs...))
			observer.ObserveInt64(playersMaxGauge, playersMax, metric.WithAttributes(attrs...))
			observer.ObserveInt64(versionProtocolGauge, versionProtocol, metric.WithAttributes(attrs...))
			observer.ObserveInt64(upGauge, upValue, metric.WithAttributes(attrs...))
		}
		return nil
	}, latencyGauge, playersOnlineGauge, playersMaxGauge, versionProtocolGauge, upGauge)
	if err != nil {
		return err
	}

	return nil
}
