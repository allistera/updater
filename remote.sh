set -e

has() { command -v "$1" >/dev/null 2>&1; }
platform=$(uname -s)
accent='' green='' red='' reset=''
if [ "${color:-}" = true ]; then
    escape=$(printf '\033')
    accent="${escape}[1;36m" green="${escape}[1;32m" red="${escape}[1;31m" reset="${escape}[0m"
fi
counting=true
total=0
index=0
failed=0
install_mas=false
mas_install_failed=false

step() {
    if [ "$counting" = true ]; then
        total=$((total + 1))
        return 0
    fi
    index=$((index + 1))
    label=$1 success=$2
    shift 2
    marker="[$index/$total]"
    if [ "$mas_install_failed" = true ] && [ "$1" = mas ]; then
        printf '\n%s %s skipped because installation failed\n' "$marker" "$label"
        return 0
    fi
    printf '\n%s %s\n' "$marker" "$label"
    if "$@"; then
        printf '%s%s%s %s\n' "$green" "$marker" "$reset" "$success"
    else
        status=$?
        printf '%s%s%s %s failed (exit %s)\n' "$red" "$marker" "$reset" "$label" "$status"
        if [ "$1" = brew ] && [ "${2:-}" = install ]; then mas_install_failed=true; fi
        failed=$((failed + 1))
    fi
}

# Keep this list in step with update() in main.go; TestLocalAndRemoteParity
# compares the two. It runs twice: once to count the steps, once to run them.
steps() {
    if has apt-get; then
        step 'Refresh APT package lists' 'APT Package Lists Refreshed' sudo apt-get update
        step 'Update APT packages' 'APT Packages Updated' sudo apt-get upgrade -y
    fi
    if has brew; then
        step 'Refresh Homebrew' 'Homebrew Refreshed' brew update
        step 'Update Homebrew packages' 'Homebrew Packages Updated' brew upgrade
    fi
    if has npm; then
        step 'Update global NPM packages' 'All Global NPM Packages Updated' npm update --global
    fi
    if has pipx; then
        step 'Update user pipx apps' 'User pipx Apps Updated' pipx upgrade-all
        step 'Check system-wide pipx apps for updates' 'System-wide pipx Check Complete' global_pipx
    fi
    if has docker; then
        step 'Check running Docker containers for updates' 'Docker Update Check Complete' update_docker
    fi
    if [ "$platform" = Darwin ]; then
        if [ "$install_mas" = true ]; then
            step 'Install the Mac App Store CLI' 'Mac App Store CLI Installed' brew install mas
        fi
        if [ "$install_mas" = true ] || has mas; then
            step 'Check for Mac App Store updates' 'Mac App Store Update Check Complete' mas outdated
        fi
        if [ -x /opt/local/bin/port ]; then
            step 'Refresh MacPorts' 'MacPorts Refreshed' sudo /opt/local/bin/port selfupdate
            step 'Update MacPorts packages' 'MacPorts Packages Updated' sudo /opt/local/bin/port upgrade outdated
        fi
        for pkgin in /opt/pkg/bin/pkgin /usr/pkg/bin/pkgin; do
            if [ -x "$pkgin" ]; then
                step 'Refresh pkgsrc package lists' 'pkgsrc Package Lists Refreshed' sudo "$pkgin" update
                step 'Update pkgsrc packages' 'pkgsrc Packages Updated' sudo "$pkgin" upgrade
            fi
        done
        step 'Install macOS software updates' 'macOS Software Update Complete' /usr/sbin/softwareupdate --install --all
    fi
}

printf '%sUpdater%s\n' "$accent" "$reset"
if [ "$platform" = Darwin ] && ! has mas && has brew && [ -t 0 ]; then
    printf 'Install mas with Homebrew to check for Mac App Store updates? [y/N] '
    if read -r answer; then
        case "$answer" in [yY]|[yY][eE][sS]) install_mas=true ;; esac
    fi
fi
steps
if [ "$total" -eq 0 ]; then
    echo 'Updater: no supported package manager found' >&2
    exit 1
fi
counting=false
steps
if [ "$failed" -gt 0 ]; then
    printf 'Updater: %s of %s steps failed\n' "$failed" "$total" >&2
    exit 1
fi
printf '\n%sComplete%s · All steps succeeded.\n' "$accent" "$reset"
