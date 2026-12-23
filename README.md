# CouchFusion – Nuxt Apps + CouchDB

> The CouchApp vision evolved

CouchFusion is the opinionated developer platform that powers our Nuxt applications and shared CouchDB-backed layers. It combines a consistent monorepo structure (`/apps`, `/layers`, `/docs`), reusable feature packs, and automation that keeps every project aligned.

## Platform Overview
- **Stack** – [Nuxt 4](https://nuxt.com/) with [VueJS](https://vuejs.org/), TypeScript, [Bun](https://bun.sh/) + Node for local dev parity, and [CouchDB](https://couchdb.apache.org/) for persistence. ([Why not React?](./docs/specs/why-not-react.md))
- **Workspace** – A single repository where Nuxt apps extend layers such as analytics, auth, content, and more. Each layer ships with docs and upgrade guidance.
- **Automation** – The Go-based couchfusion CLI bootstraps workspaces, scaffolds new apps or layers, writes configuration handoff files, and seeds CouchDB credentials.

## Why It Matters
- **Velocity** – Spin up new apps or layers in minutes with consistent routing, env files, and module wiring instructions.
- **Reliability** – Shared layers encapsulate battle-tested behaviours (auth, database access, analytics) so teams ship features instead of plumbing.

## Vision
Deliver a batteries-included platform where any contributor can clone the repo, run one command, and start building features with confidence. The CLI and documentation evolve together so CouchFusion remains the source of truth for Nuxt + CouchDB development.

---

## CouchFusion CLI

`couchfusion` is the Go CLI that provisions the workspace, scaffolds Nuxt apps and layers, and performs post-clone setup (environment docs, CouchDB admin seeding, etc.).

### Web UI quick start

Start the local workbench with:

```bash
couchfusion ui
```

The command binds to a random `127.0.0.1` port and opens a one-time, tokenized URL in your browser. If the browser cannot be opened, copy the URL printed in the terminal. Useful options:

```bash
couchfusion ui --no-open
couchfusion ui --port 4400
couchfusion ui --config ~/.couchfusion/config.yaml
```

On first use, **Getting Started** opens the system settings editor. Choose a default project folder, review the workspace, site and layer starters, and select the modules to offer by default. Keep the built-in choices with **Continue with these settings** or select **Review changes** and **Save and continue**. The editor shows the destination file before writing.

**Component coding is optional.** Leave it **Off** to preview an existing registered component or continue to your site. To generate one, select **Codex** or **Claude Code**, sign in with your subscription using the local tool and select **Check connection**. CouchFusion saves the tool name. Provider credentials stay with the local tool. Generation sends your request and code context to the provider and can use your plan allowance. Claude Code proposals show the full Vue file for approval.

After setup, check local dependencies and choose **Initialize new** or **Register existing** with an exact absolute path. Select a site with Content, Auth, `dev` and `registry:build`, start its development server, preview a component and confirm placement in Content Builder. The workbench never scans your disk for workspaces. Forgetting a workspace only removes its registry entry.

Choose **Pause setup** or **Pause** to go straight to the workbench, then **Resume setup** to continue. Review system defaults later in **Settings** and workspace overrides in **Configuration**. Provisioning jobs reconnect after a browser reload. Stopping the server stops managed processes, so you may need to start the site again. **Start another journey** resets onboarding progress and keeps your saved configuration and projects.

The server accepts only loopback hosts, exchanges the launch token for an HTTP-only same-site session cookie, and rejects foreign origins. It is a local control plane, not a remotely deployable admin panel.

Use the sidebar to switch workspaces and open a site. Press `/` or `Ctrl+K` (`⌘K` on macOS) to search by page, site or running port. The [UI server guide](./docs/ui-server.md#navigate-the-workbench) covers activity, component preview and troubleshooting.

The same Go module now builds a separate `couchfusion-server` candidate for managed workspaces. The [managed Go guide](./docs/managed-go.md) covers local rehearsal, Linux packaging and a reversible switch from the current Rust service.

#### Develop the workbench UI with HMR

From the CouchFusion source checkout:

```bash
cd web
bun install
cd ..
go run . ui --dev
```

The browser still connects to the authenticated Go server. Go forwards page, asset, and HMR WebSocket traffic to a managed Nuxt development server, so edits under `web/` update without rebuilding `internal/web/dist`. This mode reloads only Nuxt and CSS, not Go code. Stop it with Ctrl-C to terminate both servers.

### Installation & Setup

### CouchDB

This amazing open source project is a rather unknown gem to most people and companies in the industry.
It is rock solid, runs on any platform, great performance and network-native will a full HTTP API which exposes
JSON data.

It's a perfect match for a generic website CMS/builder as it can integrate tightly with any kind of data thrown at it.

### Prerequisites
- `CouchDB` 3.x - couchfusion now manages local CouchDB setup during command preflight on macOS and Debian/Ubuntu. If CouchDB is already running at `http://127.0.0.1:5984`, the CLI shows the detected version and records first-time acknowledgement. If it is missing, the CLI can install and configure it in the background.
  - macOS installs through Homebrew, bootstraps Homebrew when missing, and persists Homebrew shellenv setup into zsh/bash profile files.
  - Debian/Ubuntu installs through the Apache CouchDB apt repository.
  - Windows managed installation is not supported yet; use the [official installer](https://couchdb.apache.org/#download).
- `bun` - couchfusion manages local Bun setup during command preflight on macOS and Linux. If Bun is missing from `PATH`, the CLI can install it with the official Bun installer, refresh the current process environment, and update the user shell profile so `bun -v` works after setup.
- `git` - couchfusion manages local Git setup during command preflight on macOS and Debian/Ubuntu. If Git is missing from `PATH`, the CLI can install it before any starter repository clone runs.
- `node` - install Node separately for full Nuxt/Nitro dev parity.
> With only Bun on the box you can install dependencies and run Nuxt’s CLI,
  but Bun’s Node-compat layer isn’t yet complete enough to host Nitro/H3 in dev mode. You’ll
  hit 400s because the request pipeline breaks before it reaches the handler. For
  full parity we still need a real Node runtime (18/20) alongside Bun, at least until the
  Nitro/H3 team finishes their Bun support work or Bun closes the remaining gaps.
- Git authentication still needs to be configured by the user when cloning private repositories. Managed Git installation only installs the binary; SSH keys, HTTPS tokens, and credential helpers remain environment-specific.

### Quick Install
macOS / Linux:
```bash
curl -fsSL https://raw.githubusercontent.com/kangu/CouchFusion/main/scripts/install.sh | bash
```

Windows (PowerShell):
```powershell
powershell -ExecutionPolicy Bypass -NoLogo -Command "iwr https://raw.githubusercontent.com/kangu/CouchFusion/main/scripts/install.ps1 -UseBasicParsing | iex"
```

> Tip: set `COUCHFUSION_VERSION=v0.1.0` (or similar) before running the installer to pin a specific release; otherwise the scripts install the latest GitHub release.

The installers place the binary in `~/.couchfusion/bin` (or `%USERPROFILE%\.couchfusion\bin`) and add that directory to your shell PATH if needed.

### Interactive UI
By default, commands run with a Bubble Tea + Lip Gloss terminal interface when executed in an interactive TTY. Set `COUCHFUSION_NO_TUI=1` to disable the TUI and fall back to plain prompts.

### Build from Source

#### Prerequisites
- Go 1.24+
- Bun (to generate the embedded Nuxt UI)

```bash
# from repo root
go build -o couchfusion .
```

Add the binary to your PATH or run it directly via `./couchfusion` from the build directory.

### Configuration File
The default global file is `~/.couchfusion/config.yaml`. Use `--config /path/to/config.yaml` to choose another file at launch. In the local web workbench, a workspace can override inherited values in `<workspace>/couchfusion.yaml`. The **Reset** action removes an override so the field follows its parent again. Clearing all default modules explicitly saves an empty list.

A global file can contain just the settings you change. This example shows the main sections.
```yaml
inherits: embedded
agent:
  provider: "off"
repos:
  init:
    url: git@github.com:your-org/layers-base.git
    branch: main
    protocol: ssh
    authPrompt: false
  new:
    url: https://github.com/your-org/nuxt-app-starter.git
    branch: stable
    protocol: https
    authPrompt: false
  create_layer:
    url: git@github.com:your-org/nuxt-layer-starter.git
    branch: main
    protocol: ssh
modules:
  analytics:
    description: Analytics tracking utilities
    extends: "@layers/analytics"
  auth:
    description: Authentication middleware + helpers
    extends: "@layers/auth"
  content:
    description: Content editing workbench
workspace:
  defaultRoot: "/Users/me/Projects/nuxt-apps"
prompts:
  defaultLayerSelection:
    - analytics
    - auth
```

- The editor adds `inherits: embedded` when saving new or partial global files so terminal commands use the same inherited settings. Complete older files keep their own module catalogs. Terminal commands reject incomplete starter definitions in files without this marker.
- `agent.provider` accepts `"off"`, `codex` and `claude`. Only the global file can select a coding tool. See [local sign-in and recovery](./docs/ui-server.md#connect-a-local-coding-tool).
- `protocol` can be `ssh` or `https`. With `https` and `authPrompt: true` the legacy CLI prompts interactively. Browser jobs stop before cloning when a terminal prompt is requested. Use a configured Git credential helper or SSH agent, and keep passwords and tokens out of URLs.
- Add additional modules under `modules` to match the layers in your ecosystem. If `extends` is omitted, it defaults to `@layers/<module>`.
- Set `workspace.defaultRoot` if you routinely run the CLI outside the workspace root.
- If no config file exists at `~/.couchfusion/config.yaml` and no `--config` path is provided, the CLI uses the embedded `internal/config/default_config.yaml` and prints a warning.

---

## Global Behaviour
Every command performs the following before executing its workflow:
1. Loads configuration (YAML or JSON).
2. Falls back to the embedded default config when no user config is present.
3. Checks whether the current directory already contains `/apps` and `/layers` for workspace commands that operate on existing workspaces.
4. Runs the managed Git preflight:
   - checks `git --version`
   - shows the detected Git version when available
   - installs Git on macOS or Debian/Ubuntu when missing and approved
5. Runs the managed Bun preflight:
   - checks `bun --version`
   - installs Bun on macOS/Linux when missing and approved
   - ensures Linux prerequisites `unzip`, `ca-certificates`, and `curl` are present before running Bun's installer
   - sets `BUN_INSTALL=$HOME/.bun` and prepends `$HOME/.bun/bin` to the current process `PATH`
   - updates login and interactive shell profiles when the Bun path block is missing, for example `.bashrc` plus `.profile` for bash and `.zshrc` plus `.zprofile` for zsh
   - creates a `bun` shim in the first writable directory already on the current `PATH` when possible, so the same terminal can run `bun -v` after setup without opening a new session
   - creates a `~/.couchfusion/bin/bun` shim to `~/.bun/bin/bun` when possible, so shells that already have CouchFusion on PATH can also run `bun -v` immediately after setup
6. Runs the managed CouchDB preflight:
   - probes `http://127.0.0.1:5984/_up`
   - shows the detected CouchDB version when already running
   - records first-time acknowledgement in `~/.couchfusion/couchdb.env`
   - installs and starts CouchDB on macOS or Debian/Ubuntu when missing and approved
   - on macOS, ensures Homebrew is available in the install process and future zsh/bash sessions
   - prints the generated admin password after installation and waits for Enter before continuing
7. Prints warnings for any missing non-fatal prerequisites but continues execution unless configuration, input validation, Git setup, Bun setup, or CouchDB setup fails.

Use `--config` to select an alternate config file. Use `--yes` or `-y` to approve Git/Bun/CouchDB setup in non-interactive automation. `--verbose` and `--quiet` remain planned logging enhancements.

Managed CouchDB setup writes `~/.couchfusion/couchdb.env` with `0600` permissions:

```dotenv
COUCHDB_URL=http://127.0.0.1:5984
COUCHDB_ADMIN_USER=admin
COUCHDB_ADMIN_AUTH=<base64 admin:generated-password>
COUCHDB_ACCEPTED_VERSION=<detected version>
COUCHDB_ACCEPTED_AT=<timestamp>
```

The auth layer setup reuses `COUCHDB_ADMIN_AUTH` from the process environment or this file before prompting.

The web form also accepts a login for a single site. The launcher never imports it into the global store. If component conversations need a database login, **Use site login for this session** authorizes access to local CouchDB until you close CouchFusion. See [Auth and component conversations](./docs/ui-server.md#configure-auth-for-a-new-site).

---

## Commands

### `couchfusion init`
Initialises a fresh workspace. Creates `/apps` and `/layers`, cloning the base layers repo into `/layers`.

```bash
couchfusion init \
  --config ~/.couchfusion/config.yaml \
  --path ~/Projects/new-workspace \
  --layers-branch develop \
  --force \
  --yes
```

Flags:
- `--path` – target directory to initialise (defaults to `.`).
- `--layers-branch` – override the branch defined in config for the layers clone.
- `--force` – re-clone if directories already exist but are empty. The CLI never deletes non-empty directories unless `--force` is provided.
- `--yes`, `-y` – approve managed Git/Bun/CouchDB setup without interactive prompts.

Example output:
```
[INFO] Detected Git git version 2.x.x
[INFO] Detected Bun 1.x.x
[INFO] Creating apps directory... done
[INFO] Cloning layers repo (branch develop)... done
[INFO] Initialization complete.
```

### `couchfusion new`
Scaffolds a new Nuxt app inside `/apps/<app-name>`, records module selections, and wires the selected layers into the cloned starter.

```bash
couchfusion new \
  --name feedback-tool \
  --modules analytics,auth,content \
  --db-login-prefix ft \
  --branch preview \
  --force \
  --yes
```

You can also pass the app name positionally:

```bash
couchfusion new feedback-tool --db-login-prefix ft
```

The database login prefix is required and must contain exactly two lowercase letters. CouchFusion appends `-`, so `--db-login-prefix ft` writes `ft-` into the starter configuration. In an interactive terminal, a missing prefix is collected alongside the app name in the Bubble Tea + Lip Gloss TUI. Outside the TUI, pass `--db-login-prefix`; missing or invalid values fail before a provisioning job starts. Set `COUCHFUSION_NO_TUI=1` to use plain prompts for the app name and modules.

The command performs the following post-clone setup:

- Reinitializes the cloned app as a fresh git repository.
- Adds selected layer package dependencies to `package.json` as `@my/<module>: "file:../../layers/<module>"`.
- Rewrites the top-level `extends` array in `nuxt.config.ts` to include only the selected `../../layers/<module>` entries.
- Replaces the starter's single quoted `runtimeConfig.dbLoginPrefix` value with the validated prefix plus `-`, preserving quote style and unrelated file content.
- Runs selected layer parameter handlers. Today, the `auth` layer reuses `COUCHDB_ADMIN_AUTH` from the environment or `~/.couchfusion/couchdb.env` when available, otherwise asks for CouchDB admin credentials, writes `COUCHDB_ADMIN_AUTH` and `COUCHDB_COOKIE_SECRET` to `.env`, and ensures the matching CouchDB user document exists.
- Writes app metadata and module setup documentation.

The command produces two documentation files within the new app directory:

- `couchfusion.json` – records CLI version, app name, selected modules, timestamp.
- `docs/module_setup.json` – records selected module metadata, resolved layer entries, and post-create follow-up steps.

Example `docs/module_setup.json`:
```json
{
  "extends": [
    { "module": "@layers/analytics", "notes": "Adds analytics tracking functionality; ensure relevant env vars are configured." },
    { "module": "@layers/auth", "notes": "Provides authentication helpers and auth middleware integration." }
  ],
  "generatedAt": "2025-10-27T00:00:00Z",
  "cliVersion": "0.1.0",
  "selectedModules": ["analytics", "auth"],
  "nextSteps": [
    "Review nuxt.config.ts and package.json to confirm selected layer wiring.",
    "Review layer-specific documentation under /layers/<module>/docs for additional setup."
  ]
}
```

After a successful run:

```bash
cd apps/feedback-tool
bun install
bun run dev
```

### `couchfusion create_layer`
Clones a new layer starter into `/layers/<layer-name>` and reinitializes it as a fresh git repository.

```bash
couchfusion create_layer \
  --name analytics-pro \
  --branch feature/init \
  --force \
  --yes
```

After cloning, add the new layer to your config `modules` list manually so future app scaffolds can reference it.

---

## HTTPS Credential Prompts
When using HTTPS repositories with `authPrompt: true`, the CLI prompts for username and password/token. Entries are injected into the clone URL for the current command only and are not saved. If authentication fails, the CLI masks the password in error output and prompts to retry.

---

## Logging & Exit Codes
- Logs follow `[LEVEL] timestamp | version message` format.
- Additional `--verbose` and `--quiet` modes are planned; by default git output is streamed during clone operations.
- Non-zero exit codes indicate fatal errors (config missing, git failure, invalid inputs). Warnings do not change the exit code.

---

## Troubleshooting
| Issue | Resolution |
|-------|------------|
| `config file not found` | Create the YAML or pass `--config` pointing to it. |
| `workspace not initialized` | Run `couchfusion init` from the workspace root first. |
| `git clone failed` | Verify repository URL, credentials, and access rights. For HTTPS, ensure tokens permit repo access. |
| `git preflight failed` | Re-run in an interactive terminal or pass `--yes` / `-y` so the CLI can install Git before cloning. |
| `managed Git installation is supported on macOS and Linux only` | Install Git manually for your OS and re-run the command. |
| `bun installation requires interactive confirmation or --yes` | Re-run in an interactive terminal or pass `--yes` / `-y` for automation. |
| `managed Bun installation is supported on macOS and Linux only` | Install Bun manually for your OS and re-run the command. |
| `couchdb install or acknowledgement requires interactive confirmation or --yes` | Re-run in an interactive terminal or pass `--yes` / `-y` for automation. |
| `managed CouchDB installation is supported on macOS and Debian/Ubuntu only` | Install CouchDB manually for your OS and re-run the command. |
| UI URL returns `Authentication is required` | Start a fresh `couchfusion ui` session and use the newly printed one-time URL. |
| UI does not open automatically | Run `couchfusion ui --no-open` and open the printed URL manually. |
| `Frontend dependencies are missing` | Run `cd web && bun install`, return to the repository root, and start `go run . ui --dev` again. |
| Nuxt cannot bind its development port | Stop the process occupying the reported loopback port, then restart `go run . ui --dev`; CouchFusion selects a new private port on every run. |
| Selected workspace is unavailable | Relink or re-register its exact current path; CouchFusion does not search the disk. |
| A dev server remains active | Stop it from the site page, or stop the `couchfusion ui` process to clean up all managed children. |

---

## Development Notes
- `go build ./...` validates the code compiles; add unit tests under `internal/...` as the project evolves.
- Set `COUCHFUSION_VERSION` environment variable to override the embedded version string during development builds.
- The CLI currently mutates cloned app files during `new`: `package.json`, `.env` for selected layer parameters, `nuxt.config.ts`, `couchfusion.json`, and `docs/module_setup.json`.
- Managed Git setup lives under `internal/gitsetup`; tests use injected probes/installers and do not invoke live system package managers. It runs before clone or reinitialize operations.
- Managed Bun setup lives under `internal/bun`; tests use injected probes/installers and do not invoke the live Bun installer. It refreshes current-process env, updates login and interactive shell profiles, creates a same-session PATH shim when possible, and creates a CouchFusion bin shim when possible.
- Managed CouchDB setup lives under `internal/couchdb`; tests use injected probes/installers and do not run system package managers.
- Use `GOCACHE=<repo>/.gocache go test ./...` when the default Go cache is outside the writable sandbox.

For questions or enhancements, update the couchfusion PRD in `cli-init/docs/specs/cli_bootstrap_prd.md` and track changes under `cli-init/docs/implementation_results/` per project process.

---

## Release Guide

Follow these steps to cut and publish a new GitHub release (`kangu/CouchFusion`):

1. **Prep the version**
   - Update the `version` constant in `cli-init/main.go`.
   - Regenerate docs or changelog entries as needed.
   - Commit your changes with a message noting the new version.

2. **Tag the release**
   ```bash
   git tag vX.Y.Z
   git push origin vX.Y.Z
   ```

3. **Build binaries**
   - Run `./build.sh` to compile couchfusion for Linux (amd64/arm64), macOS, and Windows.
   - After each build, package the binary with the naming convention expected by the installers:
     ```bash
     tar -czf couchfusion_linux_amd64.tar.gz -C build/linux-x86 couchfusion
     tar -czf couchfusion_linux_arm64.tar.gz -C build/linux-arm couchfusion
     tar -czf couchfusion_darwin_amd64.tar.gz -C build/darwin-amd64 couchfusion
     tar -czf couchfusion_darwin_arm64.tar.gz -C build/darwin-arm64 couchfusion
     zip couchfusion_windows_amd64.zip build/windows/couchfusion.exe
     ```

4. **Publish on GitHub**
   - Create a new release for the tag.
   - Upload the packaged archives listed above.
   - Paste release notes / highlights; include installer commands for convenience.

5. **Verify installers**
   - Run the macOS/Linux one-liner and confirm `couchfusion --version` matches the release.
   - Run the PowerShell installer (or test via GitHub Actions/VM) to ensure Windows installs cleanly.

6. **Communicate**
   - Announce the release via your team channel.
   - Update any dependent documentation or references if paths or features changed.

## 🔗 Related Repositories

This CLI depends on the following projects:

- [layers](https://github.com/kangu/CouchFusion-BaseLayers) — provides core functionality and shared logic.
- [starter-app](https://github.com/kangu/CouchFusion-StarterApp) — starter boilerplate app.

Together, these form the **CouchFusion toolchain**.
