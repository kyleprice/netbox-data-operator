package sync

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/kyleprice/netbox-data-operator/internal/config"
	"github.com/kyleprice/netbox-data-operator/internal/k8s"
	"github.com/kyleprice/netbox-data-operator/internal/netbox"
)

// NetBoxAPI is the subset of NetBox operations used by the syncer.
type NetBoxAPI interface {
	EnsureCluster(ctx context.Context, name, clusterType, group, scope, description string) (*netbox.Cluster, error)
	LookupDevices(ctx context.Context, filters url.Values) ([]netbox.Device, error)
	SetDeviceCluster(ctx context.Context, deviceID, clusterID int) error
}

// Syncer orchestrates Kubernetes node to NetBox cluster association.
type Syncer struct {
	cfg       *config.Config
	k8s       kubernetes.Interface
	netbox    NetBoxAPI
	log       *slog.Logger
}

// New creates a Syncer.
func New(cfg *config.Config, k8sClient kubernetes.Interface, nb NetBoxAPI, log *slog.Logger) *Syncer {
	if log == nil {
		log = slog.Default()
	}
	return &Syncer{cfg: cfg, k8s: k8sClient, netbox: nb, log: log}
}

// RunOnce performs a single sync cycle.
func (s *Syncer) RunOnce(ctx context.Context) error {
	clusterResult, err := k8s.ResolveClusterName(ctx, s.k8s, k8s.ClusterNameOptions{
		NameOverride:      s.cfg.Cluster.NameOverride,
		NameFromNodeLabel: s.cfg.Cluster.NameFromNodeLabel,
		ExpectedUID:       s.cfg.Cluster.ExpectedUID,
	})
	if err != nil {
		return err
	}
	if s.cfg.Cluster.NameFromNodeLabel != "" && clusterResult.Source == k8s.ClusterNameSourceUID {
		s.log.Warn("cluster name label not usable on all nodes; using UID-derived name",
			"label", s.cfg.Cluster.NameFromNodeLabel,
			"name", clusterResult.Name,
		)
	}

	cluster, err := s.netbox.EnsureCluster(ctx, clusterResult.Name, s.cfg.Cluster.Type, s.cfg.Cluster.Group, s.cfg.Cluster.Scope, s.cfg.Cluster.Description)
	if err != nil {
		return fmt.Errorf("ensure cluster: %w", err)
	}

	s.log.Info("netbox cluster ready", "name", cluster.Name, "id", cluster.ID)

	var nodes []corev1.Node
	if PhysicalNodesEnabled(s.cfg) {
		physical, err := k8s.ListNodes(ctx, s.k8s, s.cfg.NodeTypes.Physical.LabelSelector)
		if err != nil {
			return err
		}
		nodes = append(nodes, physical...)
	}

	if VirtualNodesEnabled(s.cfg) {
		s.log.Info("virtual node sync is not implemented yet; skipping")
	}

	var associated, skipped, warnings int
	for i := range nodes {
		node := &nodes[i]
		result, err := s.syncNode(ctx, node, cluster.ID)
		if err != nil {
			s.log.Warn("sync node failed", "node", node.Name, "error", err)
			warnings++
			continue
		}
		switch result {
		case nodeAssociated:
			associated++
		case nodeSkipped:
			skipped++
		case nodeWarning:
			warnings++
		}
	}

	s.log.Info("sync cycle complete",
		"cluster", cluster.Name,
		"nodes", len(nodes),
		"associated", associated,
		"skipped", skipped,
		"warnings", warnings,
	)
	return nil
}

type nodeResult int

const (
	nodeAssociated nodeResult = iota
	nodeSkipped
	nodeWarning
)

func (s *Syncer) syncNode(ctx context.Context, node *corev1.Node, clusterID int) (nodeResult, error) {
	values, err := ExtractLookupValues(node, s.cfg.DeviceLookup.Fields)
	if err != nil {
		s.log.Warn("skipping node", "node", node.Name, "reason", err.Error())
		return nodeWarning, nil
	}

	filters := BuildDeviceFilters(values, s.cfg.DeviceLookup.Match)
	if len(filters) == 0 {
		s.log.Warn("skipping node", "node", node.Name, "reason", "no lookup values")
		return nodeWarning, nil
	}

	var devices []netbox.Device
	if s.cfg.DeviceLookup.Match == "any" {
		seen := make(map[int]struct{})
		for _, f := range filters {
			matches, err := s.netbox.LookupDevices(ctx, f)
			if err != nil {
				return nodeWarning, err
			}
			for _, d := range matches {
				if _, ok := seen[d.ID]; !ok {
					seen[d.ID] = struct{}{}
					devices = append(devices, d)
				}
			}
		}
	} else {
		devices, err = s.netbox.LookupDevices(ctx, filters[0])
		if err != nil {
			return nodeWarning, err
		}
	}

	switch len(devices) {
	case 0:
		s.log.Warn("device not found in netbox; skipping",
			"node", node.Name,
			"lookup", values,
		)
		return nodeWarning, nil
	case 1:
		device := devices[0]
		if device.Cluster != nil && device.Cluster.ID == clusterID {
			return nodeSkipped, nil
		}
		if err := s.netbox.SetDeviceCluster(ctx, device.ID, clusterID); err != nil {
			return nodeWarning, fmt.Errorf("set device cluster: %w", err)
		}
		s.log.Info("associated device with cluster",
			"node", node.Name,
			"device", device.Name,
			"deviceID", device.ID,
			"clusterID", clusterID,
		)
		return nodeAssociated, nil
	default:
		s.log.Warn("ambiguous device match in netbox; skipping",
			"node", node.Name,
			"lookup", values,
			"matches", len(devices),
		)
		return nodeWarning, nil
	}
}
