#!/usr/bin/env bash
set -euo pipefail

# memoryhub installer (macOS & Linux)
# Installs:
#   1. memoryhub binary -> ${INSTALL_DIR:-$HOME/.local/bin}/memoryhub
#   2. syncthing binary (if not already present) -> ${MEMORYHUB_HOME:-$HOME/.memoryhub}/.internal/bin/syncthing
#
# Optional environment variables:
#   INSTALL_DIR               Target directory for memoryhub CLI (default: $HOME/.local/bin)
#   MEMORYHUB_HOME            memoryHub home directory (default: $HOME/.memoryhub)
#   MEMORYHUB_BIN             Prebuilt memoryhub binary path (if omitted, builds from repo source or downloads release)
#   MEMORYHUB_VERSION         Release tag to download when not building from source (default: latest)
#   MEMORYHUB_RELEASE_URL     Base URL override for memoryhub release binaries
#   SYNCTHING_VERSION         Syncthing version to download (default: v1.28.1)
#   SYNCTHING_BASE_URL        Base download URL override (useful for private mirrors)
#   SKIP_SYNCTHING            Set to 1 to skip syncthing installation

INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"
MEMORYHUB_HOME="${MEMORYHUB_HOME:-$HOME/.memoryhub}"
MANAGED_BIN_DIR="${MEMORYHUB_HOME}/.internal/bin"
MEMORYHUB_VERSION="${MEMORYHUB_VERSION:-latest}"
if [[ "$MEMORYHUB_VERSION" == "latest" ]]; then
  MEMORYHUB_RELEASE_URL="${MEMORYHUB_RELEASE_URL:-https://github.com/DM-111/memoryHub/releases/latest/download}"
else
  MEMORYHUB_RELEASE_URL="${MEMORYHUB_RELEASE_URL:-https://github.com/DM-111/memoryHub/releases/download/${MEMORYHUB_VERSION}}"
fi
SYNCTHING_VERSION="${SYNCTHING_VERSION:-v1.28.1}"
SYNCTHING_BASE_URL="${SYNCTHING_BASE_URL:-https://github.com/syncthing/syncthing/releases/download/${SYNCTHING_VERSION}}"

log() {
  printf '[memoryhub-install] %s\n' "$*"
}

die() {
  printf '[memoryhub-install] ERROR: %s\n' "$*" >&2
  exit 1
}

detect_platform() {
  local raw_os raw_arch
  raw_os="$(uname -s)"
  raw_arch="$(uname -m)"

  case "$raw_os" in
    Darwin) OS="macos"; GOOS_TARGET="darwin" ;;
    Linux)  OS="linux"; GOOS_TARGET="linux" ;;
    *)      die "Unsupported OS: $raw_os" ;;
  esac

  case "$raw_arch" in
    x86_64|amd64)  ARCH="amd64" ;;
    arm64|aarch64) ARCH="arm64" ;;
    *)             die "Unsupported architecture: $raw_arch" ;;
  esac
}

