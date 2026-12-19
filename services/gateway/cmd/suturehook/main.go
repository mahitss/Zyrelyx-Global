package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"suturehook/gateway/internal/config"
	gatewayhttp "suturehook/gateway/internal/http"
	"suturehook/gateway/internal/reaper"
	"suturehook/gateway/internal/security"
	"suturehook/gateway/internal/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}

	rootCtx, rootCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer rootCancel()

	var db *store.Store
	if cfg.DatabaseURL != "" {
		opened, err := store.Connect(rootCtx, cfg.DatabaseURL)
		if err != nil {
			fmt.Fprintf(os.Stderr, "database: %v\n", err)
			os.Exit(1)
		}
		db = opened
		defer db.Close()
	}

	var box *security.Box
	if len(cfg.PayloadKey) == 32 {
		opened, err := security.NewBox(cfg.PayloadKey)
		if err != nil {
			fmt.Fprintf(os.Stderr, "payload key: %v\n", err)
			os.Exit(1)
		}
		box = opened
	}

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           gatewayhttp.New(cfg, gatewayhttp.Dependencies{Store: db, Box: box}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if db != nil {
		go (&reaper.Worker{Store: db, Interval: cfg.ReaperInterval, Stale: cfg.ReaperStale}).Run(ctx)
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("gateway listening on :%s env=%s auth_configured=%t policy_engine_configured=%t", cfg.Port, cfg.Env, cfg.JWTSecret != "" && cfg.ControlUser != "", cfg.PolicyEngineURL != "")
		errCh <- server.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			fmt.Fprintf(os.Stderr, "shutdown: %v\n", err)
			os.Exit(1)
		}
		log.Printf("gateway stopped")
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(os.Stderr, "server: %v\n", err)
			os.Exit(1)
		}
	}
}
