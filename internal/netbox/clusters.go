package netbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// Cluster represents a NetBox virtualization cluster.
type Cluster struct {
	ID          int       `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Type        BriefRef  `json:"type"`
	Group       *BriefRef `json:"group,omitempty"`
}

type clusterCreateBody struct {
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Type        interface{} `json:"type"`
	Group       interface{} `json:"group,omitempty"`
	Scope       interface{} `json:"scope,omitempty"`
}

// GetClusterByName returns a cluster by exact name, or nil if not found.
func (c *Client) GetClusterByName(ctx context.Context, name string) (*Cluster, error) {
	q := url.Values{"name": {name}}
	var clusters []Cluster
	if err := c.listClusters(ctx, q, &clusters); err != nil {
		return nil, err
	}
	if len(clusters) == 0 {
		return nil, nil
	}
	return &clusters[0], nil
}

func (c *Client) listClusters(ctx context.Context, query url.Values, out *[]Cluster) error {
	return c.listAll(ctx, "/api/virtualization/clusters/", query, func(results []byte) error {
		var page []Cluster
		if err := json.Unmarshal(results, &page); err != nil {
			return err
		}
		*out = append(*out, page...)
		return nil
	})
}

// EnsureCluster returns an existing cluster or creates one.
func (c *Client) EnsureCluster(ctx context.Context, name, clusterType, group, scope, description string) (*Cluster, error) {
	existing, err := c.GetClusterByName(ctx, name)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}

	typeRef, err := c.resolveClusterTypeRef(ctx, clusterType)
	if err != nil {
		return nil, err
	}

	body := clusterCreateBody{
		Name:        name,
		Description: description,
		Type:        typeRef,
	}
	if group != "" {
		body.Group = map[string]string{"name": group}
	}
	if scope != "" {
		body.Scope = map[string]string{"name": scope}
	}

	var created Cluster
	if err := c.do(ctx, http.MethodPost, "/api/virtualization/clusters/", nil, body, &created); err != nil {
		return nil, fmt.Errorf("create cluster %q: %w", name, err)
	}
	return &created, nil
}

// ResolveClusterTypeID looks up a cluster type by name and returns its ID.
func (c *Client) ResolveClusterTypeID(ctx context.Context, name string) (int, error) {
	q := url.Values{"name": {name}}
	var types []BriefRef
	if err := c.listAll(ctx, "/api/virtualization/cluster-types/", q, func(results []byte) error {
		var page []BriefRef
		if err := json.Unmarshal(results, &page); err != nil {
			return err
		}
		types = append(types, page...)
		return nil
	}); err != nil {
		return 0, err
	}
	if len(types) == 0 {
		return 0, fmt.Errorf("cluster type %q not found", name)
	}
	return types[0].ID, nil
}

func (c *Client) resolveClusterTypeRef(ctx context.Context, clusterType string) (int, error) {
	if clusterType == "" {
		return 0, fmt.Errorf("cluster type is required")
	}
	if id, err := strconv.Atoi(clusterType); err == nil {
		return id, nil
	}
	return c.ResolveClusterTypeID(ctx, clusterType)
}
