package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	_ "github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/sync/errgroup"

	"project-budget-service/internal/background"
	"project-budget-service/internal/config"
	"project-budget-service/internal/httpapi"
	"project-budget-service/internal/service"
	"project-budget-service/internal/storage/postgres"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(log)
	cfg := config.Load()

	db, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		log.Error("database configuration failed", "error", err)
		os.Exit(1)
	}
	db.SetMaxOpenConns(cfg.DBMaxOpenConns)
	db.SetMaxIdleConns(cfg.DBMaxIdleConns)
	db.SetConnMaxLifetime(cfg.DBConnMaxLifetime)

	rootCtx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	if err := db.PingContext(rootCtx); err != nil {
		log.Error("database ping failed", "error", err)
		os.Exit(1)
	}

	store := postgres.NewStore(db)
	budgetQueue := background.NewBudgetQueue(rootCtx, store, log)
	projectService := service.NewProjectService(store, budgetQueue)

	mux := http.NewServeMux()
	httpapi.NewHandler(projectService).Register(mux)

	server := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: mux,
	}

	group, groupCtx := errgroup.WithContext(rootCtx)
	group.Go(func() error {
		log.Info("http server started", "addr", cfg.HTTPAddr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	group.Go(func() error {
		<-groupCtx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		log.Info("stopping http server")
		return server.Shutdown(shutdownCtx)
	})

	if err := group.Wait(); err != nil {
		log.Error("server stopped with error", "error", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := budgetQueue.Shutdown(shutdownCtx); err != nil {
		log.Error("budget queue shutdown failed", "error", err)
	}
	if err := db.Close(); err != nil {
		log.Error("database close failed", "error", err)
	}
	log.Info("shutdown complete")
}