install_memoryhub() {
  mkdir -p "$INSTALL_DIR"
  local target="${INSTALL_DIR}/memoryhub"

  if [[ -n "${MEMORYHUB_BIN:-}" ]]; then
    [[ -f "$MEMORYHUB_BIN" ]] || die "MEMORYHUB_BIN not found: $MEMORYHUB_BIN"
    if [[ ! ( -e "$target" && "$MEMORYHUB_BIN" -ef "$target" ) ]]; then
      cp "$MEMORYHUB_BIN" "$target"
    fi
    chmod +x "$target"
    log "Installed prebuilt memoryhub -> $target"
    return
  fi

  local script_src="${BASH_SOURCE[0]:-}"
  if [[ -n "$script_src" && -f "$script_src" ]]; then
    local script_dir repo_root
    script_dir="$(cd "$(dirname "$script_src")" && pwd)"
    repo_root="$(cd "${script_dir}/.." && pwd)"

    if [[ -f "${repo_root}/go.mod" ]] && command -v go >/dev/null 2>&1; then
      log "Building memoryhub from source (${repo_root})..."
      (cd "$repo_root" && go build -o "$target" ./cmd/memoryhub)
      chmod +x "$target"
      log "Built and installed memoryhub -> $target"
      return
    fi
  fi

  local asset="memoryhub-${GOOS_TARGET}-${ARCH}"
  local url="${MEMORYHUB_RELEASE_URL}/${asset}"
  log "Downloading ${asset} (${MEMORYHUB_VERSION})..."
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 3 --connect-timeout 15 -o "$target" "$url" \
      || die "Failed to download ${url}. Set MEMORYHUB_BIN=/path/to/${asset} or MEMORYHUB_RELEASE_URL to retry."
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$target" "$url" \
      || die "Failed to download ${url}. Set MEMORYHUB_BIN=/path/to/${asset} or MEMORYHUB_RELEASE_URL to retry."
  else
    die "Neither curl nor wget is available to download memoryhub."
  fi
  chmod +x "$target"
  log "Installed memoryhub -> $target"
}

install_syncthing() {
  if [[ "${SKIP_SYNCTHING:-0}" == "1" ]]; then
    log "Skipping syncthing installation (SKIP_SYNCTHING=1)."
    return
  fi

  local managed="${MANAGED_BIN_DIR}/syncthing"
  if [[ -x "$managed" ]]; then
    log "Managed syncthing already installed: $managed"
    return
  fi

  if command -v syncthing >/dev/null 2>&1; then
    log "Found system syncthing in PATH: $(command -v syncthing)"
    return
  fi

  mkdir -p "$MANAGED_BIN_DIR"
  local tmp_dir archive_name ext url
  tmp_dir="$(mktemp -d)"

  if [[ "$OS" == "macos" ]]; then
    ext="zip"
  else
    ext="tar.gz"
  fi

  archive_name="syncthing-${OS}-${ARCH}-${SYNCTHING_VERSION}.${ext}"
  url="${SYNCTHING_BASE_URL}/${archive_name}"

  log "Downloading syncthing ${SYNCTHING_VERSION} (${OS}/${ARCH})..."
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 3 --connect-timeout 15 -o "${tmp_dir}/${archive_name}" "$url" \
      || die "Failed to download ${url}. You can set SYNCTHING_BASE_URL to a mirror or install syncthing manually."
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "${tmp_dir}/${archive_name}" "$url" \
      || die "Failed to download ${url}. You can set SYNCTHING_BASE_URL to a mirror or install syncthing manually."
  else
    die "Neither curl nor wget is available to download syncthing."
  fi

  if [[ "$ext" == "zip" ]]; then
    command -v unzip >/dev/null 2>&1 || die "unzip is required on macOS to extract syncthing."
    unzip -q "${tmp_dir}/${archive_name}" -d "$tmp_dir"
  else
    tar -xzf "${tmp_dir}/${archive_name}" -C "$tmp_dir"
  fi

  local extracted="${tmp_dir}/syncthing-${OS}-${ARCH}-${SYNCTHING_VERSION}/syncthing"
  if [[ ! -f "$extracted" ]]; then
    extracted="$(find "$tmp_dir" -maxdepth 2 -type f -name syncthing | head -n 1)"
  fi
  [[ -n "$extracted" && -f "$extracted" ]] || die "Could not find syncthing binary inside ${archive_name}"

  cp "$extracted" "$managed"
  chmod +x "$managed"
  rm -rf "$tmp_dir"
  log "Installed managed syncthing -> $managed"
}

main() {
  detect_platform
  install_memoryhub
  install_syncthing

  log "Done!"
  if [[ ":$PATH:" != *":${INSTALL_DIR}:"* ]]; then
    printf '\nAdd %s to your PATH if needed:\n  export PATH="%s:$PATH"\n' "$INSTALL_DIR" "$INSTALL_DIR"
  fi
}

main "$@"
