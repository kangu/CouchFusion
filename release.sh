#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "Usage: $0 vX.Y.Z[-rc.N]" >&2
  exit 1
fi

cd "$(dirname "${BASH_SOURCE[0]}")"
source scripts/release/stage.sh
label=$("$stage/check" label "$1")
mkdir "$stage/dist"

package_target() {
  local system=$1 arch=$2 dir="build/$3" name=$4 archive
  archive="$stage/dist/couchfusion_${system}_${arch}"
  "$stage/check" verify "$label" "$system" "$arch" "$dir/$name"
  if [[ $system == windows ]]; then
    (cd "$dir" && zip -q "$archive.zip" "$name")
    unzip -p "$archive.zip" "$name" | cmp - "$dir/$name"
  else
    COPYFILE_DISABLE=1 tar -czf "$archive.tar.gz" -C "$dir" "$name"
    tar -xOzf "$archive.tar.gz" "$name" | cmp - "$dir/$name"
  fi
}

targets package_target
(
  cd "$stage/dist"
  if command -v sha256sum >/dev/null; then
    sha256sum couchfusion_*.tar.gz couchfusion_*.zip > SHA256SUMS
    sha256sum -c SHA256SUMS
  else
    shasum -a 256 couchfusion_*.tar.gz couchfusion_*.zip > SHA256SUMS
    shasum -a 256 -c SHA256SUMS
  fi
)
replace_output "$stage/dist" dist
echo "Release artifacts staged in dist/ for $label"
