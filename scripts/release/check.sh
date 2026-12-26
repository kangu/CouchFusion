#!/usr/bin/env bash
# Linux pre-tag rehearsal. Only run with a disposable HOME, Git fixtures and CouchDB.
set -euo pipefail

cd "$(dirname "$0")/../.."
label=${1:?Expected a pinned vX.Y.Z-rc.N label}
baseline=${2:?Expected the pre-switch launcher}
case "${3:-}" in
  "") launcher_test=scripts/release/check-launch.py ;;
  --rollback) launcher_test=scripts/release/check-fallback.py ;;
  *) echo "Unexpected option. Only --rollback is supported." >&2; exit 1 ;;
esac
[[ -f "$launcher_test" ]] || { echo "Missing $launcher_test for this launch mode." >&2; exit 1; }
: "${CF_TEST_COUCHDB_PASSWORD_FILE:?Supply the disposable CouchDB admin password file}"
: "${CF_TEST_LAYERS:?Supply the pinned layers checkout}"
[[ $label == *-rc.* && -x $baseline && -r $CF_TEST_COUCHDB_PASSWORD_FILE ]] || exit 1
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export NUXT_TELEMETRY_DISABLED=1

[[ ! -L build ]] || { echo "Refusing a linked build directory." >&2; exit 1; }
mkdir -p build
retained=$(mktemp "$PWD/build/retained.XXXXXXXX")
trap 'rm -f "$retained"; rm -rf "$scratch"' EXIT
cp "$baseline" "$retained"
./build.sh "$label"
cmp "$baseline" "$retained"
go test -race ./... -count=1
go vet ./...
(cd server && cargo test --locked && cargo build --locked)
CGO_ENABLED=0 go build -trimpath -o "$scratch/managed-go" ./cmd/couchfusion-server
(
  cd web
  for suite in e2e e2e:onboarding e2e:homepage e2e:agent e2e:hmr e2e:preview; do
    bun run "$suite"
  done
)

smoke=server/tests/smoke
rust=${CARGO_TARGET_DIR:-"$PWD/server/target"}/debug/couchfusion-server
CF_SERVER_BIN="$rust" bash "$smoke/run-local.sh" "$scratch/rust"
CF_SERVER_BIN="$scratch/managed-go" bash "$smoke/run-local.sh" "$scratch/go"
python3 -B "$smoke/interop.py" "$rust" "$scratch/managed-go"
python3 -B "$smoke/workbench.py" "$rust"
python3 -B "$smoke/workbench.py" "$scratch/managed-go"

./release.sh "$label"
if ./release.sh "${label%-rc.*}" >"$scratch/rejected" 2>&1; then
  echo 'The RC was incorrectly accepted as a stable release.' >&2
  exit 1
fi
grep -q 'embedded product version does not match' "$scratch/rejected"
(cd dist && sha256sum -c SHA256SUMS)
tar -xzf "dist/couchfusion_linux_$(go env GOARCH).tar.gz" -C "$scratch" couchfusion
candidate="$scratch/couchfusion"
[[ $("$candidate" --version) == "${label#v}" ]]
python3 -B "$launcher_test" "$baseline" "$candidate"
node web/e2e/release/fresh-site.mjs "$candidate" "$baseline"
node web/e2e/release/install.mjs "$label" "$baseline"
