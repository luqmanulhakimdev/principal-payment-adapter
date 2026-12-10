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
	"github.com/luqmanul/principal-payment-adapter/internal/handler"
	"github.com/luqmanul/principal-payment-adapter/internal/pkg/logger"
	httprepo "github.com/luqmanul/principal-payment-adapter/internal/repositories/http"
	"github.com/luqmanul/principal-payment-adapter/internal/repositories/pg"
	"github.com/luqmanul/principal-payment-adapter/internal/services"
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

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("failed to connect to PostgreSQL", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		log.Error("failed to ping PostgreSQL", "error", err)
		os.Exit(1)
	}

	outletRepo := pg.NewPostgresOutletRepository(pool)
	billRepo := pg.NewPostgresBillRepository(pool)
	paymentRepo := pg.NewPostgresPaymentRepository(pool)

	principalClient := httprepo.NewHTTPClient(cfg.PrincipalBaseURL, cfg.PrincipalTimeout)
	paymentService := services.NewPaymentService(billRepo, paymentRepo, principalClient, log)
	callbackService := services.NewCallbackService(paymentRepo, cfg.CallbackSecret, log)

	paymentHandler := handler.NewPaymentHandler(paymentService, log)
	callbackHandler := handler.NewCallbackHandler(callbackService, log)

	router := handler.NewRouter(outletRepo, paymentHandler, callbackHandler, log)

	srv := &http.Server{
		Addr:              ":" + cfg.AppPort,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Info("starting payment adapter API", "port", cfg.AppPort, "env", cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("HTTP server error", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	log.Info("shutting down payment adapter API")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", "error", err)
	}
}
