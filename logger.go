package go_logger

import (
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type Config struct {
	Type        string
	Level       string
	OutputPath  string
	ServiceName string
	Version     string
}

const (
	typeDevelopment = "dev"
	typeProduction  = "prod"
)

const (
	levelDebug = "debug"
	levelInfo  = "info"
	levelWarn  = "warn"
	levelError = "error"
	levelPanic = "panic"
	levelFatal = "fatal"
)

type needRebuild struct {
	mu   sync.Mutex
	need bool
}

type Logger struct {
	config  *Config
	version string
	// Deprecated: Zap is deprecated, in version 0.0.? being hidden
	Zap   *zap.Logger
	zapMu sync.Mutex
	nr    *needRebuild
	local bool
}

func (l *Logger) Printf(msg string, arg ...any) {
	l.Zap.Debug(fmt.Sprintf(msg, arg...))
}

func New(config *Config) (*Logger, error) {
	logger := new(Logger)
	logger.config = config
	logger.zapMu = sync.Mutex{}
	logger.version = config.Version
	logger.local = false

	if err := logger.build(config.ServiceName); err != nil {
		return nil, err
	}

	// start rebuilding
	go logger.rebuilding(config.ServiceName)

	return logger, nil
}

func (l *Logger) build(serviceName string) error {
	nr := &needRebuild{
		mu:   sync.Mutex{},
		need: false,
	}

	l.nr = nr
	ws := &WriteSyncer{nr: nr}

	facFunc := func(url *url.URL) (zap.Sink, error) {
		conn, err := net.Dial("tcp", fmt.Sprintf("%s:%s", url.Hostname(), url.Port()))
		if err != nil {
			return nil, fmt.Errorf("failed to setup a TCP sink - %w", err)
		}

		ws.conn = conn
		return ws, nil
	}

	if err := zap.RegisterSink("tcp", facFunc); err != nil {
		return err
	}

	logger, err := build(l.config, true, l.version, serviceName)
	if err != nil {
		nr.need = true
		logger, err = build(l.config, false, l.version, serviceName)
		if err != nil {
			return fmt.Errorf("failed to get logger - %w", err)
		}
	}

	l.Zap = logger

	return nil
}

func (l *Logger) rebuilding(serviceName string) {
	for {
		time.Sleep(10 * time.Second)
		if !l.nr.need {
			continue
		}

		if !l.local {
			l.buildLocalLogger(serviceName)
			l.Zap.Info("connection to fluent is lost")
			l.Zap.Info("start local logger")
		}

		logger, err := build(l.config, true, l.version, serviceName)
		if err != nil {
			continue
		}

		l.zapMu.Lock()
		l.nr.mu.Lock()

		l.Zap = logger
		l.nr.need = false
		l.local = false

		l.Zap.Info("reconnection to fluent is successful")

		l.nr.mu.Unlock()
		l.zapMu.Unlock()
	}
}

func (l *Logger) buildLocalLogger(serviceName string) {
	logger, err := build(l.config, false, l.version, serviceName)
	if err != nil {
		l.Zap.Error("failed to build logger", zap.Error(err))
	}

	l.zapMu.Lock()
	l.local = true
	l.Zap = logger
	l.zapMu.Unlock()
}

func (l *Logger) LOG(lvl zapcore.Level, msg string, fields ...zap.Field) {
	l.Zap.Log(lvl, msg, fields...)
}

func (l *Logger) DEBUG(msg string, fields ...zap.Field) {
	l.Zap.Log(zapcore.DebugLevel, msg, fields...)
}

func (l *Logger) INFO(msg string, fields ...zap.Field) {
	l.Zap.Log(zapcore.InfoLevel, msg, fields...)
}

func (l *Logger) WARNING(msg string, fields ...zap.Field) {
	l.Zap.Log(zapcore.WarnLevel, msg, fields...)
}

func (l *Logger) ERROR(msg string, fields ...zap.Field) {
	l.Zap.Log(zapcore.ErrorLevel, msg, fields...)
}

func (l *Logger) PANIC(msg string, fields ...zap.Field) {
	l.Zap.Log(zapcore.PanicLevel, msg, fields...)
}

func (l *Logger) FATAL(msg string, fields ...zap.Field) {
	l.Zap.Log(zapcore.FatalLevel, msg, fields...)
}

func newConfig(config *Config, withOutputPath bool) (*zap.Config, error) {
	var loggerConfig zap.Config

	switch config.Type {
	case typeProduction:
		loggerConfig = zap.NewProductionConfig()
	case typeDevelopment:
		loggerConfig = zap.NewDevelopmentConfig()
	default:
		return nil, fmt.Errorf("unknown logger type %s", config.Type)
	}

	var level zapcore.Level
	switch config.Level {
	case levelDebug:
		level = zap.DebugLevel
	case levelInfo:
		level = zap.InfoLevel
	case levelWarn:
		level = zap.WarnLevel
	case levelError:
		level = zap.ErrorLevel
	case levelPanic:
		level = zap.PanicLevel
	case levelFatal:
		level = zap.FatalLevel
	default:
		return nil, fmt.Errorf("unknown logger level %s", config.Level)
	}

	if withOutputPath {
		if config.OutputPath != "" {
			loggerConfig.OutputPaths = strings.Split(config.OutputPath, ",")
		}
	}

	loggerConfig.Level = zap.NewAtomicLevelAt(level)
	loggerConfig.EncoderConfig.TimeKey = "time"
	loggerConfig.EncoderConfig.EncodeTime = zapcore.RFC3339NanoTimeEncoder
	loggerConfig.EncoderConfig.NameKey = "service"

	return &loggerConfig, nil
}

func build(config *Config, withOutputPath bool, version string, serviceName string) (*zap.Logger, error) {
	loggerConfig, err := newConfig(config, withOutputPath)
	if err != nil {
		return nil, err
	}

	logger, err := loggerConfig.Build()
	if err != nil {
		return nil, fmt.Errorf("failed to build logger: %w", err)
	}

	logger = logger.Named(serviceName).With(zap.String("version", version), zap.Namespace("fields"))

	return logger, nil
}
