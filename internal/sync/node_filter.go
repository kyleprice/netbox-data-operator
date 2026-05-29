package sync

import "github.com/kyleprice/netbox-data-operator/internal/config"

// PhysicalNodesEnabled reports whether physical node sync is active.
func PhysicalNodesEnabled(cfg *config.Config) bool {
	return cfg.NodeTypes.Physical.Enabled
}

// VirtualNodesEnabled reports whether virtual node sync is active (v2).
func VirtualNodesEnabled(cfg *config.Config) bool {
	return cfg.NodeTypes.Virtual.Enabled
}
