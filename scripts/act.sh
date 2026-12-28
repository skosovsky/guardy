#!/usr/bin/env bash
set -euo pipefail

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
image=catthehacker/ubuntu@sha256:6a02a73c40afee2b08159858a4c57fc1977da4c6f53a2e9b807f7677f16616f1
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
    env -i HOME="$tmp/home" PATH="$PATH" DOCKER_HOST="${DOCKER_HOST:-unix:///var/run/docker.sock}" \
        act "$trigger" --env GIT_CONFIG_COUNT=3 --env GIT_CONFIG_KEY_0=commit.gpgSign --env GIT_CONFIG_VALUE_0=false \
        --env GIT_CONFIG_KEY_1=tag.gpgSign --env GIT_CONFIG_VALUE_1=false \
        --env GIT_CONFIG_KEY_2=push.gpgSign --env GIT_CONFIG_VALUE_2=false --env GIT_ALLOW_PROTOCOL=https:file \
        -W .github/workflows/ci.yml -e "$tmp/event.json" \
        -P "ubuntu-latest=$image" --container-architecture linux/arm64 --matrix os:ubuntu-latest \
        --container-daemon-socket - --pull=false --env-file /dev/null --input-file /dev/null \
        --secret-file /dev/null --var-file /dev/null || code=$?
    echo "$sha check ubuntu-latest $event exit=$code"
    if (( code != 0 )); then result=$code; fi
done
exit "$result"
