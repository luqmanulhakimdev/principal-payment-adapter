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

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/luqmanul/principal-payment-adapter/internal/config"
	"github.com/luqmanul/principal-payment-adapter/internal/pkg/logger"
	mockhandler "github.com/luqmanul/principal-payment-adapter/mock/handler"
	mockrepo "github.com/luqmanul/principal-payment-adapter/mock/repository"
	mocksvc "github.com/luqmanul/principal-payment-adapter/mock/service"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	log := logger.New(cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, cfg.MockDatabaseURL)
	if err != nil {
		log.Error("failed to connect to PostgreSQL", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		log.Error("failed to ping PostgreSQL", "error", err)
		os.Exit(1)
	}

	repo := mockrepo.NewMockRepository(pool)
	svc := mocksvc.NewMockService(repo, cfg.CallbackSecret, cfg.CallbackTargetURL, log)
	h := mockhandler.NewMockHandler(svc, log)
	router := mockhandler.NewRouter(h)

	srv := &http.Server{
		Addr:              ":" + cfg.MockPrincipalPort,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Info("starting mock principal service", "port", cfg.MockPrincipalPort, "env", cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("mock principal server error", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	log.Info("shutting down mock principal service")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", "error", err)
	}
}
