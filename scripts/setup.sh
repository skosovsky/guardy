#!/usr/bin/env bash
# Bootstrap Debian/Ubuntu or use an existing Go installation on macOS.
set -euo pipefail
cd "$(dirname "$0")/.."
export GOWORK=off GOTOOLCHAIN=local GOENV=off GIT_TERMINAL_PROMPT=0
root="${XDG_CACHE_HOME:-$HOME/.cache}/guardy/1.27.5"
export GOBIN="$root/bin" PATH="$root/bin:$root/go/bin:$PATH"
mkdir -p "$GOBIN"
if [[ $(uname -s) == Linux ]]; then
    if ! (command -v git && command -v curl && command -v make && command -v cc &&
          command -v tar && command -v gzip && test -s /etc/ssl/certs/ca-certificates.crt &&
          python3 -c 'import sys; sys.exit(sys.version_info < (3,9))') >/dev/null; then
        admin=()
        if [[ $EUID != 0 ]]; then admin=(sudo -n); fi
        "${admin[@]}" apt-get update
        "${admin[@]}" env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
            ca-certificates curl git build-essential python3 tar gzip
    fi
    if [[ $(go env GOVERSION 2>/dev/null || true) != go1.27.5 ]]; then
        case $(uname -m) in
            x86_64) arch=amd64; sha=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91 ;;
            aarch64|arm64) arch=arm64; sha=6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb ;;
            *) echo 'Install Go 1.27.5 for this architecture first' >&2; exit 1 ;;
        esac
        stage=$(mktemp -d "$root/install.XXXXXXXX")
        trap 'rm -rf -- "$stage"' EXIT
        curl -fsSL --retry 3 "https://dl.google.com/go/go1.27.5.linux-$arch.tar.gz" -o "$stage/go.tgz"
        echo "$sha  $stage/go.tgz" | sha256sum -c -
        tar -xzf "$stage/go.tgz" -C "$stage"
        test ! -e "$root/go" || { echo "Check existing $root/go" >&2; exit 1; }
        mv "$stage/go" "$root/go"
        hash -r
    fi
fi
[[ $(go env GOVERSION) == go1.27.5 ]] || { echo 'Install Go 1.27.5 first' >&2; exit 1; }
python3 -c 'import sys; assert sys.version_info >= (3,9)'
install_tool() {
    if ! go version -m "$GOBIN/$1" 2>/dev/null | awk -v mod="$2" -v ver="$3" '
        NR==1 && $NF=="go1.27.5" {gover=1}
        $1=="mod" && $2==mod && $3==ver {ok=1}
        END {exit !(ok && gover)}'; then
        go install "$2/cmd/$1@$3"
    fi
}
install_tool golangci-lint github.com/golangci/golangci-lint/v2 v2.16.0
install_tool govulncheck golang.org/x/vuln v1.11.0
modules=$(make --no-print-directory -s modules)
while IFS= read -r module; do
    echo "[setup] $module"
    (cd "$module" && go mod download && go mod verify)
done <<< "$modules"
