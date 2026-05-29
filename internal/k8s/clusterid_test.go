package k8s

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

const testKubeSystemUID = "a1b2c3d4-e5f6-7890-abcd-ef1234567890"

func TestClusterNameFromUID(t *testing.T) {
	name := ClusterNameFromUID(testKubeSystemUID)
	if name != "k8s-a1b2c3d4" {
		t.Fatalf("name = %q", name)
	}
}

func TestResolveClusterNameOverride(t *testing.T) {
	kube := fake.NewSimpleClientset(kubeSystemNS())
	result, err := ResolveClusterName(context.Background(), kube, ClusterNameOptions{
		NameOverride: "prod-east",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Name != "prod-east" || result.Source != ClusterNameSourceOverride {
		t.Fatalf("result = %+v", result)
	}
}

func TestResolveClusterNameFromNodeLabel(t *testing.T) {
	kube := fake.NewSimpleClientset(kubeSystemNS(),
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n1", Labels: map[string]string{"netbox-sync/cluster": "edge-1"}}},
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n2", Labels: map[string]string{"netbox-sync/cluster": "edge-1"}}},
	)
	result, err := ResolveClusterName(context.Background(), kube, ClusterNameOptions{
		NameFromNodeLabel: "netbox-sync/cluster",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Name != "edge-1" || result.Source != ClusterNameSourceNodeLabel {
		t.Fatalf("result = %+v", result)
	}
}

func TestResolveClusterNameNodeLabelMissingOnSomeNodes(t *testing.T) {
	kube := fake.NewSimpleClientset(kubeSystemNS(),
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n1", Labels: map[string]string{"netbox-sync/cluster": "edge-1"}}},
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n2"}},
	)
	result, err := ResolveClusterName(context.Background(), kube, ClusterNameOptions{
		NameFromNodeLabel: "netbox-sync/cluster",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Name != "k8s-a1b2c3d4" || result.Source != ClusterNameSourceUID {
		t.Fatalf("result = %+v", result)
	}
}

func TestResolveClusterNameNodeLabelConflict(t *testing.T) {
	kube := fake.NewSimpleClientset(kubeSystemNS(),
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n1", Labels: map[string]string{"netbox-sync/cluster": "a"}}},
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n2", Labels: map[string]string{"netbox-sync/cluster": "b"}}},
	)
	result, err := ResolveClusterName(context.Background(), kube, ClusterNameOptions{
		NameFromNodeLabel: "netbox-sync/cluster",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Source != ClusterNameSourceUID {
		t.Fatalf("result = %+v", result)
	}
}

func kubeSystemNS() *corev1.Namespace {
	return &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: testKubeSystemUID},
	}
}
