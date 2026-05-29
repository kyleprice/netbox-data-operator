//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func requireDocker(t *testing.T) {
	t.Helper()
	log := newStepLogger(t, "docker")
	log.Step("checking docker daemon")
	if err := exec.Command("docker", "info").Run(); err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("docker required in CI: %v", err)
		}
		t.Skipf("docker not available: %v", err)
	}
	log.OK("docker daemon is available")
	logDockerOverview(log, "initial")
}

const (
	netboxURL           = "http://127.0.0.1:8000"
	netboxToken         = "integration-test-token"
	defaultK0sImage     = "docker.io/k0sproject/k0s:v1.32.4-k0s.0"
	composeProject      = "netbox-sync-integration"
	clusterTypeName     = "Kubernetes"
	testDeviceSerial    = "E2E-SERIAL-001"
	testNodeLabelSerial = "netbox-sync/serial"
	testNodeLabelRole   = "netbox-sync/role"
)

func startCompose(t *testing.T) {
	t.Helper()
	log := newStepLogger(t, "netbox")
	composeFile := filepath.Join(integrationDir(), "docker-compose.yml")

	log.Step("starting NetBox stack (postgres, redis, netbox)")
	cmd := exec.Command("docker", "compose", "-f", composeFile, "-p", composeProject, "up", "-d", "--wait")
	cmd.Env = append(os.Environ(), "COMPOSE_HTTP_TIMEOUT=300")
	if _, err := log.RunCommand("compose up --wait", cmd); err != nil {
		logComposeLogs(log, composeFile, composeProject)
		logContainerLogs(log, netboxContainerName())
		t.Fatalf("docker compose up: %v", err)
	}
	logDockerOverview(log, "after compose up")

	t.Cleanup(func() {
		log := newStepLogger(t, "netbox")
		log.Step("stopping NetBox stack")
		down := exec.Command("docker", "compose", "-f", composeFile, "-p", composeProject, "down", "-v")
		_, _ = log.RunCommand("compose down", down)
	})

	waitNetBox(t)
}

func waitNetBox(t *testing.T) {
	t.Helper()
	log := newStepLogger(t, "netbox")

	err := log.waitUntil("NetBox API at "+netboxURL, 10*time.Minute, 5*time.Second, func() (bool, string, error) {
		name := netboxContainerName()
		running, status := containerRunning(name)
		containerStatus := fmt.Sprintf("%s=%s", name, status)
		if status != "" && !running {
			return false, containerStatus, nil
		}

		req, _ := http.NewRequest(http.MethodGet, netboxURL+"/api/status/", nil)
		req.Header.Set("Authorization", "Token "+netboxToken)
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return false, "http: " + err.Error(), nil
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return true, "HTTP 200 /api/status/ " + containerStatus, nil
		}
		return false, fmt.Sprintf("HTTP %d %s", resp.StatusCode, containerStatus), nil
	})
	if err != nil {
		logComposeLogs(log, filepath.Join(integrationDir(), "docker-compose.yml"), composeProject)
		logContainerLogs(log, netboxContainerName(), composeProject+"-postgres-1", composeProject+"-redis-1")
		t.Fatal(err)
	}
}

// netboxContainerName returns the compose-generated NetBox container name.
func netboxContainerName() string {
	return composeProject + "-netbox-1"
}

func netboxRequest(ctx context.Context, method, path string, body any) ([]byte, int, error) {
	var bodyReader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		bodyReader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, netboxURL+path, bodyReader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Token "+netboxToken)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return data, resp.StatusCode, err
}

