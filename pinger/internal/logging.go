package pinger

import (
	"context"
	"os"

	"go.opentelemetry.io/contrib/bridges/otelzap"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/log/global"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func setupLogging(
	ctx context.Context,
	serviceName string,
	endpoint string,
	stdoutLevel int,
) (*sdklog.LoggerProvider, *zap.Logger, error) {
	exporter, err := otlploggrpc.New(
		ctx,
		otlploggrpc.WithEndpoint(endpoint),
		otlploggrpc.WithInsecure(),
	)
	if err != nil {
		return nil, nil, err
	}

	resource, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceNameKey.String(serviceName),
		),
	)
	if err != nil {
		return nil, nil, err
	}

	provider := sdklog.NewLoggerProvider(
		sdklog.WithProcessor(sdklog.NewBatchProcessor(exporter)),
		sdklog.WithResource(resource),
	)
	global.SetLoggerProvider(provider)

	otelCore := otelzap.NewCore(serviceName, otelzap.WithLoggerProvider(provider))
	consoleEncoder := zapcore.NewConsoleEncoder(zap.NewDevelopmentEncoderConfig())
	consoleCore := zapcore.NewCore(
		consoleEncoder,
		zapcore.Lock(os.Stdout),
		resolveConsoleLevel(stdoutLevel),
	)

	logger := zap.New(zapcore.NewTee(consoleCore, otelCore))
	return provider, logger, nil
}

func resolveConsoleLevel(level int) zapcore.Level {
	switch level {
	case 4:
		return zapcore.DebugLevel
	case 3:
		return zapcore.InfoLevel
	case 2:
		return zapcore.WarnLevel
	case 1:
		return zapcore.ErrorLevel
	default:
		return zapcore.FatalLevel
	}
}

func configureLogging(logger *zap.Logger) {
	if logger == nil {
		return
	}
	zap.ReplaceGlobals(logger)
	_ = zap.RedirectStdLog(logger)
}
