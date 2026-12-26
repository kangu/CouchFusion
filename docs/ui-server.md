# CouchFusion UI server

This guide covers the local launcher. For a configured VPS workspace, see the [managed Go server guide](./managed-go.md). The workbench selects the available actions from the deployment mode and capabilities returned by the server.

## Prerequisites

Start the local workbench from an installed release. You can configure it before installing a coding tool or connecting CouchDB.

```bash
couchfusion
```

With all three streams attached to terminals, this opens a browser and prints a private, single-use link. When a stream is redirected, a bare invocation prints usage and exits 2. Use `couchfusion ui --no-open` for scripts, remote terminals and manual launch. If the browser helper fails, the server stays available on the printed link. If the link has already been used, restart the launcher to get a new one. An occupied port prevents startup. Omit `--port` or choose another port.

Closing the browser leaves the server and its current jobs running. Press Ctrl+C in the terminal to stop it. Restart any development or preview processes you need in the next session.

For live Vue and CSS updates in a source checkout, use development mode.

```bash
cd web
bun install
cd ..
go run . ui --dev
```

The equivalent installed command is `couchfusion ui --dev` when the checkout's `web` dependencies are available. Open the tokenized loopback URL printed in the terminal.

Register an existing workspace by its exact absolute path, or initialize a new one. CouchFusion never scans the disk for projects. Use `--no-open` to prevent automatic browser launch and `--port 4400` to request a fixed Go server port.

## Navigate the workbench

Select the workspace name under the illustration to switch workspaces. Choose **All workspaces** to register, initialize or manage one. The browser remembers the last workspace you opened and checks that it is still registered. Cancelling a switch with unsaved edits keeps both your draft and your selection.

- Expand **Sites** to open a project, or choose **Sites** itself to filter by **Running** or **Idle**. These states refer to development servers managed by this launcher. A green dot can appear before the server reports a local port.
- Press `/`, `Ctrl+K` or `⌘K` outside a text field to search pages and sites in the current workspace. Search also matches a running port. Use the arrow keys to move through results, Enter to open and Escape to dismiss.
- Use the panel button to collapse the sidebar or open the mobile menu. The browser remembers the desktop layout, sidebar color scheme and activity range. The gear opens global **Settings**. **Configuration** applies to the selected workspace.

The activity chart shows retained job and process events in the last 30 or 60 minutes. Hover over the chart or focus it and use the arrow keys to inspect an interval. Home and End jump to the earliest and latest intervals.

The local launcher refreshes the selected workspace summary every ten seconds while the tab is visible. The summary contains counts and running site IDs with local ports. Log text, command arguments and full URLs stay out of it. Without a selected workspace the chart uses events observed in this tab.

**Activity** restores active and recent jobs from your current local session when you reload. The launcher retains limited history until it stops. If an update fails, reconnect to the job or reload Activity before submitting anything again. A lost connection does not cancel the underlying work. After a partial failure, inspect the target listed on the job and preserve any files you need. Register an existing workspace or choose a fresh target before retrying.

On the managed Rust and Go servers, **Activity** remains a navigation link. The local chart, running filters, setup wizard and configuration controls are hidden. **Services** appears when the server supports it.

### Move provisioning to the browser

The legacy `init` command maps to **All workspaces → Initialize new**. In the selected workspace, use **Sites → Create site** for `new` or **Layers → Create layer** for `create_layer`. These commands continue to work in scripts during this compatibility release. The browser asks for confirmation before writing and rejects forced replacement. It cannot answer interactive Git prompts. Set up an SSH agent or credential helper first.

Use ordinary directories for the workspace and the destination under `apps` or `layers`. A starter must also provide ordinary files or leave space for `package.json`, `nuxt.config.ts`, `.env`, `couchfusion.json` and `docs/module_setup.json`. If a link redirects one of those paths, browser setup stops before editing the checkout. Inspect the partial clone, fix the starter and choose a fresh destination. Links elsewhere in the starter can remain in place.

## Configure the system

On a fresh installation, **Getting Started** opens **Set up CouchFusion**. The first screen shows the global file path, project folder and optional coding tool. Use the section list or the **Section** menu on a small screen to edit the other defaults.

