//go:build integration

package integration_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	k8sComposeProject = "netbox-sync-k8s"
	k8sControllerName = "netbox-sync-k8s-controller"
	k8sWorkerName     = "netbox-sync-k8s-worker"
	k8sWorkerHostname = "k8s-worker"
	k8sNetworkName    = "netbox-sync-k8s"
)

var (
	k8sClusterOnce sync.Once
	k8sKubeconfig  string
	k8sClusterErr  error
)

func integrationDir() string {
	_, file, _, ok := runtime.Caller(0)
	if ok {
		return filepath.Dir(file)
	}
	wd, _ := os.Getwd()
	if filepath.Base(wd) == "integration" {
		return wd
	}
	return filepath.Join(wd, "test", "integration")
}

func ensureK8sCluster(t *testing.T) string {
	t.Helper()
	k8sClusterOnce.Do(func() {
		log := newStepLogger(t, "k8s")
		k8sKubeconfig, k8sClusterErr = bootstrapK8sCluster(log)
		if k8sClusterErr != nil {
			log.Warn("k8s cluster bootstrap failed: %v", k8sClusterErr)
			logDockerOverview(log, "after failure")
			logContainerLogs(log, k8sControllerName, k8sWorkerName)
			dir := integrationDir()
			logComposeLogs(log, filepath.Join(dir, "docker-compose.k8s.yml"), k8sComposeProject)
		}
	})
	if k8sClusterErr != nil {
		t.Fatal(k8sClusterErr)
	}
	return k8sKubeconfig
}

func TestMain(m *testing.M) {
	fmt.Fprintln(os.Stderr, "[integration] starting test suite (set INTEGRATION_VERBOSE=1 for command output)")
	code := m.Run()
	teardownK8sCluster(newStepLogger(nil, "k8s-teardown"))
	os.Exit(code)
}

func bootstrapK8sCluster(log *stepLogger) (string, error) {
	if err := exec.Command("docker", "info").Run(); err != nil {
		if os.Getenv("CI") == "true" {
			return "", fmt.Errorf("docker required in CI: %w", err)
		}
		return "", fmt.Errorf("docker not available: %w", err)
	}

	dir := integrationDir()
	composeFile := filepath.Join(dir, "docker-compose.k8s.yml")
	image := k0sImage()

	log.Step("using k0s image %s", image)
	logDockerOverview(log, "before k8s bootstrap")

	log.Step("removing previous k8s test containers")
	_, _ = log.RunCommand("rm worker", exec.Command("docker", "rm", "-f", k8sWorkerName))
	_, _ = log.RunCommand("rm worker volume", exec.Command("docker", "volume", "rm", "-f", k8sWorkerName+"-data"))
	_, _ = log.RunCommand("compose down", exec.Command("docker", "compose", "-f", composeFile, "-p", k8sComposeProject, "down", "-v"))

	log.Step("starting k8s controller container (compose)")
	up := exec.Command("docker", "compose", "-f", composeFile, "-p", k8sComposeProject, "up", "-d")
	up.Dir = dir
	up.Env = append(os.Environ(), "K0S_IMAGE="+image)
	if _, err := log.RunCommand("compose up controller", up); err != nil {
		return "", fmt.Errorf("start k8s controller: %w", err)
	}

	running, status := containerRunning(k8sControllerName)
	if !running {
		return "", fmt.Errorf("controller container not running after compose up: %s", status)
	}
	log.OK("controller container running: %s", status)

	if err := waitControllerAPI(log, 10*time.Minute); err != nil {
		return "", err
	}

	if err := startK8sWorker(log); err != nil {
		return "", err
	}

	running, status = containerRunning(k8sWorkerName)
	if !running {
		logContainerLogs(log, k8sWorkerName)
		return "", fmt.Errorf("worker container not running: %s", status)
	}
	log.OK("worker container running: %s", status)

	if err := waitK8sNodesReady(log, 10*time.Minute, 1); err != nil {
		return "", err
	}

	kubeconfigPath := filepath.Join(os.TempDir(), "netbox-sync-kubeconfig")
	if err := writeKubeconfigForHost(kubeconfigPath); err != nil {
		return "", err
	}
	log.OK("wrote kubeconfig for host: %s", kubeconfigPath)

	nodes, _ := exec.Command("docker", "exec", k8sControllerName, "k0s", "kubectl", "get", "nodes", "-o", "wide").CombinedOutput()
	log.Detail("nodes:\n" + string(nodes))
	logDockerOverview(log, "k8s cluster ready")

	return kubeconfigPath, nil
}

func teardownK8sCluster(log *stepLogger) {
	if log == nil {
		log = newStepLogger(nil, "k8s-teardown")
	}
	dir := integrationDir()
	composeFile := filepath.Join(dir, "docker-compose.k8s.yml")
	log.Step("tearing down k8s test cluster")
	_, _ = log.RunCommand("rm worker", exec.Command("docker", "rm", "-f", k8sWorkerName))
	_, _ = log.RunCommand("rm worker volume", exec.Command("docker", "volume", "rm", "-f", k8sWorkerName+"-data"))
	_, _ = log.RunCommand("compose down", exec.Command("docker", "compose", "-f", composeFile, "-p", k8sComposeProject, "down", "-v"))
}

func k0sImage() string {
	if img := os.Getenv("K0S_IMAGE"); img != "" {
		return img
	}
	return defaultK0sImage
}

