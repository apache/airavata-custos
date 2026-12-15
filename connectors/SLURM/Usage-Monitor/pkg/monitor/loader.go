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

package monitor

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/connectors/SLURM/Usage-Monitor/internal/smonitor"
	"github.com/apache/airavata-custos/internal/config"
	"github.com/apache/airavata-custos/internal/connectors/health"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/service"
)

// Type is the connector type in the config file.
const Type = "slurm-usage-monitor"

// LoadConnector starts the usage monitor for one cluster.
func LoadConnector(ctx context.Context, _ *sqlx.DB, eventBus *events.Bus, coreService *service.Service, wg *sync.WaitGroup, _ *identity.Router, connectorConfig *config.ConnectorConfig) error {

	// Read url, username, and password from config or environment variables
	var apiURL, user, token, apiVersion, clusterID string
	var lookback time.Duration

	if connectorConfig != nil {
		slurmAPI, err := connectorConfig.GetNestedConfig("slurm_api")
		if err == nil {
			if url, ok := slurmAPI["url"].(string); ok {
				apiURL = url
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
		if id, ok := connectorConfig.Config["cluster_id"].(string); ok {
			clusterID = id
		}
		if lb, ok := connectorConfig.Config["usage_lookback"].(string); ok && lb != "" {
			if d, err := time.ParseDuration(lb); err == nil {
				lookback = d
			} else {
				slog.Warn("invalid usage_lookback, using default", "value", lb, "error", err)
			}
		}
	}

	// Fall back to environment variables
	if apiURL == "" {
		apiURL = os.Getenv("SLURM_API")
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
	if clusterID == "" {
		clusterID = os.Getenv("SLURM_MONITOR_CLUSTER_ID")
		if clusterID == "" {
			slog.Warn("SLURM_MONITOR_CLUSTER_ID not set, defaulting to 'slurm-cluster'")
			clusterID = "slurm-cluster"
		}
	}

	if apiURL == "" || user == "" || token == "" || apiVersion == "" {
		slog.Warn("SLURM API credentials not fully provided, skipping SLURM Usage Monitor connector")
		slog.Warn("SLURM API credentials", "apiUrl", apiURL, "user", user, "token_set", token != "", "apiVersion", apiVersion)
		health.Record(Type, "config", errors.New("SLURM API credentials not fully provided"))
		return nil
	}

	slurmClient := client.New(apiURL, user, token, apiVersion)
	monitor := smonitor.NewSlurmMonitor(slurmClient, eventBus, coreService, clusterID, lookback)
	wg.Add(1)
	go func() {
		defer wg.Done()
		monitor.StartMonitor(ctx)
	}()
	return nil
}
