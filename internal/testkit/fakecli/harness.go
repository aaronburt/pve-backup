package fakecli

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aaronburt/pve-backup/internal/execx"
)

var DefaultTools = []string{
	"qm", "pct", "vzdump", "borg", "rclone", "lvs", "mountpoint",
	"timedatectl", "ionice", "pveversion", "lsblk", "dpkg", "pgrep",
}

var (
	buildOnce sync.Once
	builtPath string
	buildErr  error
)

func Binary(t testing.TB) string {
	t.Helper()
	buildOnce.Do(func() { builtPath, buildErr = buildFakeBinary() })
	if buildErr != nil {
		t.Fatalf("building fakecli: %v", buildErr)
	}
	return builtPath
}

func buildFakeBinary() (string, error) {
	dir, err := os.MkdirTemp("", "fakecli-build-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "fakecli")
	_, thisFile, _, _ := runtime.Caller(0)
	build := exec.Command("go", "build", "-o", path, ".")
	build.Dir = filepath.Join(filepath.Dir(thisFile), "cmd", "fakecli")
	if out, err := build.CombinedOutput(); err != nil {
		return "", &buildError{cause: err, output: string(out)}
	}
	return path, nil
}

type buildError struct {
	cause  error
	output string
}

func (e *buildError) Error() string { return e.cause.Error() + ": " + e.output }

type Host struct {
	t            testing.TB
	BinDir       string
	LogPath      string
	scenario     Scenario
	scenarioPath string
}

func NewHost(t testing.TB, tools ...string) *Host {
	t.Helper()
	if len(tools) == 0 {
		tools = DefaultTools
	}
	fake := Binary(t)
	dir := t.TempDir()
	h := &Host{
		t:            t,
		BinDir:       filepath.Join(dir, "bin"),
		LogPath:      filepath.Join(dir, "calls.jsonl"),
		scenarioPath: filepath.Join(dir, "scenario.json"),
	}
	if err := os.Mkdir(h.BinDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if err := os.Symlink(fake, filepath.Join(h.BinDir, tool)); err != nil {
			t.Fatal(err)
		}
	}
	h.saveScenario()
	return h
}

func (h *Host) FailUnmatchedCalls() *Host {
	h.scenario.FailUnmatchedCalls = true
	h.saveScenario()
	return h
}

func (h *Host) On(tool, argsPrefix string, responses ...Response) *Host {
	h.scenario.Rules = append(h.scenario.Rules, Rule{Tool: tool, ArgsPrefix: argsPrefix, Responses: responses})
	h.saveScenario()
	return h
}

func (h *Host) saveScenario() {
	raw, err := json.MarshalIndent(h.scenario, "", "  ")
	if err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(h.scenarioPath, raw, 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *Host) HarnessEnv() []string {
	return []string{EnvScenario + "=" + h.scenarioPath, EnvLog + "=" + h.LogPath}
}

func (h *Host) Runner(terminationGrace time.Duration) execx.Runner {
	return hostRunner{
		inner:      execx.ExecRunner{SearchPath: h.BinDir, TerminationGrace: terminationGrace},
		harnessEnv: h.HarnessEnv(),
	}
}

type hostRunner struct {
	inner      execx.ExecRunner
	harnessEnv []string
}

func (r hostRunner) Run(ctx context.Context, c execx.Cmd) (execx.Result, error) {
	c.Env = append(append([]string(nil), c.Env...), r.harnessEnv...)
	return r.inner.Run(ctx, c)
}

func (h *Host) Calls() []Invocation {
	h.t.Helper()
	log, err := os.Open(h.LogPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		h.t.Fatal(err)
	}
	defer log.Close()
	var calls []Invocation
	lines := bufio.NewScanner(log)
	lines.Buffer(make([]byte, 1<<20), 1<<24)
	for lines.Scan() {
		var call Invocation
		if err := json.Unmarshal(lines.Bytes(), &call); err != nil {
			h.t.Fatalf("bad log line %q: %v", lines.Text(), err)
		}
		calls = append(calls, call)
	}
	return calls
}

func (h *Host) CommandLines() []string {
	var lines []string
	for _, call := range h.Calls() {
		lines = append(lines, strings.TrimSpace(call.Tool+" "+strings.Join(call.Args, " ")))
	}
	return lines
}
