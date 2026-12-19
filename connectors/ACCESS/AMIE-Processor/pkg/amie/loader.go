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
	"fmt"
	"log/slog"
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

const connectorName = "amie"

// Type is the connector type in the config file.
const Type = "amie-processor"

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
	cfg, err := loadConfig(connectorConfig)
	if cfg.APIKey == "" || cfg.BaseURL == "" || cfg.SiteCode == "" {
		slog.Warn("AMIE credentials not fully provided, skipping AMIE connector")
		health.Record(Type, "config", errors.New("AMIE credentials not fully provided"))
		return nil
	}
	if err == nil {
		if worker.MaxAttempts, _ = connectorConfig.GetIntField("max_attempts"); worker.MaxAttempts <= 0 {
			err = errors.New("max_attempts must be set to a positive value")
		}
	}
	if err == nil {
		worker.BaseBackoff, err = custosconfig.DurationIn(connectorConfig.Config, "retry_base")
	}
	if err == nil {
		worker.MaxBackoff, err = custosconfig.DurationIn(connectorConfig.Config, "retry_max")
	}
	if err != nil {
		slog.Warn("skipping AMIE connector", "error", err)
		health.Record(Type, "config", err)
		return nil
	}

	// One AMIE site is tied to one downstream cluster by protocol, so cluster
	// identity is per-deployment configuration rather than per-packet.
	clusterID := loadClusterID(connectorConfig)
	if clusterID == "" {
		slog.Warn("skipping AMIE connector: required setting cluster.id not set")
		health.Record(Type, "config", errors.New("required setting cluster.id not set"))
		return nil
	}

	migFS := amiedb.MigrationFS()
	if err := db.MigrateConnectorFS(database, migFS, "migrations", connectorName); err != nil {
		return err
	}

	packetStore := store.NewPacketStore(database)
	eventStore := store.NewEventStore(database)
	errorStore := store.NewProcessingErrorStore(database)
	auditExtras := store.NewAuditExtrasStore(database)
	userDNStore := store.NewUserDNStore(database)
	auditSvc := service.NewAuditService(corestore.NewAuditEventStore(database), auditExtras)
	resourceAliases := loadResourceAliases(connectorConfig)
	packetAuditStore := store.NewPacketAuditStore(database)

	amie := amieclient.New(cfg)

	dispatcher := handler.NewRouter(
		handler.NewRequestProjectCreateHandler(coreService, clusterID, amie, auditSvc, resourceAliases),
		handler.NewRequestAccountCreateHandler(coreService, clusterID, amie, auditSvc, resourceAliases),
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

// loadConfig reads the client settings; a missing or invalid tunable gives an error naming its key.
func loadConfig(connectorConfig *custosconfig.ConnectorConfig) (amieclient.Config, error) {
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
			if v, ok := polling["poller_enabled"]; ok { // YAML reads an env-set 0 or 1 as a number
				if enabled, err := strconv.ParseBool(fmt.Sprint(v)); err == nil {
					cfg.PollerEnabled = enabled
					pollerEnabledSet = true
				}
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

	for key, d := range map[string]time.Duration{
		"polling.poll_interval": cfg.PollInterval, "polling.worker_interval": cfg.WorkerInterval,
		"timeouts.connect_timeout": cfg.ConnectTimeout, "timeouts.read_timeout": cfg.ReadTimeout,
	} {
		if d <= 0 {
			return cfg, fmt.Errorf("%s must be set to a positive duration", key)
		}
	}
	if !pollerEnabledSet {
		return cfg, errors.New("polling.poller_enabled must be set to true or false")
	}

	return cfg, nil
}

func loadClusterID(connectorConfig *custosconfig.ConnectorConfig) string {
	if connectorConfig != nil {
		if cluster, err := connectorConfig.GetNestedConfig("cluster"); err == nil {
			if id, ok := cluster["id"].(string); ok && id != "" {
				return id
			}
		}
	}
	return ""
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
