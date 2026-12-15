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

// Package amie wires the ACCESS-AMIE connector into the core binary.
package amie

//go:generate go run github.com/swaggo/swag/cmd/swag init -g loader.go -d .,../../server,../../store -o ../../api --outputTypes yaml --parseDependency --useStructName
//go:generate mv ../../api/swagger.yaml ../../api/amie.openapi.yaml

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/amieclient"
	amiedb "github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/db"
	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/handler"
	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/metrics"
	amieserver "github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/server"
	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/service"
	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/store"
	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/worker"
	custosconfig "github.com/apache/airavata-custos/internal/config"
	"github.com/apache/airavata-custos/internal/connectors/health"
	"github.com/apache/airavata-custos/internal/db"
	corestore "github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/identity"
	coreservice "github.com/apache/airavata-custos/pkg/service"
)

const (
	// Type is the connector type in the config file.
	Type = "amie-processor"
	// connectorName names the connector's migrations.
	connectorName = "amie"
)

// Defaults when neither the config nor the AMIE_* environment sets them.
var (
	PollInterval   = 30 * time.Second
	WorkerInterval = 5 * time.Second
	ConnectTimeout = 5 * time.Second
	ReadTimeout    = 60 * time.Second
)

// LoadConnector skips silently when AMIE_BASE_URL / AMIE_SITE_CODE /
// AMIE_API_KEY are not all set. When enabled, it attaches /connectors/amie/*
// endpoints to mux.
//
// @title	AMIE Connector API
// @version	0.1.0
// @description	REST endpoints for the ACCESS-CI AMIE connector, all under /connectors/amie/.
// @host	localhost:8080
// @BasePath	/
// @securityDefinitions.apikey	BearerAuth
// @in	header
// @name	Authorization
// @description.BearerAuth	OIDC bearer token. Header value: `Bearer <jwt>`.
func LoadConnector(ctx context.Context, database *sqlx.DB, eventBus *events.Bus, coreService *coreservice.Service, wg *sync.WaitGroup, router *identity.Router, connectorConfig *custosconfig.ConnectorConfig) error {
	cfg := loadConfig(connectorConfig)
	if cfg.APIKey == "" || cfg.BaseURL == "" || cfg.SiteCode == "" {
		slog.Warn("AMIE credentials not fully provided, skipping AMIE connector")
		health.Record(Type, "config", errors.New("AMIE credentials not fully provided"))
		return nil
	}

	if err := db.MigrateConnectorFS(database, amiedb.MigrationFS(), "migrations", connectorName); err != nil {
		return err
	}

	packetStore := store.NewPacketStore(database)
	eventStore := store.NewEventStore(database)
	errorStore := store.NewProcessingErrorStore(database)
	auditExtras := store.NewAuditExtrasStore(database)
	userDNStore := store.NewUserDNStore(database)
	auditSvc := service.NewAuditService(corestore.NewAuditEventStore(database), auditExtras)
	packetAuditStore := store.NewPacketAuditStore(database)

	// One AMIE site is tied to one downstream cluster by protocol, so cluster
	// identity is per-deployment configuration rather than per-packet.
	clusterID := loadClusterID(connectorConfig)
	if clusterID == "" {
		slog.Warn("AMIE cluster id not set (cluster.id in YAML or AMIE_CLUSTER_ID env); account and project create handlers will fail")
	}

	amie := amieclient.New(cfg)

	dispatcher := handler.NewRouter(
		handler.NewRequestProjectCreateHandler(coreService, clusterID, amie, auditSvc, loadResourceAliases(connectorConfig)),
		handler.NewRequestAccountCreateHandler(coreService, clusterID, amie, auditSvc),
		handler.NewRequestProjectInactivateHandler(coreService, amie, auditSvc),
		handler.NewRequestProjectReactivateHandler(coreService, amie, auditSvc),
		handler.NewRequestAccountInactivateHandler(coreService, amie, auditSvc),
		handler.NewRequestAccountReactivateHandler(coreService, amie, auditSvc),
		handler.NewRequestPersonMergeHandler(coreService, amie, auditSvc),
		handler.NewRequestUserModifyHandler(coreService, userDNStore, amie, auditSvc),
		handler.NewDataProjectCreateHandler(coreService, userDNStore, amie, auditSvc),
		handler.NewDataAccountCreateHandler(coreService, userDNStore, amie, auditSvc),
		handler.NewInformTransactionCompleteHandler(auditSvc),
		handler.NewNoOpHandler(),
	)

	held := handler.NewHeldReplies(database, packetStore, eventStore, userDNStore, amie, auditSvc)
	held.Subscribe(eventBus, Type)
	if router != nil {
		amieserver.NewHandlers(packetAuditStore, packetStore, held).RegisterRoutes(router)
	}

	met := metrics.New()
	poller := worker.NewPoller(amie, packetStore, eventStore, met, database, cfg)
	processor := worker.NewProcessor(eventStore, packetStore, errorStore, dispatcher, met, auditSvc, amie, database, cfg)

	wg.Add(3)
	go func() {
		defer wg.Done()
		poller.Run(ctx)
		slog.Info("AMIE poller stopped")
	}()
	go func() {
		defer wg.Done()
		reportHealth(ctx, amie, cfg)
	}()
	go func() {
		defer wg.Done()
		processor.Run(ctx)
		slog.Info("AMIE processor stopped")
	}()

	slog.Info("AMIE connector started", "site", cfg.SiteCode, "baseURL", cfg.BaseURL)
	return nil
}

