package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadValidConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
netbox:
  url: https://netbox.example.com
  token: test-token
cluster:
  type: Kubernetes
deviceLookup:
  match: all
  fields:
    - source: label
      key: netbox-sync/serial
      netboxFilter: serial
      required: true
nodeTypes:
  physical:
    enabled: true
    labelSelector: netbox-sync/role=physical
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.NetBox.URL != "https://netbox.example.com" {
		t.Fatalf("url = %q", cfg.NetBox.URL)
	}
	if cfg.Cluster.Type != "Kubernetes" {
		t.Fatalf("cluster type = %q", cfg.Cluster.Type)
	}
}

func TestValidateMissingURL(t *testing.T) {
	cfg := &Config{
		NetBox: NetBoxConfig{Token: "x"},
		Cluster: ClusterConfig{Type: "K8s"},
		DeviceLookup: DeviceLookupConfig{
			Fields: []LookupFieldConfig{{Source: "label", Key: "k", NetboxFilter: "serial"}},
		},
		NodeTypes: NodeTypesConfig{
			Physical: PhysicalNodeConfig{Enabled: true, LabelSelector: "a=b"},
		},
	}
	applyDefaults(cfg)
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error for missing URL")
	}
}