func waitControllerAPI(log *stepLogger, timeout time.Duration) error {
	return log.waitUntil("kubernetes API on controller", timeout, 5*time.Second, func() (bool, string, error) {
		if running, status := containerRunning(k8sControllerName); !running {
			return false, "controller: " + status, nil
		}
		ver := exec.Command("docker", "exec", k8sControllerName, "k0s", "kubectl", "version", "--request-timeout=5s")
		out, err := ver.CombinedOutput()
		if err != nil {
			return false, "kubectl version not ready", err
		}
		return true, strings.TrimSpace(string(out)), nil
	})
}

func startK8sWorker(log *stepLogger) error {
	log.Step("creating worker join token on controller")
	tokenCmd := exec.Command("docker", "exec", k8sControllerName, "k0s", "token", "create", "--role=worker")
	tokenOut, err := tokenCmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("create worker token: %w\n%s", err, tokenOut)
	}
	token := strings.TrimSpace(string(tokenOut))
	if token == "" {
		return fmt.Errorf("empty worker token")
	}
	log.OK("worker join token created (%d bytes)", len(token))

	log.Step("starting worker container %q on network %q", k8sWorkerName, k8sNetworkName)
	run := exec.Command(
		"docker", "run", "-d",
		"--name", k8sWorkerName,
		"--hostname", k8sWorkerHostname,
		"--network", k8sNetworkName,
		"--privileged",
		"--tmpfs", "/run",
		"-v", "/var/lib/k0s",
		"-v", "/var/log/pods",
		k0sImage(),
		"k0s", "worker", token,
	)
	if out, err := run.CombinedOutput(); err != nil {
		log.Warn("docker run worker failed: %v", err)
		if len(out) > 0 {
			log.Detail(string(out))
		}
		return err
	}
	log.OK("worker container started")
	return nil
}

func waitK8sNodesReady(log *stepLogger, timeout time.Duration, minReady int) error {
	attempt := 0
	return log.waitUntil(fmt.Sprintf("%d Ready worker node(s)", minReady), timeout, 5*time.Second, func() (bool, string, error) {
		attempt++
		if running, status := containerRunning(k8sWorkerName); !running {
			if attempt%6 == 0 {
				logContainerLogs(log, k8sWorkerName)
			}
			return false, "worker: " + status, nil
		}
		cmd := exec.Command("docker", "exec", k8sControllerName, "k0s", "kubectl", "get", "nodes",
			"-o", "jsonpath={range .items[*]}{.metadata.name}{\" \"}{.status.conditions[?(@.type=='Ready')].status}{\"\\n\"}{end}")
		out, err := cmd.CombinedOutput()
		if err != nil {
			return false, "kubectl get nodes failed", err
		}
		ready := 0
		var lines []string
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			lines = append(lines, line)
			parts := strings.Fields(line)
			if len(parts) >= 2 && parts[len(parts)-1] == "True" {
				ready++
			}
		}
		status := fmt.Sprintf("nodes: %s; ready=%d want>=%d", strings.Join(lines, ", "), ready, minReady)
		return ready >= minReady, status, nil
	})
}

func writeKubeconfigForHost(path string) error {
	cmd := exec.Command("docker", "exec", k8sControllerName, "k0s", "kubeconfig", "admin")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("kubeconfig: %w\n%s", err, out)
	}
	cfg := string(out)
	// Host must reach the API via the published port, not the container network IP.
	serverRE := regexp.MustCompile(`(?m)^(\s+server:\s+)https?://[^\s]+`)
	cfg = serverRE.ReplaceAllString(cfg, `${1}https://127.0.0.1:6443`)
	// client-go rejects insecure-skip-tls-verify together with certificate-authority-data.
	cfg = regexp.MustCompile(`(?m)^\s+certificate-authority-data:.*\n`).ReplaceAllString(cfg, "")
	if !strings.Contains(cfg, "insecure-skip-tls-verify") {
		cfg = strings.Replace(cfg, "    server:", "    insecure-skip-tls-verify: true\n    server:", 1)
	}
	return os.WriteFile(path, []byte(cfg), 0o600)
}

func kubectl(t *testing.T, args ...string) {
	t.Helper()
	log := newStepLogger(t, "kubectl")
	full := append([]string{"exec", k8sControllerName, "k0s", "kubectl"}, args...)
	cmd := exec.Command("docker", full...)
	out, err := log.RunCommand(strings.Join(args, " "), cmd)
	if err != nil {
		t.Fatalf("kubectl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func labelK8sWorkerNode(t *testing.T) {
	t.Helper()
	newStepLogger(t, "k8s").Step("labeling worker node %q", k8sWorkerHostname)
	kubectl(t, "label", "node", k8sWorkerHostname,
		testNodeLabelRole+"=physical",
		testNodeLabelSerial+"="+testDeviceSerial,
		"--overwrite")
	newStepLogger(t, "k8s").OK("node labels applied")
}

func TestKubernetesClusterMultiContainer(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	requireDocker(t)

	ensureK8sCluster(t)

	log := newStepLogger(t, "k8s-test")
	logDockerOverview(log, "test assertions")

	for _, name := range []string{k8sControllerName, k8sWorkerName} {
		running, status := containerRunning(name)
		if !running {
			logContainerLogs(log, name)
			t.Fatalf("container %q not running: %s", name, status)
		}
		log.OK("container %s: %s", name, status)
	}

	out, err := exec.Command("docker", "exec", k8sControllerName, "k0s", "kubectl", "get", "nodes", "-o", "wide").CombinedOutput()
	if err != nil {
		t.Fatalf("kubectl get nodes: %v\n%s", err, out)
	}
	log.Detail(string(out))
	if !strings.Contains(string(out), "Ready") {
		t.Fatalf("expected Ready nodes:\n%s", out)
	}
	if !strings.Contains(string(out), k8sWorkerHostname) {
		t.Fatalf("expected worker node %q:\n%s", k8sWorkerHostname, out)
	}
}
