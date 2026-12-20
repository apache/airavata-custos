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

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/applied"
	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/subscribers"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/config"
	"github.com/apache/airavata-custos/internal/connectors/health"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/service"
)

// Type is the connector type in the config file and the subscriber name on the bus.
const Type = "slurm-association-mapper"

func LoadConnector(ctx context.Context, database *sqlx.DB, eventBus *events.Bus, coreService *service.Service, wg *sync.WaitGroup, _ *identity.Router, connectorConfig *config.ConnectorConfig) error {

	// Read url, username, and password from config or environment variables
	var apiUrl, user, token, apiVersion string
	var provisionGrace, requestTimeout time.Duration
	var cfgErr error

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
		requestTimeout, cfgErr = config.DurationIn(slurmAPI, "request_timeout")
		if cfgErr == nil {
			provisionGrace, cfgErr = config.DurationIn(connectorConfig.Config, "association_provision_grace")
		}
	}

	if apiUrl == "" || user == "" || token == "" || apiVersion == "" {
		slog.Info("SLURM API credentials not fully provided, skipping SLURM Association Mapper connector")
		slog.Info("SLURM API credentials", "apiUrl", apiUrl, "user", user, "token_set", token != "", "apiVersion", apiVersion)
		health.Record(Type, "config", errors.New("SLURM API credentials not fully provided"))
		return nil
	}

	if cfgErr != nil {
		slog.Info("skipping SLURM Association Mapper connector", "error", cfgErr)
		health.Record(Type, "config", cfgErr)
		return nil
	}

	slurmClient := client.New(apiUrl, user, token, apiVersion)
	slurmClient.SetTimeout(requestTimeout)
	subscriber := subscribers.NewAssociationSubscriber(slurmClient, eventBus, coreService, service.ReconcileInterval, provisionGrace)
	store, err := applied.Open(database)
	if err != nil {
		return err
	}
	subscriber.AppliedStore = store
	subscriber.RegisterSubscribers(Type)

	// The sweep, not the events above, is what guarantees associations exist.
	wg.Add(1)
	go func() {
		defer wg.Done()
		subscriber.StartReconciler(ctx)
	}()
	return nil
}
