package main

import (
	"bufio"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

//go:embed docker.sh
var dockerScript string

//go:embed pipx.sh
var pipxScript string

//go:embed remote.sh
var remoteScript string

var managers = []string{"apt", "brew", "npm", "skills", "pipx", "docker", "mas", "macports", "pkgsrc", "macos"}

type selection struct {
	keepDockerImages bool
	only, skip       []string
}

func (s selection) dockerHelper() string {
	return fmt.Sprintf("keep_docker_images=%t\n%s", s.keepDockerImages, dockerScript)
}

func managerList(value string) ([]string, error) {
	names := strings.Split(value, ",")
	for i, name := range names {
		names[i] = strings.TrimSpace(name)
		if !slices.Contains(managers, names[i]) {
			return nil, fmt.Errorf("unknown manager %q (choose from %s)", names[i], strings.Join(managers, ", "))
		}
	}
	return names, nil
}

func (s selection) includes(name string) bool {
	return (len(s.only) == 0 || slices.Contains(s.only, name)) && !slices.Contains(s.skip, name)
}

type step struct {
	label        string
	success      string
	command      []string
	installsMas  bool
	needsMas     bool
	needsRefresh bool
}

func command(label, success string, args ...string) step {
	return step{label: label, success: success, command: args}
}

func upgrade(label, success string, args ...string) step {
	s := command(label, success, args...)
	s.needsRefresh = true
	return s
}

func shell(label, success, script string) step {
	return command(label, success, "sh", "-c", script)
}

// Keep this list in step with steps() in remote.sh; TestLocalAndRemoteParity
// compares the two.
func update(selected selection, in io.Reader, out io.Writer, color bool, platform string, available func(string) bool, run func(string, ...string) error) error {
	accent, green, red, reset := "", "", "", ""
	if color {
		accent, green, red, reset = "\x1b[1;36m", "\x1b[1;32m", "\x1b[1;31m", "\x1b[0m"
	}
	fmt.Fprintf(out, "%sUpdater%s\n", accent, reset)
	const sudo = "/usr/bin/sudo"
	var steps []step
	if selected.includes("apt") && available("apt-get") {
		steps = append(steps, command("Refresh APT package lists", "APT Package Lists Refreshed", sudo, "apt-get", "update"), upgrade("Update APT packages", "APT Packages Updated", sudo, "apt-get", "upgrade", "-y"))
	}
	hasBrew := available("brew")
	if selected.includes("brew") && hasBrew {
		steps = append(steps, command("Refresh Homebrew", "Homebrew Refreshed", "brew", "update"), upgrade("Update Homebrew packages", "Homebrew Packages Updated", "brew", "upgrade", "--yes"))
	}
	if selected.includes("npm") && available("npm") {
		steps = append(steps, command("Update global NPM packages", "All Global NPM Packages Updated", "npm", "update", "--global"))
	}
	if selected.includes("skills") && available("npx") {
		steps = append(steps, command("Update AI skills", "AI Skills Updated", "npx", "--yes", "skills", "update", "-g", "-p", "--discover"))
	}
	if selected.includes("pipx") && available("pipx") {
		steps = append(steps, command("Update user pipx apps", "User pipx Apps Updated", "pipx", "upgrade-all"), shell("Check system-wide pipx apps for updates", "System-wide pipx Check Complete", pipxScript+"\nglobal_pipx"))
	}
	if selected.includes("docker") && available("docker") {
		steps = append(steps, shell("Check running Docker containers for updates", "Docker Update Check Complete", selected.dockerHelper()+"\nupdate_docker"), shell("Pull updates for Docker images", "Docker Images Updated", selected.dockerHelper()+"\nupdate_docker_images"))
	}
	if platform == "darwin" {
		hasMas := selected.includes("mas") && available("mas")
		if selected.includes("mas") && !hasMas && hasBrew && in != nil {
			fmt.Fprint(out, "Install mas with Homebrew to check for Mac App Store updates? [y/N] ")
			scanner := bufio.NewScanner(in)
			if scanner.Scan() {
				switch strings.ToLower(strings.TrimSpace(scanner.Text())) {
				case "y", "yes":
					install := command("Install the Mac App Store CLI", "Mac App Store CLI Installed", "brew", "install", "mas")
					install.installsMas = true
					steps = append(steps, install)
					hasMas = true
				}
			}
		}
		if hasMas {
			outdated := command("Check for Mac App Store updates", "Mac App Store Update Check Complete", "mas", "outdated")
			outdated.needsMas = true
			steps = append(steps, outdated)
		}
		if port := "/opt/local/bin/port"; selected.includes("macports") && available(port) {
			steps = append(steps, command("Refresh MacPorts", "MacPorts Refreshed", sudo, port, "selfupdate"), upgrade("Update MacPorts packages", "MacPorts Packages Updated", sudo, port, "upgrade", "outdated"))
		}
		for _, pkgin := range []string{"/opt/pkg/bin/pkgin", "/usr/pkg/bin/pkgin"} {
			if selected.includes("pkgsrc") && available(pkgin) {
				steps = append(steps, command("Refresh pkgsrc package lists", "pkgsrc Package Lists Refreshed", sudo, pkgin, "update"), upgrade("Update pkgsrc packages", "pkgsrc Packages Updated", sudo, pkgin, "upgrade"))
			}
		}
		if selected.includes("macos") {
			steps = append(steps, command("Install macOS software updates", "macOS Software Update Complete", "/usr/sbin/softwareupdate", "--install", "--all"))
		}
	}
	if len(steps) == 0 {
		if len(selected.only)+len(selected.skip) > 0 {
			return errors.New("no selected update steps available")
		}
		return fmt.Errorf("no supported package manager found")
	}
	failed := 0
	previousFailed := false
	masInstallFailed := false
	for i, s := range steps {
		marker := fmt.Sprintf("[%d/%d]", i+1, len(steps))
		if s.needsRefresh && previousFailed {
			fmt.Fprintf(out, "\n%s %s skipped because refresh failed\n", marker, s.label)
			continue
		}
		previousFailed = false
		if masInstallFailed && s.needsMas {
			fmt.Fprintf(out, "\n%s %s skipped because installation failed\n", marker, s.label)
			continue
		}
		fmt.Fprintf(out, "\n%s %s\n", marker, s.label)
		if err := run(s.command[0], s.command[1:]...); err != nil {
			fmt.Fprintf(out, "%s%s%s %s failed: %v\n", red, marker, reset, s.label, err)
			if s.installsMas {
				masInstallFailed = true
			}
			previousFailed = true
			failed++
		} else {
			fmt.Fprintf(out, "%s%s%s %s\n", green, marker, reset, s.success)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d steps failed", failed, len(steps))
	}
	fmt.Fprintf(out, "\n%sComplete%s · All steps succeeded.\n", accent, reset)
	return nil
}

func runCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

var remoteDestination = regexp.MustCompile(`^([a-zA-Z0-9_][a-zA-Z0-9_.-]*@)?[a-zA-Z0-9_:][a-zA-Z0-9_.:-]*$`)

// remoteSeparator stands in for newlines in the remote command, because csh
// and tcsh login shells reject a quoted string that spans lines.
const remoteSeparator = "\x1f"

func updateRemote(selected selection, host string, color bool, run func(string, ...string) error) error {
	if !remoteDestination.MatchString(host) {
		return fmt.Errorf("invalid SSH destination %q (expected [user@]host)", host)
	}
	var enabled []string
	for _, name := range managers {
		if selected.includes(name) {
			enabled = append(enabled, name)
		}
	}
	filterActive := len(selected.only)+len(selected.skip) > 0
	script := fmt.Sprintf("filter_active=%t\nenabled=%s\ncolor=%t\n%s\n%s\n%s", filterActive, strings.Join(enabled, ","), color, selected.dockerHelper(), pipxScript, remoteScript)
	if strings.Contains(script, remoteSeparator) {
		return errors.New("remote script contains the reserved separator character")
	}
	script = strings.ReplaceAll(script, "\n", remoteSeparator)
	script = strings.ReplaceAll(script, "'", `'"'"'`)
	return run("ssh", "-t", "--", host, `sh -c 'eval "$(printf %s "$1" | tr "\037" "\n")"' updater '`+script+`'`)
}

func main() {
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: updater [--only list] [--skip list] [--keep-docker-images]\n       updater [--only list] [--skip list] [--keep-docker-images] remote [user@]host\nUpdate installed package managers (APT, Homebrew, npm, pipx, MacPorts, pkgin), AI skills, running Docker containers and images, and macOS system software.")
	}
	var selected selection
	flag.BoolVar(&selected.keepDockerImages, "keep-docker-images", false, "keep old Docker images after updating containers and images")
	flag.Func("only", "include comma-separated managers", func(value string) error {
		names, err := managerList(value)
		selected.only = append(selected.only, names...)
		return err
	})
	flag.Func("skip", "exclude comma-separated managers", func(value string) error {
		names, err := managerList(value)
		selected.skip = append(selected.skip, names...)
		return err
	})
	flag.Parse()
	info, err := os.Stdout.Stat()
	color := err == nil && info.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	if flag.NArg() == 2 && flag.Arg(0) == "remote" {
		if err := updateRemote(selected, flag.Arg(1), color, runCommand); err != nil {
			// SSH or the remote script has already reported a nonzero exit.
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				os.Exit(exitErr.ExitCode())
			}
			fmt.Fprintln(os.Stderr, "Updater:", err)
			os.Exit(1)
		}
		return
	}
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	var promptInput io.Reader
	if stdin, statErr := os.Stdin.Stat(); statErr == nil && stdin.Mode()&os.ModeCharDevice != 0 {
		promptInput = os.Stdin
	}
	err = update(selected, promptInput, os.Stdout, color, runtime.GOOS, func(path string) bool { _, err := exec.LookPath(path); return err == nil }, runCommand)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Updater:", err)
		os.Exit(1)
	}
}