// reportHealth caches whether AMIE answers, checked on the poll interval.
func reportHealth(ctx context.Context, amie *amieclient.Client, cfg amieclient.Config) {
	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()
	for {
		health.Record(Type, cfg.SiteCode, amie.CheckHealth(ctx))
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// loadConfig reads the connector config, then the AMIE_* environment, then the defaults.
func loadConfig(connectorConfig *custosconfig.ConnectorConfig) amieclient.Config {
	cfg := amieclient.Config{}
	pollerEnabledSet := false

	if connectorConfig != nil {
		if credentials, err := connectorConfig.GetNestedConfig("credentials"); err == nil {
			if url, ok := credentials["base_url"].(string); ok {
				cfg.BaseURL = url
			}
			if code, ok := credentials["site_code"].(string); ok {
				cfg.SiteCode = code
			}
			if key, ok := credentials["api_key"].(string); ok {
				cfg.APIKey = key
			}
		}

		if polling, err := connectorConfig.GetNestedConfig("polling"); err == nil {
			if interval, ok := polling["poll_interval"].(string); ok {
				if d, err := time.ParseDuration(interval); err == nil {
					cfg.PollInterval = d
				}
			}
			if interval, ok := polling["worker_interval"].(string); ok {
				if d, err := time.ParseDuration(interval); err == nil {
					cfg.WorkerInterval = d
				}
			}
			if enabled, ok := polling["poller_enabled"].(bool); ok {
				cfg.PollerEnabled = enabled
				pollerEnabledSet = true
			}
		}

		if timeouts, err := connectorConfig.GetNestedConfig("timeouts"); err == nil {
			if timeout, ok := timeouts["connect_timeout"].(string); ok {
				if d, err := time.ParseDuration(timeout); err == nil {
					cfg.ConnectTimeout = d
				}
			}
			if timeout, ok := timeouts["read_timeout"].(string); ok {
				if d, err := time.ParseDuration(timeout); err == nil {
					cfg.ReadTimeout = d
				}
			}
		}
	}

	if cfg.BaseURL == "" {
		cfg.BaseURL = os.Getenv("AMIE_BASE_URL")
	}
	if cfg.SiteCode == "" {
		cfg.SiteCode = os.Getenv("AMIE_SITE_CODE")
	}
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv("AMIE_API_KEY")
	}
	if cfg.PollInterval == 0 {
		cfg.PollInterval = durationEnv("AMIE_POLL_INTERVAL", PollInterval)
	}
	if cfg.WorkerInterval == 0 {
		cfg.WorkerInterval = durationEnv("AMIE_WORKER_INTERVAL", WorkerInterval)
	}
	if cfg.ConnectTimeout == 0 {
		cfg.ConnectTimeout = durationEnv("AMIE_CONNECT_TIMEOUT", ConnectTimeout)
	}
	if cfg.ReadTimeout == 0 {
		cfg.ReadTimeout = durationEnv("AMIE_READ_TIMEOUT", ReadTimeout)
	}
	if !pollerEnabledSet {
		cfg.PollerEnabled = boolEnv("AMIE_POLLER_ENABLED", true)
	}

	return cfg
}

// loadClusterID reads cluster.id, else AMIE_CLUSTER_ID.
func loadClusterID(connectorConfig *custosconfig.ConnectorConfig) string {
	if connectorConfig != nil {
		if cluster, err := connectorConfig.GetNestedConfig("cluster"); err == nil {
			if id, ok := cluster["id"].(string); ok && id != "" {
				return id
			}
		}
	}
	return os.Getenv("AMIE_CLUSTER_ID")
}

// loadResourceAliases reads each alias as one catalog name or a list of them.
func loadResourceAliases(connectorConfig *custosconfig.ConnectorConfig) map[string][]string {
	aliases := map[string][]string{}
	if connectorConfig == nil {
		return aliases
	}
	raw, err := connectorConfig.GetNestedConfig("resource_aliases")
	if err != nil {
		return aliases
	}
	for name, v := range raw {
		switch local := v.(type) {
		case string:
			aliases[name] = []string{local}
		case []any:
			for _, item := range local {
				if s, ok := item.(string); ok {
					aliases[name] = append(aliases[name], s)
				}
			}
		}
	}
	return aliases
}

func durationEnv(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func boolEnv(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}
