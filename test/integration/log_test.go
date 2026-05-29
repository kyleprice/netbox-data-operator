//go:build integration

package integration_test

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// stepLogger prints integration progress to the test log and stderr so CI/local runs
// show container bootstrap status without requiring extra flags.
type stepLogger struct {
	t      *testing.T
	prefix string
}

func newStepLogger(t *testing.T, prefix string) *stepLogger {
	if t == nil {
		t = &testing.T{}
	}
	return &stepLogger{t: t, prefix: prefix}
}

func (l *stepLogger) Step(format string, args ...any) {
	l.log("→", format, args...)
}

func (l *stepLogger) OK(format string, args ...any) {
	l.log("✓", format, args...)
}

func (l *stepLogger) Warn(format string, args ...any) {
	l.log("!", format, args...)
}

func (l *stepLogger) Detail(msg string) {
	for _, line := range strings.Split(strings.TrimSpace(msg), "\n") {
		if line == "" {
			continue
		}
		l.log(" ", "%s", line)
	}
}

func (l *stepLogger) log(symbol, format string, args ...any) {
	msg := fmt.Sprintf("[%s] %s %s", l.prefix, symbol, fmt.Sprintf(format, args...))
	if l.t != nil {
		l.t.Log(msg)
	}
	// Always mirror to stderr so progress is visible without -v.
	_, _ = fmt.Fprintln(os.Stderr, msg)
}

func (l *stepLogger) RunCommand(step string, cmd *exec.Cmd) ([]byte, error) {
	l.Step("%s: %s", step, strings.Join(cmd.Args, " "))
	out, err := cmd.CombinedOutput()
	if err != nil {
		l.Warn("%s failed: %v", step, err)
		if len(out) > 0 {
			l.Detail(string(out))
		}
		return out, err
	}
	if verboseIntegration() && len(out) > 0 {
		l.Detail(string(out))
	}
	return out, nil
}

func verboseIntegration() bool {
	return os.Getenv("INTEGRATION_VERBOSE") == "1" || os.Getenv("CI") == "true"
}

// waitUntil polls until readyFn returns true, logging status each interval.
func (l *stepLogger) waitUntil(description string, timeout time.Duration, interval time.Duration, readyFn func() (ready bool, status string, err error)) error {
	l.Step("waiting for %s (timeout %s)", description, timeout)
	deadline := time.Now().Add(timeout)
	attempt := 0
	for time.Now().Before(deadline) {
		attempt++
		ready, status, err := readyFn()
		if err != nil {
			l.Warn("attempt %d: %v (%s)", attempt, err, status)
		} else if status != "" {
			l.log("…", "attempt %d: %s", attempt, status)
		}
		if ready {
			l.OK("%s ready after %d attempt(s)", description, attempt)
			return nil
		}
		time.Sleep(interval)
	}
	return fmt.Errorf("timeout waiting for %s after %s", description, timeout)
}

func logDockerOverview(l *stepLogger, label string) {
	l.Step("docker status: %s", label)
	ps := exec.Command("docker", "ps", "-a",
		"--filter", "name=netbox-sync",
		"--format", "table {{.Names}}\t{{.Status}}\t{{.Ports}}")
	out, _ := ps.CombinedOutput()
	if len(out) == 0 {
		ps = exec.Command("docker", "ps", "-a", "--format", "table {{.Names}}\t{{.Status}}\t{{.Ports}}")
		out, _ = ps.CombinedOutput()
	}
	l.Detail(string(out))
}

func logContainerLogs(l *stepLogger, names ...string) {
	for _, name := range names {
		l.Step("logs for container %s (last 80 lines)", name)
		cmd := exec.Command("docker", "logs", "--tail", "80", name)
		out, err := cmd.CombinedOutput()
		if err != nil {
			l.Warn("could not fetch logs for %s: %v", name, err)
		}
		l.Detail(string(out))
	}
}

func logComposeLogs(l *stepLogger, composeFile, project string) {
	l.Step("compose logs for project %s", project)
	cmd := exec.Command("docker", "compose", "-f", composeFile, "-p", project, "logs", "--tail", "40")
	out, _ := cmd.CombinedOutput()
	l.Detail(string(out))
}

func containerRunning(name string) (bool, string) {
	cmd := exec.Command("docker", "inspect", "-f", "{{.State.Status}} (health: {{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}})", name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, strings.TrimSpace(string(out))
	}
	status := strings.TrimSpace(string(out))
	return strings.HasPrefix(status, "running"), status
}
