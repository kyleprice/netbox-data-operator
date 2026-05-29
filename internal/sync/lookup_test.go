package sync

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kyleprice/netbox-data-operator/internal/config"
)

func TestExtractLookupValues(t *testing.T) {
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "n1",
			Labels:      map[string]string{"netbox-sync/serial": "ABC"},
			Annotations: map[string]string{"netbox.company/rack": "R1"},
		},
	}
	fields := []config.LookupFieldConfig{
		{Source: "label", Key: "netbox-sync/serial", NetboxFilter: "serial", Required: true},
		{Source: "annotation", Key: "netbox.company/rack", NetboxFilter: "cf_rack"},
	}
	values, err := ExtractLookupValues(node, fields)
	if err != nil {
		t.Fatal(err)
	}
	if values["serial"] != "ABC" || values["cf_rack"] != "R1" {
		t.Fatalf("values = %+v", values)
	}
}

func TestBuildDeviceFiltersAll(t *testing.T) {
	filters := BuildDeviceFilters(map[string]string{"serial": "ABC", "name": "host"}, "all")
	if len(filters) != 1 {
		t.Fatalf("filters = %+v", filters)
	}
	if filters[0].Get("serial") != "ABC" {
		t.Fatal("expected AND filter")
	}
}