func seedNetBox(t *testing.T) {
	t.Helper()
	log := newStepLogger(t, "netbox")
	log.Step("seeding NetBox DCIM objects and cluster type")

	ctx := context.Background()

	typeBody, status, err := netboxRequest(ctx, http.MethodPost, "/api/virtualization/cluster-types/", map[string]string{
		"name": clusterTypeName,
		"slug": "kubernetes",
	})
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusCreated {
		// Idempotent re-runs: verify the type exists before treating errors as OK.
		existing, getStatus, getErr := netboxRequest(ctx, http.MethodGet, "/api/virtualization/cluster-types/?name="+clusterTypeName, nil)
		if getErr != nil || getStatus != http.StatusOK {
			t.Fatalf("cluster type status %d: %s", status, typeBody)
		}
		var page struct {
			Count int `json:"count"`
		}
		_ = json.Unmarshal(existing, &page)
		if page.Count == 0 {
			t.Fatalf("cluster type status %d: %s", status, typeBody)
		}
	}
	log.OK("cluster type %q", clusterTypeName)

	manuBody, status, _ := netboxRequest(ctx, http.MethodPost, "/api/dcim/manufacturers/", map[string]string{"name": "E2E Manufacturer", "slug": "e2e-manufacturer"})
	if status != http.StatusCreated {
		t.Fatalf("manufacturer status %d: %s", status, manuBody)
	}
	var manu struct{ ID int `json:"id"` }
	_ = json.Unmarshal(manuBody, &manu)

	dtBody, status, _ := netboxRequest(ctx, http.MethodPost, "/api/dcim/device-types/", map[string]any{
		"manufacturer": manu.ID,
		"model":        "E2E Model",
		"slug":         "e2e-model",
	})
	if status != http.StatusCreated {
		t.Fatalf("device type status %d: %s", status, dtBody)
	}
	var dt struct{ ID int `json:"id"` }
	_ = json.Unmarshal(dtBody, &dt)

	roleBody, status, _ := netboxRequest(ctx, http.MethodPost, "/api/dcim/device-roles/", map[string]string{
		"name": "E2E Server", "slug": "e2e-server", "color": "2196f3",
	})
	if status != http.StatusCreated {
		t.Fatalf("device role status %d: %s", status, roleBody)
	}
	var role struct{ ID int `json:"id"` }
	_ = json.Unmarshal(roleBody, &role)

	siteBody, status, _ := netboxRequest(ctx, http.MethodPost, "/api/dcim/sites/", map[string]string{
		"name": "E2E Site", "slug": "e2e-site", "status": "active",
	})
	if status != http.StatusCreated {
		t.Fatalf("site status %d: %s", status, siteBody)
	}
	var site struct{ ID int `json:"id"` }
	_ = json.Unmarshal(siteBody, &site)

	devBody, status, _ := netboxRequest(ctx, http.MethodPost, "/api/dcim/devices/", map[string]any{
		"name":        "e2e-host-1",
		"serial":      testDeviceSerial,
		"device_type": dt.ID,
		"role":        role.ID,
		"site":        site.ID,
		"status":      "active",
	})
	if status != http.StatusCreated {
		t.Fatalf("device status %d: %s", status, devBody)
	}
	log.OK("seeded device serial=%s", testDeviceSerial)
}

func writeTestConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	content := fmt.Sprintf(`
netbox:
  url: %s
  token: %s
  insecureSkipTLSVerify: false
sync:
  interval: 1m
cluster:
  type: %s
deviceLookup:
  match: all
  fields:
    - source: label
      key: %s
      netboxFilter: serial
      required: true
nodeTypes:
  physical:
    enabled: true
    labelSelector: %s=physical
  virtual:
    enabled: false
server:
  listenAddr: ":18080"
`, netboxURL, netboxToken, clusterTypeName, testNodeLabelSerial, testNodeLabelRole)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	newStepLogger(t, "sync").OK("wrote test config %s", path)
	return path
}

func runSyncOnce(t *testing.T, configPath, kubeconfig string) {
	t.Helper()
	log := newStepLogger(t, "sync")

	bin := os.Getenv("NETBOX_SYNC_BIN")
	if bin == "" {
		bin = filepath.Join(t.TempDir(), "netbox-sync")
		repoRoot, err := filepath.Abs(filepath.Join(integrationDir(), "..", ".."))
		if err != nil {
			t.Fatal(err)
		}
		log.Step("building netbox-sync binary")
		build := exec.Command("go", "build", "-o", bin, "./cmd/netbox-sync")
		build.Dir = repoRoot
		if _, err := log.RunCommand("go build", build); err != nil {
			t.Fatalf("build: %v", err)
		}
		log.OK("built %s", bin)
	}

	log.Step("running sync once (kubeconfig=%s)", kubeconfig)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, "-config", configPath, "-kubeconfig", kubeconfig, "-once")
	out, err := log.RunCommand("netbox-sync -once", cmd)
	if err != nil {
		t.Fatalf("sync failed: %v\n%s", err, out)
	}
	log.OK("sync completed")
	if len(out) > 0 {
		log.Detail(string(out))
	}
}

func getDeviceBySerial(t *testing.T, serial string) map[string]any {
	t.Helper()
	log := newStepLogger(t, "netbox")
	log.Step("verifying device serial=%s in NetBox", serial)

	ctx := context.Background()
	data, status, err := netboxRequest(ctx, http.MethodGet, "/api/dcim/devices/?serial="+serial, nil)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK {
		t.Fatalf("get device status %d", status)
	}
	var page struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Results) == 0 {
		t.Fatal("device not found")
	}
	log.OK("found device in NetBox")
	return page.Results[0]
}
