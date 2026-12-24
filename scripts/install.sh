#!/usr/bin/env bash
set -euo pipefail

REPO="kangu/CouchFusion"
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
    *)        log "Unsupported operating system: ${uname_out}"; exit 1 ;;
  esac
}

detect_arch() {
  local arch
  arch="$(uname -m)"
  case "${arch}" in
    x86_64) echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *) log "Unsupported architecture: ${arch}"; exit 1 ;;
  esac
}

fetch_latest_version() {
  # GitHub can return compact or indented JSON. Consume the full response
  # under pipefail and let main validate the tag before building a URL.
  curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" \
    | tr '\n' ' ' \
    | awk -F '"' '{
        for (i = 2; i + 2 <= NF; i++) {
          if ($i == "tag_name" && $(i + 1) ~ /^[[:space:]]*:[[:space:]]*$/) {
            print $(i + 2)
            exit
          }
        }
      }'
}

main() {
  local version os arch asset base archive_path binary_path shell_rc number stable rc expected actual

  os="$(detect_os)"
  arch="$(detect_arch)"

  version="${COUCHFUSION_VERSION:-}"
  if [[ -z "${version}" ]]; then
    log "Discovering latest release..."
    version="$(fetch_latest_version)"
  fi

  if [[ -z "${version}" ]]; then
    log "Unable to determine release version. Set COUCHFUSION_VERSION and retry."
    exit 1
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
  base="https://github.com/${REPO}/releases/download/${version}"
  log "Installing ${BINARY_NAME} ${version} for ${os}/${arch}"

  mkdir -p "${INSTALL_DIR}"
  tmp="$(mktemp -d "$INSTALL_DIR/.install.XXXXXXXX")"
  trap 'rm -rf "$tmp"' EXIT
  archive_path="$tmp/$asset"
  curl -fsSL "$base/$asset" -o "$archive_path"
  if [[ $version =~ $rc ]]; then
    curl -fsSL "$base/SHA256SUMS" -o "$tmp/SHA256SUMS"
    expected=$(awk -v asset="$asset" '$2 == asset { print $1 }' "$tmp/SHA256SUMS")
    if command -v sha256sum >/dev/null; then
      actual=$(sha256sum < "$archive_path")
    else
      actual=$(shasum -a 256 < "$archive_path")
    fi
    [[ $expected =~ ^[0-9a-f]{64}$ && $expected == "${actual%% *}" ]] || { log "Checksum mismatch for $asset."; exit 1; }
  fi

  tar -xOzf "$archive_path" "$BINARY_NAME" > "$tmp/$BINARY_NAME"
  [[ -s "$tmp/$BINARY_NAME" ]] || { log "Missing $BINARY_NAME."; exit 1; }
  if [[ $version =~ $rc ]] && ! LC_ALL=C grep -aFq "CouchFusion[$version]" "$tmp/$BINARY_NAME"; then
    log "The downloaded launcher does not match $version."
    exit 1
  fi
  chmod 755 "$tmp/$BINARY_NAME"
  mv -f "$tmp/$BINARY_NAME" "$INSTALL_DIR/$BINARY_NAME"

  binary_path="${INSTALL_DIR}/${BINARY_NAME}"
  log "Binary installed to ${binary_path}"

  if ! command -v "${BINARY_NAME}" >/dev/null 2>&1; then
    shell_rc="$(resolve_shell_rc "${os}")"

    mkdir -p "$(dirname "${shell_rc}")"

    # Keep HOME and PATH literal until the user's next shell reads the profile.
    if ! grep -Fq -e "$INSTALL_DIR" -e "\$HOME/.couchfusion/bin" "$shell_rc" 2>/dev/null; then
      if [[ "${shell_rc}" == *"config.fish" ]]; then
        echo "set -gx PATH \"\$HOME/.couchfusion/bin\" \$PATH" >> "${shell_rc}"
      else
        echo "export PATH=\"\$HOME/.couchfusion/bin:\$PATH\"" >> "${shell_rc}"
      fi
      log "Added ${INSTALL_DIR} to PATH in ${shell_rc}"
    fi
  fi

  log "Done! Restart your shell or source your profile to use ${BINARY_NAME}."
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
