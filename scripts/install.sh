#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
grep -qxF 'module github.com/skosovsky/guardy' go.mod
[[ $# == 0 || ( $# == 1 && $1 == --with-act ) ]] || { echo 'Usage: bash scripts/install.sh [--with-act]' >&2; exit 2; }
export GIT_TERMINAL_PROMPT=0 GOWORK=off GOTOOLCHAIN=local GOENV=off CGO_ENABLED=1
unset GOFLAGS
bash scripts/setup.sh
make modules
make check
if [[ ${1:-} == --with-act ]]; then
    bash scripts/setup-act.sh
    bash scripts/act.sh --prepare
fi
