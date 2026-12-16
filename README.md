# pve-backup

Host-level backup orchestrator for Proxmox VE 9.x. It drives the existing host
tools (`vzdump`, `borg`, `rclone`, ...) rather than reimplementing backup or
encryption formats, and ships as one static binary at
`/usr/local/bin/pve-backup`.

Ground rules: no comments in code (only machine directives such as `//go:build`), and security-focused design.

Status: under construction, built one step at a time. Steps 1 (skeleton and test harness) and 2 (config and strict validation) are
done; the backup run itself is not implemented yet.

## Layout

| Path | What |
|---|---|
| `cmd/pve-backup` | entry point |
| `internal/execx` | `Runner` interface for every external command: tools resolved only from a fixed trusted search path (never the inherited `PATH`), only allowlisted environment variables inherited so secrets reach a child only when passed explicitly, bounded output capture, own process group with SIGTERM then SIGKILL after a grace period; plus `FakeRunner` for unit tests |
| `internal/config` | YAML config: strict structural checks (unknown or duplicate keys, wrong types, `yes` for booleans, anchors and aliases all rejected), value validation that reports every problem at once, and a secure loader (no symlinks, must be a regular file owned by `root:root` with mode 0600 or 0400 in a directory nobody else can write, at most 64 KiB). The webhook URL is held in a `Secret` type that never prints |
| `internal/exitcode` | the exit codes 0 to 7 from the spec |
| `internal/clock` | injectable clock so tests can pin "Sunday" or "20 hours later" |
| `internal/testkit/fakecli` | fake `qm`, `pct`, `vzdump`, `borg`, `rclone`, ... binaries driven by a JSON scenario, logging every call with argv and `BORG_*`/`RCLONE_*` env |

## Configuration

See [`examples/pve-backup.yaml`](examples/pve-backup.yaml). Install it as
`/etc/pve-backup.yaml` (`root:root`, mode 0600) and check it with:

```
pve-backup --validate-config
```

It prints `config OK` and exits 0, or lists every problem and exits 2.

## Development

```
make lint    # gofmt + go vet
make test    # go test -race ./...
make build   # static linux/amd64 binary in dist/
```

Tests need only Go (1.24+) and `sh`; no Proxmox host, root or network.
