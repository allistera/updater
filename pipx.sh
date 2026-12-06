global_pipx() (
    if ! pipx upgrade-all --help 2>/dev/null | grep -q -e --global; then
        echo 'Skipping the system-wide pipx upgrade because this pipx does not support --global.'
        return 0
    fi
    diagnostic=$(mktemp) || return 1
    trap 'rm -f "$diagnostic"' EXIT
    # Stream stderr while keeping a copy, to distinguish a permissions failure
    # from other errors. The exit status travels through descriptor 4 because
    # POSIX sh cannot report the status of the left side of a pipeline.
    exec 3>&1
    status=$({ { if pipx upgrade-all --global 2>&1 >&3 3>&- 4>&-; then echo 0 >&4; else echo $? >&4; fi; } | tee "$diagnostic" >&2 4>&-; } 4>&1)
    exec 3>&-
    if [ "$status" = 0 ]; then
        return 0
    fi
    if [ "$(id -u)" = 0 ] || ! grep -Eiq 'permission denied|run pipx with sudo' "$diagnostic"; then
        return "$status"
    fi
    echo 'Retrying the system-wide pipx upgrade with sudo.' >&2
    set -- "$(command -v pipx)" upgrade-all --global
    if [ "${PIPX_GLOBAL_HOME+x}" ]; then set -- "PIPX_GLOBAL_HOME=$PIPX_GLOBAL_HOME" "$@"; fi
    if [ "${PIPX_GLOBAL_BIN_DIR+x}" ]; then set -- "PIPX_GLOBAL_BIN_DIR=$PIPX_GLOBAL_BIN_DIR" "$@"; fi
    if [ "${PIPX_GLOBAL_MAN_DIR+x}" ]; then set -- "PIPX_GLOBAL_MAN_DIR=$PIPX_GLOBAL_MAN_DIR" "$@"; fi
    sudo "$@"
)
