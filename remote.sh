set -e

has() { command -v "$1" >/dev/null 2>&1; }
selected() {
    [ "${filter_active:-false}" = true ] || return 0
    case ",$enabled," in
        *,"$1",*) return 0 ;;
        *) return 1 ;;
    esac
}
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
previous_failed=false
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
    if [ "$needs_refresh" = true ] && [ "$previous_failed" = true ]; then
        printf '\n%s %s skipped because refresh failed\n' "$marker" "$label"
        return 0
    fi
    previous_failed=false
    if [ "$mas_install_failed" = true ] && [ "$1" = mas ]; then
        printf '\n%s %s skipped because installation failed\n' "$marker" "$label"
        return 0
    fi
    printf '\n%s %s\n' "$marker" "$label"
    if "$@"; then
        printf '%s%s%s %s\n' "$green" "$marker" "$reset" "$success"
    else
        status=$?
        previous_failed=true
        printf '%s%s%s %s failed (exit %s)\n' "$red" "$marker" "$reset" "$label" "$status"
        if [ "$1" = brew ] && [ "${2:-}" = install ]; then mas_install_failed=true; fi
        failed=$((failed + 1))
    fi
}

# Keep this list in step with update() in main.go; TestLocalAndRemoteParity
# compares the two. It runs twice: once to count the steps, once to run them.
steps() {
    needs_refresh=false
    if selected apt && has apt-get; then
        step 'Refresh APT package lists' 'APT Package Lists Refreshed' sudo apt-get update
        needs_refresh=true step 'Update APT packages' 'APT Packages Updated' sudo apt-get upgrade -y
    fi
    if selected brew && has brew; then
        step 'Refresh Homebrew' 'Homebrew Refreshed' brew update
        needs_refresh=true step 'Update Homebrew packages' 'Homebrew Packages Updated' brew upgrade --yes
    fi
    if selected npm && has npm; then
        step 'Update global NPM packages' 'All Global NPM Packages Updated' npm update --global
    fi
    if selected skills && has npx; then
        step 'Update AI skills' 'AI Skills Updated' npx --yes skills update -g -p --discover
    fi
    if selected pipx && has pipx; then
        step 'Update user pipx apps' 'User pipx Apps Updated' pipx upgrade-all
        step 'Check system-wide pipx apps for updates' 'System-wide pipx Check Complete' global_pipx
    fi
    if selected docker && has docker; then
        step 'Check running Docker containers for updates' 'Docker Update Check Complete' update_docker
        step 'Pull updates for Docker images' 'Docker Images Updated' update_docker_images
    fi
    if [ "$platform" = Darwin ]; then
        if [ "$install_mas" = true ]; then
            step 'Install the Mac App Store CLI' 'Mac App Store CLI Installed' brew install mas
        fi
        if [ "$install_mas" = true ] || { selected mas && has mas; }; then
            step 'Check for Mac App Store updates' 'Mac App Store Update Check Complete' mas outdated
        fi
        if selected macports && [ -x /opt/local/bin/port ]; then
            step 'Refresh MacPorts' 'MacPorts Refreshed' sudo /opt/local/bin/port selfupdate
            needs_refresh=true step 'Update MacPorts packages' 'MacPorts Packages Updated' sudo /opt/local/bin/port upgrade outdated
        fi
        for pkgin in /opt/pkg/bin/pkgin /usr/pkg/bin/pkgin; do
            if selected pkgsrc && [ -x "$pkgin" ]; then
                step 'Refresh pkgsrc package lists' 'pkgsrc Package Lists Refreshed' sudo "$pkgin" update
                needs_refresh=true step 'Update pkgsrc packages' 'pkgsrc Packages Updated' sudo "$pkgin" upgrade
            fi
        done
        if selected macos; then
            step 'Install macOS software updates' 'macOS Software Update Complete' /usr/sbin/softwareupdate --install --all
        fi
    fi
}

printf '%sUpdater%s\n' "$accent" "$reset"
if [ "$platform" = Darwin ] && selected mas && ! has mas && has brew && [ -t 0 ]; then
    printf 'Install mas with Homebrew to check for Mac App Store updates? [y/N] '
    if read -r answer; then
        case "$answer" in [yY]|[yY][eE][sS]) install_mas=true ;; esac
    fi
fi
steps
if [ "$total" -eq 0 ]; then
    if [ "${filter_active:-false}" = true ]; then
        echo 'Updater: no selected update steps available' >&2
        exit 1
    fi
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
