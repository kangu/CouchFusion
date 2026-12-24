# CouchFusion web-first release candidate implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal** — Make the browser the normal place to set up and configure CouchFusion. Keep existing installations and scripts working while terminal provisioning is phased out.

**Architecture** — Keep the local Go server and embedded Nuxt workbench. Both Go interfaces already use `internal/app` and `internal/workspace`. Retire terminal input and presentation separately from those services. The same frontend serves the managed Rust server and the opt-in managed Go server. Deployment mode and capabilities determine which operations are available.

**Tech stack** — Go 1.24+, Bun, Nuxt 4, Vue, Vitest, Playwright, Rust 1.90+.

**Spec** — This proposal updates the [local workbench design](../specs/2026-07-13-couchfusion-web-control-plane-design.md) and preserves the [first-site journey](../specs/2026-07-18-first-website-onboarding-design.md). The [Rust roadmap](../specs/2026-10-29-rust-vps-control-plane-design.md) originally kept Go commands and deferred local Rust mode and state import to phase 4. Revisit that migration separately. Those replacement features are absent today.

## Release decision

**Hold publication pending native verification.** The local candidate opens the workbench on interactive launch and keeps scripts working. Use the [pre-tag rehearsal](../../release-candidate.md) on every supported target before selecting a release number. Keep the old commands through at least one stable compatibility release. Confirm external automation has migrated before removal.

| Current entry | Candidate behavior | Retirement condition |
|---|---|---|
| Bare `couchfusion` | Open the workbench on interactive launch. Preserve exit 2 with usage for unattended no-argument calls. | Keep an explicit launcher for headless use. |
| `ui`, `--no-open`, `--port`, `--config`, `--dev`, version aliases | Preserve existing invocations, output and exit behavior. | Keep as launch and diagnostic options. |
| `init` | Workspaces → Initialize new or Register existing | Test fresh, existing, interrupted and custom-branch setups. |
| `new` | Sites → Create site, or Getting Started for Content + Auth | Match generated files, module choices, credentials and database prefixes. |
| `create_layer` | Layers → Create layer | Match starter, branch, destination and Git behavior. |
| `couchfusion-server` | Keep `serve`, `login-url`, `agent-runner` and `doctor` | Outside this retirement. Services and operator access depend on them. |

## Evidence from 23 December 2026

Assessed tracked revision `2522f00` on Linux ARM64 in a disposable copy. The closest local tag is `0.4.2`, 99 commits behind. The Go binary reports `0.6.0`. No release number has been selected.

| Check | Result |
|---|---|
| Go 1.27.4 | 24 tested packages passed, including a separate race run. Vet passed. |
| Bun 1.4.5, Node 26.14.0 | Frozen install, 180 tests in 25 files, typecheck and static generation passed. |
| Browser | Control plane, onboarding, agent and HMR passed using system Chromium and temporary test configs. HMR required a local `bunx` alias. These tests use a fixture server. Onboarding selects an existing site. |
| Build and package | All five Go targets built and archived with a stable-format test version. The unpacked Linux ARM64 binary served the UI, rejected token reuse, retained registration across restart and forgot the registration without deleting files. Other platforms were cross-built only. |
| RC tooling | `release.sh v0.6.0-rc.1` failed version validation. The script does not check the binary version against the requested label. The tracked embedded bundle predates ten web commits. `web/dist` points to a developer-specific macOS path. |
| Rust 1.99.1 | 81 passed, one failed twice. `workspace::tests::finds_code_references` found the correct four references in a different order. |
| Outstanding | Preview E2E needs sibling `layers/content`. Rust smoke copies from sibling `apps/radustanciu`. Both are absent. No live installs, private clones, database changes, VPS deploys or release publication were attempted. |

## Global constraints

- Preserve `~/.couchfusion/{config.yaml,workspaces.json,onboarding.json,couchdb.env}`, workspace `couchfusion.yaml`, site metadata, `.env`, repository keys and `cliVersion`. No automatic migration or disk search.
- Keep loopback binding, one-use links, session cookies, origin checks, redaction, job ownership, mutation locks and graceful shutdown. Closing a tab must leave jobs running.
- Test with disposable homes, fake credentials, temporary repositories and isolated services. Never rehearse against a user's workspace or a live deployment.
- Keep each numbered change independently revertible. Separate safety fixes from launch changes. Run the stated checks before committing each change.

## Review focus

