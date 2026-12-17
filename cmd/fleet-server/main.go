// fleet-server is the team coordinator for ses capacity sharing: it receives
// per-seat usage heartbeats, serves the capacity board, and runs the task
// queue that `ses away` workers claim from.
//
// Config comes from env vars so the same binary works locally and on Deploio:
//
//	FLEET_ADMIN_TOKEN     — required; bearer token for /v1/admin/* (user provisioning)
//	FLEET_DB_URL          — PostgreSQL URL; overrides everything below
//	NINE_PG*_<REF>_DSN    — injected by Deploio for an attached PostgreSQL service
//	FLEET_DB_SERVICE      — which attached service to use, if there are several
//	FLEET_DB_NAME         — database name for Business-tier DSNs (default: postgres)
//	FLEET_DB              — SQLite path, for local runs (default: ./data/fleet.db)
//	FLEET_ADDR            — listen address (default: 0.0.0.0:$PORT, else :8081)
//	FLEET_SWEEP_INTERVAL  — lease/expiry sweeper interval (default: 1m)
//	FLEET_DEFAULT_WEEKLY_BUDGET — weekly token budget for people who join via invite (default: 0, none)
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/timae/ses/internal/fleet"
)

func main() {
	logger := log.New(os.Stdout, "fleet-server ", log.LstdFlags|log.Lmsgprefix)

	adminToken := os.Getenv("FLEET_ADMIN_TOKEN")
	if adminToken == "" {
		logger.Fatal("FLEET_ADMIN_TOKEN is required")
	}
	dbCfg, err := fleet.ResolveDatabase(os.Getenv, os.Environ())
	if err != nil {
		logger.Fatalf("database config: %v", err)
	}
	// On a platform ($PORT set, e.g. Deploio) the container disk is wiped on
	// every deploy, so falling back to SQLite would silently lose all seats
	// and tasks. Require a real database unless FLEET_DB asks for SQLite.
	if dbCfg.Driver == fleet.DriverSQLite && os.Getenv("FLEET_DB") == "" && os.Getenv("PORT") != "" {
		logger.Fatal("no database configured: attach a PostgreSQL service " +
			"(nctl update application <app> --service=db=postgresdatabase/<name>, then redeploy) " +
			"or set FLEET_DB_URL; set FLEET_DB to use a SQLite file deliberately")
	}

	addr := os.Getenv("FLEET_ADDR")
	if addr == "" {
		addr = ":8081"
		if port := os.Getenv("PORT"); port != "" {
			addr = "0.0.0.0:" + port // Deploio routes traffic to 0.0.0.0:$PORT
		}
	}
	sweepInterval := envDuration("FLEET_SWEEP_INTERVAL", time.Minute, logger)

	store, err := fleet.Open(dbCfg)
	if err != nil {
		logger.Fatalf("init store: %v", err)
	}
	defer store.Close()

	defaultBudget, err := envInt64("FLEET_DEFAULT_WEEKLY_BUDGET", 0)
	if err != nil {
		logger.Fatalf("invalid FLEET_DEFAULT_WEEKLY_BUDGET: %v", err)
	}
	srv, err := fleet.NewServer(fleet.Config{AdminToken: adminToken, DefaultWeeklyBudget: defaultBudget, Logger: logger}, store)
	if err != nil {
		logger.Fatalf("init server: %v", err)
	}

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	go runSweeper(ctx, store, sweepInterval, logger)

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	logger.Printf("listening on %s (database: %s)", addr, dbCfg.Source)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Fatalf("serve: %v", err)
	}
}

func runSweeper(ctx context.Context, store *fleet.Store, interval time.Duration, logger *log.Logger) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			requeued, expired, failed, err := store.Sweep()
			if err != nil {
				logger.Printf("sweep: %v", err)
				continue
			}
			if requeued+expired+failed > 0 {
				logger.Printf("sweep: %d requeued, %d expired, %d failed (worker lost)", requeued, expired, failed)
			}
		}
	}
}

func envInt64(key string, def int64) (int64, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	return strconv.ParseInt(v, 10, 64)
}

func envDuration(key string, def time.Duration, logger *log.Logger) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		logger.Fatalf("invalid %s: %v", key, err)
	}
	return d
}
