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
	"strings"
)

//go:embed docker.sh
var dockerScript string

//go:embed pipx.sh
var pipxScript string

//go:embed remote.sh
var remoteScript string

type step struct {
	label       string
	success     string
	command     []string
	installsMas bool
	needsMas    bool
}

func command(label, success string, args ...string) step {
	return step{label: label, success: success, command: args}
}

func shell(label, success, script string) step {
	return command(label, success, "sh", "-c", script)
}

// Keep this list in step with steps() in remote.sh; TestLocalAndRemoteParity
// compares the two.
func update(in io.Reader, out io.Writer, color bool, platform string, available func(string) bool, run func(string, ...string) error) error {
	accent, green, red, reset := "", "", "", ""
	if color {
		accent, green, red, reset = "\x1b[1;36m", "\x1b[1;32m", "\x1b[1;31m", "\x1b[0m"
	}
	fmt.Fprintf(out, "%sUpdater%s\n", accent, reset)
	const sudo = "/usr/bin/sudo"
	var steps []step
	if available("apt-get") {
		steps = append(steps, command("Refresh APT package lists", "APT Package Lists Refreshed", sudo, "apt-get", "update"), command("Update APT packages", "APT Packages Updated", sudo, "apt-get", "upgrade", "-y"))
	}
	hasBrew := available("brew")
	if hasBrew {
		steps = append(steps, command("Refresh Homebrew", "Homebrew Refreshed", "brew", "update"), command("Update Homebrew packages", "Homebrew Packages Updated", "brew", "upgrade"))
	}
	if available("npm") {
		steps = append(steps, command("Update global NPM packages", "All Global NPM Packages Updated", "npm", "update", "--global"))
	}
	if available("pipx") {
		steps = append(steps, command("Update user pipx apps", "User pipx Apps Updated", "pipx", "upgrade-all"), shell("Check system-wide pipx apps for updates", "System-wide pipx Check Complete", pipxScript+"\nglobal_pipx"))
	}
	if available("docker") {
		steps = append(steps, shell("Check running Docker containers for updates", "Docker Update Check Complete", dockerScript+"\nupdate_docker"))
	}
	if platform == "darwin" {
		hasMas := available("mas")
		if !hasMas && hasBrew && in != nil {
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
		if port := "/opt/local/bin/port"; available(port) {
			steps = append(steps, command("Refresh MacPorts", "MacPorts Refreshed", sudo, port, "selfupdate"), command("Update MacPorts packages", "MacPorts Packages Updated", sudo, port, "upgrade", "outdated"))
		}
		for _, pkgin := range []string{"/opt/pkg/bin/pkgin", "/usr/pkg/bin/pkgin"} {
			if available(pkgin) {
				steps = append(steps, command("Refresh pkgsrc package lists", "pkgsrc Package Lists Refreshed", sudo, pkgin, "update"), command("Update pkgsrc packages", "pkgsrc Packages Updated", sudo, pkgin, "upgrade"))
			}
		}
		steps = append(steps, command("Install macOS software updates", "macOS Software Update Complete", "/usr/sbin/softwareupdate", "--install", "--all"))
	}
	if len(steps) == 0 {
		return fmt.Errorf("no supported package manager found")
	}
	failed := 0
	masInstallFailed := false
	for i, s := range steps {
		marker := fmt.Sprintf("[%d/%d]", i+1, len(steps))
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

func updateRemote(host string, color bool, run func(string, ...string) error) error {
	if !remoteDestination.MatchString(host) {
		return fmt.Errorf("invalid SSH destination %q (expected [user@]host)", host)
	}
	script := fmt.Sprintf("color=%t\n%s\n%s\n%s", color, dockerScript, pipxScript, remoteScript)
	if strings.Contains(script, remoteSeparator) {
		return errors.New("remote script contains the reserved separator character")
	}
	script = strings.ReplaceAll(script, "\n", remoteSeparator)
	script = strings.ReplaceAll(script, "'", `'"'"'`)
	return run("ssh", "-t", "--", host, `sh -c 'eval "$(printf %s "$1" | tr "\037" "\n")"' updater '`+script+`'`)
}

func main() {
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: updater\n       updater remote [user@]host\nUpdate installed package managers (APT, Homebrew, npm, pipx, MacPorts, pkgin), running Docker containers, and macOS system software.")
	}
	flag.Parse()
	info, err := os.Stdout.Stat()
	color := err == nil && info.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	if flag.NArg() == 2 && flag.Arg(0) == "remote" {
		if err := updateRemote(flag.Arg(1), color, runCommand); err != nil {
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
	err = update(promptInput, os.Stdout, color, runtime.GOOS, func(path string) bool { _, err := exec.LookPath(path); return err == nil }, runCommand)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Updater:", err)
		os.Exit(1)
	}
}
