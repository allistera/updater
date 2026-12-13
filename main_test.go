package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// mockBin fills a temporary directory with fake commands. Each entry in
// scripts is a /bin/sh body stored at that relative path. Names in real are
// linked to the host's own binaries.
func mockBin(t *testing.T, scripts map[string]string, real ...string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range real {
		binary, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(binary, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// runScript runs a shell script that can only see the commands in dir.
func runScript(dir, script string, env ...string) (string, int) {
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Env = append([]string{"PATH=" + dir}, env...)
	output, _ := cmd.CombinedOutput()
	return string(output), cmd.ProcessState.ExitCode()
}

// ran returns the commands that fake binaries reported with a "RAN " prefix.
func ran(output string) []string {
	var commands []string
	for _, line := range strings.Split(output, "\n") {
		if command, ok := strings.CutPrefix(line, "RAN "); ok {
			commands = append(commands, command)
		}
	}
	return commands
}

const fakePipx = `case "$*" in
*--help*) [ "$mode" = unsupported ] || echo "usage: pipx upgrade-all [--global]" ;;
*) echo RAN pipx "$@"
   case "$mode" in
   denied) echo "PermissionError: [Errno 13] Permission denied" >&2; exit 1 ;;
   broken) echo "unexpected failure" >&2; exit 3 ;;
   esac ;;
esac`

func TestUpdate(t *testing.T) {
	for _, platform := range []string{"darwin", "linux"} {
		steps := []string{"/usr/bin/sudo apt-get update", "/usr/bin/sudo apt-get upgrade -y", "brew update", "brew upgrade --yes", "npm update --global", "npx --yes skills update -g -p --discover", "pipx upgrade-all"}
		steps = append(steps, "sh -c "+pipxScript+"\nglobal_pipx", "sh -c "+selection{}.dockerHelper()+"\nupdate_docker", "sh -c "+selection{}.dockerHelper()+"\nupdate_docker_images")
		if platform == "darwin" {
			steps = append(steps, "mas outdated", "/usr/bin/sudo /opt/local/bin/port selfupdate", "/usr/bin/sudo /opt/local/bin/port upgrade outdated", "/usr/bin/sudo /opt/pkg/bin/pkgin update", "/usr/bin/sudo /opt/pkg/bin/pkgin upgrade", "/usr/sbin/softwareupdate --install --all")
		}
		for _, fail := range append(slices.Clone(steps), "") {
			var calls []string
			var output strings.Builder
			err := update(selection{}, nil, &output, false, platform, func(path string) bool { return path != "/usr/pkg/bin/pkgin" }, func(name string, args ...string) error {
				step := strings.Join(append([]string{name}, args...), " ")
				calls = append(calls, step)
				if step == fail {
					return errors.New("simulated failure")
				}
				return nil
			})
			if strings.Contains(output.String(), "failed: simulated failure") != (fail != "") {
				t.Fatalf("unexpected failure output %q", output.String())
			}
			want := slices.Clone(steps)
			switch fail {
			case "/usr/bin/sudo apt-get update", "brew update", "/usr/bin/sudo /opt/local/bin/port selfupdate", "/usr/bin/sudo /opt/pkg/bin/pkgin update":
				i := slices.Index(want, fail)
				want = slices.Delete(want, i+1, i+2)
			}
			if !slices.Equal(calls, want) || (err != nil) != (fail != "") {
				t.Fatalf("failure at %q: calls %v, error %v", fail, calls, err)
			}
		}
	}
}

func TestStepLabels(t *testing.T) {
	var output strings.Builder
	err := update(selection{}, nil, &output, false, "linux", func(name string) bool { return name == "pipx" || name == "docker" }, func(string, ...string) error { return nil })
	want := "Updater\n\n[1/4] Update user pipx apps\n[1/4] User pipx Apps Updated\n\n[2/4] Check system-wide pipx apps for updates\n[2/4] System-wide pipx Check Complete\n\n[3/4] Check running Docker containers for updates\n[3/4] Docker Update Check Complete\n\n[4/4] Pull updates for Docker images\n[4/4] Docker Images Updated\n\nComplete · All steps succeeded.\n"
	if err != nil || output.String() != want {
		t.Fatalf("output %q, error %v", output.String(), err)
	}
}

func TestStepResultColors(t *testing.T) {
	for _, color := range []bool{false, true} {
		var output strings.Builder
		err := update(selection{}, nil, &output, color, "linux", func(name string) bool { return name == "brew" }, func(_ string, args ...string) error {
			if args[0] == "update" {
				return errors.New("offline")
			}
			return nil
		})
		red, reset := "", ""
		if color {
			red, reset = "\x1b[1;31m", "\x1b[0m"
		}
		if err == nil || !strings.Contains(output.String(), red+"[1/2]"+reset+" Refresh Homebrew failed: offline") ||
			!strings.Contains(output.String(), "[2/2] Update Homebrew packages skipped because refresh failed") {
			t.Fatalf("color=%t: output %q, error %v", color, output.String(), err)
		}
	}
}

func TestMacWithoutPackageManagers(t *testing.T) {
	var calls []string
	err := update(selection{}, nil, io.Discard, false, "darwin", func(string) bool { return false }, func(name string, args ...string) error {
		calls = append(calls, name)
		return nil
	})
	if err != nil || !slices.Equal(calls, []string{"/usr/sbin/softwareupdate"}) {
		t.Fatalf("commands %v, error %v", calls, err)
	}
}

func TestLinuxWithoutPackageManagers(t *testing.T) {
	err := update(selection{}, nil, io.Discard, false, "linux", func(string) bool { return false }, func(string, ...string) error {
		t.Fatal("ran a command without a package manager")
		return nil
	})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestOptionalMasInstall(t *testing.T) {
	for _, answer := range []string{"yes", "n", "", "yes please", "noninteractive"} {
		var input io.Reader = strings.NewReader(answer + "\n")
		if answer == "noninteractive" {
			input = nil
		}
		var commands []string
		var output strings.Builder
		err := update(selection{}, input, &output, false, "darwin", func(name string) bool { return name == "brew" }, func(name string, args ...string) error {
			commands = append(commands, strings.Join(append([]string{name}, args...), " "))
			return nil
		})
		want := []string{"brew update", "brew upgrade --yes"}
		if answer == "yes" {
			want = append(want, "brew install mas", "mas outdated")
		}
		want = append(want, "/usr/sbin/softwareupdate --install --all")
		if err != nil || !slices.Equal(commands, want) || strings.Contains(output.String(), "[y/N]") != (input != nil) {
			t.Errorf("answer %q: commands %v, output %q, error %v", answer, commands, output.String(), err)
		}
	}
}

func TestFailedMasInstall(t *testing.T) {
	var calls []string
	var output strings.Builder
	err := update(selection{}, strings.NewReader("y\n"), &output, false, "darwin", func(name string) bool { return name == "brew" }, func(name string, args ...string) error {
		calls = append(calls, strings.Join(append([]string{name}, args...), " "))
		if name == "brew" && args[0] == "install" {
			return errors.New("offline")
		}
		return nil
	})
	want := []string{"brew update", "brew upgrade --yes", "brew install mas", "/usr/sbin/softwareupdate --install --all"}
	if err == nil || !slices.Equal(calls, want) || !strings.Contains(output.String(), "Check for Mac App Store updates skipped") {
		t.Fatalf("calls %v, output %q, error %v", calls, output.String(), err)
	}
}

func TestUpdateRemote(t *testing.T) {
	failure := errors.New("SSH failed")
	err := updateRemote(selection{}, "ubuntu@vps", true, func(name string, args ...string) error {
		want := []string{"-t", "--", "ubuntu@vps"}
		if name != "ssh" || len(args) != 4 || !slices.Equal(args[:3], want) {
			t.Fatalf("unexpected command %s %v", name, args)
		}
		// A csh or tcsh login shell rejects a quoted string that spans lines.
		if strings.Contains(args[3], "\n") || !strings.Contains(args[3], "color=true") {
			t.Fatalf("unexpected remote command %q", args[3])
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("expected SSH failure, got %v", err)
	}
	for _, host := range []string{"", "-oProxyCommand=x", "ubuntu@", "host;cmd"} {
		if err := updateRemote(selection{}, host, false, func(string, ...string) error {
			t.Fatal("ran SSH with invalid destination", host)
			return nil
		}); err == nil {
			t.Errorf("accepted invalid destination %q", host)
		}
	}
}

func TestRemotePackageUpdates(t *testing.T) {
	dir := mockBin(t, map[string]string{
		"uname":   "echo Linux",
		"apt-get": `echo RAN apt-get "$@"`,
		"sudo":    `echo RAN sudo "$@"`,
		"brew":    `echo RAN brew "$@"`,
		"npm":     `echo RAN npm "$@"`,
		"npx":     `echo RAN npx "$@"`,
		"pipx":    fakePipx,
	}, "sh", "tr", "mktemp", "tee", "grep", "rm")
	err := updateRemote(selection{}, "host", false, func(_ string, args ...string) error {
		output, status := runScript(dir, args[3])
		want := []string{"sudo apt-get update", "sudo apt-get upgrade -y", "brew update", "brew upgrade --yes", "npm update --global", "npx --yes skills update -g -p --discover", "pipx upgrade-all", "pipx upgrade-all --global"}
		if status != 0 || !slices.Equal(ran(output), want) ||
			!strings.Contains(output, "[5/8] All Global NPM Packages Updated\n") ||
			!strings.HasPrefix(output, "Updater\n\n[1/8] Refresh APT package lists\n") ||
			!strings.HasSuffix(output, "[8/8] System-wide pipx Check Complete\n\nComplete · All steps succeeded.\n") {
			t.Errorf("status %d, output %q", status, output)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRemoteContinuesAfterFailure(t *testing.T) {
	dir := mockBin(t, map[string]string{
		"uname": "echo Linux",
		"brew":  `[ "$1" != update ]`,
	})
	for _, color := range []bool{false, true} {
		red, reset := "", ""
		if color {
			red, reset = "\x1b[1;31m", "\x1b[0m"
		}
		output, status := runScript(dir, remoteScript, "color="+map[bool]string{false: "false", true: "true"}[color])
		if status != 1 || !strings.Contains(output, red+"[1/2]"+reset+" Refresh Homebrew failed (exit 1)\n") ||
			!strings.Contains(output, "[2/2] Update Homebrew packages skipped because refresh failed\n") ||
			!strings.HasSuffix(output, "Updater: 1 of 2 steps failed\n") {
			t.Fatalf("color=%t: status %d, output %q", color, status, output)
		}
	}
}

func TestRemoteWithoutPackageManagers(t *testing.T) {
	dir := mockBin(t, map[string]string{"uname": "echo Linux"})
	output, status := runScript(dir, remoteScript)
	if status != 1 || !strings.Contains(output, "no supported package manager found") {
		t.Fatalf("status %d, output %q", status, output)
	}
}

// TestLocalAndRemoteParity checks that the local Go step list and the remote
// shell step list announce the same steps in the same order.
func TestLocalAndRemoteParity(t *testing.T) {
	// The remote script names these macOS tools by absolute path. Redirect
	// each one into the fake directory so the test never runs the real tool.
	absolute := []string{"/usr/sbin/softwareupdate", "/opt/local/bin/port", "/opt/pkg/bin/pkgin", "/usr/pkg/bin/pkgin"}
	summary := func(output string) []string {
		var lines []string
		for _, line := range strings.Split(output, "\n") {
			if strings.HasPrefix(line, "[") || strings.HasPrefix(line, "Updater") || strings.HasPrefix(line, "Complete") {
				lines = append(lines, line)
			}
		}
		return lines
	}
	for platform, kernel := range map[string]string{"linux": "Linux", "darwin": "Darwin"} {
		t.Run(platform, func(t *testing.T) {
			installed := []string{"apt-get", "brew", "npm", "npx", "pipx", "docker", "mas", "/opt/local/bin/port", "/opt/pkg/bin/pkgin"}
			var local strings.Builder
			err := update(selection{}, nil, &local, false, platform, func(name string) bool { return slices.Contains(installed, name) }, func(string, ...string) error { return nil })
			if err != nil {
				t.Fatal(err)
			}

			scripts := map[string]string{"uname": "echo " + kernel, "sudo": ":", "pipx": fakePipx, "usr/sbin/softwareupdate": ":"}
			for _, name := range installed {
				if name != "pipx" {
					scripts[strings.TrimPrefix(name, "/")] = ":"
				}
			}
			dir := mockBin(t, scripts, "mktemp", "tee", "grep", "rm")
			script := dockerScript + "\n" + pipxScript + "\n" + remoteScript
			for _, path := range absolute {
				if strings.Contains(script, dir+path) {
					t.Fatalf("%s is already redirected", path)
				}
				script = strings.ReplaceAll(script, path, dir+path)
				if strings.Count(script, path) != strings.Count(script, dir+path) {
					t.Fatalf("%s is not fully redirected", path)
				}
			}
			remote, status := runScript(dir, script)
			if status != 0 {
				t.Fatalf("status %d, output %q", status, remote)
			}

			want := summary(strings.ReplaceAll(local.String(), "/usr/bin/sudo ", "sudo "))
			got := summary(strings.ReplaceAll(remote, dir, ""))
			if !slices.Equal(got, want) {
				t.Fatalf("remote steps\n%s\nlocal steps\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

func TestGlobalPipx(t *testing.T) {
	dir := mockBin(t, map[string]string{
		"pipx": fakePipx,
		"sudo": `echo RAN sudo "$@"`,
		"id":   "echo 501",
	}, "mktemp", "tee", "grep", "rm")
	for _, tc := range []struct {
		mode   string
		status int
		ran    []string
		output string
	}{
		{"unsupported", 0, nil, "does not support --global"},
		{"working", 0, []string{"pipx upgrade-all --global"}, ""},
		{"denied", 0, []string{"pipx upgrade-all --global", "sudo PIPX_GLOBAL_HOME=/srv/pipx " + filepath.Join(dir, "pipx") + " upgrade-all --global"}, "Permission denied"},
		{"broken", 3, []string{"pipx upgrade-all --global"}, "unexpected failure"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			output, status := runScript(dir, pipxScript+"\nglobal_pipx", "mode="+tc.mode, "PIPX_GLOBAL_HOME=/srv/pipx")
			if status != tc.status || !slices.Equal(ran(output), tc.ran) || !strings.Contains(output, tc.output) {
				t.Fatalf("status %d, output %q", status, output)
			}
		})
	}
}

func TestDockerUpdates(t *testing.T) {
	for _, tc := range []struct {
		mode, want string
		fail       bool
	}{
		{"offline", "Skipping Docker", false},
		{"denied", "cannot access the daemon", true},
		{"empty", "No running Docker containers", false},
		{"running", "--cleanup --run-once web db", false},
		{"failed", "--cleanup --run-once web db", true},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			mock := `docker() {
case "$1" in
info) if [ "$mode" = denied ]; then echo "permission denied while trying to connect to the Docker daemon socket" >&2; return 1; fi
    [ "$mode" != offline ];;
ps) [ "$*" = "ps --filter status=running --format {{.Names}}" ] || return 2
    if [ "$mode" != empty ]; then printf 'web\ndb\n'; fi;;
run) echo "$@"; [ "$mode" != failed ];;
*) return 2;;
esac
}
`
			cmd := exec.Command("sh", "-c", mock+dockerScript+"\nupdate_docker")
			cmd.Env = append(os.Environ(), "mode="+tc.mode)
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.fail || !strings.Contains(string(out), tc.want) {
				t.Fatalf("output %q, error %v", out, err)
			}
		})
	}
}

// fakeDockerImages lists a pullable image, an image built locally, and an
// untagged image. Pulling web:latest changes its ID; $mode controls failures.
// Pulls and removals are logged to $state/log, because the script hides the
// output of removals.
const fakeDockerImages = `case "$1 $2" in
"info ") ;;
"image ls") [ "$*" = "image ls --digests --filter dangling=false --format {{.Digest}} {{.Repository}}:{{.Tag}}" ] || exit 2
    [ "$mode" = empty ] && exit 0
    printf 'sha256:aaa web:latest\n<none> local:dev\nsha256:bbb db:16\nsha256:ccc app:<none>\n' ;;
"image inspect") if [ -e "$state/$5" ]; then echo new-$5; else echo old-$5; fi ;;
"image rm") echo RAN docker "$@" >>"$state/log" ;;
"pull "*) echo RAN docker "$@" >>"$state/log"
    [ "$mode" = failed ] && [ "$2" = db:16 ] && exit 1
    [ "$2" = web:latest ] && : >"$state/$2"
    exit 0 ;;
*) exit 2 ;;
esac`

func TestDockerImageUpdates(t *testing.T) {
	dir := mockBin(t, map[string]string{"docker": fakeDockerImages}, "sh")
	pulls := []string{"docker pull web:latest", "docker pull db:16"}
	for _, tc := range []struct {
		mode   string
		keep   bool
		status int
		ran    []string
		output string
	}{
		{"empty", false, 0, nil, "No tagged Docker images from a registry."},
		{"working", false, 0, append(slices.Clone(pulls[:1]), "docker image rm old-web:latest", pulls[1]), ""},
		{"working", true, 0, pulls, ""},
		{"failed", false, 1, append(slices.Clone(pulls[:1]), "docker image rm old-web:latest", pulls[1]), "1 of 2 Docker images could not be pulled."},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			state := t.TempDir()
			output, status := runScript(dir, dockerScript+"\nupdate_docker_images", "mode="+tc.mode, "state="+state, "keep_docker_images="+strconv.FormatBool(tc.keep))
			log, _ := os.ReadFile(filepath.Join(state, "log"))
			if status != tc.status || !slices.Equal(ran(string(log)), tc.ran) || !strings.Contains(output, tc.output) {
				t.Fatalf("keep=%t: status %d, output %q, log %q", tc.keep, status, output, log)
			}
		})
	}
}

func TestManagerFilters(t *testing.T) {
	only, err := managerList("brew, npm")
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"", "apt,", "unknown"} {
		if _, err := managerList(invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
	selected := selection{only: only, skip: []string{"brew"}}
	var local []string
	var output strings.Builder
	err = update(selected, strings.NewReader("y\n"), &output, false, "darwin", func(name string) bool { return name != "mas" }, func(name string, args ...string) error {
		local = append(local, strings.Join(append([]string{name}, args...), " "))
		return nil
	})
	want := []string{"npm update --global"}
	if err != nil || !slices.Equal(local, want) || strings.Contains(output.String(), "[y/N]") {
		t.Fatalf("local commands %v, output %q, error %v", local, output.String(), err)
	}
	dir := mockBin(t, map[string]string{"uname": "echo Linux", "brew": "echo RAN brew", "npm": `echo RAN npm "$@"`, "docker": "echo RAN docker"}, "sh", "tr")
	err = updateRemote(selected, "host", false, func(_ string, args ...string) error {
		output, status := runScript(dir, args[3])
		if status != 0 || !slices.Equal(ran(output), want) {
			t.Fatalf("remote status %d, output %q", status, output)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDockerCleanupSelection(t *testing.T) {
	dir := mockBin(t, map[string]string{
		"uname": "echo Linux",
		"docker": `case "$1" in
info) ;;
ps) echo web ;;
run) echo RAN "$@" ;;
esac`,
	}, "sh", "tr")
	for _, keep := range []bool{false, true} {
		selected := selection{only: []string{"docker"}, keepDockerImages: keep}
		check := func(script string) {
			t.Helper()
			output, status := runScript(dir, script, "keep_docker_images=true")
			calls := ran(output)
			if status != 0 || len(calls) != 1 || !strings.HasSuffix(calls[0], "--run-once web") || slices.Contains(strings.Fields(calls[0]), "--cleanup") != !keep {
				t.Fatalf("keep=%t: status %d, output %q", keep, status, output)
			}
		}
		err := update(selected, nil, io.Discard, false, "linux", func(name string) bool { return name == "docker" }, func(_ string, args ...string) error {
			if !strings.HasSuffix(args[1], "\nupdate_docker_images") {
				check(args[1])
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		err = updateRemote(selected, "host", false, func(_ string, args ...string) error {
			check(args[3])
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
