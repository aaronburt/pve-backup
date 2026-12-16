package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func currentOwner() Owner { return Owner{UID: os.Getuid(), GID: os.Getgid()} }

func writeConfig(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "pve-backup.yaml")
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadAcceptsOwnerOnlyModes(t *testing.T) {
	for _, mode := range []os.FileMode{0o600, 0o400} {
		path := writeConfig(t, exampleConfig(t), mode)
		if _, err := Load(path, currentOwner()); err != nil {
			t.Errorf("mode %04o rejected: %v", mode, err)
		}
	}
}

func TestLoadRejectsInsecureFiles(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T) string
		owner Owner
		want  string
	}{
		{"group readable", func(t *testing.T) string { return writeConfig(t, exampleConfig(t), 0o640) }, currentOwner(), "must be 0600 or 0400"},
		{"world readable", func(t *testing.T) string { return writeConfig(t, exampleConfig(t), 0o644) }, currentOwner(), "must be 0600 or 0400"},
		{"wrong owner", func(t *testing.T) string { return writeConfig(t, exampleConfig(t), 0o600) }, Owner{UID: os.Getuid() + 1, GID: os.Getgid()}, "owner"},
		{"wrong group", func(t *testing.T) string { return writeConfig(t, exampleConfig(t), 0o600) }, Owner{UID: os.Getuid(), GID: os.Getgid() + 1}, "owner is"},
		{"symlink", func(t *testing.T) string {
			target := writeConfig(t, exampleConfig(t), 0o600)
			link := filepath.Join(filepath.Dir(target), "link.yaml")
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			return link
		}, currentOwner(), "symlink"},
		{"directory", func(t *testing.T) string {
			dir := filepath.Join(t.TempDir(), "dir.yaml")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			return dir
		}, currentOwner(), "regular file"},
		{"fifo", func(t *testing.T) string {
			fifo := filepath.Join(t.TempDir(), "fifo.yaml")
			if err := syscall.Mkfifo(fifo, 0o600); err != nil {
				t.Fatal(err)
			}
			return fifo
		}, currentOwner(), "regular file"},
		{"oversized", func(t *testing.T) string {
			return writeConfig(t, exampleConfig(t)+strings.Repeat("\n", MaxConfigBytes), 0o600)
		}, currentOwner(), "larger than"},
		{"writable parent directory", func(t *testing.T) string {
			path := writeConfig(t, exampleConfig(t), 0o600)
			if err := os.Chmod(filepath.Dir(path), 0o777); err != nil {
				t.Fatal(err)
			}
			return path
		}, currentOwner(), "writable by group or others"},
		{"relative path", func(t *testing.T) string { return "pve-backup.yaml" }, currentOwner(), "absolute"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(tc.setup(t), tc.owner)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
			if !errors.Is(err, ErrInsecureFile) {
				t.Fatalf("expected ErrInsecureFile, got %v", err)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "absent.yaml"), currentOwner())
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected not-exist error, got %v", err)
	}
}

func TestLoadReturnsValidationErrors(t *testing.T) {
	path := writeConfig(t, exampleConfig(t)+"extra: 1\n", 0o600)
	_, err := Load(path, currentOwner())
	var validation *ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
}
