package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	DefaultConfigPath   = "/etc/netbox-sync/config.yaml"
	DefaultSyncInterval = 5 * time.Minute
	DefaultListenAddr   = ":8080"
)

// Config holds all runtime configuration for the sync service.
type Config struct {
	NetBox      NetBoxConfig      `yaml:"netbox"`
	Sync        SyncConfig        `yaml:"sync"`
	Cluster     ClusterConfig     `yaml:"cluster"`
	DeviceLookup DeviceLookupConfig `yaml:"deviceLookup"`
	NodeTypes   NodeTypesConfig   `yaml:"nodeTypes"`
	Server      ServerConfig      `yaml:"server"`
}

type NetBoxConfig struct {
	URL                   string `yaml:"url"`
	Token                 string `yaml:"token"`
	TokenEnv              string `yaml:"tokenEnv"`
	InsecureSkipTLSVerify bool   `yaml:"insecureSkipTLSVerify"`
}

type SyncConfig struct {
	Interval string `yaml:"interval"`
}

type ClusterConfig struct {
	NameOverride      string `yaml:"nameOverride"`
	NameFromNodeLabel string `yaml:"nameFromNodeLabel"`
	ExpectedUID       string `yaml:"expectedUID"`
	Type              string `yaml:"type"`
	Group             string `yaml:"group"`
	Scope             string `yaml:"scope"`
	Description       string `yaml:"description"`
}

type DeviceLookupConfig struct {
	Match  string              `yaml:"match"`
	Fields []LookupFieldConfig `yaml:"fields"`
}

type LookupFieldConfig struct {
	Source       string `yaml:"source"`
	Key          string `yaml:"key"`
	NetboxFilter string `yaml:"netboxFilter"`
	Required     bool   `yaml:"required"`
}

type NodeTypesConfig struct {
	Physical PhysicalNodeConfig `yaml:"physical"`
	Virtual  VirtualNodeConfig  `yaml:"virtual"`
}

type PhysicalNodeConfig struct {
	Enabled       bool   `yaml:"enabled"`
	LabelSelector string `yaml:"labelSelector"`
}

type VirtualNodeConfig struct {
	Enabled       bool   `yaml:"enabled"`
	LabelSelector string `yaml:"labelSelector"`
}

type ServerConfig struct {
	ListenAddr string `yaml:"listenAddr"`
}

// Load reads configuration from path and applies environment overrides.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	applyDefaults(&cfg)
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func applyDefaults(cfg *Config) {
	if cfg.Server.ListenAddr == "" {
		cfg.Server.ListenAddr = DefaultListenAddr
	}
	if cfg.Sync.Interval == "" {
		cfg.Sync.Interval = DefaultSyncInterval.String()
	}
	if cfg.DeviceLookup.Match == "" {
		cfg.DeviceLookup.Match = "all"
	}
	if cfg.NetBox.TokenEnv == "" {
		cfg.NetBox.TokenEnv = "NETBOX_TOKEN"
	}
	if cfg.NetBox.Token == "" {
		cfg.NetBox.Token = os.Getenv(cfg.NetBox.TokenEnv)
	}
}

// Validate checks required configuration fields.
func (c *Config) Validate() error {
	if c.NetBox.URL == "" {
		return fmt.Errorf("netbox.url is required")
	}
	if c.NetBox.Token == "" {
		return fmt.Errorf("netbox token is required (set netbox.token or %s)", c.NetBox.TokenEnv)
	}
	if c.Cluster.Type == "" {
		return fmt.Errorf("cluster.type is required")
	}
	if len(c.DeviceLookup.Fields) == 0 {
		return fmt.Errorf("deviceLookup.fields must have at least one entry")
	}
	if c.NodeTypes.Physical.Enabled && c.NodeTypes.Physical.LabelSelector == "" {
		return fmt.Errorf("nodeTypes.physical.labelSelector is required when physical nodes are enabled")
	}
	for i, f := range c.DeviceLookup.Fields {
		if f.Source != "label" && f.Source != "annotation" {
			return fmt.Errorf("deviceLookup.fields[%d].source must be label or annotation", i)
		}
		if f.Key == "" {
			return fmt.Errorf("deviceLookup.fields[%d].key is required", i)
		}
		if f.NetboxFilter == "" {
			return fmt.Errorf("deviceLookup.fields[%d].netboxFilter is required", i)
		}
	}
	if c.DeviceLookup.Match != "all" && c.DeviceLookup.Match != "any" {
		return fmt.Errorf("deviceLookup.match must be all or any")
	}
	return nil
}

// SyncInterval parses the sync interval duration.
func (c *Config) SyncInterval() (time.Duration, error) {
	return time.ParseDuration(c.Sync.Interval)
}
