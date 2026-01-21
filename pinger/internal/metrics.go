package pinger

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

type statusSnapshot struct {
	LatencyMs       float64
	PlayersOnline   int64
	PlayersMax      int64
	VersionName     string
	VersionProtocol int64
	Description     string
	Up              bool
	ServerName      string
}

type pingerTelemetry struct {
	startTime  time.Time
	targets    int64
	pingsTotal metric.Int64Counter
}

func newPingerTelemetry(targets int) (*pingerTelemetry, error) {
	meter := otel.Meter("pinger")
	pingsTotal, err := meter.Int64Counter("mc.pinger.pings_total")
	if err != nil {
		return nil, err
	}
	uptimeGauge, err := meter.Float64ObservableGauge("mc.pinger.uptime_seconds")
	if err != nil {
		return nil, err
	}
	activeTargetsGauge, err := meter.Int64ObservableGauge("mc.pinger.active_targets")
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
		observer.ObserveInt64(activeTargetsGauge, telemetry.targets)
		return nil
	}, uptimeGauge, activeTargetsGauge)
	if err != nil {
		return nil, err
	}

	return telemetry, nil
}

func (telemetry *pingerTelemetry) recordPing(ctx context.Context, serverName string, success bool) {
	if telemetry == nil {
		return
	}
	status := "error"
	if success {
		status = "success"
	}
	telemetry.pingsTotal.Add(ctx, 1, metric.WithAttributes(
		attribute.String("server.name", serverName),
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
	endpoint string,
) (*sdkmetric.MeterProvider, error) {
	exporter, err := otlpmetricgrpc.New(
		ctx,
		otlpmetricgrpc.WithEndpoint(endpoint),
		otlpmetricgrpc.WithInsecure(),
	)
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

func normalizeEndpoint(endpoint string) string {
	if endpoint == "" {
		endpoint = os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	}
	if endpoint == "" {
		return "localhost:4317"
	}
	endpoint = strings.TrimPrefix(endpoint, "http://")
	endpoint = strings.TrimPrefix(endpoint, "https://")
	return endpoint
}

func registerMetrics(store *metricsStore) error {
	meter := otel.Meter("pinger")
	latencyGauge, err := meter.Float64ObservableGauge("mc.ping.latency_ms")
	if err != nil {
		return err
	}
	playersOnlineGauge, err := meter.Int64ObservableGauge("mc.players.online")
	if err != nil {
		return err
	}
	playersMaxGauge, err := meter.Int64ObservableGauge("mc.players.max")
	if err != nil {
		return err
	}
	versionProtocolGauge, err := meter.Int64ObservableGauge("mc.version.protocol")
	if err != nil {
		return err
	}
	upGauge, err := meter.Int64ObservableGauge("mc.ping.up")
	if err != nil {
		return err
	}

	_, err = meter.RegisterCallback(func(ctx context.Context, observer metric.Observer) error {
		for _, status := range store.snapshot() {
			attrs := []attribute.KeyValue{
				attribute.String("server.name", status.ServerName),
			}
			if status.VersionName != "" {
				attrs = append(attrs, attribute.String("mc.version.name", status.VersionName))
			}
			if status.Description != "" {
				attrs = append(attrs, attribute.String("mc.description", status.Description))
			}
			if status.Up {
				observer.ObserveFloat64(latencyGauge, status.LatencyMs, metric.WithAttributes(attrs...))
				observer.ObserveInt64(playersOnlineGauge, status.PlayersOnline, metric.WithAttributes(attrs...))
				observer.ObserveInt64(playersMaxGauge, status.PlayersMax, metric.WithAttributes(attrs...))
				observer.ObserveInt64(versionProtocolGauge, status.VersionProtocol, metric.WithAttributes(attrs...))
			}
			upValue := int64(0)
			if status.Up {
				upValue = 1
			}
			observer.ObserveInt64(upGauge, upValue, metric.WithAttributes(attrs...))
		}
		return nil
	}, latencyGauge, playersOnlineGauge, playersMaxGauge, versionProtocolGauge, upGauge)
	if err != nil {
		return err
	}

	return nil
}
