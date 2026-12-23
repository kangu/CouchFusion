#!/usr/bin/env bash
# Check the same archive layout the host installer reads, without running it.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
WORK=$(mktemp -d)
trap 'rm -rf "${WORK:?}"' EXIT
cd "$WORK"
export CF_GO_DIST="$WORK/bundles"

if CF_GO_ARCH=unsupported "$ROOT/server/release-go.sh" >/dev/null 2>&1; then
  echo "unexpected architecture accepted" >&2
  exit 1
fi

for arch in amd64 arm64; do
  CF_GO_ARCH=$arch "$ROOT/server/release-go.sh"
  archives=("$CF_GO_DIST"/couchfusion-server-go-*-linux-"$arch".tar.zst)
  [[ ${#archives[@]} == 1 && -f ${archives[0]} ]]
  archive=$(basename "${archives[0]}")
  (
    cd "$CF_GO_DIST"
    if command -v sha256sum >/dev/null; then
      sha256sum -c "$archive.sha256"
    else
      shasum -a 256 -c "$archive.sha256"
    fi
  )
  rel=${archive#couchfusion-server-}
  rel=${rel%.tar.zst}
  mkdir "$arch"
  tar --zstd -xf "$CF_GO_DIST/$archive" -C "$arch"
  root="$arch/couchfusion-$rel"
  test -x "$root/couchfusion-server"
  test -f "$root/web/index.html"
  diff -qr "$ROOT/internal/web/dist" "$root/web"
  test -z "$(find "$arch" -type f ! -path "$root/web/*" ! -path "$root/couchfusion-server" -print)"
  test -z "$(find "$arch" -type l -print)"
  if [[ $(go env GOHOSTOS) == linux && $(go env GOHOSTARCH) == "$arch" ]]; then
    [[ $("$root/couchfusion-server" --version) == "couchfusion-server $rel" ]]
  fi
  echo "Verified $rel"
done
