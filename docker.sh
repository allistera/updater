# docker_ready returns 0 when the daemon answers, 1 when this user cannot
# access it, and 2 when it is unavailable.
docker_ready() {
    if diagnostic=$(docker info 2>&1 >/dev/null); then
        return 0
    fi
    printf '%s\n' "$diagnostic" >&2
    case "$diagnostic" in
        *[Pp]ermission\ denied*)
            echo 'Docker updates failed because this user cannot access the daemon.' >&2
            return 1
            ;;
    esac
    echo 'Skipping Docker updates because the daemon is unavailable.'
    return 2
}

update_docker() {
    docker_ready || return $(($? == 1))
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

update_docker_images() {
    docker_ready || return $(($? == 1))
    # Untagged images and images built locally, which have no registry
    # digest, report <none> and are skipped.
    images=$(docker image ls --digests --filter dangling=false --format '{{.Digest}} {{.Repository}}:{{.Tag}}') || return 1
    image_count=0
    image_failures=0
    while read -r digest image; do
        case "$digest $image" in
            *'<none>'* | ' ') continue ;;
        esac
        image_count=$((image_count + 1))
        old_id=$(docker image inspect --format '{{.Id}}' "$image" </dev/null) || old_id=
        if ! docker pull "$image" </dev/null; then
            image_failures=$((image_failures + 1))
            continue
        fi
        if [ "${keep_docker_images:-false}" != true ] && [ -n "$old_id" ] &&
            new_id=$(docker image inspect --format '{{.Id}}' "$image" </dev/null) && [ "$new_id" != "$old_id" ]; then
            # Removal fails while a container or another tag still uses the
            # previous image, which is then kept.
            docker image rm "$old_id" </dev/null >/dev/null 2>&1 || true
        fi
    done <<IMAGES
$images
IMAGES
    if [ "$image_count" -eq 0 ]; then
        echo 'No tagged Docker images from a registry.'
    elif [ "$image_failures" -gt 0 ]; then
        printf '%s of %s Docker images could not be pulled.\n' "$image_failures" "$image_count" >&2
        return 1
    fi
}
