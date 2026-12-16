package execx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRunCapturesOutputAndExitCode(t *testing.T) {
	res, err := ExecRunner{}.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "echo out; echo err >&2; exit 3"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.ExitCode != 3 || strings.TrimSpace(string(res.Stdout)) != "out" || strings.TrimSpace(string(res.Stderr)) != "err" {
		t.Fatalf("bad result: %+v", res)
	}
}

func TestRunMissingBinary(t *testing.T) {
	_, err := ExecRunner{}.Run(context.Background(), Cmd{Name: "definitely-not-a-real-binary-xyz"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestOnlyAllowlistedEnvIsInherited(t *testing.T) {
	t.Setenv("BORG_PASSPHRASE", "leaked")
	t.Setenv("SOME_RANDOM_TOKEN", "leaked")
	t.Setenv("LANG", "C.UTF-8")
	res, err := ExecRunner{}.Run(context.Background(), Cmd{Name: "env"})
	if err != nil {
		t.Fatal(err)
	}
	env := string(res.Stdout)
	if strings.Contains(env, "leaked") {
		t.Fatalf("non-allowlisted variable inherited:\n%s", env)
	}
	if !strings.Contains(env, "LANG=C.UTF-8") {
		t.Fatalf("allowlisted LANG missing:\n%s", env)
	}
}

func TestExplicitEnvReachesChild(t *testing.T) {
	res, err := ExecRunner{}.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", `printf %s "$BORG_PASSPHRASE"`}, Env: []string{"BORG_PASSPHRASE=given"}})
	if err != nil || string(res.Stdout) != "given" {
		t.Fatalf("explicit env not passed: %q err=%v", res.Stdout, err)
	}
}

func TestChildPathIsTheTrustedSearchPath(t *testing.T) {
	t.Setenv("PATH", "/tmp/evil:"+os.Getenv("PATH"))
	res, err := ExecRunner{}.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", `printf %s "$PATH"`}})
	if err != nil || string(res.Stdout) != TrustedSearchPath {
		t.Fatalf("child PATH = %q, want %q (err=%v)", res.Stdout, TrustedSearchPath, err)
	}
}

func TestInheritedPathCannotHijackTools(t *testing.T) {
	evilDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(evilDir, "pve-backup-test-tool"), []byte("#!/bin/sh\necho hijacked\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", evilDir+":"+os.Getenv("PATH"))
	_, err := ExecRunner{}.Run(context.Background(), Cmd{Name: "pve-backup-test-tool"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("tool resolved through inherited PATH: %v", err)
	}
}

func TestRelativePathsAreRejected(t *testing.T) {
	if _, err := ResolveExecutable("./borg", TrustedSearchPath); !errors.Is(err, ErrRelativeLookup) {
		t.Fatalf("relative executable accepted: %v", err)
	}
	if _, err := ResolveExecutable("borg", "relative/bin"); !errors.Is(err, ErrRelativeLookup) {
		t.Fatalf("relative search dir accepted: %v", err)
	}
}

func TestNonExecutableFilesAreSkipped(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "borg"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveExecutable("borg", dir); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-executable file resolved: %v", err)
	}
}

func TestBuildEnvExplicitOverridesInherited(t *testing.T) {
	got := BuildEnv([]string{"HOME=/root", "LANG=C", "BORG_PASSPHRASE=x", "PATH=/evil"}, []string{"HOME", "LANG"}, "/usr/bin", []string{"LANG=C.UTF-8"})
	want := "PATH=/usr/bin,HOME=/root,LANG=C.UTF-8"
	if strings.Join(got, ",") != want {
		t.Fatalf("got %v want %s", got, want)
	}
}

func TestCapturedOutputIsBounded(t *testing.T) {
	res, err := ExecRunner{CaptureLimit: 64}.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "i=0; while [ $i -lt 100 ]; do echo line$i; i=$((i+1)); done"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Stdout) != 64 || !res.OutputTruncated || !strings.HasSuffix(string(res.Stdout), "line99\n") {
		t.Fatalf("expected last 64 bytes and truncation flag, got %d bytes %q truncated=%v", len(res.Stdout), res.Stdout, res.OutputTruncated)
	}
}

func TestCancelSendsTermToGroup(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "cleaned")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	started := time.Now()
	script := `trap 'touch "` + marker + `"; exit 0' TERM; sleep 30 & wait`
	_, err := ExecRunner{TerminationGrace: 5 * time.Second}.Run(ctx, Cmd{Name: "sh", Args: []string{"-c", script}})
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled, got %v", err)
	}
	if time.Since(started) > 4*time.Second {
		t.Fatalf("graceful child took too long: %v", time.Since(started))
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("child did not run its TERM handler: %v", err)
	}
}

func TestCancelKillsGroupAfterGrace(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	started := time.Now()
	script := `trap '' TERM; sh -c 'trap "" TERM; echo $$ > "` + pidFile + `"; while :; do sleep 1; done' & wait`
	res, err := ExecRunner{TerminationGrace: 500 * time.Millisecond}.Run(ctx, Cmd{Name: "sh", Args: []string{"-c", script}})
	if !errors.Is(err, ErrCancelled) || !res.Signaled {
		t.Fatalf("expected cancelled and signaled, got %+v %v", res, err)
	}
	if elapsed := time.Since(started); elapsed < 600*time.Millisecond || elapsed > 5*time.Second {
		t.Fatalf("unexpected elapsed time %v", elapsed)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("grandchild never started: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("grandchild %d survived group kill", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAlreadyCancelledDoesNotStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (ExecRunner{}).Run(ctx, Cmd{Name: "true"}); !errors.Is(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled, got %v", err)
	}
}

func TestCmdStringOmitsEnv(t *testing.T) {
	c := Cmd{Name: "borg", Args: []string{"info", "/repo"}, Env: []string{"BORG_PASSPHRASE=secret"}}
	if strings.Contains(c.String(), "secret") {
		t.Fatalf("Cmd.String leaked env: %s", c.String())
	}
}
