package sync

import (
	"fmt"
	"net/url"

	corev1 "k8s.io/api/core/v1"

	"github.com/kyleprice/netbox-data-operator/internal/config"
)

// ExtractLookupValues reads configured fields from a node.
func ExtractLookupValues(node *corev1.Node, fields []config.LookupFieldConfig) (map[string]string, error) {
	values := make(map[string]string, len(fields))
	for _, f := range fields {
		var val string
		switch f.Source {
		case "label":
			val = node.Labels[f.Key]
		case "annotation":
			if node.Annotations != nil {
				val = node.Annotations[f.Key]
			}
		default:
			return nil, fmt.Errorf("unknown source %q", f.Source)
		}
		if val == "" && f.Required {
			return nil, fmt.Errorf("missing required %s %q on node %s", f.Source, f.Key, node.Name)
		}
		if val != "" {
			values[f.NetboxFilter] = val
		}
	}
	return values, nil
}

// BuildDeviceFilters converts extracted values into NetBox query parameters.
// For match=all, all non-empty filters are ANDed. For match=any, only the first
// non-empty filter is used per lookup attempt (caller may iterate).
func BuildDeviceFilters(values map[string]string, match string) []url.Values {
	if len(values) == 0 {
		return nil
	}

	if match == "all" {
		q := url.Values{}
		for k, v := range values {
			q.Set(k, v)
		}
		return []url.Values{q}
	}

	// match=any: one filter per field
	var filters []url.Values
	for k, v := range values {
		q := url.Values{}
		q.Set(k, v)
		filters = append(filters, q)
	}
	return filters
}
