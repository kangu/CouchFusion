# Rehearsing a CouchFusion release candidate

Run this rehearsal in a disposable Linux VM. Keep personal workspaces, credentials, provider subscriptions and live services outside it. Use private test homes and the exact source revision under review. The examples use `v0.6.0-rc.1` as a test label. They create no tag or release.

## Inputs

- Use Go 1.24 or newer, Rust 1.90 or newer, Bun, Node.js, Python 3, Git, Bash, curl, jq, tar, zip, unzip, a C compiler and Playwright Chromium. Use `CF_TEST_CHROMIUM` for an existing Chromium executable or install the browser specified by the frozen web lockfile.
- Retain commit `75e157c16e6c090517f8b4eaa0b6f203f089579a` locally. The baseline script builds the pre-switch launcher and its matching embedded workbench. A checkout with only the old `0.4.2` release cannot supply this fallback.
- Set `CF_TEST_LAYERS` to an absolute path to the layers Git checkout. Use revision `492a748a7c282e992728f944e7031e4b1d28f9a3` or a revision with identical `content` and `database` trees. The [fixture preparation script](../web/e2e/fixtures/component-preview/prepare.sh) verifies both tree IDs, exports only committed sources and installs the pinned test dependencies. Local edits in that checkout are ignored.
- Start a fresh, isolated CouchDB 3.x on `127.0.0.1:5984` with a disposable `admin` password. Supply a private file containing that password through `CF_TEST_COUCHDB_PASSWORD_FILE`. Create an empty `couchfusion_release_fixture` database on that instance only. The site test checks the marker before making any changes. It exercises Auth against the database and clones only temporary local Git repositories. Never add the marker to an existing installation.

## Pre-tag checks

The [manual workflow](../.github/workflows/release-check.yml) starts with a Linux build and runs each native installer job against the same archives. Supply the candidate label and a GitHub layers repository with the required revision. For a private mirror, configure a read-only `LAYERS_READ_TOKEN` with access to that repository. A local checkout with the same trees also works for the VM command below.

```bash
# From the repository root in the VM, with the input variables set
previous="$(mktemp -d)/couchfusion"
bash scripts/release/baseline.sh "$previous"
bash scripts/release/check.sh v0.6.0-rc.1 "$previous"
```

The Linux command performs these checks in order.

1. Regenerate the Nuxt bundle, run web tests and type checking, run Go tests, and build five launchers. Run the race detector, vet, locked Rust tests and both managed server builds.
2. Run the Playwright control plane, onboarding, homepage selection, coding agent, HMR and component preview suites sequentially. Run the Rust and managed Go smoke tests, interoperability checks and workbench tests. The managed smoke scripts create their own projects. Agent tests use local doubles.
3. Reject an RC presented as a stable release. Check the launcher path, operating system, CPU, product version and generated assets in each executable. Verify the archive contents byte for byte and write `SHA256SUMS`. The HTTP API remains version `1`.
4. Test the packaged Linux launcher with a pseudo-terminal, each redirected stream, a failed browser helper, an occupied port and both shutdown signals. Keep a live Activity stream open during SIGTERM and require the managed child to exit. Compare all three terminal provisioning commands with the pre-switch binary and compare the resulting site with web setup.
5. Exercise the installers using local responses at the expected release URLs. Confirm automatic selection when GitHub's Latest link changes, support for older numeric tags, an explicit RC pin, rejection of missing or invalid checksums and wrong versions, initial setup without Codex or Claude, an upgrade, a second launch and rollback.

For the native installer check alone, prepare the same `dist/` and browser dependencies on each target. Build the baseline there, using an `.exe` suffix on Windows, then run `node web/e2e/release/install.mjs v0.6.0-rc.1 /path/to/previous`. The test uses a disposable home and skips Windows user PATH changes. Only the Linux database rehearsal checks authentication against the live test database. Other runners check that the private login files remain available.

The five required runner targets are Linux AMD64 and ARM64, macOS Intel and Apple silicon, and Windows AMD64. The workflow uses [GitHub-hosted runner labels](https://docs.github.com/en/actions/reference/runners/github-hosted-runners). A cross-build, emulated run or extracted archive does not establish a native pass.

## Installer assets

For each release use the tag passed to both `build.sh` and `release.sh`. Attach the five archives below and the generated `SHA256SUMS` file from `dist/` to that release. Keep the filenames unchanged.

| Target | Archive |
| --- | --- |
| Linux x64 | `couchfusion_linux_amd64.tar.gz` |
| Linux ARM64 | `couchfusion_linux_arm64.tar.gz` |
| macOS Intel | `couchfusion_darwin_amd64.tar.gz` |
| macOS Apple silicon | `couchfusion_darwin_arm64.tar.gz` |
| Windows x64 | `couchfusion_windows_amd64.zip` |

The [one-line installers](../README.md#quick-install) follow [GitHub's Latest link](https://github.com/kangu/CouchFusion/releases/latest) once and download the archive and manifest from that same tag. For `vX.Y.Z` and explicitly pinned `vX.Y.Z-rc.N` releases, both the archive checksum and embedded launcher version must match before replacement. Older numeric tags without the `v` prefix predate this verification. If the required asset is missing, the installer stops and keeps the existing executable.

## Rollback and decision

1. Before an upgrade, keep the tested previous executable and its checksum somewhere private, outside `build/`, `dist/` and the installer target. The UI is part of that executable. Keep a separate private backup of the registry, onboarding, global and workspace YAML, credential files and any user work that could change.
2. Stop the candidate and its managed processes. Replace only the launcher with the retained binary. Start it with `couchfusion ui` and the same optional `--config` path, then use its newly printed one-use link.
3. Confirm the registered paths, paused journey, effective settings, site metadata, private file permissions and login availability. Compare against the state immediately before rollback, including work saved after upgrading. Restore individual files from backup only after checking for subsequent changes. Never copy a backup wholesale over the workspace.
4. Keep publication on hold for data loss, configuration drift, leaked secrets, blocked setup, script regressions, missing native evidence or any failed check. If interactive startup alone regresses, revert `5c304c1` in a disposable checkout. Run `bash scripts/release/check.sh v0.6.0-rc.1 "$previous" --rollback` there. This substitutes a check for exit 2 with no command, keeping the explicit `ui`, live-stream shutdown, data protection and installer checks. Run the normal gate without `--rollback` for the web-first candidate.

After a separate release decision, use the exact verified binaries and manifest. Mark candidates as prereleases so default discovery stays stable. Keep `init`, `new` and `create_layer` through at least one stable compatibility release and confirm external automation has migrated before retiring them.
