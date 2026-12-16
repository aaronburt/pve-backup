package execx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	TrustedSearchPath       = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	DefaultTerminationGrace = 60 * time.Second
	DefaultCaptureLimit     = 1 << 20
	ExitCodeUnknown         = -1
)

var DefaultInheritedEnvKeys = []string{"HOME", "LANG", "LC_ALL", "LC_CTYPE", "TZ", "USER", "LOGNAME"}

var (
	ErrCancelled      = errors.New("command cancelled")
	ErrNotFound       = errors.New("executable not found in trusted search path")
	ErrRelativeLookup = errors.New("executable paths and search path entries must be absolute")
)

type Cmd struct {
	Name   string
	Args   []string
	Env    []string
	Dir    string
	Stdout io.Writer
	Stderr io.Writer
}

func (c Cmd) String() string {
	return strings.TrimSpace(c.Name + " " + strings.Join(c.Args, " "))
}

type Result struct {
	Stdout          []byte
	Stderr          []byte
	OutputTruncated bool
	ExitCode        int
	Signaled        bool
}

type Runner interface {
	Run(ctx context.Context, c Cmd) (Result, error)
}

type ExecRunner struct {
	SearchPath       string
	InheritedEnvKeys []string
	TerminationGrace time.Duration
	CaptureLimit     int
}

func (r ExecRunner) searchPath() string {
	if r.SearchPath == "" {
		return TrustedSearchPath
	}
	return r.SearchPath
}

func (r ExecRunner) terminationGrace() time.Duration {
	if r.TerminationGrace <= 0 {
		return DefaultTerminationGrace
	}
	return r.TerminationGrace
}

func (r ExecRunner) captureLimit() int {
	if r.CaptureLimit <= 0 {
		return DefaultCaptureLimit
	}
	return r.CaptureLimit
}

func (r ExecRunner) inheritedEnvKeys() []string {
	if r.InheritedEnvKeys == nil {
		return DefaultInheritedEnvKeys
	}
	return r.InheritedEnvKeys
}

func (r ExecRunner) Run(ctx context.Context, c Cmd) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{ExitCode: ExitCodeUnknown}, fmt.Errorf("%s: %w", c.Name, ErrCancelled)
	}
	path, err := ResolveExecutable(c.Name, r.searchPath())
	if err != nil {
		return Result{ExitCode: ExitCodeUnknown}, err
	}

	cmd := exec.Command(path, c.Args...)
	cmd.Args[0] = c.Name
	cmd.Dir = c.Dir
	cmd.Env = BuildEnv(os.Environ(), r.inheritedEnvKeys(), r.searchPath(), c.Env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdout := NewTailBuffer(r.captureLimit())
	stderr := NewTailBuffer(r.captureLimit())
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if c.Stdout != nil {
		cmd.Stdout = io.MultiWriter(c.Stdout, stdout)
	}
	if c.Stderr != nil {
		cmd.Stderr = io.MultiWriter(c.Stderr, stderr)
	}

	if err := cmd.Start(); err != nil {
		return Result{ExitCode: ExitCodeUnknown}, fmt.Errorf("start %s: %w", c.Name, err)
	}
	processGroup := cmd.Process.Pid

	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()

	var waitErr error
	cancelled := false
	select {
	case waitErr = <-waited:
	case <-ctx.Done():
		cancelled = true
		waitErr = terminateGroup(processGroup, waited, r.terminationGrace())
	}

	res := Result{
		Stdout:          stdout.Bytes(),
		Stderr:          stderr.Bytes(),
		OutputTruncated: stdout.Truncated() || stderr.Truncated(),
	}
	res.ExitCode, res.Signaled = exitStatus(cmd.ProcessState)

	if cancelled {
		return res, fmt.Errorf("%s: %w", c.Name, ErrCancelled)
	}
	var exitErr *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exitErr) {
		return res, fmt.Errorf("wait %s: %w", c.Name, waitErr)
	}
	return res, nil
}

func terminateGroup(processGroup int, waited <-chan error, grace time.Duration) error {
	_ = syscall.Kill(-processGroup, syscall.SIGTERM)
	graceExpired := time.NewTimer(grace)
	defer graceExpired.Stop()
	var waitErr error
	select {
	case waitErr = <-waited:
	case <-graceExpired.C:
		_ = syscall.Kill(-processGroup, syscall.SIGKILL)
		waitErr = <-waited
	}
	_ = syscall.Kill(-processGroup, syscall.SIGKILL)
	return waitErr
}

func exitStatus(ps *os.ProcessState) (code int, signaled bool) {
	if ps == nil {
		return ExitCodeUnknown, false
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return ExitCodeUnknown, true
	}
	return ps.ExitCode(), false
}

func ResolveExecutable(name, searchPath string) (string, error) {
	if strings.Contains(name, "/") {
		if !filepath.IsAbs(name) {
			return "", fmt.Errorf("%s: %w", name, ErrRelativeLookup)
		}
		if isExecutableFile(name) {
			return name, nil
		}
		return "", fmt.Errorf("%s: %w", name, ErrNotFound)
	}
	for _, dir := range filepath.SplitList(searchPath) {
		if !filepath.IsAbs(dir) {
			return "", fmt.Errorf("%q: %w", dir, ErrRelativeLookup)
		}
		candidate := filepath.Join(dir, name)
		if isExecutableFile(candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s: %w", name, ErrNotFound)
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

func BuildEnv(parent, inheritedKeys []string, searchPath string, explicit []string) []string {
	allowed := map[string]bool{}
	for _, k := range inheritedKeys {
		allowed[k] = true
	}
	overridden := map[string]bool{"PATH": true}
	for _, kv := range explicit {
		overridden[envKey(kv)] = true
	}
	env := []string{"PATH=" + searchPath}
	for _, kv := range parent {
		k := envKey(kv)
		if allowed[k] && !overridden[k] {
			env = append(env, kv)
		}
	}
	return append(env, explicit...)
}

func envKey(kv string) string {
	k, _, _ := strings.Cut(kv, "=")
	return k
}