1. A non-empty destination survives every web request, including stale clients sending `force: true`.
2. A one-field edit preserves unrelated overrides and inherited values, including explicit `false` and empty lists.
3. Missing credentials or privileges cannot leave a hidden terminal prompt or a half-created site.
4. A managed server, failed bootstrap or stale session never offers unsupported local mutations.
5. A legacy script keeps its output and exit status and never opens a browser by accident.

## Implementation sequence

### 1. Block destructive web provisioning

**Reproduced and fixed** — The old “Allow an existing empty target” checkbox forwarded `force` to the shared clone code. In a disposable initialization it deleted `layers/keep.txt`. Missing and empty destinations already worked without that flag.

- [x] Add `TestWebRejectsForcedProvisioning` in `internal/web/api_test.go` for initialization, site and layer creation. Verify that forced requests first failed the test, then returned HTTP 422 with zero application calls. In `internal/workspace/workspace_test.go`, check that ordinary retries preserve sentinel files and stop before cloning.
- [x] Reject `force: true` in all three handlers before queuing work. Remove the checkbox and flag from web submissions. Continue accepting omitted and false values. Offer Register existing or another destination on conflict. Keep explicit CLI behavior and its failure messages intact.
- [x] Run the Go, form and wizard tests. Prove missing and empty targets still work, including through Getting Started. Commit the guard separately.

### 2. Make configuration edits lossless

**Reproduced and fixed** — Saving only `workspace.defaultRoot` used to replace the workspace override file. A custom `repos.new.branch` changed from `staging` to inherited `main`.

- [x] Reproduce the branch regression in `TestWorkspaceEditPreservesOverrides`. Cover custom modules, comments, unknown keys, `authPrompt: false`, an empty selection and byte preservation on rejected saves.
- [x] In `internal/config/{layers,patch,write}.go`, merge supplied fields into the existing override document before effective validation and atomic save. Keep inherited values out of the workspace file. Test legacy `create_app` resolution, explicit `new` precedence, custom paths and missing files.
- [x] Keep workspace GET and PUT compatible. The editor sends the revision it reviewed. Return HTTP 409 for stale saves, retain the draft on screen and require an explicit reload and fresh review. Coordinate writes across local launchers. Legacy requests without a revision patch only the fields they supply.
- [x] Run `go test ./internal/config ./internal/app ./internal/web` and `cd web && bun run test:run`. Repeat the packaged edit, reload, restart the server and verify new sites clone `staging`. Commit persistence and editor changes separately.
- [x] Add local GET/PUT `/api/v1/config` through `internal/app/{service,types}.go` and `internal/web/workspaces.go` for pre-workspace defaults. Resolve the file from launcher settings only. Apply revision checks and give inherited settings an explicit reset action.
- [x] Extend `web/components/config/ConfigEditor.vue`, `web/pages/workspaces/[workspaceId]/config.vue` and a new `web/pages/settings.vue` to cover repositories, branches, protocols, modules, default selection and root. Show scope, source, changed values, validation and recovery. Keep the actual target explicit. Test Unix and Windows paths, including spaces, in the editor and workspace form.
- [x] Put the shared system settings editor at the beginning of a new journey. Allow pause and resume, an optional connection check for a local Codex or Claude Code account and an explicit choice to stay off. Keep workspace configuration from enabling a coding tool. Support component generation, review and registry refresh through the selected provider.

**Editor and navigation verification, 23 December 2026** — Tested in a disposable Linux ARM64 VM with only loopback networking. All 27 Go packages passed ordinary and race tests. Vet, 239 frontend tests, type checking, generation, control plane, onboarding, agent, HMR and real component preview browser suites passed. Checked responsive layouts from 320 to 1440 pixels. All five targets built and packaged locally. Only the Linux ARM64 archive was executed.

The Studio sidebar and Sites list ran against four registered workspaces, including an empty one and a 38-site project. Checked two live dev servers, port search, both activity ranges, keyboard navigation and a cancelled switch with an unsaved draft. Automated accessibility scans of the light and dark sidebar, search, workspace switcher and mobile drawer found no violations. The same assets ran against a local build of the managed Rust server. All 82 Rust tests passed in this run. The separate scan ordering issue remains open.

The unpacked build used throwaway homes, local Git starters and CouchDB 3.5.4. Verified a new workspace and Content + Auth site, bad-login recovery at the same path, restart, dependency install, dev server startup, and agreement with CLI-generated site files apart from timestamps. Both real coding tools were checked signed out. Successful account and model responses used local fixtures, including an offline Claude Code run. No live subscription request, remote clone, deployment or release publication took place.

