# updater

A terminal CLI that updates the package managers it finds, AI skills, Docker containers and images, and macOS system software. It works on the local machine or on a remote host over SSH.

## Getting started

With Git, Make, and Go 1.22 or newer installed, clone the repository and build the CLI.

```sh
git clone https://github.com/allistera/updater.git
cd updater
make build
```

To start updating the local machine, run the following command.

```sh
./updater
```

To update another machine over SSH, see [Update a remote host](#update-a-remote-host).

## Choose what to update

Use `--only` to select managers and `--skip` to exclude them. Place flags before `remote` for SSH runs.

```sh
./updater --only brew
./updater --skip docker,macos remote ubuntu@vps
```

Valid names are `apt`, `brew`, `npm`, `skills`, `pipx`, `docker`, `mas`, `macports`, `pkgsrc`, and `macos`. Both flags accept comma-separated lists and can be repeated. Exclusions take precedence. The updater keeps its usual step order and exits with an error if the selection leaves no available steps. Selecting `pkgsrc` covers both supported installation paths.

## What it updates

The updater runs these steps in order, skipping tools that are not installed:

| Tool | Detected by | Commands |
| --- | --- | --- |
| APT | `apt-get` on PATH | `sudo apt-get update`, `sudo apt-get upgrade -y` |
| Homebrew | `brew` on PATH | `brew update`, `brew upgrade --yes` |
| npm | `npm` on PATH | `npm update --global` |
| skills | `npx` on PATH | `npx --yes skills update -g -p --discover` |
| pipx | `pipx` on PATH | `pipx upgrade-all`, `pipx upgrade-all --global` |
| Docker | `docker` on PATH | Watchtower, run once, then `docker pull` for each tagged image (see [Docker containers and images](#docker-containers-and-images)) |
| Mac App Store | `mas` on PATH, macOS only | `mas outdated` |
| MacPorts | `/opt/local/bin/port`, macOS only | `sudo port selfupdate`, `sudo port upgrade outdated` |
| pkgsrc | `/opt/pkg/bin/pkgin` and `/usr/pkg/bin/pkgin`, macOS only | `sudo pkgin update`, `sudo pkgin upgrade` for each installation |
| Apple Software Update | always, macOS only | `/usr/sbin/softwareupdate --install --all` |

Notes on individual steps:

- **sudo.** The APT, MacPorts and pkgsrc steps use sudo and can prompt for a password or confirmation.
- **npm.** Only packages in the active global prefix are updated.
- **pipx.** The system-wide step is skipped when the installed pipx does not support `--global`. If pipx reports a permissions error, the updater retries that command with sudo, which may prompt for your password. Python libraries managed by Homebrew are updated through Homebrew. Project environments and packages installed directly with pip are out of scope.
- **Mac App Store.** `mas outdated` lists pending updates and does not install them. If `mas` is missing and Homebrew is available, interactive runs offer to install it with `brew install mas`. Enter `y` or `yes` to install, or press Return to skip. Runs with redirected input skip the prompt. If the installation fails, the App Store check is skipped.
- **Apple Software Update.** macOS may request authentication or require a manual restart.

## Output and exit status

- Each step shows its position and a plain-language description while streaming the tool’s own output. For example, a successful global npm update ends with `All Global NPM Packages Updated`.
- After a step finishes, its marker appears green for a pass or red for a failure. Set `NO_COLOR=1` to disable color.
- If an APT, Homebrew, MacPorts, or pkgsrc refresh exits with an error, the updater reports the failure and skips the corresponding upgrade. Other managers and the other pkgsrc installation can still run.
- The exit status is nonzero if any step failed, or if no supported package manager was found.

## Update a remote host

Run `./updater remote ubuntu@vps`, substituting your SSH destination or host alias.

- A single SSH session detects the tools on the remote command's PATH and runs the same steps as a local run, with the same output.
- SSH and sudo may prompt for authentication.
- The remote host needs no updater installation. It needs a POSIX `sh`; the login shell itself can be another shell, such as zsh or csh.

## Docker containers and images

Local and remote runs check whether the Docker CLI can reach its daemon.

- If the daemon is not running, the Docker steps are skipped.
- If the current user is not permitted to use the daemon, the Docker steps fail.
- Otherwise the updater first lists running containers and runs Watchtower once against those names. It pulls updates for their configured image references and recreates containers whose images changed, briefly interrupting those services.
- Stopped containers are skipped. A version tag stays on that tag, and a digest pin stays on that digest.
- Next, the updater runs `docker pull` for every tagged image on the host, including images with no running container. Images built locally, which have no registry digest, and untagged images are skipped. If any pull fails, the step fails after trying the rest.
- By default, Watchtower removes the previous images of containers it updates, and the image step removes the previous image of each tag it updates unless a container or another tag still uses it. To keep those images, pass `--keep-docker-images`. For example, use `./updater --only docker --keep-docker-images` locally or `./updater --only docker --keep-docker-images remote user@host` over SSH.

The temporary Watchtower 1.24.3 container uses a pinned image digest and accesses the daemon through its host-side `/var/run/docker.sock`. This requires a daemon exposing that socket. Watchtower exclusion labels are respected. Private registries requiring credentials may need separate configuration.

## Development

| Command | Purpose |
| --- | --- |
| `make build` | Build the `updater` binary. |
| `make lint` | Check Go formatting, run `go vet`, and syntax-check the shell scripts. |
| `make test` | Run the tests, which use fake commands and never run a real package manager. |

The targets require Make and the Go toolchain on your PATH.