| Section | Effect |
|---|---|
| General | An absolute path prefills **Initialize new**. Leave `.` to pick a path at creation time. **Register existing** always asks for the exact path. |
| Workspace, site and layer starters | Each has its own Git URL, branch, protocol and terminal prompt flag. Changing a branch affects future clones. Existing checkouts stay in place. |
| Module catalog | A module ID identifies the layer folder. Description and extends are used in setup notes. Adding an entry does not install a layer. |
| Default modules | New sites start with these choices. Deselect every item to start with none. Getting Started also selects Content and Auth. |

Select **Continue with these settings** to use existing values without writing a configuration file. For edits, select **Review changes**. Check the target file and compare the old and new values. **Preview YAML changes** shows only the edits, with comments for removals. **Save and continue** writes settings before recording your progress. If you pause, saved settings remain available. Confirming that you want to discard a draft clears unsaved edits.

### Change settings later

- **Settings** edits global defaults in `~/.couchfusion/config.yaml` or the path chosen by `couchfusion ui --config <path>`. The browser cannot redirect writes to another file.
- The editor adds `inherits: embedded` when saving new or partial global files. This keeps the original terminal commands aware of built-in settings even after you customize every starter. Existing complete CLI configurations keep their own catalogs. Without this marker, terminal commands require complete starter definitions.
- The launcher checks paths using its own operating system before initialization, registration or relinking. If a default came from another system, enter a local absolute path before continuing.
- Existing module IDs containing dots or other unsupported characters stay visible and selectable. Their definitions are read-only in the editor. Edit those definitions directly in the configuration file.
- Open a workspace and choose **Configuration** to edit `couchfusion.yaml` at its root. **Rename** changes the local registration only. It never moves the folder.
- A field shows whether it came from built-in defaults, the global file or the workspace. **Reset** removes the local key so future changes to its parent apply. **Undo** cancels a draft edit. Saving `false` or an empty list keeps an explicit override.
- Files are patched by key. Unrelated keys and comments are preserved where possible, though formatting can change. If the file or an inherited setting changes after loading, save stops. Your draft stays visible. Copy any values you need before **Reload configuration**, then reapply and review them. Ambiguous YAML merges or linked targets can require local cleanup.
- Use credential-free Git URLs. An HTTPS starter with **Prompt in the terminal** enabled blocks browser creation before cloning. Browser jobs use Git without interactive prompts. Set up a credential helper or load your key into the SSH agent, and verify the host in your SSH known hosts file. SSH uses batch mode and strict host checks, so put any host-specific identity settings in your SSH configuration.

### Connect a local coding tool

The local Go workbench supports one coding tool at a time. New installations start with **Off**. Journeys that already selected a workspace before the settings step was introduced retain the previous Codex default unless you choose another option. A checked-in workspace file cannot enable or switch the tool.