Repeated onboarding without a page reload and delayed the health check to verify focus on the correct milestone. Tested explicit, session-only use of a site login, stale prompts after another tab changed providers, two launchers sharing the same settings, and a Codex process exiting during approval. The conversation package also passed 120 consecutive runs under Go’s race detector.

**Safety verification, 23 December 2026** — Go tests and race tests passed for 24 packages. Vet, 185 web tests, type checking, generation and the control plane, onboarding, HMR and agent browser suites passed. All five targets built and packaged locally. The Linux ARM64 archive and a direct Go build passed the browser and API checks with disposable homes and local Git starters. The packaged Getting Started check used simulated dependency health. In 60 pairs of concurrent reviewed edits from two launchers, each pair produced one success and one conflict. Other platforms were cross-built only.

**Compatibility limits** — An older client can still overwrite the same field without a revision. The editor refuses ambiguous YAML merges, shared targets, linked files and conflicting repository aliases. Changed YAML may be reformatted. Direct edits from other programs are checked again before replacement, but those programs do not participate in CouchFusion’s write lock. An HTTPS starter configured for a terminal prompt stops before cloning. Private starters need noninteractive credentials. Auth provisioning requires access to the local CouchDB configuration.

### 3. Complete browser provisioning without terminal input

- [x] In `web/tests/site-wizard.test.ts` and `web/tests/workspaces.test.ts`, test a configured `search` module, a non-main starter branch and an empty default selection. Remove the hard-coded starter choices.
- [x] Feed effective settings into `WorkspaceForm.vue`, `SiteWizard.vue`, `SiteProvisionForm.vue` and `LayerWizard.vue` from both onboarding and workspace pages. Preserve required Content/Auth only for onboarding. Submit `ac` and verify the generated setting is `ac-`. Compare generated dependencies, Nuxt extends, metadata and module instructions with the legacy flow.
- [x] Add an application job test and closed-stdin Auth checks in `internal/workspace/auth_preflight_test.go`. Check Auth readiness before cloning with either stored CouchDB credentials or one-site input. Verify missing and invalid credentials leave no site directory. Keep secrets out of reviews, logs, URLs, browser storage and error bodies.
- [x] In `internal/gitutil/git.go` and the web provisioner, prevent terminal prompts for private clones. Use configured helpers or SSH agents and give actionable recovery when unavailable. Preserve legacy prompt behavior only on the CLI path.
- [x] In `web/pages/{getting-started,system}.vue` expose supported Git repairs alongside Bun and CouchDB. The Go installer already accepts Git. Require explicit confirmation, detect unsupported platforms and privilege requirements before starting, and provide manual setup and recheck where needed. Never collect sudo passwords. Keep Node guidance and Codex optional until generation.
- [x] In `web/components/activity/JobStatus.vue` and Getting Started, offer an explicit one-time password handoff after managed CouchDB installation via the existing `POST /api/v1/jobs/{jobId}/secret/consume` route. Test that only the initiating session can consume it once. Clear the display when dismissed and handle an unavailable secret without repeating installation.
- [x] Run `go test ./internal/app ./internal/workspace ./internal/gitutil ./internal/jobs`, web tests and onboarding E2E. Exercise a fresh creation with local starters and a test database alongside the existing registration case. Cover failure, retry, pause, reload, restart and cancellation.
- [x] Move the disposable VM rehearsal for a real fresh Content + Auth site into repeatable release infrastructure. The checked-in Playwright journey still uses a fixture server.

**Verified 24 December 2026** — Browser repairs check support at display and submission, serialize package changes and never prompt for sudo. Existing CouchDB configuration is preserved. The web install omits the optional Photon download. Passwords are available on request once to the owner. The disposable VM passed 269 web tests, type checking, generation, onboarding and the relevant Go packages. The new [fresh site check](../../../web/e2e/release/fresh-site.mjs) used local Git repositories and a marked CouchDB 3.5.4 instance. It verified a failed login preflight, one-site retry, reload, Content and Auth wiring, private credentials and matching generated metadata. Privileged package installs were simulated.

### 4. Keep local and managed web behavior separate

