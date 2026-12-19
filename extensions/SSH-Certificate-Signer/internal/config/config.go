// Licensed to the Apache Software Foundation (ASF) under one or more
// contributor license agreements.  See the NOTICE file distributed with
// this work for additional information regarding copyright ownership.
// The ASF licenses this file to You under the Apache License, Version 2.0
// (the "License"); you may not use this file except in compliance with
// the License.  You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package config handles YAML configuration loading with environment variable overrides.
package config

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

const minServiceTokenLength = 32

type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Database DatabaseConfig `yaml:"database"`
	Vault    VaultConfig    `yaml:"vault"`
	Signer   SignerConfig   `yaml:"signer"`
	Logging  LoggingConfig  `yaml:"logging"`
}

type ServerConfig struct {
	Port                   int `yaml:"port"`
	ReadTimeoutSeconds     int `yaml:"read_timeout_seconds"`
	WriteTimeoutSeconds    int `yaml:"write_timeout_seconds"`
	ShutdownTimeoutSeconds int `yaml:"shutdown_timeout_seconds"`
}

type DatabaseConfig struct {
	Host                   string `yaml:"host"`
	Port                   int    `yaml:"port"`
	Name                   string `yaml:"name"`
	Username               string `yaml:"username"`
	Password               string `yaml:"password"`
	SSLMode                string `yaml:"sslmode"`
	MaxOpenConns           int    `yaml:"max_open_conns"`
	MaxIdleConns           int    `yaml:"max_idle_conns"`
	ConnMaxLifetimeSeconds int    `yaml:"conn_max_lifetime_seconds"`
}

type VaultConfig struct {
	Address        string `yaml:"address"`
	Token          string `yaml:"token"`
	MountPath      string `yaml:"mount_path"`
	CAKeyPath      string `yaml:"ca_key_path"`
	TimeoutSeconds int    `yaml:"timeout_seconds"`
}

type SignerConfig struct {
	ServiceToken      string           `yaml:"service_token"`
	ReservedUsernames []string         `yaml:"reserved_usernames"`
	LoginHost         string           `yaml:"login_host"`
	LoginPort         int              `yaml:"login_port"`
	CA                CAConfig         `yaml:"ca"`
	Policy            PolicyConfig     `yaml:"policy"`
	Validation        ValidationConfig `yaml:"validation"`
	KRL               KRLConfig        `yaml:"krl"`
}

// KRLConfig says where the revocation list is written and how often it is rebuilt.
type KRLConfig struct {
	Path           string `yaml:"path"`
	RefreshSeconds int    `yaml:"refresh_seconds"`
}

type CAConfig struct {
	CreateIfMissing bool `yaml:"create_if_missing"`
}

type PolicyConfig struct {
	MaxTTLSeconds    int                    `yaml:"max_ttl_seconds"`
	AllowedKeyTypes  []string               `yaml:"allowed_key_types"`
	DeniedExtensions []string               `yaml:"denied_extensions"`
	CertificateLimit CertificateLimitConfig `yaml:"certificate_limit"`
}

type CertificateLimitConfig struct {
	MaxPerUser    int `yaml:"max_per_user"`
	WindowSeconds int `yaml:"window_seconds"`
}

type ValidationConfig struct {
	PrincipalValidator string `yaml:"principal_validator"`
	CacheTTLSeconds    int    `yaml:"cache_ttl_seconds"`
}

type LoggingConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

