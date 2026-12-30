// Package logger provides the process-wide logger used by raven-go.
// It wraps zap and supports console/stdout logging, JSON or console encoding,
// daily rotating log files, retention, and sampling for hot paths.
package logger

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	rotatelogs "github.com/lestrrat-go/file-rotatelogs"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var (
	globalLogger *zap.SugaredLogger
	globalAtom   zap.AtomicLevel
	globalCloser io.Closer
)

// Config controls logger initialization.
type Config struct {
	Level            string
	Format           string
	OutputPath       string
	RotateDaily      bool
	RetentionDays    int
	SamplingEnabled  bool
	SampleInitial    int
	SampleThereafter int
}

// DefaultConfig returns the default logger configuration.
func DefaultConfig() *Config {
	return &Config{
		Level:            "info",
		Format:           "json",
		OutputPath:       "stdout",
		RotateDaily:      true,
		RetentionDays:    14,
		SamplingEnabled:  true,
		SampleInitial:    10,
		SampleThereafter: 100,
	}
}

// Init initializes the global logger.
// If OutputPath is "stdout" or empty, logs are written to stdout only.
// Otherwise, logs are written to stdout and a daily rotated file.
func Init(cfg *Config) error {
	Close()

	if cfg == nil {
		cfg = DefaultConfig()
	} else {
		cfg = normalizeConfig(cfg)
	}

	globalAtom = zap.NewAtomicLevelAt(parseLevel(cfg.Level))

	encoderCfg := zap.NewProductionEncoderConfig()
	encoderCfg.TimeKey = "ts"
	encoderCfg.EncodeTime = zapcore.ISO8601TimeEncoder
	encoderCfg.EncodeLevel = zapcore.CapitalLevelEncoder
	encoderCfg.EncodeDuration = zapcore.MillisDurationEncoder

	var encoder zapcore.Encoder
	switch strings.ToLower(strings.TrimSpace(cfg.Format)) {
	case "console":
		encoder = zapcore.NewConsoleEncoder(encoderCfg)
	default:
		encoder = zapcore.NewJSONEncoder(encoderCfg)
	}

	writeSyncer, closer, err := buildWriteSyncer(cfg)
	if err != nil {
		return err
	}
	globalCloser = closer

	core := zapcore.NewCore(encoder, writeSyncer, globalAtom)
	if cfg.SamplingEnabled {
		initial := cfg.SampleInitial
		if initial <= 0 {
			initial = 10
		}
		thereafter := cfg.SampleThereafter
		if thereafter <= 0 {
			thereafter = 100
		}
		core = zapcore.NewSamplerWithOptions(core, time.Second, initial, thereafter)
	}

	hostname, _ := os.Hostname()
	baseLogger := zap.New(
		core,
		zap.AddCaller(),
		zap.AddCallerSkip(1),
		zap.AddStacktrace(zap.ErrorLevel),
		zap.ErrorOutput(zapcore.Lock(zapcore.AddSync(os.Stderr))),
		zap.Fields(
			zap.String("hostname", hostname),
			zap.String("service", "raven-go"),
		),
	)

	globalLogger = baseLogger.Sugar()
	return nil
}

func normalizeConfig(cfg *Config) *Config {
	out := *cfg
	if out.Level == "" {
		out.Level = "info"
	}
	if out.Format == "" {
		out.Format = "json"
	}
	if out.OutputPath == "" {
		out.OutputPath = "stdout"
	}
	if out.RetentionDays <= 0 {
		out.RetentionDays = 14
	}
	if out.SampleInitial <= 0 {
		out.SampleInitial = 10
	}
	if out.SampleThereafter <= 0 {
		out.SampleThereafter = 100
	}
	return &out
}

func parseLevel(level string) zapcore.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return zap.DebugLevel
	case "warn", "warning":
		return zap.WarnLevel
	case "error":
		return zap.ErrorLevel
	default:
		return zap.InfoLevel
	}
}

func buildWriteSyncer(cfg *Config) (zapcore.WriteSyncer, io.Closer, error) {
	if cfg.OutputPath == "" || cfg.OutputPath == "stdout" {
		return zapcore.Lock(zapcore.AddSync(os.Stdout)), nil, nil
	}

	dir := filepath.Dir(cfg.OutputPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, fmt.Errorf("failed to create log directory %s: %w", dir, err)
	}

	if cfg.RotateDaily {
		pattern := dailyLogPattern(cfg.OutputPath)
		options := []rotatelogs.Option{
			rotatelogs.WithRotationTime(24 * time.Hour),
			rotatelogs.WithLocation(time.Local),
		}
		if cfg.RetentionDays > 0 {
			options = append(options, rotatelogs.WithMaxAge(time.Duration(cfg.RetentionDays)*24*time.Hour))
		}

		rotator, err := rotatelogs.New(pattern, options...)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create rotating log writer: %w", err)
		}

		writer := zapcore.NewMultiWriteSyncer(
			zapcore.Lock(zapcore.AddSync(os.Stdout)),
			zapcore.Lock(zapcore.AddSync(rotator)),
		)
		return writer, rotator, nil
	}

	file, err := os.OpenFile(cfg.OutputPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open log file %s: %w", cfg.OutputPath, err)
	}

	writer := zapcore.NewMultiWriteSyncer(
		zapcore.Lock(zapcore.AddSync(os.Stdout)),
		zapcore.Lock(zapcore.AddSync(file)),
	)
	return writer, file, nil
}

func dailyLogPattern(outputPath string) string {
	clean := filepath.Clean(outputPath)
	dir := filepath.Dir(clean)
	base := filepath.Base(clean)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	if ext == "" {
		ext = ".log"
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%%Y%%m%%d%s", name, ext))
}

// L returns the global logger. If Init has not been called, a production logger is returned.
func L() *zap.SugaredLogger {
	if globalLogger == nil {
		fallback, _ := zap.NewProduction()
		return fallback.Sugar()
	}
	return globalLogger
}

// With returns a logger with additional structured fields.
func With(fields ...zap.Field) *zap.SugaredLogger {
	return L().Desugar().With(fields...).Sugar()
}

// Debugw logs at debug level.
func Debugw(msg string, keysAndValues ...interface{}) {
	L().Debugw(msg, keysAndValues...)
}

// Infow logs at info level.
func Infow(msg string, keysAndValues ...interface{}) {
	L().Infow(msg, keysAndValues...)
}

// Warnw logs at warn level.
func Warnw(msg string, keysAndValues ...interface{}) {
	L().Warnw(msg, keysAndValues...)
}

// Errorw logs at error level.
func Errorw(msg string, keysAndValues ...interface{}) {
	L().Errorw(msg, keysAndValues...)
}

// Sync flushes buffered logs.
func Sync() {
	if globalLogger != nil {
		_ = globalLogger.Sync()
	}
}

// Close flushes and releases logger resources.
func Close() {
	Sync()
	if globalCloser != nil {
		_ = globalCloser.Close()
		globalCloser = nil
	}
	globalLogger = nil
}
