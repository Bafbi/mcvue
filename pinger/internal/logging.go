package pinger

import (
	"context"
	"crypto/tls"
	"os"

	"go.opentelemetry.io/contrib/bridges/otelzap"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/log/global"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"google.golang.org/grpc/credentials"
)

func setupLogging(
	ctx context.Context,
	serviceName string,
	otlp otlpConfig,
	stdoutLevel int,
) (*sdklog.LoggerProvider, *zap.Logger, error) {
	opts := []otlploggrpc.Option{otlploggrpc.WithEndpoint(otlp.endpoint)}
	if otlp.insecure {
		opts = append(opts, otlploggrpc.WithInsecure())
	} else {
		opts = append(opts, otlploggrpc.WithTLSCredentials(credentials.NewTLS(&tls.Config{})))
	}

	exporter, err := otlploggrpc.New(ctx, opts...)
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

// newConsoleLogger builds a console-only zap logger at the given verbosity,
// used before (and as a fallback when) OTLP logging is unavailable.
func newConsoleLogger(verbosity int) *zap.Logger {
	consoleEncoder := zapcore.NewConsoleEncoder(zap.NewDevelopmentEncoderConfig())
	consoleCore := zapcore.NewCore(
		consoleEncoder,
		zapcore.Lock(os.Stdout),
		resolveConsoleLevel(verbosity),
	)
	return zap.New(consoleCore)
}

func resolveConsoleLevel(level int) zapcore.Level {
	switch level {
	case 0:
		return zapcore.FatalLevel
	case 1:
		return zapcore.ErrorLevel
	case 2:
		return zapcore.WarnLevel
	case 3:
		return zapcore.InfoLevel
	case 4:
		return zapcore.DebugLevel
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