1. Install your preferred tool so the process launching CouchFusion can find the executable on `PATH`. Sign in under the same operating system account as CouchFusion. Use `codex login` with ChatGPT or `claude auth login` with your Claude subscription. See the [Codex app server guide](https://developers.openai.com/codex/app-server/) and [Claude Code command reference](https://code.claude.com/docs/en/cli-reference).
2. Select **Codex** or **Claude Code** in **General**, then **Check connection**. This checks the executable and local sign-in without generating a component. An API-key-only session does not satisfy this check. CouchFusion does not ask for provider passwords, OAuth tokens or API keys. Only the tool name is saved in configuration.
3. Review and save the selection. **System** also checks access to the CouchDB control database used by component conversations. A successful sign-in check cannot guarantee quota, network access or a successful generation.
4. To disconnect, finish or interrupt any active generation, choose **Off**, review and save. This stops CouchFusion’s connection without signing you out of the CLI. Reconnect the same tool to resume its retained conversations.

The CLI runs on this computer. Generating a component can send your prompt and code context to the selected provider and use your plan allowance. Avoid secrets in prompts and generated files. For Claude Code, use your own authorized account and follow [Anthropic’s usage guidance](https://code.claude.com/docs/en/legal-and-compliance).

If another tab switches tools, the previous composer keeps your unsent text. Copy it and reload the site before sending a new request. While one launcher is generating or waiting for approval, finish or interrupt that turn there before using another launcher for generation or changing providers. Other configuration sections remain available.

## Complete the first website

After system setup, Getting Started follows six milestones.

1. Choose **Bun** (default) or **Node.js with npm** in **Runtime for new sites**. Confirm Git, your chosen runtime and CouchDB. You can leave component coding off.
2. Initialize a new workspace or register one exact existing path.
3. Create or select a site with Content, Auth, `dev`, and `registry:build`. **Site runtime** lets you override the default for a new site. The choice stays with that site in `couchfusion.json`. Onboarding locks Content and Auth on for new sites. Check the CouchDB login under the module choices, then set up an editor or choose **Configure later**.
4. Choose **Run install**. The starter builds the component registry. If you started from a site outside Getting Started, the same choice appears in the local site workbench after installation.
5. In **Choose a homepage**, select **Empty site**, **Stillwater** (cabins), **Forma** (product) or **Offset Studio** (portfolio). **Preview** opens a scrollable page. **Select template** marks your choice. Confirm with **Use** and the template name, or **Start empty**. You can change your selection until you confirm.
6. Choose **Start dev server**. When the local address appears, use **Open site** to inspect `/` or **Open Content Builder** to edit it. Select **Complete getting started** when ready. This path works with the coding tool off.

On **Review site**, the **Production builds** section shows who each build serves. **Require both builds** is selected for the standard StarterApp. It stops creation if the configured starter cannot provide both targets. Turn it off to accept a custom starter's existing build scripts. A compatible standard site always has both targets.

Each template creates a published **Home** page at `/` on the first development or admin start with an unused content database. Existing content and deleted pages are preserved. Keep the generated `starter-homepage.json` and local artwork with your project. Make subsequent changes in Content Builder.

Open the site's **Operations** to run `build:public` and `build:admin`. Start `preview:public` and `preview:admin` to compare them locally. Choose **View** to switch between listeners and access their logs and stop controls. Only development and the admin preview offer a Builder link. Connect the public URL to `.output/dist` and serve `.output_admin/dist` through a separate restricted origin. See [production builds](../internal/sitebuild/starter/build-policy/README.md) for deployment details.

**Empty site** creates no page. The public site shows “Page not found” until you publish a homepage. In Content Builder, open the actions menu, choose **New Page**, set the path to `/`, enter a title and choose **Save Page**. Use **+ Section** to add your first block.

Choose a section in Builder or click text or a photo in the inline preview. Edit the text, links, lists and image descriptions, then choose **OK** and **Save**. Use **Choose a starter photo** to reuse any photo supplied with your design, enter your own image URL or use a configured media library. Local uploads require the site's existing `auth` or `admin` permissions.

The **Make it yours** section contains short prompts for adapting that design. **Copy prompt** copies text locally. Replace the bracketed details in your assistant, update the sample email address and remove the guide before launch.

Existing sites and custom starters without homepage setup retain the component workflow. Start the server, generate a component or select **Preview an existing component** and **Use this component**, open the fullscreen preview and confirm it. If the registry is empty and generation is unavailable, choose **Continue to site** to pause, add a component and rebuild the registry. Finish by saving your homepage in Builder and confirming placement.

Provisioning job state and selections survive browser reloads. Restarting CouchFusion stops managed dev processes, so an active journey can return to **Run locally**. **Pause** opens the normal workbench. **Resume setup** continues your journey. **Start another journey** resets onboarding progress and keeps the projects and settings you saved.

If the component list cannot load, use **Retry component check**. A failed read or a stale, missing or invalid registry leaves the saved component, preview confirmation and active job intact. Once a current registry is available, setup checks whether the selected component still exists.

### Sign in to Content Builder

When a local site uses both Content and Auth, **Open Content Builder** opens `/login` on the running site. Sign in with your editor account to reach `/builder`. Opening `/builder` directly while signed out shows a 404 by design.

Choose a unique database prefix for each site on a CouchDB instance. A site with prefix `ab` stores the editor `writer` as `ab-writer`. Sites that share a prefix also share the same account namespace and content database.

- **Create a new editor** asks for a username, password and confirmation. Use at least 12 characters for the password and save it in your password manager. CouchFusion checks for conflicts before cloning, creates the user after writing the site and verifies sign-in. It never replaces an existing password.
- **Use an existing account** verifies the site's credentials and editing permissions without changing the user or granting roles.
- **Configure later** skips account setup. In the local site workbench, choose **Operations → Set up editor** and allow CouchFusion to use the site's saved local CouchDB login for this request. You can also use this option to retry if the site was created but account setup failed.

The editor password is sent for setup and verification only. It stays out of project files, job output and workbench settings. The site uses a separate database login for its server. Editors can create, edit and publish pages. Page deletion, history and site-wide settings require an administrator. Existing workspaces need the matching updates to the Auth, Content and Database layers for these permissions to take effect.

### Configure Auth for a new site

Auth uses the local CouchDB admin login from `COUCHDB_ADMIN_AUTH` or `~/.couchfusion/couchdb.env`. For a different login, choose **Enter credentials for this site** in the module step. This applies to one creation request. The browser clears both fields on submission and leaves your global settings unchanged. A successful setup writes `COUCHDB_ADMIN_AUTH`, `COUCHDB_COOKIE_SECRET` and the local `COUCHDB_URL` to the site's private `.env`. Keep this file out of Git.

Before cloning, CouchFusion checks access to the cookie secret on `127.0.0.1:5984`. On a fresh instance with no secret it attempts one local session login and checks again. It also checks the admin user document in `_users` and creates it if missing. If either check fails, verify the database and admin login, then retry with the same site name. For a later failure, inspect the destination before retrying. CouchFusion refuses to replace a non-empty site directory.

**Component conversations** use a separate control database. If the stored login is unavailable, you can select **Use site login for this session** on the generation panel. This gives all component conversations in this launcher access through the current site's local login until you close CouchFusion. The connection is limited to `http://127.0.0.1:5984` and refuses redirects, remote addresses and linked environment files. Nothing is copied into the global login file. Reopening CouchFusion requires a new choice if your stored login is still unavailable.

### Recover an interrupted CouchDB installation

**Cancel job** lets the current package command finish before stopping setup. Wait for **Cancelled** and run the checks again. Changes already made by the package manager stay in place.

Before changing the system, browser setup saves the generated login in `~/.couchfusion/couchdb.env.pending` with owner-only permissions. This file contains a reversible Base64 login. Keep it private. CouchFusion uses only the verified `couchdb.env` for new sites. A successful install normally removes its own pending copy.

If setup stops, run **System → Run checks** and check whether CouchDB is already installed. Keep any existing `couchdb.env`. On an installed service, verify the pending login locally against `127.0.0.1:5984` and finish the single-node setup before using it. If the login works and there is no existing `couchdb.env`, rename the verified file to `couchdb.env` and retain mode `0600`. If a login already exists, preserve both until you know which one works. If no installation took place, move the pending file to a private backup before retrying. Never paste the contents into logs, a command line or a support request.

## Generate a content component

1. Open **System** and check the selected tool and CouchDB connection.
2. Open a workspace site and find **Create component with Codex** or **Create component with Claude Code** under **Local content components**.
3. Describe the component's content, behavior, responsive layout, and visual tone, then select **Generate**.
4. With Codex, answer clarification questions and review proposed commands or file changes. **Approve for this generation** applies only to the current turn. Dependency changes and network requests have separate consent prompts.
5. With Claude Code, review the complete proposed source and destination under `app/components/content/`. **Approve once** writes that Vue file. **Decline** leaves the site untouched. The CLI runs in a temporary directory with tools disabled. The workbench performs the write after approval, then runs the site's own registry build.
6. Review **Already modified before generation** separately from **Changed by this conversation**. CouchFusion automatically rebuilds the component registry after a successful turn.
7. If that rebuild fails, the generated files remain in place. Select **Retry rebuild** after correcting the reported problem.
8. Use the follow-up field to resume a Codex thread or send Claude Code a revision request with the previous approved component. Approvals expire after each turn. Claude Code proposals cannot replace an existing unrelated component or overwrite a detected manual edit. Keep your manual changes and start a new draft with a different name if needed.

CouchFusion allows existing tracked and untracked changes and never reverts them automatically. Agent work is restricted to the registered site. The workflow does not stage, commit, branch, push, reset, clean, or otherwise change Git history. Review and commit all changes yourself.

## Preview a registered component

1. Open a workspace, then a site with a ready build-time component registry.
2. Select **Start preview host** in **Local content components**.
3. Select **Preview** beside a component.
4. Use the desktop/mobile controls at the top of the fullscreen preview. Mobile uses a 375 px render viewport.
5. Edit the site's component source; the preview updates through the site's Nuxt HMR connection.
6. Close the fullscreen view when finished. Select **Stop preview host** to terminate its dedicated Nuxt process.

The preview host is explicit, separate from the site's normal development task, and bound only to loopback. If it fails to start, confirm the site has an exact `dev` package script and installed dependencies. Rebuild a missing or stale registry, and inspect the reported host problem or Nuxt terminal output for compile errors. Stop CouchFusion with Ctrl-C; it also stops UI-managed child processes.

Component generation never starts the preview host automatically. Start it manually only after the registry is ready.

## Readiness and repair

Use **System → Run checks** before creating a workspace. On the local launcher, use **Set up** for an offered repair. Review the method and confirm the installation. Managed servers report health according to their capabilities and never offer these local installs.

- Git and CouchDB need Bash and existing Homebrew on macOS, or apt and noninteractive sudo on Debian or Ubuntu. Automatic CouchDB setup on Linux also needs systemd and a distribution codename. CouchFusion does not collect a sudo password. If CouchDB is stopped or its port is busy, check your existing service and credentials before trying again.
- **System** shows both runtime checks. Getting Started only requires the chosen runtime. Bun setup on macOS or Linux requires Bash, curl and unzip. Node.js setup checks npm separately and offers Homebrew or compatible Debian and Ubuntu packages when available. For manual setup, use a current Node.js LTS with npm. On Windows or when an installer is unavailable, install the missing tool manually and run the checks again. Restart CouchFusion if you changed its PATH.
- Follow an installation in the current step or **Activity**. The stage and elapsed time stay visible while the installer is quiet. Percentages apply to the individual download or package step when apt reports progress. During other steps, the bar has no percentage. If you cancel, let the current package command finish safely before retrying.
- After a new local CouchDB installation, **Show password once** retrieves the generated admin password for the session that started the job. Save it privately before dismissing it or leaving the page. A lost response can consume the reveal. The protected file `~/.couchfusion/couchdb.env` still supplies the local login. Use the saved login or reset the password through CouchDB if you lose access.

### Coding tools

- If a tool is missing, verify `codex --version` or `claude --version` in the environment that starts CouchFusion. Restart the launcher if you changed its `PATH`.
- If sign-in is missing, sign in through the local tool and select **Check again**. Choose **Off** to continue setup without an account.
- This build accepts Codex CLI `0.144.x` and `0.180.x`. Claude Code must support safe mode, disabled tools and structured JSON output. The compatibility check looks for these options in `claude --help`.
- If the app server cannot launch, check `codex app-server --help` and repair the local installation if necessary.
- If the control database is unavailable, restore local CouchDB access and reload the site. An expired browser session requires a fresh launch link from `couchfusion ui`.

The `couchfusion-control` database stores conversation metadata, including a title derived from the first line of your request, the provider, site binding, file paths, digests and recovery status. It does not store transcripts, proposed source, provider credentials or pending approvals. Codex manages its own threads. Claude Code runs without session persistence and uses the approved file on disk for follow-ups.

If the Codex app server exits, CouchFusion discards its pending approvals and releases the workspace. A failed interruption of a live turn can be retried. After a launcher restart, opening a site recovers abandoned turns for that site and the selected provider. Review the project files before sending a follow-up. If the control database reports a failure after an approved write, check the file and rebuild the component registry. Nothing is replayed or approved automatically.
