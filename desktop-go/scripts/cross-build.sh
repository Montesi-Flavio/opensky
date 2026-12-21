#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

out_dir="${1:-${TMPDIR:-/tmp}/icode-dive-probe-build}"
mkdir -p "$out_dir"

targets=(
  darwin/amd64
  darwin/arm64
  windows/amd64
  windows/arm64
  linux/amd64
  linux/arm64
)

for target in "${targets[@]}"; do
  goos="${target%/*}"
  goarch="${target#*/}"
  ext=""
  if [ "$goos" = "windows" ]; then
    ext=".exe"
  fi
  echo "building $goos/$goarch"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath \
    -o "$out_dir/dive-probe-$goos-$goarch$ext" ./cmd/dive-probe
done

echo "built ${#targets[@]} targets in $out_dir"
ls -lh "$out_dir"
