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

package signer

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/connectors/Signer/internal"
	"github.com/apache/airavata-custos/internal/config"
	"github.com/apache/airavata-custos/internal/connectors/health"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/service"
)

const (
	// Type is the connector type in the config file.
	Type = internal.Type
	// DefaultCertificateTTLSeconds is the certificate lifetime when certificate_ttl_seconds is unset.
	DefaultCertificateTTLSeconds = 14400
	// DefaultTimeoutSeconds bounds one signer call when timeout_seconds is unset.
	DefaultTimeoutSeconds = 10
)

// LoadConnector registers the signer routes when base_url, service_token and cluster_id are set.
func LoadConnector(ctx context.Context, _ *sqlx.DB, _ *events.Bus, core *service.Service, _ *sync.WaitGroup, router *identity.Router, cfg *config.ConnectorConfig) error {
	settings := make(map[string]string, 3)
	for _, key := range []string{"base_url", "service_token", "cluster_id"} {
		value, _ := cfg.GetStringField(key)
		if value == "" {
			slog.Info("signer: required setting not set; skipping", "setting", key)
			health.Record(Type, "config", fmt.Errorf("required setting %s not set", key))
			return nil
		}
		settings[key] = value
	}
	timeoutSeconds, err := cfg.GetIntField("timeout_seconds")
	if err != nil {
		timeoutSeconds = DefaultTimeoutSeconds
	}
	ttl, err := cfg.GetIntField("certificate_ttl_seconds")
	if err != nil {
		ttl = DefaultCertificateTTLSeconds
	}
	handlers := internal.NewHandlers(internal.Config{
		BaseURL:      settings["base_url"],
		ServiceToken: settings["service_token"],
		ClusterID:    settings["cluster_id"],
		TTLSeconds:   ttl,
		Timeout:      time.Duration(timeoutSeconds) * time.Second,
	}, core)
	handlers.RegisterRoutes(router)
	// In the background so a down signer does not hold up startup.
	go handlers.CheckHealth(ctx)
	slog.Info("signer: routes registered", "base_url", settings["base_url"])
	return nil
}
