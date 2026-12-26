# CouchFusion – Nuxt Apps + CouchDB

> The CouchApp vision evolved

CouchFusion is the opinionated developer platform that powers our Nuxt applications and shared CouchDB-backed layers. It combines a consistent monorepo structure (`/apps`, `/layers`, `/docs`), reusable feature packs, and automation that keeps every project aligned.

## Platform Overview
- **Stack** – [Nuxt 4](https://nuxt.com/) with [VueJS](https://vuejs.org/), TypeScript, [Bun](https://bun.sh/) or Node.js with npm, and [CouchDB](https://couchdb.apache.org/) for persistence. ([Why not React?](./docs/specs/why-not-react.md))
- **Workspace** – A single repository where Nuxt apps extend layers such as analytics, auth, content, and more. Each layer ships with docs and upgrade guidance.
- **Automation** – The local web workbench initializes workspaces, creates sites and layers, and configures CouchDB access. Existing Go commands remain available to scripts during this compatibility release.

## Why It Matters
- **Velocity** – Spin up new apps or layers in minutes with consistent routing, env files, and module wiring instructions.
- **Reliability** – Shared layers encapsulate battle-tested behaviours (auth, database access, analytics) so teams ship features instead of plumbing.

## Vision
Deliver a batteries-included platform where any contributor can clone the repo, run one command, and start building features with confidence. The workbench and documentation evolve together so CouchFusion remains the source of truth for Nuxt + CouchDB development.

---

## CouchFusion launcher

The Go executable includes the web workbench. You can configure a fresh installation before installing project dependencies or signing in to a coding tool.

### Quick Install

Run the command for your platform to install or update CouchFusion. Each run downloads the matching binary from the [latest stable GitHub release](https://github.com/kangu/CouchFusion/releases/latest). You can inspect the [Bash installer](./scripts/install.sh) or [PowerShell installer](./scripts/install.ps1) first. No Git checkout, Go compiler or JavaScript runtime is needed to install the launcher.

**macOS or Linux** · Intel/AMD x64 and ARM64

```bash
curl -fsSL https://raw.githubusercontent.com/kangu/CouchFusion/main/scripts/install.sh | bash
```

**Windows x64** · PowerShell

```powershell
& { Invoke-RestMethod -UseBasicParsing https://raw.githubusercontent.com/kangu/CouchFusion/main/scripts/install.ps1 | Invoke-Expression }
```

Open a new terminal and run `couchfusion --version`. The installer prints the full command for the current terminal. It installs under `~/.couchfusion/bin` or `%USERPROFILE%\.couchfusion\bin` and adds that folder to your user PATH. Set `COUCHFUSION_SKIP_PATH=1` to manage PATH yourself.

The script comes from `main`. The installed features depend on the published release. Older releases such as `0.4.2` predate Workbench. For early access to a published candidate, set `COUCHFUSION_VERSION` to its exact `vX.Y.Z-rc.N` tag when running the installer. Unset it to resume automatic selection.

### Web UI quick start

In an interactive terminal, run the launcher and keep it open while you work.

```bash
couchfusion
```

The command binds to a random `127.0.0.1` port and opens a one-time, tokenized URL in your browser. If your browser stays closed, open the printed link manually. Keep the link private. Press Ctrl+C to stop the server and its managed processes. Use the explicit `ui` command for options, redirected streams or headless operation.

```bash
couchfusion ui --no-open
couchfusion ui --port 4400
couchfusion ui --config ~/.couchfusion/config.yaml
```

On first use, **Getting Started** opens the system settings editor. Choose **Bun** (default) or **Node.js with npm** under **Runtime for new sites**. Choose a default project folder, review the starters and select the modules to offer. Keep the built-in choices with **Continue with these settings** or select **Review changes** and **Save and continue**. The editor shows the destination file before writing.

**Component coding is optional.** Leave it **Off** to preview an existing registered component or continue to your site. To generate one, select **Codex** or **Claude Code**, sign in with your subscription using the local tool and select **Check connection**. CouchFusion saves the tool name. Provider credentials stay with the local tool. Generation sends your request and code context to the provider and can use your plan allowance. Claude Code proposals show the full Vue file for approval.

After setup, check local dependencies and choose **Initialize new** or **Register existing** with an exact absolute path. Create or select a site with Content, Auth, `dev` and `registry:build`. The workbench never scans your disk for workspaces. Forgetting a workspace only removes its registry entry.

On **Review site**, check **Production builds**. The standard starter always provides a [public website and a private admin build](#public-website-and-private-admin). **Require both builds** stops setup if the chosen starter lacks support.

For the shared admin layout and role-based sidebar, select `admin_workspace` alongside `auth` in the site wizard or pass `--modules auth,admin_workspace` to `couchfusion new`. The standard starter also loads this layout automatically when Auth is paired with Content or Analytics.

When you create a site with **Content** and **Auth**, choose **Create a new editor**, **Use an existing account** or **Configure later**. Use a unique two-letter database prefix for each site sharing CouchDB. New editors sign in with their short username and a password of at least 12 characters. Keep that password in your password manager. You can also open **Operations → Set up editor** in the local site workbench.

Choose **Run install**. With the matching StarterApp and BaseLayers, the last setup choice is your homepage. Preview any of the three designs or start empty.

| Starting point | What you get |
| --- | --- |
| Empty site | The component library with no sample page or photos. Create a page at `/` when ready. |
| Stillwater | A lakeside retreat with a cabin comparison, travel directions and guest questions. |
| Forma | A lamp showcase with a working light switch, finish selector and dimensions. |
| Offset Studio | A print portfolio with an interactive project index and illustrated case studies. |

Choose **Start dev server**. On the first start with an unused content database, a template creates a published **Home** page at `/`. Existing pages and previously deleted homepages stay untouched. **Open site** opens the public page. **Open Content Builder** takes you to `/login`. Edit the sections, links, photos and alt text there. Each sample has an editable **Make it yours** section with three short prompts you can copy into an AI assistant. Replace the sample contact details and remove the guide before launch.

The [setup guide](./docs/ui-server.md#complete-the-first-website) also covers existing sites and custom starters that keep the component preview and placement steps.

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

## Installation and setup

### Prerequisites

The packaged launcher includes Workbench. A local site needs Git, **one** JavaScript runtime and CouchDB 3.x on `127.0.0.1:5984`. Configure an SSH agent or Git credential helper for private starters. The [System checks](./docs/ui-server.md#readiness-and-repair) offer an installation review for supported tools before making changes.

- Git and CouchDB setup use existing Homebrew on macOS, or apt with noninteractive sudo on Debian or Ubuntu. CouchDB setup on Linux also needs systemd and a distribution codename. Start an existing database yourself.
- Bun setup requires Bash, curl and unzip on macOS or Linux.
- For Node.js, use an LTS release with npm compatible with the starter (`^20.19.0 || >=22.12.0`). Workbench can install Node and npm using Homebrew or a compatible Debian or Ubuntu package. Some systems package npm separately.
- On Windows and other unsupported hosts, install dependencies manually. Select **Run checks** in **System** after installation. Restart the launcher if its PATH changed.

### Choosing a site runtime

The shared starter contains standard Nuxt scripts and no package manager lockfile. In **Create site**, use **Site runtime** to override the default for this project. The launcher writes `runtime` to the site's `couchfusion.json`, sets up registry scripts for the chosen runtime and uses it for site tasks. The first install creates the corresponding lockfile. Commit it with your site.

| Site choice | Install in the site directory | Develop | Build |
|---|---|---|---|
| Bun | `bun install` | `bun run --bun dev` | `bun run --bun build` |
| Node.js with npm | `npm install --install-links` | `npm run dev` | `npm run build` |

With the standard Node starter, a project `.npmrc` enables `install-links` so plain `npm install` also installs dependencies of local layers. Workbench supplies the flag itself and preserves custom npm settings.

Changing the system or workspace default affects future sites. Older sites keep their scripts and lockfiles. The launcher recognizes an npm `packageManager` or an unambiguous `package-lock.json` and otherwise keeps the legacy Bun commands. Custom starters and older workspaces may have their own runtime requirements. Use the matching StarterApp and BaseLayers revisions for automatic component updates on both runtimes. Building Workbench from source still uses Bun.

### Public website and private admin

Local development includes all selected layers. Once you have initialized the content database in development or admin, use **Operations** to build and preview each production target.

| Audience | Script | Preview | Deployment directory |
|---|---|---|---|
| Visitors | `build:public` | `preview:public` on port 3000 | `.output/dist` |
| Editors and administrators | `build:admin` | `preview:admin` on port 3001 | `.output_admin/dist` |

Use `bun run --bun <script>` or `npm run <script>`. The existing `build` and `preview` commands select public. Each artifact has its own `server/index.mjs` and `route-inventory.json`. Route the public domain only to the visitor service. The admin service binds to loopback and needs a separate private origin with restricted access. Configure runtime credentials and ingress separately.

The visitor policy in `build-policy/public.mjs` approves individual pages and API methods. New routes default to development and admin. Public Content reads require a single published page and ignore editor sessions. The split leaves existing sites untouched. The launcher includes a compatibility copy of the policy for new clones of the previous standard StarterApp. Custom build scripts are preserved. See the [build and deployment guide](./internal/sitebuild/starter/build-policy/README.md) for runtime settings and policy examples.

### Moving setup to the browser

| Existing command | Workbench action |
| --- | --- |
| `couchfusion init --path <dir>` | **All workspaces → Initialize new**. Choose **Register existing** for a populated workspace. |
| `couchfusion new` | Select a workspace, then **Sites → Create site**. |
| `couchfusion create_layer` | Select a workspace, then **Layers → Create layer**. |
| `--config <path>` | Start with `couchfusion ui --config <path>`. Edit defaults in **Settings** and overrides in **Configuration**. |
| `--yes` or `--force` | Review each action in the browser. Choose an empty target or a different name. The browser refuses forced replacement. |

The three provisioning commands are deprecated and remain available in this release. Their notice appears only on interactive stderr. Existing flags and exit codes remain available to scripts. `COUCHFUSION_NO_TUI=1` disables the legacy terminal forms. A bare launch with **any** of stdin, stdout or stderr redirected still prints usage and exits 2. Use `couchfusion ui --no-open` to run a headless server explicitly.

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
The default global file is `~/.couchfusion/config.yaml`. Use `couchfusion ui --config /path/to/config.yaml` to choose another file at launch. In the local web workbench, a workspace can override inherited values in `<workspace>/couchfusion.yaml`. The **Reset** action removes an override so the field follows its parent again. Clearing all default modules explicitly saves an empty list.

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
  runtime: bun  # or node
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

## Legacy provisioning preflight

The terminal commands `init`, `new` and `create_layer` retain the following preflight steps.
1. Loads configuration (YAML or JSON).
2. Falls back to the embedded default config when no user config is present.
3. Checks whether the current directory already contains `/apps` and `/layers` for workspace commands that operate on existing workspaces.
4. Runs the managed Git preflight:
   - checks `git --version`
   - shows the detected Git version when available
   - installs Git on macOS or Debian/Ubuntu when missing and approved
5. Checks the configured runtime. For `node`, install Node.js and npm before using the terminal commands. The Bun preflight runs for `bun` or when the setting is absent. It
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
7. Prints warnings for any missing non-fatal prerequisites but continues execution unless configuration, input validation, Git setup, the selected runtime check, or CouchDB setup fails.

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

## Legacy commands

Use the [browser equivalents](#moving-setup-to-the-browser) for new projects. The examples below document the compatibility interface.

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
- `--force` – re-clone if directories already exist but are empty. **This legacy flag can delete existing files.** Use an empty target instead.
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
  --homepage forma \
  --branch preview \
  --force \
  --yes
```

You can also pass the app name positionally:

```bash
couchfusion new --db-login-prefix ft feedback-tool
```

The database login prefix is required and must contain exactly two lowercase letters. CouchFusion appends `-`, so `--db-login-prefix ft` writes `ft-` into the starter configuration. In an interactive terminal, a missing prefix is collected alongside the app name in the Bubble Tea + Lip Gloss TUI. Outside the TUI, pass `--db-login-prefix`; missing or invalid values fail before a provisioning job starts. Set `COUCHFUSION_NO_TUI=1` to use plain prompts for the app name and modules.

For the standard Content starter, use `--homepage empty`, `--homepage stillwater`, `--homepage forma` or `--homepage offset` to choose in advance. The interactive terminal offers the choice at the end of scaffolding. Press Esc to decide in Workbench after installing dependencies. Noninteractive creation without the flag also leaves the decision there. The flag requires Content and compatible StarterApp and BaseLayers revisions.

Use `couchfusion new --name shop --db-login-prefix sh --require-split-builds` to require both production targets in scripts. In the interactive terminal, press `s` on the review screen to toggle this requirement. New standard sites always get both builds. A custom starter that lacks the split keeps its own commands when the requirement is off.

The command performs the following post-clone setup:

- Reinitializes the cloned app as a fresh git repository.
- Adds packaged layers to `package.json` as `@my/<module>: "file:../../layers/<module>"`. Nuxt layers without a package manifest, such as `admin_workspace`, load directly through `extends`.
- Rewrites the top-level `extends` array in `nuxt.config.ts` to include only the selected `../../layers/<module>` entries.
- Replaces the starter's single quoted `runtimeConfig.dbLoginPrefix` value with the validated prefix plus `-`, preserving quote style and unrelated file content.
- Adds the editable blocks to `app/components/content/` on a fresh matching Content site. The selected site's `starter-homepage.json` supplies the first-start page and lists the local photos in `public/images/starter/`. Keep these files with the site. After startup, edit the saved page in Content Builder.
- Runs selected layer parameter handlers. Today, the `auth` layer reuses `COUCHDB_ADMIN_AUTH` from the environment or `~/.couchfusion/couchdb.env` when available, otherwise asks for CouchDB admin credentials, writes `COUCHDB_ADMIN_AUTH` and `COUCHDB_COOKIE_SECRET` to `.env`, and ensures the matching CouchDB user document exists.
- Writes app metadata and module setup documentation.

The command produces two documentation files within the new app directory:

- `couchfusion.json` – records CLI version, app name, selected modules, runtime, timestamp and `splitBuilds` when supported.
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
- `couchfusion version`, `--version` and `-v` print the installed version and exit 0. Unknown commands and invalid launcher options exit 2. An occupied UI port exits 1. Omit `--port` for automatic selection.
- Logs follow `[LEVEL] timestamp version | message` format.
- Additional `--verbose` and `--quiet` modes are planned; by default git output is streamed during clone operations.
- Non-zero exit codes indicate fatal errors (config missing, git failure, invalid inputs). Warnings do not change the exit code.

---

## Troubleshooting
| Issue | Resolution |
|-------|------------|
| `config file not found` | Create the YAML or pass `--config` pointing to it. |
| `workspace not initialized` | Open **All workspaces** and initialize a new workspace or register the existing root. |
| `git clone failed` | Verify repository URL, credentials, and access rights. For HTTPS, ensure tokens permit repo access. |
| `git preflight failed` | Check **System**, install Git if needed and run the checks again. |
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
- `go build .` uses the embedded development version and the checked-in workbench. `./build.sh vX.Y.Z-rc.N` regenerates the UI and stamps the product version into all five launchers. `COUCHFUSION_VERSION` selects a download for the installers.
- The CLI currently mutates cloned app files during `new`: `package.json`, `.env` for selected layer parameters, `nuxt.config.ts`, `couchfusion.json`, and `docs/module_setup.json`.
- Managed Git setup lives under `internal/gitsetup`; tests use injected probes/installers and do not invoke live system package managers. It runs before clone or reinitialize operations.
- Managed Bun setup lives under `internal/bun`; tests use injected probes/installers and do not invoke the live Bun installer. It refreshes current-process env, updates login and interactive shell profiles, creates a same-session PATH shim when possible, and creates a CouchFusion bin shim when possible.
- Managed CouchDB setup lives under `internal/couchdb`; tests use injected probes/installers and do not run system package managers.
- Use `GOCACHE=<repo>/.gocache go test ./...` when the default Go cache is outside the writable sandbox.

For questions or enhancements, update the couchfusion PRD in `cli-init/docs/specs/cli_bootstrap_prd.md` and track changes under `cli-init/docs/implementation_results/` per project process.

---

## Release guide

Run the [pre-tag rehearsal](./docs/release-candidate.md) against the exact revision to be released. It covers the shared workbench, all three server modes, CLI compatibility, a disposable database, installer checks and a tested rollback. The manual workflow has no publishing step.

For local packaging, pass the same label to both commands. The following example is a rehearsal label.

```bash
./build.sh v0.6.0-rc.1
./release.sh v0.6.0-rc.1
```

The build refreshes `internal/web/dist`. The packager checks the product version, target and embedded files, then writes five archives and `SHA256SUMS` to `dist/`. Stable labels use `vX.Y.Z`. Hold tagging and publication until every required platform passes.

When you publish a stable release, use the same tag you built and attach [all six files](./docs/release-candidate.md#installer-assets) from `dist/` unchanged. Mark the release as **Latest** on GitHub. Both [install commands](#quick-install) pick it up on the next run. Mark candidates as prereleases to keep them opt-in.

## 🔗 Related Repositories

The default starter configuration uses these repositories.

- [layers](https://github.com/kangu/CouchFusion-BaseLayers) — provides core functionality and shared logic.
- [starter-app](https://github.com/kangu/CouchFusion-StarterApp) — starter boilerplate app.

Together, these form the **CouchFusion toolchain**.
