package execx

import (
	"context"
	"testing"
)

func TestFakeRunnerSequenceAndPrefix(t *testing.T) {
	f := (&FakeRunner{FailUnmatchedCalls: true}).
		On("vzdump", Response{ExitCode: 1}, Response{ExitCode: 0}).
		On("borg prune", Response{Stdout: "pruned"})
	ctx := context.Background()

	r1, _ := f.Run(ctx, Cmd{Name: "vzdump", Args: []string{"101"}})
	r2, _ := f.Run(ctx, Cmd{Name: "vzdump", Args: []string{"101"}})
	r3, _ := f.Run(ctx, Cmd{Name: "vzdump", Args: []string{"101"}})
	if r1.ExitCode != 1 || r2.ExitCode != 0 || r3.ExitCode != 0 {
		t.Fatalf("sequence wrong: %d %d %d", r1.ExitCode, r2.ExitCode, r3.ExitCode)
	}
	r4, err := f.Run(ctx, Cmd{Name: "borg", Args: []string{"prune", "--glob-archives", "vm-1-*"}, Env: []string{"BORG_PASSPHRASE=p"}})
	if err != nil || string(r4.Stdout) != "pruned" {
		t.Fatalf("prune rule not matched: %v %q", err, r4.Stdout)
	}
	if _, err := f.Run(ctx, Cmd{Name: "rclone", Args: []string{"cleanup"}}); err == nil {
		t.Fatal("strict runner accepted unexpected command")
	}
	calls := f.Calls()
	if len(calls) != 5 {
		t.Fatalf("expected 5 calls, got %d", len(calls))
	}
	if v, ok := calls[3].EnvValue("BORG_PASSPHRASE"); !ok || v != "p" {
		t.Fatalf("env not recorded: %v", calls[3].Env)
	}
}

func TestMatchPrefixWholeWords(t *testing.T) {
	if matchPrefix("vm-10 x", "vm-1") {
		t.Fatal("vm-1 must not match vm-10")
	}
	if !matchPrefix("qm list --full", "qm list") || !matchPrefix("qm list", "qm list") {
		t.Fatal("expected whole-word prefix match")
	}
}
