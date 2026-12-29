package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/agent-smith/internal/app"
	"github.com/agent-smith/internal/config"
)

func main() {
	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = config.DefaultConfigPath
	}

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	application, err := app.New(cfg)
	if err != nil {
		log.Fatalf("Failed to initialize Agent-Smith: %v", err)
	}

	errCh := make(chan error, 1)

	go func() {
		errCh <- application.Run()
	}()

	stopCh := make(chan os.Signal, 1)
	signal.Notify(stopCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-stopCh:
	case err := <-errCh:
		if err != nil {
			log.Fatalf("Agent-Smith died with cause: %v", err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second) // Will make config driven later
	defer cancel()

	if err := application.Shutdown(ctx); err != nil {
		log.Fatalf("Unable to kill Agent-Smith: %v", err)
	}
}
