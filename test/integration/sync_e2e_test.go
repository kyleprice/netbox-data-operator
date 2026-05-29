//go:build integration

package integration_test

import (
	"testing"
)

func TestSyncE2E(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	requireDocker(t)

	// Bootstrap k8s before NetBox so Docker isn't saturated during worker join.
	kubeconfig := ensureK8sCluster(t)
	labelK8sWorkerNode(t)

	startCompose(t)
	seedNetBox(t)

	configPath := writeTestConfig(t)
	runSyncOnce(t, configPath, kubeconfig)

	device := getDeviceBySerial(t, testDeviceSerial)
	cluster, ok := device["cluster"].(map[string]any)
	if !ok || cluster == nil {
		t.Fatalf("expected device to have cluster assigned: %+v", device)
	}
	if cluster["name"] == nil || cluster["name"] == "" {
		t.Fatalf("cluster name missing: %+v", cluster)
	}
}
