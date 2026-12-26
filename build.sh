#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"
source scripts/release/stage.sh
label=$("$stage/check" label "$@")
stamp=$("$stage/check" stamp "$label")
echo "Building CouchFusion $label"
command -v bun >/dev/null 2>&1 || { echo "Bun is required to build the embedded UI." >&2; exit 1; }

bun test ./internal/sitebuild/starter/build-policy/policy.test.mjs

(
  cd web
  bun install --frozen-lockfile
  bun run test:run
  bun run typecheck
  bun run generate
)

public=web/.output/public
grep -Fq "CouchFusion Workbench" "$public/index.html" || { echo "Missing generated workbench." >&2; exit 1; }
if [[ -n $(find "$public" ! -type f ! -type d -print) ]]; then
  echo "The generated workbench must contain only regular files and directories." >&2
  exit 1
fi
cp -R "$public" "$stage/assets"
replace_output "$stage/assets" internal/web/dist
go test ./... -count=1

build_target() {
  local system=$1 arch=$2 output="$stage/build/$3/$4"
  if [[ -L build || -L "build/$3" || -d "build/$3/$4" ]]; then
    echo "Expected a local build directory and a file target for $system/$arch." >&2
    exit 1
  fi
  mkdir -p "$(dirname "$output")" "build/$3"
  CGO_ENABLED=0 GOOS="$system" GOARCH="$arch" go build -mod=readonly -trimpath \
    -ldflags "-X=github.com/nuxt-apps/couchfusion/internal/cli.versionStamp=$stamp" -o "$output" .
  "$stage/check" verify "$label" "$system" "$arch" "$output"
  echo "Verified $system/$arch for $label"
}

install_target() {
  # Older installs may keep a pre-switch binary alongside the generated files.
  mv -f "$stage/build/$3/$4" "build/$3/$4"
}

targets build_target
targets install_target
