package k8s

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

const kubeSystemNamespace = "kube-system"

// ClusterNameSource describes how the NetBox cluster name was chosen.
type ClusterNameSource string

const (
	ClusterNameSourceOverride  ClusterNameSource = "override"
	ClusterNameSourceNodeLabel ClusterNameSource = "nodeLabel"
	ClusterNameSourceUID       ClusterNameSource = "uid"
)

// ClusterNameOptions configures NetBox cluster name resolution.
type ClusterNameOptions struct {
	NameOverride      string
	ExpectedUID       string
	NameFromNodeLabel string // label key; when set, all nodes must share the same value
}

// ClusterNameResult is the resolved NetBox cluster name and its source.
type ClusterNameResult struct {
	Name   string
	Source ClusterNameSource
}

// ClusterNameFromUID derives a stable NetBox cluster name from the kube-system namespace UID.
func ClusterNameFromUID(uid string) string {
	uid = strings.TrimSpace(uid)
	if len(uid) >= 8 {
		return "k8s-" + strings.ToLower(uid[:8])
	}
	return "k8s-" + strings.ToLower(uid)
}

// ResolveClusterName returns the NetBox cluster name using override, a shared node label, or kube-system UID.
func ResolveClusterName(ctx context.Context, client kubernetes.Interface, opts ClusterNameOptions) (ClusterNameResult, error) {
	ns, err := client.CoreV1().Namespaces().Get(ctx, kubeSystemNamespace, metav1.GetOptions{})
	if err != nil {
		return ClusterNameResult{}, fmt.Errorf("get kube-system namespace: %w", err)
	}

	uid := string(ns.UID)
	if opts.ExpectedUID != "" && uid != opts.ExpectedUID {
		return ClusterNameResult{}, fmt.Errorf("kube-system UID %q does not match expected %q", uid, opts.ExpectedUID)
	}

	if opts.NameOverride != "" {
		return ClusterNameResult{Name: opts.NameOverride, Source: ClusterNameSourceOverride}, nil
	}

	if opts.NameFromNodeLabel != "" {
		if name, ok, err := clusterNameFromNodeLabel(ctx, client, opts.NameFromNodeLabel); err != nil {
			return ClusterNameResult{}, err
		} else if ok {
			return ClusterNameResult{Name: name, Source: ClusterNameSourceNodeLabel}, nil
		}
	}

	return ClusterNameResult{Name: ClusterNameFromUID(uid), Source: ClusterNameSourceUID}, nil
}

func clusterNameFromNodeLabel(ctx context.Context, client kubernetes.Interface, labelKey string) (name string, ok bool, err error) {
	list, err := client.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", false, fmt.Errorf("list nodes for cluster name label: %w", err)
	}
	if len(list.Items) == 0 {
		return "", false, nil
	}

	var value string
	for i := range list.Items {
		node := &list.Items[i]
		v, found := nodeLabelValue(node, labelKey)
		if !found || v == "" {
			return "", false, nil
		}
		if value == "" {
			value = v
			continue
		}
		if v != value {
			return "", false, nil
		}
	}
	return value, true, nil
}

func nodeLabelValue(node *corev1.Node, key string) (string, bool) {
	if node.Labels == nil {
		return "", false
	}
	v, ok := node.Labels[key]
	return v, ok
}
