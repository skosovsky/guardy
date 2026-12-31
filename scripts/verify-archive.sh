#!/usr/bin/env bash
set -euo pipefail
if command -v sha256sum >/dev/null; then
    digest=$(sha256sum < "$1")
else
    digest=$(shasum -a 256 < "$1")
fi
[[ ${digest%% *} == "$2" ]] || { echo "SHA-256 mismatch: $1" >&2; exit 1; }
