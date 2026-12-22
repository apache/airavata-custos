// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements.  See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership.  The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License.  You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

// Command server starts the Custos HTTP API.
package main

//go:generate go run github.com/swaggo/swag/cmd/swag init -g main.go -d .,../../internal/server,../../internal/connectors,../../pkg/models -o ../../api --outputTypes yaml --parseDependency --useStructName
//go:generate mv ../../api/swagger.yaml ../../api/core.openapi.yaml
//go:generate go run -C ../../tools/eventgraph . -root ../.. -o ../../internal/server/eventgraph/graph.json

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/apache/airavata-custos/internal/config"
	"github.com/apache/airavata-custos/internal/connectors"
	"github.com/apache/airavata-custos/internal/db"
	"github.com/apache/airavata-custos/internal/server"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/posix"
	"github.com/apache/airavata-custos/pkg/service"
)

const (
	defaultConfigPath   = "config/custos.yaml"
	readHeaderTimeout   = 10 * time.Second
	idleTimeout         = 120 * time.Second
	shutdownTimeout     = 15 * time.Second
	drainTimeout        = 30 * time.Second
	tracingFlushTimeout = 10 * time.Second
)

// @title	Apache Custos Core API
// @version	0.2.0
// @description	REST API for Apache Custos: organizations, users, projects, compute clusters, allocations, audit traces, and the privilege/role authorization layer. OIDC bearer auth required. Connector endpoints live under /connectors/<name>/.
// @host	localhost:8080
// @BasePath	/
// @securityDefinitions.apikey	BearerAuth
// @in	header
// @name	Authorization
// @description.BearerAuth	OIDC bearer token. Header value: `Bearer <jwt>`.
func main() {
	slog.SetDefault(slog.New(tracing.SlogHandler(slog.NewJSONHandler(os.Stdout, nil))))

	if err := run(); err != nil {
		slog.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := envDefault("CONFIG_PATH", defaultConfigPath)
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		return errors.New("failed to load config: " + err.Error())
	}

	if err := applyLogLevel(cfg.Core.LogLevel); err != nil {
		return err
	}
	slog.Info("loaded config", "path", configPath)

	dsn := cfg.Core.Database.URL
	if dsn == "" {
		return errors.New("database.url in config is required")
	}

	ev := cfg.Core.Events
	if err := errors.Join(
		requirePositive("core.database.max_open_conns", cfg.Core.Database.MaxOpenConns),
		requirePositive("core.database.max_idle_conns", cfg.Core.Database.MaxIdleConns),
		requirePositive("core.api.port", cfg.Core.API.Port),
		requirePositive("core.api.read_timeout", cfg.Core.API.ReadTimeout),
		requirePositive("core.api.write_timeout", cfg.Core.API.WriteTimeout),
		requirePositive("core.events.handler_timeout", ev.HandlerTimeout),
		requirePositive("core.events.max_attempts", ev.MaxAttempts),
		requirePositive("core.events.retry_base", ev.RetryBase),
		requirePositive("core.events.retry_max", ev.RetryMax),
		requirePositive("core.storage.max_quota_days", cfg.Core.Storage.MaxQuotaDays),
		requirePositive("core.call_timeout", cfg.Core.CallTimeout),
		requirePositive("core.reconcile_interval", cfg.Core.ReconcileInterval),
		requirePositive("core.reconcile_timeout", cfg.Core.ReconcileTimeout),
	); err != nil {
		return err
	}
	if maxDays := int(math.MaxInt64 / int64(24*time.Hour)); cfg.Core.Storage.MaxQuotaDays > maxDays { // the cutoff is a time.Duration
		return fmt.Errorf("core.storage.max_quota_days must be at most %d", maxDays)
	}
	if p := cfg.Core.Users.UsernamePrefix; !posix.ValidChosen(p) || len(p) > posix.MaxLoginLen-5 { // leaves a separator, one name character and a three-digit suffix
		return fmt.Errorf("core.users.username_prefix must be a valid login of at most %d characters", posix.MaxLoginLen-5)
	}
	addr := ":" + strconv.Itoa(cfg.Core.API.Port)

	database, err := db.Open(db.Config{
		DSN:          dsn,
		MaxOpenConns: cfg.Core.Database.MaxOpenConns,
		MaxIdleConns: cfg.Core.Database.MaxIdleConns,
	})
	if err != nil {
		return err
	}
	defer database.Close()

	// Core schema must run before connector migrations because connector
	// schemas may FK into core tables.
	if err := db.MigrateEmbedded(database); err != nil {
		return err
	}

	tracingShutdown, err := tracing.Init(tracing.InitConfig{
		Logger:      slog.Default(),
		ServiceName: "custos",
	})
	if err != nil {
		return err
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), tracingFlushTimeout)
		defer cancel()
		if err := tracingShutdown(shutdownCtx); err != nil {
			slog.Warn("tracing shutdown returned error", "error", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// The bus carries events from the service to the connectors through the
	// database, so nothing is lost across a restart or a failed handler.
	events.HandlerTimeout = ev.HandlerTimeout
	events.MaxAttempts = ev.MaxAttempts
	events.RetryBase = ev.RetryBase
	events.RetryMax = ev.RetryMax
	eventBus, err := events.New(ctx, database)
	if err != nil {
		return err
	}
	svc := service.New(database, eventBus)
	service.CallTimeout = cfg.Core.CallTimeout
	service.ReconcileInterval = cfg.Core.ReconcileInterval
	service.ReconcileTimeout = cfg.Core.ReconcileTimeout
	service.MaxQuotaDays = cfg.Core.Storage.MaxQuotaDays
	loginHosts := map[string]string{}
	for _, c := range cfg.Core.Clusters {
		loginHosts[c.ID] = c.LoginHost
	}
	svc.SetLoginHosts(loginHosts)
	posix.UsernamePrefix = cfg.Core.Users.UsernamePrefix
	targets := map[string]map[models.StorageType]models.StorageTarget{}
	for _, c := range cfg.Core.Storage.Clusters {
		targets[c.ID] = c.Targets
	}
	if err := svc.SetStorageTargets(targets); err != nil {
		return err
	}

	tryBootstrap(ctx, svc, cfg.Core.BootstrapAdminEmail)

	router := identity.NewRouter(http.NewServeMux())
	srv := server.New(svc, router)

	// Tracks every background goroutine spawned by connectors so we can wait
	// for them to drain on shutdown instead of killing them mid-flight.
	var connectorsWG sync.WaitGroup
	if err := connectors.LoadConnectorsFromConfig(ctx, cfg, database, eventBus, svc, &connectorsWG, router); err != nil {
		return err
	}
	// Started after the connectors, so every handler is registered before
	// the first delivery.
	connectorsWG.Add(1)
	go func() {
		defer connectorsWG.Done()
		eventBus.Run(ctx)
	}()
	connectorsWG.Add(1)
	go func() {
		defer connectorsWG.Done()
		svc.StartAllocationSchedule(ctx)
	}()

	verifier, err := identity.NewJWTVerifier(ctx, cfg.Core.Auth.OIDC.Issuer, cfg.Core.Auth.OIDC.Audience)
	if err != nil {
		return err
	}
	svc.SetIdentityCacheTTL(cfg.Core.Auth.CacheTTL)
	svc.SetReservedUsernames(cfg.Core.Users.ReservedUsernames)

	// identity.Middleware sits in front of the router-backed server, so every
	// gated route sees a verified caller + privilege set on ctx.
	authed := identity.Middleware(verifier, svc, router.PublicRoutes(), router.WithoutUserConsentRoutes(), srv)
	routed := identity.ServiceAccountMiddleware(svc, srv, authed)
	handler := server.LoggingMiddleware(tracing.Middleware(routed))

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       cfg.Core.API.ReadTimeout,
		WriteTimeout:      cfg.Core.API.WriteTimeout,
		IdleTimeout:       idleTimeout,
	}

	serverErr := make(chan error, 1)
	go func() {
		slog.Info("http server listening", "addr", addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutdown signal received")
	case err := <-serverErr:
		if err != nil {
			return err
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return err
	}

	slog.Info("waiting for connectors to drain")
	connectorsDone := make(chan struct{})
	go func() {
		connectorsWG.Wait()
		close(connectorsDone)
	}()
	select {
	case <-connectorsDone:
		slog.Info("connectors drained cleanly")
	case <-time.After(drainTimeout):
		slog.Warn("connector drain timed out; some workers may have leaked")
	}

	slog.Info("server stopped cleanly")
	return nil
}

func envDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func requirePositive[T int | time.Duration](key string, v T) error {
	if v > 0 {
		return nil
	}
	return fmt.Errorf("%s must be set to a positive value", key)
}

func applyLogLevel(level string) error {
	var lvl slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn", "warning":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	case "info":
		lvl = slog.LevelInfo
	default:
		return fmt.Errorf("core.log_level must be debug, info, warn or error, not %q", level)
	}
	slog.SetDefault(slog.New(tracing.SlogHandler(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))))
	return nil
}
