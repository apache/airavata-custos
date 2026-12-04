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

package smapper

//go:generate go run github.com/swaggo/swag/cmd/swag init -g loader.go -d .,../../internal/qos -o ../../api --outputTypes yaml --parseDependency --useStructName
//go:generate mv ../../api/swagger.yaml ../../api/slurm.openapi.yaml

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	slurmdb "github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/db"
	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/qos"
	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/subscribers"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/config"
	"github.com/apache/airavata-custos/internal/connectors/health"
	"github.com/apache/airavata-custos/internal/db"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/service"
)

// Type is the connector type in the config file and the subscriber name on the bus.
const Type = "slurm-association-mapper"

// LoadConnector wires the SLURM association mapper and its QoS routes.
//
// @title	SLURM Connector API
// @version	0.1.0
// @description	REST endpoints for the SLURM connector, all under /connectors/slurm/.
// @host	localhost:8080
// @BasePath	/
// @securityDefinitions.apikey	BearerAuth
// @in	header
// @name	Authorization
// @description.BearerAuth	OIDC bearer token. Header value: `Bearer <jwt>`.
func LoadConnector(ctx context.Context, database *sqlx.DB, eventBus *events.Bus, coreService *service.Service, wg *sync.WaitGroup, router *identity.Router, connectorConfig *config.ConnectorConfig) error {

	// Read url, username, and password from config or environment variables
	var apiUrl, user, token, apiVersion string
	var reconcileInterval, provisionGrace time.Duration

	if connectorConfig != nil {
		slurmAPI, err := connectorConfig.GetNestedConfig("slurm_api")
		if err == nil {
			if url, ok := slurmAPI["url"].(string); ok {
				apiUrl = url
			}
			if u, ok := slurmAPI["username"].(string); ok {
				user = u
			}
			if t, ok := slurmAPI["token"].(string); ok {
				token = t
			}
			if v, ok := slurmAPI["version"].(string); ok {
				apiVersion = v
			}
		}
		if ri, ok := connectorConfig.Config["association_reconcile_interval"].(string); ok && ri != "" {
			if d, err := time.ParseDuration(ri); err == nil {
				reconcileInterval = d
			} else {
				slog.Warn("invalid association_reconcile_interval, using default", "value", ri, "error", err)
			}
		}
		if pg, ok := connectorConfig.Config["association_provision_grace"].(string); ok && pg != "" {
			if d, err := time.ParseDuration(pg); err == nil {
				provisionGrace = d
			} else {
				slog.Warn("invalid association_provision_grace, using default", "value", pg, "error", err)
			}
		}
	}

	// Fall back to environment variables
	if apiUrl == "" {
		apiUrl = os.Getenv("SLURM_API")
	}
	if user == "" {
		user = os.Getenv("SLURM_USER")
	}
	if token == "" {
		token = os.Getenv("SLURM_TOKEN")
	}
	if apiVersion == "" {
		apiVersion = os.Getenv("SLURM_API_VERSION")
	}

	if apiUrl == "" || user == "" || token == "" || apiVersion == "" {
		slog.Info("SLURM API credentials not fully provided, skipping SLURM Association Mapper connector")
		slog.Info("SLURM API credentials", "apiUrl", apiUrl, "user", user, "token_set", token != "", "apiVersion", apiVersion)
		health.Record(Type, "config", errors.New("SLURM API credentials not fully provided"))
		return nil
	}

	if err := db.MigrateConnectorFS(database, slurmdb.MigrationFS(), "migrations", "slurm"); err != nil {
		return err
	}
	qosService := qos.NewService(database, eventBus, coreService)
	qosService.RegisterRoutes(router)

	slurmClient := client.New(apiUrl, user, token, apiVersion)
	subscriber := subscribers.NewAssociationSubscriber(slurmClient, eventBus, coreService, qosService, reconcileInterval, provisionGrace)
	subscriber.RegisterSubscribers(Type)

	// The sweep, not the events above, is what guarantees associations exist.
	wg.Add(1)
	go func() {
		defer wg.Done()
		subscriber.StartReconciler(ctx)
	}()
	return nil
}
