#!/usr/bin/env bash
set -euo pipefail

RELEASES="https://github.com/kangu/CouchFusion/releases"
INSTALL_DIR="${HOME}/.couchfusion/bin"
BINARY_NAME="couchfusion"

log() {
  echo "[couchfusion installer] $*"
}

detect_os() {
  local uname_out
  uname_out="$(uname -s)"
  case "${uname_out}" in
    Linux*)   echo "linux" ;;
    Darwin*)  echo "darwin" ;;
    *)        log "Unsupported operating system: ${uname_out}. Use install.ps1 on Windows." >&2; exit 1 ;;
  esac
}

detect_arch() {
  local arch
  arch="$(uname -m)"
  # A shell running under Rosetta reports x86_64 on Apple silicon.
  if [[ $1 == darwin && $arch == x86_64 && $(sysctl -n sysctl.proc_translated 2>/dev/null) == 1 ]]; then
    arch=arm64
  fi
  case "${arch}" in
    x86_64) echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *) log "Unsupported architecture: ${arch}. Expected x86_64 or ARM64." >&2; exit 1 ;;
  esac
}

fetch_latest_version() {
  # Resolve Latest once. Both downloads must belong to this exact release.
  local url
  url=$(curl -fsSIL "$RELEASES/latest" -o /dev/null -w '%{url_effective}' \
    --proto '=https' --retry 2) || return 1
  [[ $url == "$RELEASES/tag/"* ]] || return 1
  printf '%s\n' "${url#"$RELEASES/tag/"}"
}

download() {
  if ! curl -fsSL "$1" -o "$2" --proto '=https' --retry 2; then
    log "Could not download $1. Check the release assets and retry." >&2
    exit 1
  fi
}

main() {
  local version os arch asset base archive_path binary_path shell_rc number stable rc expected actual

  os="$(detect_os)"
  arch="$(detect_arch "$os")"

  version="${COUCHFUSION_VERSION:-}"
  if [[ -z "${version}" ]]; then
    log "Discovering latest release..."
    if ! version=$(fetch_latest_version); then
      log "Could not resolve $RELEASES/latest. Check GitHub or set COUCHFUSION_VERSION." >&2
      exit 1
    fi
  fi

  # Older stable tags lack both a v prefix and a checksum manifest.
  number='(0|[1-9][0-9]*)'
  stable="^v?${number}[.]${number}[.]${number}$"
  rc="^v${number}[.]${number}[.]${number}-rc[.]${number}$"
  if [[ ! $version =~ $stable && ( -z ${COUCHFUSION_VERSION:-} || ! $version =~ $rc ) ]]; then
    log "Use a stable release or pin vX.Y.Z-rc.N explicitly."
    exit 1
  fi
  asset="${BINARY_NAME}_${os}_${arch}.tar.gz"
  base="$RELEASES/download/$version"
  log "Installing ${BINARY_NAME} ${version} for ${os}/${arch}"

  mkdir -p "${INSTALL_DIR}"
  tmp="$(mktemp -d "$INSTALL_DIR/.install.XXXXXXXX")"
  trap 'rm -rf "$tmp"' EXIT
  archive_path="$tmp/$asset"
  download "$base/$asset" "$archive_path"
  if [[ $version == v* ]]; then
    download "$base/SHA256SUMS" "$tmp/SHA256SUMS"
    expected=$(awk -v asset="$asset" '$2 == asset { print $1 }' "$tmp/SHA256SUMS")
    if command -v sha256sum >/dev/null; then
      actual=$(sha256sum < "$archive_path")
    elif command -v shasum >/dev/null; then
      actual=$(shasum -a 256 < "$archive_path")
    else
      log "Install sha256sum or shasum to verify $asset." >&2
      exit 1
    fi
    [[ $expected =~ ^[0-9a-f]{64}$ && $expected == "${actual%% *}" ]] || { log "Checksum mismatch for $asset."; exit 1; }
    log "Verified SHA-256 for $asset."
  else
    log "Legacy release $version has no required checksum manifest."
  fi

  tar -xOzf "$archive_path" "$BINARY_NAME" > "$tmp/$BINARY_NAME"
  [[ -s "$tmp/$BINARY_NAME" ]] || { log "Missing $BINARY_NAME."; exit 1; }
  if [[ $version == v* ]] && ! LC_ALL=C grep -aFq "CouchFusion[$version]" "$tmp/$BINARY_NAME"; then
    log "The downloaded launcher does not match $version."
    exit 1
  fi
  chmod 755 "$tmp/$BINARY_NAME"
  mv -f "$tmp/$BINARY_NAME" "$INSTALL_DIR/$BINARY_NAME"

  binary_path="${INSTALL_DIR}/${BINARY_NAME}"
  log "Binary installed to ${binary_path}"

  if [[ ${COUCHFUSION_SKIP_PATH:-} != 1 && :$PATH: != *":$INSTALL_DIR:"* ]]; then
    shell_rc="$(resolve_shell_rc "${os}")"

    mkdir -p "$(dirname "${shell_rc}")"

    # Keep HOME and PATH literal until the user's next shell reads the profile.
    if ! grep -Fq -e "$INSTALL_DIR" -e "\$HOME/.couchfusion/bin" "$shell_rc" 2>/dev/null; then
      # The last command in an existing profile may have no terminating newline.
      if [[ -s $shell_rc ]]; then printf '\n' >> "$shell_rc"; fi
      if [[ "${shell_rc}" == *"config.fish" ]]; then
        echo "set -gx PATH \"\$HOME/.couchfusion/bin\" \$PATH" >> "${shell_rc}"
      else
        echo "export PATH=\"\$HOME/.couchfusion/bin:\$PATH\"" >> "${shell_rc}"
      fi
      log "Added ${INSTALL_DIR} to PATH in ${shell_rc}"
    fi
  fi

  log 'Run now with "$HOME/.couchfusion/bin/couchfusion"'
}

resolve_shell_rc() {
  local os="$1"
  local shell_name

  shell_name="$(basename "${SHELL:-}")"

  case "${shell_name}" in
    zsh)
      if [[ "${os}" == "darwin" ]]; then
        echo "${HOME}/.zprofile"
      else
        echo "${HOME}/.zshrc"
      fi
      ;;
    bash)
      if [[ "${os}" == "darwin" ]]; then
        echo "${HOME}/.bash_profile"
      else
        echo "${HOME}/.bashrc"
      fi
      ;;
    fish)
      echo "${HOME}/.config/fish/config.fish"
      ;;
    *)
      echo "${HOME}/.profile"
      ;;
  esac
}

main "$@"
