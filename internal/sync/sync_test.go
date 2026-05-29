package sync

import (
	"context"
	"log/slog"
	"net/url"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/kyleprice/netbox-data-operator/internal/config"
	"github.com/kyleprice/netbox-data-operator/internal/netbox"
)

type fakeNetBox struct {
	clusterID int
	devices   []netbox.Device
	patched   []int
}

func (f *fakeNetBox) EnsureCluster(ctx context.Context, name, clusterType, group, scope, description string) (*netbox.Cluster, error) {
	return &netbox.Cluster{ID: f.clusterID, Name: name}, nil
}

func (f *fakeNetBox) LookupDevices(ctx context.Context, filters url.Values) ([]netbox.Device, error) {
	return f.devices, nil
}

func (f *fakeNetBox) SetDeviceCluster(ctx context.Context, deviceID, clusterID int) error {
	f.patched = append(f.patched, deviceID)
	return nil
}

func TestSyncNodeAssociatesDevice(t *testing.T) {
	cfg := &config.Config{
		Cluster: config.ClusterConfig{Type: "Kubernetes"},
		DeviceLookup: config.DeviceLookupConfig{
			Match: "all",
			Fields: []config.LookupFieldConfig{{
				Source: "label", Key: "netbox-sync/serial", NetboxFilter: "serial", Required: true,
			}},
		},
		NodeTypes: config.NodeTypesConfig{
			Physical: config.PhysicalNodeConfig{Enabled: true, LabelSelector: "netbox-sync/role=physical"},
		},
	}

	kube := fake.NewSimpleClientset(&corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: "a1b2c3d4-e5f6-7890-abcd-ef1234567890"},
	}, &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "node-1",
			Labels: map[string]string{"netbox-sync/role": "physical", "netbox-sync/serial": "SN001"},
		},
	})

	nb := &fakeNetBox{
		clusterID: 10,
		devices:   []netbox.Device{{ID: 5, Name: "host-1", Serial: "SN001"}},
	}

	syncer := New(cfg, kube, nb, slog.Default())
	if err := syncer.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(nb.patched) != 1 || nb.patched[0] != 5 {
		t.Fatalf("patched = %v", nb.patched)
	}
}

func TestSyncNodeSkipsMissingDevice(t *testing.T) {
	cfg := &config.Config{
		Cluster: config.ClusterConfig{Type: "Kubernetes"},
		DeviceLookup: config.DeviceLookupConfig{
			Match: "all",
			Fields: []config.LookupFieldConfig{{
				Source: "label", Key: "netbox-sync/serial", NetboxFilter: "serial", Required: true,
			}},
		},
		NodeTypes: config.NodeTypesConfig{
			Physical: config.PhysicalNodeConfig{Enabled: true, LabelSelector: "netbox-sync/role=physical"},
		},
	}

	kube := fake.NewSimpleClientset(&corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: "a1b2c3d4-e5f6-7890-abcd-ef1234567890"},
	}, &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "node-1",
			Labels: map[string]string{"netbox-sync/role": "physical", "netbox-sync/serial": "MISSING"},
		},
	})

	nb := &fakeNetBox{clusterID: 10, devices: nil}
	syncer := New(cfg, kube, nb, slog.Default())
	if err := syncer.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(nb.patched) != 0 {
		t.Fatalf("expected no patches, got %v", nb.patched)
	}
}
