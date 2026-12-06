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
    case "$1" in
        global_pipx) label='pipx upgrade-all --global' ;;
        update_docker) label='Update running Docker containers' ;;
        *) label="$*" ;;
    esac
    marker="[$index/$total]"
    if [ "$mas_install_failed" = true ] && [ "$label" = 'mas outdated' ]; then
        printf '\n%s %s skipped because installation failed\n' "$marker" "$label"
        return 0
    fi
    printf '\n%s %s\n' "$marker" "$label"
    if "$@"; then
        printf '%s%s%s %s passed\n' "$green" "$marker" "$reset" "$label"
    else
        status=$?
        printf '%s%s%s %s failed (exit %s)\n' "$red" "$marker" "$reset" "$label" "$status"
        if [ "$label" = 'brew install mas' ]; then mas_install_failed=true; fi
        failed=$((failed + 1))
    fi
}

# Keep this list in step with update() in main.go; TestLocalAndRemoteParity
# compares the two. It runs twice: once to count the steps, once to run them.
steps() {
    if has apt-get; then
        step sudo apt-get update
        step sudo apt-get upgrade -y
    fi
    if has brew; then
        step brew update
        step brew upgrade
    fi
    if has npm; then
        step npm update --global
    fi
    if has pipx; then
        step pipx upgrade-all
        step global_pipx
    fi
    if has docker; then
        step update_docker
    fi
    if [ "$platform" = Darwin ]; then
        if [ "$install_mas" = true ]; then
            step brew install mas
        fi
        if [ "$install_mas" = true ] || has mas; then
            step mas outdated
        fi
        if [ -x /opt/local/bin/port ]; then
            step sudo /opt/local/bin/port selfupdate
            step sudo /opt/local/bin/port upgrade outdated
        fi
        for pkgin in /opt/pkg/bin/pkgin /usr/pkg/bin/pkgin; do
            if [ -x "$pkgin" ]; then
                step sudo "$pkgin" update
                step sudo "$pkgin" upgrade
            fi
        done
        step /usr/sbin/softwareupdate --install --all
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
