package fakecli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aaronburt/pve-backup/internal/execx"
)

func TestScriptedOutputsAndRetrySequence(t *testing.T) {
	host := NewHost(t).
		On("qm", "list", Response{Stdout: "VMID NAME STATUS\n101 web running\n"}).
		On("vzdump", "", Response{Exit: 2, Stderr: "boom"}, Response{Exit: 0})
	runner, ctx := host.Runner(time.Second), context.Background()

	listed, err := runner.Run(ctx, execx.Cmd{Name: "qm", Args: []string{"list"}})
	if err != nil || !strings.Contains(string(listed.Stdout), "101 web running") {
		t.Fatalf("qm list: %v %q", err, listed.Stdout)
	}
	first, _ := runner.Run(ctx, execx.Cmd{Name: "vzdump", Args: []string{"101"}})
	second, _ := runner.Run(ctx, execx.Cmd{Name: "vzdump", Args: []string{"101"}})
	if first.ExitCode != 2 || string(first.Stderr) != "boom" || second.ExitCode != 0 {
		t.Fatalf("retry sequence wrong: %+v %+v", first, second)
	}
	want := "qm list|vzdump 101|vzdump 101"
	if got := strings.Join(host.CommandLines(), "|"); got != want {
		t.Fatalf("command lines = %s, want %s", got, want)
	}
}

func TestUnmatchedCallsFailWhenRequested(t *testing.T) {
	host := NewHost(t).FailUnmatchedCalls()
	res, err := host.Runner(time.Second).Run(context.Background(), execx.Cmd{Name: "rclone", Args: []string{"cleanup", "x:"}})
	if err != nil || res.ExitCode != ExitUnmatched {
		t.Fatalf("expected exit %d, got %+v %v", ExitUnmatched, res, err)
	}
}

func TestOnlyExplicitlyPassedSecretsReachTools(t *testing.T) {
	host := NewHost(t)
	t.Setenv("BORG_PASSPHRASE", "should-not-leak")
	runner, ctx := host.Runner(time.Second), context.Background()
	_, _ = runner.Run(ctx, execx.Cmd{Name: "rclone", Args: []string{"sync"}})
	_, _ = runner.Run(ctx, execx.Cmd{Name: "borg", Args: []string{"info"}, Env: []string{"BORG_PASSPHRASE=pw"}})
	calls := host.Calls()
	if _, leaked := calls[0].RecordedEnv["BORG_PASSPHRASE"]; leaked {
		t.Fatalf("rclone saw BORG_PASSPHRASE: %v", calls[0].RecordedEnv)
	}
	if calls[1].RecordedEnv["BORG_PASSPHRASE"] != "pw" {
		t.Fatalf("borg did not get passphrase: %v", calls[1].RecordedEnv)
	}
}

func TestWriteFilesExpandsArgPlaceholders(t *testing.T) {
	dumpDir := t.TempDir()
	host := NewHost(t).On("vzdump", "", Response{WriteFiles: map[string]string{
		"{flag:--dumpdir}/vzdump-qemu-{arg:0}-test.vma": "data",
		"{flag:--dumpdir}/vzdump-qemu-{arg:0}-test.log": "log",
	}})
	if _, err := host.Runner(time.Second).Run(context.Background(), execx.Cmd{Name: "vzdump", Args: []string{"101", "--dumpdir", dumpDir}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vzdump-qemu-101-test.vma", "vzdump-qemu-101-test.log"} {
		if _, err := os.Stat(filepath.Join(dumpDir, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
}

func TestCancelledToolHandlesTermGracefully(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "term")
	host := NewHost(t).On("vzdump", "", Response{RunForMS: 30000, TermMarkerFile: marker})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	res, err := host.Runner(5*time.Second).Run(ctx, execx.Cmd{Name: "vzdump", Args: []string{"101"}})
	if !errors.Is(err, execx.ErrCancelled) || res.ExitCode != ExitOnSIGTERM {
		t.Fatalf("expected graceful exit %d, got %+v %v", ExitOnSIGTERM, res, err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("TERM marker missing: %v", err)
	}
}

func TestCancelledToolIgnoringTermIsKilled(t *testing.T) {
	host := NewHost(t).On("vzdump", "", Response{RunForMS: 30000, OnTerm: IgnoreTerm})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	started := time.Now()
	res, err := host.Runner(400*time.Millisecond).Run(ctx, execx.Cmd{Name: "vzdump", Args: []string{"101"}})
	if !errors.Is(err, execx.ErrCancelled) || !res.Signaled {
		t.Fatalf("expected kill, got %+v %v", res, err)
	}
	if time.Since(started) > 5*time.Second {
		t.Fatal("kill took too long")
	}
}

func TestToolsOutsideFakeBinAreNotFound(t *testing.T) {
	host := NewHost(t, "qm")
	_, err := host.Runner(time.Second).Run(context.Background(), execx.Cmd{Name: "sh", Args: []string{"-c", "true"}})
	if !errors.Is(err, execx.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for tool outside search path, got %v", err)
	}
}
