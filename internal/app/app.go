package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/agent-smith/internal/audit"
	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/gateway"
	"github.com/agent-smith/internal/httpx"
	"github.com/agent-smith/internal/logger"
	"github.com/agent-smith/internal/provider/catalog"
	httptransport "github.com/agent-smith/internal/transport/http"
	"go.uber.org/zap"
)

type App struct {
	cfg    config.Config
	server *http.Server
}

func New(cfg config.Config) (*App, error) {
	if err := logger.InitializeLogging(cfg.Logger); err != nil {
		return nil, err
	}

	resolved, err := config.ResolveKeys(cfg)
	if err != nil {
		return nil, fmt.Errorf("credential resolution failed: %w", err)
	}

	outbound := httpx.NewFromConfig(httpx.HTTPXConfig(cfg.HTTPClient))

	registry := catalog.NewRegistry(catalog.Dependencies{HTTP: outbound})

	auditLogger := audit.NewLogLogger(logger.L())
	gatewayService := gateway.New(registry, resolved, auditLogger)
	router := httptransport.NewRouter(cfg, gatewayService, auditLogger)

	server := &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second, // revisit when inbound SSE lands
		IdleTimeout:       60 * time.Second,
	}

	return &App{
		cfg:    cfg,
		server: server,
	}, nil
}

func (app *App) Run() error {
	logger.L().Info("starting gateway", zap.String("service", app.cfg.App.Name), zap.String("addr", app.cfg.Server.Addr))
	err := app.server.ListenAndServe()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (a *App) Shutdown(ctx context.Context) error {
	logger.L().Info("shutting down gateway", zap.String("service", a.cfg.App.Name))
	defer logger.Sync()
	return a.server.Shutdown(ctx)
}
