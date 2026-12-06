# Agent Instructions

Project-specific guidance for the updater CLI. The shared global rules still apply.

## Commands

- `make build` builds the `updater` binary. It needs Go 1.22 or newer.
- `make lint` checks Go formatting, runs `go vet`, and syntax-checks the shell scripts with `sh -n`.
- `make test` runs `go test ./...`. The tests use fake commands and never run a real package manager.

## Layout

- `main.go` holds the CLI and the local step list in `update()`.
- `remote.sh` holds the step list for SSH runs in `steps()`.
- `docker.sh` and `pipx.sh` hold shell functions shared by local and remote runs.

## Conventions

- A step added to `update()` in `main.go` must also be added to `steps()` in `remote.sh`, and the reverse. `TestLocalAndRemoteParity` compares the two lists.
- The shell scripts are embedded in the binary and run on remote hosts, so keep them to POSIX `sh`.
- A test that runs `remote.sh` must supply a fake `uname`. A test of the Darwin branch must redirect the absolute tool paths, as `TestLocalAndRemoteParity` does, so it never runs the real `softwareupdate`.
- Update `README.md` when behaviour changes.
