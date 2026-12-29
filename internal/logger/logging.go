package logger

import (
	"strings"

	"github.com/agent-smith/internal/config"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var Logger *zap.Logger
var undoGlobals func()

func InitializeLogging(cfg config.LoggerConfig) error {
	zapConfig := zap.NewDevelopmentConfig()

	if strings.EqualFold(cfg.Environment, "prod") {
		zapConfig = zap.NewProductionConfig()
	}
	zapConfig.DisableStacktrace = true
	zapConfig.Encoding = "json"

	level := zapcore.DebugLevel
	switch strings.ToLower(cfg.Level) {
	case "debug":
		level = zapcore.DebugLevel
	case "info":
		level = zapcore.InfoLevel
	case "warn":
		level = zapcore.WarnLevel
	case "error":
		level = zapcore.ErrorLevel
	}

	zapConfig.Level = zap.NewAtomicLevelAt(level)
	l, err := zapConfig.Build()
	if err != nil {
		return err
	}
	Logger = l
	undoGlobals = zap.ReplaceGlobals(l)

	return nil
}

func Sync() {
	if Logger != nil {
		_ = Logger.Sync()
	}
	if undoGlobals != nil {
		undoGlobals()
	}

}

func L() *zap.Logger {
	if Logger != nil {
		return Logger
	}
	return zap.L()
}
