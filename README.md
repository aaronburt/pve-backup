# pve-backup

Host-level backup orchestrator for Proxmox VE 9.x. It drives the existing host
tools (`vzdump`, `borg`, `rclone`, ...) rather than reimplementing backup or
encryption formats, and ships as one static binary at
`/usr/local/bin/pve-backup`.

Ground rules: no comments in code (only machine directives such as `//go:build`), and security-focused design.

Status: under construction, built one step at a time. Step 1 is the project
skeleton and test harness only.

## Layout

| Path | What |
|---|---|
| `cmd/pve-backup` | entry point |
| `internal/execx` | `Runner` interface for every external command: tools resolved only from a fixed trusted search path (never the inherited `PATH`), only allowlisted environment variables inherited so secrets reach a child only when passed explicitly, bounded output capture, own process group with SIGTERM then SIGKILL after a grace period; plus `FakeRunner` for unit tests |
| `internal/clock` | injectable clock so tests can pin "Sunday" or "20 hours later" |
| `internal/testkit/fakecli` | fake `qm`, `pct`, `vzdump`, `borg`, `rclone`, ... binaries driven by a JSON scenario, logging every call with argv and `BORG_*`/`RCLONE_*` env |

## Development

```
make lint    # gofmt + go vet
make test    # go test -race ./...
make build   # static linux/amd64 binary in dist/
```

Tests need only Go (1.24+) and `sh`; no Proxmox host, root or network.
