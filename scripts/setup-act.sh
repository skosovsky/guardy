#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
bin="${XDG_CACHE_HOME:-$HOME/.cache}/guardy/1.27.5/bin"
mkdir -p "$bin"
if [[ $("$bin/act" --version 2>/dev/null || true) == 'act version 0.2.97' ]]; then
    exit 0
fi
os=$(uname -s)
arch=$(uname -m)
if [[ $arch == aarch64 ]]; then arch=arm64; fi
case "$os/$arch" in
    Linux/x86_64) sha=67b4976a56f33ea7870b798912e738ec44eef38e7578ae7b532f2def1c73a5ad ;;
    Linux/arm64) sha=44d48e3d4a6409053fdec6fc6518322467d79a2d5be8f72c021b0421e2ac113d ;;
    Darwin/x86_64) sha=cba9cf071f69c47b2fef60a4c735002b6cbd416533920406f72eac0cf7ffec3a ;;
    Darwin/arm64) sha=6dbb1ef34a7e34bb1ee0db188d1682ea35b82d9d9012626497f6c659e55a7cb5 ;;
    *) echo "Unsupported act platform: $os/$arch" >&2; exit 1 ;;
esac
stage=$(mktemp -d "$bin/act.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
curl -fsSL --retry 3 "https://github.com/nektos/act/releases/download/v0.2.97/act_${os}_${arch}.tar.gz" -o "$stage/act.tgz"
bash scripts/verify-archive.sh "$stage/act.tgz" "$sha"
tar -xzf "$stage/act.tgz" -C "$stage" act
mv "$stage/act" "$bin/act"
"$bin/act" --version
