package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/aaronburt/pve-backup/internal/config"
	"github.com/aaronburt/pve-backup/internal/exitcode"
)

type captured struct {
	code   exitcode.Code
	stdout string
	stderr string
}

func runCaptured(args ...string) captured {
	var stdout, stderr bytes.Buffer
	env := environment{
		configOwner: config.Owner{UID: os.Getuid(), GID: os.Getgid()},
		stdout:      &stdout,
		stderr:      &stderr,
	}
	code := run(args, env)
	return captured{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func exampleConfigCopy(t *testing.T, extra string) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile), "..", "..", "examples", "pve-backup.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "pve-backup.yaml")
	if err := os.WriteFile(path, append(raw, extra...), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestVersionAndHelp(t *testing.T) {
	if got := runCaptured("--version"); got.code != exitcode.OK || !strings.HasPrefix(got.stdout, "pve-backup ") {
		t.Fatalf("--version: %+v", got)
	}
	if got := runCaptured("--help"); got.code != exitcode.OK || !strings.Contains(got.stderr, "-validate-config") {
		t.Fatalf("--help: %+v", got)
	}
}

func TestValidateConfigAcceptsExample(t *testing.T) {
	path := exampleConfigCopy(t, "")
	got := runCaptured("--config", path, "--validate-config")
	if got.code != exitcode.OK || got.stdout != "config OK: "+path+"\n" {
		t.Fatalf("got %+v", got)
	}
}

func TestValidateConfigReportsProblemsWithPreflightExit(t *testing.T) {
	path := exampleConfigCopy(t, "retentoin: {}\n")
	got := runCaptured("--config", path, "--validate-config")
	if got.code != exitcode.Preflight || !strings.Contains(got.stderr, "retentoin: unknown key") {
		t.Fatalf("got %+v", got)
	}
}

func TestMissingConfigIsPreflightFailure(t *testing.T) {
	got := runCaptured("--config", filepath.Join(t.TempDir(), "absent.yaml"), "--validate-config")
	if got.code != exitcode.Preflight {
		t.Fatalf("got %+v", got)
	}
}

func TestBadArgumentsArePreflightFailures(t *testing.T) {
	for _, args := range [][]string{{"--bogus"}, {"extra-positional"}} {
		if got := runCaptured(args...); got.code != exitcode.Preflight {
			t.Errorf("%v: got %+v", args, got)
		}
	}
}

func TestInvalidConfigStopsBeforeAnyWork(t *testing.T) {
	path := exampleConfigCopy(t, "extra: 1\n")
	got := runCaptured("--config", path)
	if got.code != exitcode.Preflight || strings.Contains(got.stderr, "not implemented") {
		t.Fatalf("got %+v", got)
	}
}

func TestStaticBinaryBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	bin := filepath.Join(t.TempDir(), "pve-backup")
	build := exec.Command("go", "build", "-ldflags", "-X main.version=test", "-o", bin, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "--version").Output()
	if err != nil || strings.TrimSpace(string(out)) != "pve-backup test" {
		t.Fatalf("binary --version: %q %v", out, err)
	}
}
