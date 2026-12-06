update_docker() {
    if ! diagnostic=$(docker info 2>&1 >/dev/null); then
        printf '%s\n' "$diagnostic" >&2
        case "$diagnostic" in
            *[Pp]ermission\ denied*)
                echo 'Docker updates failed because this user cannot access the daemon.' >&2
                return 1
                ;;
        esac
        echo 'Skipping Docker updates because the daemon is unavailable.'
        return 0
    fi
    containers=$(docker ps --filter status=running --format '{{.Names}}') || return 1
    if [ -z "$containers" ]; then
        echo 'No running Docker containers.'
        return 0
    fi

    # Docker container names contain no whitespace or shell pattern characters.
    set -- $containers
    set -- --run-once "$@"
    if [ "${keep_docker_images:-false}" != true ]; then
        set -- --cleanup "$@"
    fi
    docker run --rm --label com.centurylinklabs.watchtower.enable=false \
        --mount type=bind,src=/var/run/docker.sock,dst=/var/run/docker.sock \
        nickfedor/watchtower:1.24.3@sha256:849df619799241d19611336404e47d6a1c38373b1da5210aaaa1c3abd70d4187 \
        "$@"
}
