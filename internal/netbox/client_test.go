package netbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestLookupDevices(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/dcim/devices/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("serial") != "ABC123" {
			http.Error(w, "unexpected query", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"count": 1,
			"next":  nil,
			"results": []Device{{
				ID:     42,
				Name:   "host-1",
				Serial: "ABC123",
			}},
		})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := NewClient(srv.URL, "token", false)
	filters := url.Values{"serial": {"ABC123"}}
	devices, err := client.LookupDevices(context.Background(), filters)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 || devices[0].ID != 42 {
		t.Fatalf("devices = %+v", devices)
	}
}

func TestEnsureClusterCreates(t *testing.T) {
	created := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/virtualization/cluster-types/", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"count": 1, "next": nil, "results": []BriefRef{{ID: 1, Name: "Kubernetes"}},
		})
	})
	mux.HandleFunc("/api/virtualization/clusters/", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"count": 0, "next": nil, "results": []any{},
			})
		case http.MethodPost:
			created = true
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["type"].(float64) != 1 {
				t.Fatalf("type = %v", body["type"])
			}
			_ = json.NewEncoder(w).Encode(Cluster{ID: 7, Name: "k8s-test", Type: BriefRef{ID: 1, Name: "Kubernetes"}})
		default:
			http.Error(w, "method", http.StatusMethodNotAllowed)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := NewClient(srv.URL, "token", false)
	cluster, err := client.EnsureCluster(context.Background(), "k8s-test", "Kubernetes", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !created || cluster.ID != 7 {
		t.Fatalf("created=%v cluster=%+v", created, cluster)
	}
}

func TestSetDeviceCluster(t *testing.T) {
	var gotBody map[string]int
	mux := http.NewServeMux()
	mux.HandleFunc("/api/dcim/devices/42/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := NewClient(srv.URL, "token", false)
	if err := client.SetDeviceCluster(context.Background(), 42, 7); err != nil {
		t.Fatal(err)
	}
	if gotBody["cluster"] != 7 {
		t.Fatalf("body = %+v", gotBody)
	}
}
