// Package logger provides a structured, levelled logger built on uber-go/zap.
// ISSUE-022 fix: replaces all fmt.Printf calls with structured JSON logging.
//
// Usage:
//
//	logger := logger.New("production")
//	logger.Info("order created", zap.String("order_id", id), zap.Float64("amount", total))
package logger

import (
	"context"
	"os"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type contextKey struct{}

// New creates a production or development logger based on env.
// Production: JSON output, Info level and above, timestamps in ISO 8601.
// Development: Console output, Debug level and above, coloured.
func New(env string) *zap.Logger {
	var cfg zap.Config

	if env == "production" || env == "prod" {
		cfg = zap.NewProductionConfig()
		cfg.EncoderConfig.TimeKey = "ts"
		cfg.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
		cfg.EncoderConfig.MessageKey = "msg"
		cfg.EncoderConfig.LevelKey = "level"
		cfg.EncoderConfig.CallerKey = "caller"
		cfg.EncoderConfig.StacktraceKey = "stacktrace"
	} else {
		cfg = zap.NewDevelopmentConfig()
		cfg.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	}

	log, err := cfg.Build(zap.AddCallerSkip(0))
	if err != nil {
		// Fallback to nop logger so callers don't panic
		return zap.NewNop()
	}
	return log
}

// WithRequestID returns a child logger with the request_id field attached.
func WithRequestID(log *zap.Logger, requestID string) *zap.Logger {
	return log.With(zap.String("request_id", requestID))
}

// FromContext extracts the *zap.Logger from context; returns a nop logger if not found.
func FromContext(ctx context.Context) *zap.Logger {
	if log, ok := ctx.Value(contextKey{}).(*zap.Logger); ok && log != nil {
		return log
	}
	return zap.NewNop()
}

// WithContext returns a new context carrying the given logger.
func WithContext(ctx context.Context, log *zap.Logger) context.Context {
	return context.WithValue(ctx, contextKey{}, log)
}

// Sync flushes any buffered log entries — call at process exit.
func Sync(log *zap.Logger) {
	_ = log.Sync()
}
