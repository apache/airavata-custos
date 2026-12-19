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

package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/apache/airavata-custos/pkg/models"
)

// IdentityCacheMaxTTL caps how long the caller resolver may hold a verified
// identity in process memory.
const IdentityCacheMaxTTL = 60 * time.Second

type Config struct {
	Core       CoreConfig                  `yaml:"core"`
	Connectors map[string]*ConnectorConfig `yaml:"connectors"`
}

type CoreConfig struct {
	Database DatabaseConfig `yaml:"database"`
	API      APIConfig      `yaml:"api"`
	LogLevel string         `yaml:"log_level"`
	Auth     AuthConfig     `yaml:"auth"`
	Users    UsersConfig    `yaml:"users"`
	Storage  StorageConfig  `yaml:"storage"`

	BootstrapAdminEmail string `yaml:"bootstrap_admin_email"`

	Clusters          []ClusterConfig `yaml:"clusters"`
	Events            EventsConfig    `yaml:"events"`
	CallTimeout       time.Duration   `yaml:"call_timeout"`
	ReconcileInterval time.Duration   `yaml:"reconcile_interval"`
	ReconcileTimeout  time.Duration   `yaml:"reconcile_timeout"`
}

// EventsConfig tunes event delivery.
type EventsConfig struct {
	HandlerTimeout time.Duration `yaml:"handler_timeout"`
	MaxAttempts    int           `yaml:"max_attempts"`
	RetryBase      time.Duration `yaml:"retry_base"`
	RetryMax       time.Duration `yaml:"retry_max"`
}

type StorageConfig struct {
	Clusters []struct {
		ID      string                                      `yaml:"id"`
		Targets map[models.StorageType]models.StorageTarget `yaml:"targets"`
	} `yaml:"clusters"`
	MaxQuotaDays int `yaml:"max_quota_days"`
}

type UsersConfig struct {
	ReservedUsernames []string `yaml:"reserved_usernames"`
	UsernamePrefix    string   `yaml:"username_prefix"`
}

// ClusterConfig holds one cluster's properties; connectors name the cluster they serve by its id.
type ClusterConfig struct {
	ID        string `yaml:"id"`
	LoginHost string `yaml:"login_host"`
}

type DatabaseConfig struct {
	URL          string `yaml:"url"`
	MaxOpenConns int    `yaml:"max_open_conns"`
	MaxIdleConns int    `yaml:"max_idle_conns"`
}

type APIConfig struct {
	Port         int           `yaml:"port"`
	ReadTimeout  time.Duration `yaml:"read_timeout"`
	WriteTimeout time.Duration `yaml:"write_timeout"`
}

type AuthConfig struct {
	OIDC     OIDCConfig    `yaml:"oidc"`
	CacheTTL time.Duration `yaml:"cache_ttl"`
}

type OIDCConfig struct {
	Issuer   string `yaml:"issuer"`
	Audience string `yaml:"audience"`
}

type ConnectorConfig struct {
	Type    string                 `yaml:"type"`
	Enabled bool                   `yaml:"enabled"`
	Config  map[string]interface{} `yaml:",inline"`
}

func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	expandedData := expandEnvVars(string(data))

	var cfg Config
	if err := yaml.Unmarshal([]byte(expandedData), &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	if err := applyAuthDefaults(&cfg.Core.Auth); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// applyAuthDefaults enforces the auth invariants:
//   - Issuer and Audience are required.
//   - CacheTTL must be positive.
//   - CacheTTL > IdentityCacheMaxTTL is rejected.
func applyAuthDefaults(a *AuthConfig) error {
	if a.OIDC.Issuer == "" {
		return fmt.Errorf("core.auth.oidc.issuer is required")
	}
	if a.OIDC.Audience == "" {
		return fmt.Errorf("core.auth.oidc.audience is required")
	}
	if a.CacheTTL <= 0 {
		return fmt.Errorf("core.auth.cache_ttl must be set to a positive value")
	}
	if a.CacheTTL > IdentityCacheMaxTTL {
		return fmt.Errorf("core.auth.cache_ttl must be at most %s", IdentityCacheMaxTTL)
	}
	return nil
}

func expandEnvVars(input string) string {
	re := regexp.MustCompile(`\$\{([^}]+)\}`)
	return re.ReplaceAllStringFunc(input, func(match string) string {
		name, fallback, _ := strings.Cut(match[2:len(match)-1], ":-")
		if value := os.Getenv(name); value != "" {
			return value
		}
		return fallback
	})
}

func (c *ConnectorConfig) GetStringField(key string) (string, error) {
	if val, ok := c.Config[key]; ok {
		if str, ok := val.(string); ok {
			return str, nil
		}
		return "", fmt.Errorf("field %s is not a string", key)
	}
	return "", fmt.Errorf("field %s not found", key)
}

func (c *ConnectorConfig) GetIntField(key string) (int, error) {
	if val, ok := c.Config[key]; ok {
		if num, ok := val.(int); ok {
			return num, nil
		}
		return 0, fmt.Errorf("field %s is not an integer", key)
	}
	return 0, fmt.Errorf("field %s not found", key)
}

func (c *ConnectorConfig) GetDurationField(key string) (time.Duration, error) {
	if val, ok := c.Config[key]; ok {
		if str, ok := val.(string); ok {
			return time.ParseDuration(str)
		}
		return 0, fmt.Errorf("field %s is not a string", key)
	}
	return 0, fmt.Errorf("field %s not found", key)
}

// DurationIn reads a positive duration key from a config map.
func DurationIn(values map[string]interface{}, key string) (time.Duration, error) {
	s, _ := values[key].(string)
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be set to a positive duration", key)
	}
	return d, nil
}

func (c *ConnectorConfig) GetNestedConfig(key string) (map[string]interface{}, error) {
	if val, ok := c.Config[key]; ok {
		if nested, ok := val.(map[string]interface{}); ok {
			return nested, nil
		}
		return nil, fmt.Errorf("field %s is not a map", key)
	}
	return nil, fmt.Errorf("field %s not found", key)
}
