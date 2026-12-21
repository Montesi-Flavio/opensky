#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

out_dir="${1:-${TMPDIR:-/tmp}/icode-dive-desktop-go-build}"
mkdir -p "$out_dir"

targets=(
  darwin/amd64
  darwin/arm64
  windows/amd64
  windows/arm64
  linux/amd64
  linux/arm64
)

commands=(
  dive-probe
  icode-dive
)

for target in "${targets[@]}"; do
  goos="${target%/*}"
  goarch="${target#*/}"
  ext=""
  if [ "$goos" = "windows" ]; then
    ext=".exe"
  fi
  for command in "${commands[@]}"; do
    echo "building $command $goos/$goarch"
    CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath \
      -o "$out_dir/$command-$goos-$goarch$ext" "./cmd/$command"
  done
done

echo "built ${#commands[@]} commands x ${#targets[@]} targets in $out_dir"
ls -lh "$out_dir"