- [x] Add Go, legacy version-only, Rust, loading and failed bootstrap fixtures in `web/tests/useBootstrap.test.ts`. Check navigation, direct settings routes, create actions, repair and expired-session guidance.
- [x] In `web/composables/{useBootstrap,useApi}.ts`, `web/layouts/default.vue` and the affected pages, wait for a successful bootstrap. Recognize the existing Go response. Hide local-only settings, provisioning, repair and component generation actions on Rust and while unresolved. Preserve managed capabilities and use backend-specific session guidance.
- [x] In `server/couchfusion-server/src/workspace.rs`, sort candidate files before scanning to make the 200-reference limit deterministic. Run `cd server && cargo test --locked` before and after. Require all 82 existing tests to pass. Commit this independent Rust fix separately.
- [x] Run web tests and typecheck against both backend fixtures. Verify the same generated assets with both backends before any shared frontend release.

**Verified 24 December 2026** — The independent Rust fix in `cf10847` was already on local main. An isolated build of its parent reproduced the reference-order failure (81 passed, 1 failed). The current locked suite passed all 83 tests, including the 200-hit limit. A single generated workbench passed on local Go, managed Go and Rust. Both managed servers exposed read-only System checks and supported explicitly reviewed edits. The Rust → Go → Rust fixture preserved sessions, recovered jobs and restored components.

### 4a. Polish the first run and recovery paths

- [x] Extend `web/e2e/{control-plane,onboarding}.spec.ts` at 390 × 844 and 1280 × 720. Exercise keyboard-only navigation, visible focus, long paths, field errors and review dialogs. Require a reachable primary action with no horizontal scrolling and focus returned to the opener after dismissal.
- [x] In `web/pages/{getting-started,activity}.vue` and `web/components/activity/JobStatus.vue`, show the affected workspace or site and a clear next action after each job. Distinguish cancellation, partial creation and completion. Test double submission, lost connection and refresh. Reconnect to the same job without resubmitting it.
- [x] Verify a returning user can register a workspace and manage existing sites without completing the sample website journey or signing into Codex. Keep pause, resume and explicit Builder confirmation. Commit the tested usability changes before changing launch behavior.
- [x] Integrate the selected Studio sidebar and activity chart. Keep workspace selection in sync with completed navigations, show real running state and expose the existing actions only where supported. Verify long lists, mobile dismissal, keyboard shortcuts, hidden-tab polling and managed workspaces.

**Verified 24 December 2026** — The local session can read its bounded job history through `GET /api/v1/jobs`. The API returns no credentials or session identifiers. Activity and Getting Started identify targets, partial work and next steps, recover after dropped reads and prevent duplicate submissions. The follow-up interruption tests also cover a quiet event stream after a failed read and an unavailable health check after a successful install. Both cases recover without another submission. The 277 frontend tests, type checking, generation and both browser journeys passed.

### 5. Switch the default while preserving automation

- [x] Extend `internal/cli/{run,ui}_test.go`, `main_test.go` and `ui_runtime_test.go`. Test interactive and piped invocations, invalid arguments, aliases, occupied ports, browser failure, signals and child cleanup. The current missing-command test must still cover automation.
- [x] In `main.go` and `internal/cli/run.go`, dispatch an interactive bare launch to the existing `RunUI` path. Instantiate the legacy service only for legacy commands. Preserve explicit `ui` for scripts. Unknown commands still exit 2. Keep deprecation messages on interactive stderr only. Never redirect a provisioning command to a long-running server.
- [x] Update `README.md` and `docs/ui-server.md` with a browser quick start, command mapping, supported platform limits and recovery. Check downstream scripts and installer use before scheduling removal. No tracked automation calling the three provisioning commands was found here. External usage remains unknown.
- [x] Run `go test ./... -count=1`, `go test -race ./...`, `go vet ./...` and subprocess checks with a pseudo-terminal and redirected streams. Compare legacy output, exit codes and generated files. Commit the launch switch independently.

**Verified 24 December 2026** — In the isolated Linux ARM64 VM, the Go tests, race detector, vet, real pseudo-terminal and individually redirected streams passed. The browser helper failed after launch and the printed link still opened a working session. Compared with `75e157c`, all three commands retained their output, exit behavior and generated project files. The browser produced equivalent site files with the same private login and permissions. No tracked installer or automation uses these verbs. Keep them available until external use is confirmed.

### 6. Rehearse the candidate and rollback

