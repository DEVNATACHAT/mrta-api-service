package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mrta/api-service/internal/app"
	"mrta/api-service/internal/config"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		log.Error("config_validation_failed", "error", err.Error())
		os.Exit(1)
	}

	rootCtx, cancel := context.WithCancel(context.Background())
	defer cancel()

	deps, err := app.BuildDependencies(rootCtx, cfg, log)
	if err != nil {
		log.Error("dependency_init_failed", "error", err.Error())
		os.Exit(1)
	}

	router, err := app.NewRouter(rootCtx, deps, log)
	if err != nil {
		log.Error("router_init_failed", "error", err.Error())
		os.Exit(1)
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Info("server_starting",
			"addr", cfg.HTTPAddr,
			"env", cfg.AppEnv,
			"data_source", cfg.DataSource,
			"auth_mode", cfg.AuthMode,
			"version", cfg.AppVersion,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server_failed", "error", err.Error())
			os.Exit(1)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Info("server_shutting_down", "timeout_seconds", 30)
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("server_shutdown_error", "error", err.Error())
	}
	log.Info("server_stopped")
}
