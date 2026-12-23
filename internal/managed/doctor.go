//go:build linux || darwin

package managed

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"

	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"github.com/nuxt-apps/couchfusion/internal/managed/state"
	"github.com/nuxt-apps/couchfusion/internal/project"
)

// Doctor checks paths and configuration as the service user. No site code
// runs, no listeners are opened and existing jobs are never recovered here.
func Doctor(ctx context.Context, c *config.Config, out io.Writer) error {
	failures := 0
	check := func(ok bool, description string) {
		status := "ok  "
		if !ok {
			status = "FAIL"
			failures++
		}
		fmt.Fprintln(out, status, description)
	}
	spa := filepath.Join(c.Server.SPADir, "index.html")
	st, err := os.Stat(spa)
	check(err == nil && st.Mode().IsRegular(), "SPA at "+c.Server.SPADir)
	db, err := state.Open(c.Server.StateDir)
	if err == nil {
		err = db.Close()
	}
	check(err == nil, "state db "+filepath.Join(c.Server.StateDir, "control.db"))
	root := tree{root: c.Workspace.Root}
	check(root.isDir("apps"), "workspace "+c.Workspace.Root)
	tool := func(name, path string) {
		st, err := os.Stat(path)
		check(err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0, name+" at "+path)
	}
	tool("bun", c.Toolchain.Bun)
	tool("git", c.Toolchain.Git)
	tool("codex", c.Toolchain.Codex)
	if c.Server.Runner == "systemd" {
		tool("systemctl", c.Toolchain.Systemctl)
		tool("journalctl", c.Toolchain.Journalctl)
		_, err := user.Lookup("cfagent")
		check(err == nil, "cfagent account")
		_, err = sourceGroup()
		check(err == nil, "cfsrc shared source group")
	}
	trash := filepath.Join(c.Server.StateDir, "trash")
	check(os.MkdirAll(trash, 0700) == nil && (tree{root: c.Server.StateDir}).isDir("trash"), "private trash directory")
	for _, site := range c.Sites {
		app := tree{root: c.Workspace.Root, prefix: "apps/" + site.ID}
		registry := (project.ComponentInspector{}).InspectFS(ctx, app)
		check(usable(registry), fmt.Sprintf("%s component registry %s (%d components)", site.ID, registry.Status, len(registry.Components)))
		check(app.absent(".env"), site.ID+" has no .env in the workspace")
		if p := site.Prod; p != nil {
			check(releases(p).isDir("."), site.ID+" production releases directory")
			info, err := os.Lstat(p.BuildDir)
			check(err == nil && info.IsDir(), site.ID+" production snapshot directory")
		}
	}
	if failures > 0 {
		return fmt.Errorf("%d checks failed", failures)
	}
	return nil
}