// Load reads configuration from a YAML file after expanding its ${VAR:-default} references.
func Load(path string) (*Config, error) {
	cfg := &Config{}

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var root yaml.Node
		if err := yaml.Unmarshal(data, &root); err != nil {
			return nil, err
		}
		expandNode(&root)
		if err := root.Decode(cfg); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

// ValidateDatabase checks the connection settings migrate needs.
func (c *Config) ValidateDatabase() error {
	for key, set := range map[string]bool{
		"database.host":     c.Database.Host != "",
		"database.port":     c.Database.Port > 0,
		"database.name":     c.Database.Name != "",
		"database.username": c.Database.Username != "",
		"database.password": c.Database.Password != "",
		"database.sslmode":  c.Database.SSLMode != "",
	} {
		if !set {
			return fmt.Errorf("%s is missing or invalid", key)
		}
	}
	return nil
}

// Validate stops startup on unsafe settings. Whoever holds the service token can get a certificate for any user that is not reserved.
func (c *Config) Validate() error {
	if err := c.ValidateDatabase(); err != nil {
		return err
	}
	for _, setting := range []struct {
		key string
		set bool
	}{
		{"server.port", c.Server.Port > 0},
		{"server.read_timeout_seconds", c.Server.ReadTimeoutSeconds > 0},
		{"server.write_timeout_seconds", c.Server.WriteTimeoutSeconds > 0},
		{"server.shutdown_timeout_seconds", c.Server.ShutdownTimeoutSeconds > 0},
		{"database.max_open_conns", c.Database.MaxOpenConns > 0},
		{"database.max_idle_conns", c.Database.MaxIdleConns > 0},
		{"database.conn_max_lifetime_seconds", c.Database.ConnMaxLifetimeSeconds > 0},
		{"vault.address", c.Vault.Address != ""},
		{"vault.mount_path", c.Vault.MountPath != ""},
		{"vault.ca_key_path", c.Vault.CAKeyPath != ""},
		{"vault.timeout_seconds", c.Vault.TimeoutSeconds > 0},
		{"signer.login_port", c.Signer.LoginPort > 0},
		{"signer.policy.allowed_key_types", len(c.Signer.Policy.AllowedKeyTypes) > 0},
		{"signer.validation.cache_ttl_seconds", c.Signer.Validation.CacheTTLSeconds > 0},
		{"logging.level", slices.Contains([]string{"debug", "info", "warn", "error"}, strings.ToLower(c.Logging.Level))},
		{"logging.format", slices.Contains([]string{"json", "text"}, strings.ToLower(c.Logging.Format))},
	} {
		if !setting.set {
			return fmt.Errorf("%s is missing or invalid", setting.key)
		}
	}
	if len(c.Signer.ServiceToken) < minServiceTokenLength {
		return fmt.Errorf("service_token must be at least %d characters", minServiceTokenLength)
	}
	if v := c.Signer.Validation.PrincipalValidator; v != "none" && v != "ldap" {
		return fmt.Errorf("principal_validator %q must be none or ldap", v)
	}
	if !slices.ContainsFunc(c.Signer.ReservedUsernames, func(name string) bool { return strings.EqualFold(name, "root") }) {
		return fmt.Errorf("reserved_usernames must include root")
	}
	if c.Signer.LoginHost == "" {
		return fmt.Errorf("login_host is required")
	}
	if limit := c.Signer.Policy.CertificateLimit; limit.MaxPerUser < 1 || limit.WindowSeconds < 1 {
		return fmt.Errorf("certificate_limit max_per_user and window_seconds must be at least 1")
	}
	if c.Signer.Policy.MaxTTLSeconds < 1 {
		return fmt.Errorf("max_ttl_seconds or SIGNER_MAX_TTL_SECONDS must be at least 1")
	}
	if c.Signer.KRL.Path == "" {
		return fmt.Errorf("krl path is required")
	}
	if c.Signer.KRL.RefreshSeconds < 1 {
		return fmt.Errorf("krl refresh_seconds must be at least 1")
	}
	return nil
}

// expandNode expands env references in each scalar, so a value's quotes or newlines never reach the YAML parser.
func expandNode(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode {
		if v := expandEnvVars(n.Value); v != n.Value {
			n.Value = v
			if n.Style == 0 {
				n.Tag = "" // a plain scalar retypes from its expanded value, such as an int
			}
		}
	}
	for _, c := range n.Content {
		expandNode(c)
	}
}

// expandEnvVars replaces each ${VAR} or ${VAR:-default} with the variable's value, or the default when it is empty.
func expandEnvVars(input string) string {
	return envVarRef.ReplaceAllStringFunc(input, func(match string) string {
		name, fallback, _ := strings.Cut(match[2:len(match)-1], ":-")
		if value := os.Getenv(name); value != "" {
			return value
		}
		return fallback
	})
}

var envVarRef = regexp.MustCompile(`\$\{([^}]+)\}`)