- [x] In `build.sh`, `release.sh` and `internal/cli/run.go`, accept stable and `vX.Y.Z-rc.N` labels, reject malformed or mismatched builds and verify the embedded product version. Preserve API version `1`. Keep installer archive names and generate checksums. Remove the tracked machine-specific `web/dist` symlink and ignore that generated path. Build from fresh assets in a clean staging directory.
- [x] Make `web/e2e/fixtures/component-preview/nuxt.config.ts` and `server/tests/smoke/run-local.sh` reproducible with pinned test fixtures or declared checkout inputs. Run `bun run e2e`, `bun run e2e:onboarding`, `bun run e2e:agent`, `bun run e2e:hmr` and `bun run e2e:preview` sequentially from `web/`, then the Rust smoke script. Require every suite to pass. Provide a manual release workflow and a local equivalent.
- [ ] Run the manual pre-tag workflow on the exact candidate revision. Exercise `scripts/install.sh` and `scripts/install.ps1` with pinned RC archives in disposable environments. Test Linux and macOS amd64/arm64 and Windows amd64. Verify first launch, upgrade from an existing setup, startup without Codex, process shutdown and a second launch. Keep the candidate opt-in. Leave stable discovery unchanged. Native Linux AMD64, both macOS targets and Windows execution still require evidence.
- [x] Rehearse rollback using a retained, tested pre-switch binary and its matching UI. Stop the candidate, restore that binary, reopen via `ui` and compare registry, onboarding, YAML, site files and credential availability. Restore private backups only when needed and preserve subsequent user changes. Do not rely on the older `0.4.2` tag for a web fallback.
- [x] Hold publication on data loss, silent config drift, exposed secrets, blocked setup, broken scripts or failed checks. Revert the default-launch change independently if startup regresses. Retain the data-protection fixes.

**Local evidence, 24 December 2026** — The isolated Linux VM built stable `v0.6.0` and rehearsal-only `v0.6.0-rc.1` archives for all five targets. Malformed labels, stale assets, a mismatched target and cross-label packaging were rejected. Both managed implementations passed 92 smoke checks each and the shared workbench and interoperability tests. Installer rejection, startup without a coding tool, upgrade, restart and rollback passed on native ARM64 and emulated AMD64 Linux. The restored login authenticated against disposable CouchDB. The retained UI and registry, paused onboarding, both YAML scopes, sites and post-upgrade edits survived. An independent reversal of `5c304c1` restored bare exit 2 while explicit `ui` and the data guards still worked. PowerShell on Linux exercised the Windows ZIP and failed upgrades without executing the Windows binary.

### Review and local verification, 24 December 2026

The review fixes passed all 34 Go test packages, race detection and vet, 281 frontend tests, type checking, 83 Rust tests and all five browser suites. Each managed server passed 92 smoke checks and the shared workbench and interoperability checks. Native platform evidence is still required before tagging.

- A real Git checkout on each Linux binary rejected seven linked output paths and left unrelated files intact. An unrelated link remained usable. Explicit CLI provisioning retained its existing behavior.
- A simulated package manager exercised cancellation, failure and success through the launcher. Cancellation waited for the current command. Interrupted CouchDB setup kept a private recovery login and prevented repeat installation. Successful setup authenticated to a disposable CouchDB 3.5.4 instance, created the three system databases and allowed one password reveal. The Homebrew script ran against a temporary prefix on Linux.
- With a live child and an open Activity subscription, SIGTERM released the stream, stopped the child and returned success. Expired sessions no longer offered cancellation or a password reveal.
- A registry outage and repeated failed reads preserved the selected component, preview confirmation and tracked job. Retrying recovered the Builder step. Stale, invalid and missing registries also preserved the selection.
- Compact stable-release metadata with other keys before `tag_name` worked in the shell and PowerShell download fixtures.
- In a disposable checkout, reverting only `5c304c1` applied cleanly. The [rollback check](../../release-candidate.md#rollback-and-decision) passed the full Linux rehearsal with explicit `ui`, exit 2 on a bare launch and an open Activity subscription during shutdown. The existing commands and data protections still worked.

## After the compatibility release

Remove terminal provisioning only in an announced breaking release after confirming downstream automation has migrated or has a supported pinned fallback. Remove Bubble Tea forms, prompts, `internal/ui` and unused dependencies in a dedicated change. Keep the shared workspace functions, job engine, web launcher, version metadata and Rust operator commands. Retired verbs should fail promptly with migration guidance. Repeat the full release and rollback checks before shipping.
