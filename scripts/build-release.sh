#!/usr/bin/env bash
set -euo pipefail

# Cross-compile memoryhub binaries for personal macOS & Linux (Lighthouse) distribution.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
OUT_DIR="${OUT_DIR:-${REPO_ROOT}/dist}"

mkdir -p "$OUT_DIR"

targets=(
  "darwin/arm64"
  "darwin/amd64"
  "linux/amd64"
  "linux/arm64"
)

for target in "${targets[@]}"; do
  os="${target%/*}"
  arch="${target#*/}"
  out="${OUT_DIR}/memoryhub-${os}-${arch}"
  printf 'Building %s -> %s\n' "$target" "$out"
  (cd "$REPO_ROOT" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$out" ./cmd/memoryhub)
done

cp "${SCRIPT_DIR}/install.sh" "${OUT_DIR}/install.sh"
chmod +x "${OUT_DIR}/install.sh"
printf 'Release artifacts ready in %s\n' "$OUT_DIR"
