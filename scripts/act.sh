#!/usr/bin/env bash
set -euo pipefail

image=catthehacker/ubuntu@sha256:6a02a73c40afee2b08159858a4c57fc1977da4c6f53a2e9b807f7677f16616f1
# Resolve the active context before act runs with an empty HOME.
if [[ -n ${DOCKER_CONTEXT:-} || -z ${DOCKER_HOST:-} ]]; then
    DOCKER_HOST=$(docker context inspect --format '{{.Endpoints.docker.Host}}')
fi
unset DOCKER_CONTEXT
export DOCKER_HOST
[[ $DOCKER_HOST == unix://* ]] || { echo 'Select a local Docker Unix socket' >&2; exit 1; }
engine=$(docker info --format '{{.OSType}}/{{.Architecture}}')
case "$engine" in
    linux/amd64|linux/x86_64) platform=linux/amd64 ;;
    linux/arm64|linux/aarch64) platform=linux/arm64 ;;
    *) echo "Unsupported Docker engine: $engine" >&2; exit 1 ;;
esac
if [[ ${1:-} == --prepare ]]; then
    exec docker pull --platform "$platform" "$image"
fi
command -v act >/dev/null || { echo 'Run bash scripts/install.sh --with-act first' >&2; exit 1; }

git_local() {
    git -c commit.gpgSign=false -c tag.gpgSign=false -c push.gpgSign=false "$@"
}
sha=$(git_local rev-parse HEAD)
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
mkdir "$tmp/home"
git_local clone -q --no-hardlinks . "$tmp/repo"
cd "$tmp/repo"
git_local checkout -q --detach "$sha"
git_local remote set-url origin https://github.com/skosovsky/guardy.git
# Keep the isolated HOME. Allow unauthenticated network proxies in Cloud.
host_env=(HOME="$tmp/home" PATH="$PATH" DOCKER_HOST="$DOCKER_HOST")
cache="${XDG_CACHE_HOME:-$HOME/.cache}/guardy/act/$platform"
options=(--container-architecture "$platform" --cache-server-path "$cache/jobs" --action-cache-path "$cache/actions")
if [[ $(uname -s) == Linux ]]; then
    # With host networking, the job reaches act's cache on loopback.
    options+=(--network host --cache-server-addr 127.0.0.1
              --env NO_PROXY=localhost,127.0.0.1 --env no_proxy=localhost,127.0.0.1)
fi
for name in HTTPS_PROXY HTTP_PROXY https_proxy http_proxy; do
    value=${!name:-}
    if [[ $value =~ ^https?://[a-zA-Z0-9._-]+(:[0-9]+)?/?$ ]]; then
        host_env+=("$name=$value")
        options+=(--env "$name=$value")
    fi
done
if [[ ${SSL_CERT_FILE:-} == /etc/ssl/certs/ca-certificates.crt && -f $SSL_CERT_FILE ]]; then
    options+=(--container-options "-v $SSL_CERT_FILE:$SSL_CERT_FILE:ro" --env "NODE_EXTRA_CA_CERTS=$SSL_CERT_FILE")
fi
result=0
for event in pull_request main tag; do
    trigger=push
    case "$event" in
        pull_request)
            trigger=pull_request
            payload='"action":"opened","number":1,"pull_request":{"base":{"ref":"main"},"head":{"ref":"task/0047","sha":"'"$sha"'"}}'
            ;;
        main) payload='"ref":"refs/heads/main"' ;;
        tag) payload='"ref":"refs/tags/v0.0.0-local"' ;;
    esac
    printf '{"repository":{"full_name":"skosovsky/guardy","default_branch":"main"},"after":"%s",%s}\n' "$sha" "$payload" > "$tmp/event.json"
    code=0
    env -i "${host_env[@]}" \
        act "$trigger" --env GIT_CONFIG_COUNT=3 --env GIT_CONFIG_KEY_0=commit.gpgSign --env GIT_CONFIG_VALUE_0=false \
        --env GIT_CONFIG_KEY_1=tag.gpgSign --env GIT_CONFIG_VALUE_1=false \
        --env GIT_CONFIG_KEY_2=push.gpgSign --env GIT_CONFIG_VALUE_2=false --env GIT_ALLOW_PROTOCOL=https:file \
        -W .github/workflows/ci.yml -e "$tmp/event.json" \
        -P "ubuntu-latest=$image" "${options[@]}" --matrix os:ubuntu-latest \
        --container-daemon-socket - --pull=false --env-file /dev/null --input-file /dev/null \
        --secret-file /dev/null --var-file /dev/null || code=$?
    echo "$sha check ubuntu-latest $event exit=$code"
    if (( code != 0 )); then result=$code; fi
done
exit "$result"
