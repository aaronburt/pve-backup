package execx

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

type Call struct {
	Name string
	Args []string
	Env  []string
}

func (c Call) Line() string { return strings.TrimSpace(c.Name + " " + strings.Join(c.Args, " ")) }

func (c Call) EnvValue(key string) (string, bool) {
	for _, kv := range c.Env {
		if envKey(kv) == key {
			return kv[len(key)+1:], true
		}
	}
	return "", false
}

type Response struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Err      error
}

type fakeRule struct {
	prefix    string
	responses []Response
	used      int
}

type FakeRunner struct {
	mu    sync.Mutex
	rules []*fakeRule
	calls []Call

	FailUnmatchedCalls bool
}

func (f *FakeRunner) On(prefix string, responses ...Response) *FakeRunner {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(responses) == 0 {
		responses = []Response{{}}
	}
	f.rules = append(f.rules, &fakeRule{prefix: prefix, responses: responses})
	return f
}

func (f *FakeRunner) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Call(nil), f.calls...)
}

func (f *FakeRunner) Lines() []string {
	var out []string
	for _, c := range f.Calls() {
		out = append(out, c.Line())
	}
	return out
}

func (f *FakeRunner) Run(ctx context.Context, c Cmd) (Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	call := Call{Name: c.Name, Args: append([]string(nil), c.Args...), Env: append([]string(nil), c.Env...)}
	f.calls = append(f.calls, call)
	if err := ctx.Err(); err != nil {
		return Result{ExitCode: ExitCodeUnknown}, fmt.Errorf("%s: %w", c.Name, ErrCancelled)
	}

	line := call.Line()
	var best *fakeRule
	for _, r := range f.rules {
		if matchPrefix(line, r.prefix) && (best == nil || len(r.prefix) > len(best.prefix)) {
			best = r
		}
	}
	if best == nil {
		if f.FailUnmatchedCalls {
			return Result{ExitCode: ExitCodeUnknown}, fmt.Errorf("fake runner: unexpected command %q", line)
		}
		return Result{}, nil
	}
	i := best.used
	if i >= len(best.responses) {
		i = len(best.responses) - 1
	}
	best.used++
	resp := best.responses[i]
	if c.Stdout != nil {
		_, _ = c.Stdout.Write([]byte(resp.Stdout))
	}
	if c.Stderr != nil {
		_, _ = c.Stderr.Write([]byte(resp.Stderr))
	}
	return Result{Stdout: []byte(resp.Stdout), Stderr: []byte(resp.Stderr), ExitCode: resp.ExitCode}, resp.Err
}

func matchPrefix(line, prefix string) bool {
	if !strings.HasPrefix(line, prefix) {
		return false
	}
	return len(line) == len(prefix) || line[len(prefix)] == ' '
}
