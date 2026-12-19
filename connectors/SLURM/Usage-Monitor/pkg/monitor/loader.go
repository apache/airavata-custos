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
	"sync"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/connectors/SLURM/Usage-Monitor/internal/smonitor"
	"github.com/apache/airavata-custos/internal/config"
	"github.com/apache/airavata-custos/internal/connectors/health"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/service"
	"github.com/jmoiron/sqlx"
)

// Type is the connector type in the config file.
const Type = "slurm-usage-monitor"

func LoadConnector(ctx context.Context, _ *sqlx.DB, eventBus *events.Bus, coreService *service.Service, wg *sync.WaitGroup, _ *identity.Router, connectorConfig *config.ConnectorConfig) error {

	// Read url, username, and password from config or environment variables
	var apiUrl, user, token, apiVersion, clusterID string
	var pollOverlap, pollInterval, pollStep, catchUp, requestTimeout time.Duration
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
		if id, ok := connectorConfig.Config["cluster_id"].(string); ok {
			clusterID = id
		}
		requestTimeout, cfgErr = config.DurationIn(slurmAPI, "request_timeout")
		for key, d := range map[string]*time.Duration{"usage_lookback": &pollOverlap, "poll_interval": &pollInterval, "poll_window": &pollStep, "initial_backfill": &catchUp} {
			if cfgErr == nil {
				*d, cfgErr = config.DurationIn(connectorConfig.Config, key)
			}
		}
	}

	if apiUrl == "" || user == "" || token == "" || apiVersion == "" {
		slog.Warn("SLURM API credentials not fully provided, skipping SLURM Usage Monitor connector")
		slog.Warn("SLURM API credentials", "apiUrl", apiUrl, "user", user, "token_set", token != "", "apiVersion", apiVersion)
		health.Record(Type, "config", errors.New("SLURM API credentials not fully provided"))
		return nil
	}

	if cfgErr == nil && pollOverlap < time.Second {
		cfgErr = errors.New("usage_lookback must be at least one second")
	}
	if cfgErr == nil && pollStep.Truncate(time.Second) <= pollInterval {
		cfgErr = errors.New("poll_window must exceed poll_interval and one second")
	}
	if cfgErr == nil && clusterID == "" {
		cfgErr = errors.New("required setting cluster_id not set")
	}
	if cfgErr != nil {
		slog.Warn("skipping SLURM Usage Monitor connector", "error", cfgErr)
		health.Record(Type, "config", cfgErr)
		return nil
	}

	slurmClient := client.New(apiUrl, user, token, apiVersion)
	slurmClient.SetTimeout(requestTimeout)
	monitor := smonitor.NewSlurmMonitor(slurmClient, eventBus, coreService, clusterID, pollOverlap, pollInterval, pollStep, catchUp)
	wg.Add(1)
	go func() {
		defer wg.Done()
		monitor.StartMonitor(ctx)
	}()
	return nil
}
