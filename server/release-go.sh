#!/usr/bin/env bash
# Build the opt-in managed Go server with the same workbench as the launcher.
# The resulting archive follows packaging/*/phase1/02-release.sh.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
DIST=${CF_GO_DIST:-"$ROOT/server/dist"}
ARCH=${CF_GO_ARCH:-amd64}
case "$ARCH" in
  amd64|arm64) ;;
  *) echo "CF_GO_ARCH must be amd64 or arm64" >&2; exit 1 ;;
esac
umask 022
mkdir -p "$DIST"
DIST=$(cd "$DIST" && pwd)
cd "$ROOT"
SPA=internal/web/dist
grep -Fq "CouchFusion Workbench" "$SPA/index.html" || { echo "Run ./build.sh to refresh the workbench" >&2; exit 1; }
if [[ -n $(find "$SPA" ! -type f ! -type d -print) ]]; then
  echo "Only regular files and directories are allowed in $SPA" >&2
  exit 1
fi
REV=$(git rev-parse --short HEAD)
if [[ -n $(git status --porcelain -- cmd/couchfusion-server internal go.mod go.sum server/release-go.sh) ]]; then
  REV="$REV-dirty$(date -u +%Y%m%d%H%M%S)"
fi
REL="go-$REV-linux-$ARCH"
ARCHIVE="couchfusion-server-$REL.tar.zst"
STAGE=$(mktemp -d "$DIST/.build-go.XXXXXXXX")
trap 'rm -rf "${STAGE:?}"' EXIT
PACKAGE="$STAGE/couchfusion-$REL"
mkdir "$PACKAGE"
BIN="$PACKAGE/couchfusion-server"
CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" go build -mod=readonly -trimpath \
  -ldflags "-s -w -X main.version=$REL" -o "$BIN" ./cmd/couchfusion-server
file -b "$BIN" | grep -q 'statically linked' || { echo "Expected a static server" >&2; exit 1; }
cp -R "$SPA" "$PACKAGE/web"
chmod -R u=rwX,go=rX "$PACKAGE"
(
  cd "$STAGE"
  COPYFILE_DISABLE=1 tar --zstd -cf "$ARCHIVE" "couchfusion-$REL"
  if command -v sha256sum >/dev/null; then
    sha256sum "$ARCHIVE" > "$ARCHIVE.sha256"
  else
    shasum -a 256 "$ARCHIVE" > "$ARCHIVE.sha256"
  fi
)
mv "$STAGE/$ARCHIVE" "$STAGE/$ARCHIVE.sha256" "$DIST/"
echo "$DIST/$ARCHIVE"
