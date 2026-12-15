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

package connectors

import (
	"net/http"

	"github.com/apache/airavata-custos/internal/config"
	"github.com/apache/airavata-custos/pkg/common"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/service"
)

// PortalSettings is the deployment config the portal reads at runtime.
type PortalSettings struct {
	LoginHost        string         `json:"login_host,omitempty"`         // The only cluster's login host; unset with several
	EventMaxAttempts int            `json:"event_max_attempts,omitempty"` // Tries before an event delivery fails
	MaxQuotaDays     int            `json:"max_quota_days,omitempty"`     // How far ahead a storage quota may lapse
	Connectors       map[string]any `json:"connectors"`                   // Each enabled connector's settings, by type
}

// @Summary	Get the deployment config the portal reads
// @Description	Any signed-in user.
// @Tags	Connectors
// @Security	BearerAuth
// @Produce	json
// @Success	200	{object}	PortalSettings
// @Router	/settings [get]
func getPortalSettings(cfg *config.Config) http.HandlerFunc {
	connectors := map[string]any{}
	for _, c := range cfg.Connectors {
		if c == nil || !c.Enabled {
			continue
		}
		settings := map[string]int{}
		if ttl, err := c.GetIntField("certificate_ttl_seconds"); err == nil {
			settings["max_ttl_seconds"] = ttl
		}
		connectors[c.Type] = settings
	}
	settings := PortalSettings{EventMaxAttempts: events.MaxAttempts, MaxQuotaDays: service.MaxQuotaDays, Connectors: connectors}
	if len(cfg.Core.Clusters) == 1 { // with more, the user's cluster is unknown here
		settings.LoginHost = cfg.Core.Clusters[0].LoginHost
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		common.WriteJSON(w, http.StatusOK, settings)
	}
}
