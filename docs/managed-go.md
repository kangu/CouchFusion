# Managed Go server

The Go control plane is an **opt-in candidate**. The existing Rust release remains the deployment default and the rollback target. Use a disposable workspace for evaluation. Serving against a real state directory can mark interrupted jobs failed and reconnect to running services.

## What runs where

The Go module builds two executables. The [launcher](../main.go) owns local setup, workspace registration, provisioning, preview and user-owned child processes. The [managed command](../cmd/couchfusion-server/main.go) operates one configured workspace. It serves the same workbench with its own listeners, identity checks, SQLite state and systemd units. Existing Nuxt/Nitro applications, the content layer, Node and CouchDB keep their current roles.

The two commands share [API types, JSON and event streams](../internal/controlapi), [job records](../internal/jobs), component inspection, redaction, agent prompts and mutation leases. The managed package has no local provisioning routes. SQLite and the managed runtime stay out of the launcher dependency graph.

The [managed v1 contract test](../internal/managed/routes_test.go) covers all 39 method and path pairs. The server implements the 13 existing capabilities, including dev slots and HMR, component generation and recovery, reviewed page changes, repository operations, health, logs and production releases. Replaying a job reads its original event history. Retrying a keyed operation returns its stored result within the retry window.

The workbench reads `mode` and `capabilities` from `GET /api/v1/bootstrap`. A managed Go server sends `mode: "managed"` and keeps the legacy `backend: "rust"` value while cached clients depend on it. Old clients equate `backend: "go"` with a local launcher. Use `couchfusion-server --version` to identify the installed executable. Retire the legacy discriminator after those clients have aged out.

## Build and rehearse

Run these commands from the repository root on Linux or macOS with Go 1.24 or newer. The smoke suite uses Bash, curl, jq, Git, Python 3 and loopback ports. It provisions test repositories and simulated dev, agent and service processes in a fresh directory. It requires no server credentials.

```bash
work=$(mktemp -d)
go test -count=1 ./...
go vet ./...
CGO_ENABLED=0 go build -mod=readonly -trimpath -o "$work/couchfusion-server" ./cmd/couchfusion-server
"$work/couchfusion-server" --version
CF_SERVER_BIN="$work/couchfusion-server" bash server/tests/smoke/run-local.sh "$work/site"
```

Keep the test directory private. It contains temporary login state, a database and test logs. Remove it after reviewing the run. The `process_group` runner exists for trusted local fixtures. Use `systemd` with the packaged account boundaries on a VPS.

Use the reference implementation for a switch in both directions. The following test alternates the binaries against the same temporary database and files. It checks login links, sessions, interrupted jobs, event replay, read responses, site release metadata, reviewed proposals, image handoff and component restoration.

```bash
cargo build --locked --manifest-path server/Cargo.toml --target-dir "$work/rust"
python3 -B server/tests/smoke/interop.py "$work/rust/debug/couchfusion-server" "$work/couchfusion-server"
```

On Linux, `python3 -B server/tests/smoke/memory.py "$work/couchfusion-server"` measures the controller's peak RSS during six concurrent 10 MiB uploads. It deliberately leaves dev stopped and checks that every validated request receives a conflict. It does not measure a full service cgroup or the separate agent, build and site processes.

To exercise the generated workbench, install Chromium for Playwright or set `CF_TEST_CHROMIUM` to a local Chromium executable. The fixture obtains a one-use login link and verifies that a proposed page change is applied only after the user action.

```bash
(cd web && bun install --frozen-lockfile && bun run test:run && bun run typecheck && bun run generate)
python3 -B server/tests/smoke/workbench.py "$work/couchfusion-server"
```

## Package a candidate

[release-go.sh](../server/release-go.sh) builds a static Linux executable and bundles the checked-in [workbench](../internal/web/dist). Run [build.sh](../build.sh) first when refreshing that workbench from modified frontend sources. Packaging requires Git, `file`, tar with zstd support, and `sha256sum` or `shasum`. It leaves [release.sh](../server/release.sh) unchanged.

```bash
bash server/tests/smoke/release-go.sh
CF_GO_ARCH=amd64 bash server/release-go.sh
CF_GO_ARCH=arm64 bash server/release-go.sh
```

Each `server/dist/couchfusion-server-go-<revision>-linux-<arch>.tar.zst` has a sibling `.sha256` file. Set `CF_GO_DIST` to choose another output directory. Verify the checksum before installing. The archive follows the current installer layout, `couchfusion-<release>/{couchfusion-server,web/}`. Use a clean revision for a rollout. The packaging script does not restart services, install files under `/opt` or change the current release.

## Staging and rollback

1. **Isolate staging.** Use a separate machine or isolated service environment with dedicated ports, writable paths, accounts, units and disposable repositories. Start with the [hydra1](../server/packaging/hydra1/phase1/server.toml) or [hetzner1](../server/packaging/hetzner1/phase1/server.toml) example. Replace the host, logins and paths. Keep the two listeners separate. Only the protected Unix sockets trust Tailscale identity headers. The loopback tunnel uses a one-use link and a session cookie.
2. **Check the installed pair.** Point the staging configuration's `spa_dir` at the candidate's `web/`. Run `couchfusion-server doctor --config /path/to/staging.toml` as the controller account. It checks tools, accounts, state, configured sites and registry files. It can initialize the database and trash directory. It never recovers jobs or runs site code. The candidate requires an explicit `--config` for `doctor`, `serve` and `login-url`. The packaged `cf-agent@` unit uses `agent-runner --app SITE` under the separate agent account.
3. **Rehearse operations.** Start `serve --config /path/to/staging.toml` under the staging unit. Test the SSH tunnel with `login-url --config /path/to/staging.toml` and verify Tailscale access separately. Exercise dev restart, HMR, dev reattachment after a controller restart, journal redaction, component restore and staged Git operations. Use a disposable CouchDB database to check draft review, stale revisions and explicit apply. Test a real isolated agent and paired public/admin build only with approved staging credentials. Confirm a failed health check restores the previous site release.
4. **Measure on the host.** Check service memory under concurrent browsing, event replay, large page requests and image uploads. The packaged controller limit is 256 MiB. Check the build and agent units separately. Preserve the existing runtime, shared source group, private directories, polkit allowlist and filesystem restrictions.
5. **Prepare a switch.** Record the previous control-plane release and the current site release links. Drain jobs, agent and build units and stop dev sessions. Stop the old controller before changing `/opt/couchfusion/current`. Take a consistent offline SQLite backup, including any WAL state, and preserve the matching private state directory, trash, proposals, configuration and workspace. Keep the previous executable and web assets together. Run only one controller per state directory. Point both the service and agent unit at the same release through `current`, run diagnostics and verify login and recent jobs before reopening writes.
6. **Roll back if necessary.** Quiesce writes and stop the candidate. Restore the previous control-plane release link, its web assets and matching configuration. Start Rust with the current compatible state and verify sessions, history and site health. Restoring an old database alone can lose newer changes or re-enable consumed links. Use a coordinated data restore only for a separate recovery incident. A controller rollback leaves site deployments, commits and already-applied page changes in place.

Keep Rust available until the staging switch, rollback and a monitored production trial succeed. Then the Go packager can become the default and the Rust implementation and temporary compatibility fixtures can be retired.
