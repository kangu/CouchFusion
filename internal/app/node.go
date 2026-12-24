package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/aptprogress"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

// NodeToolchain checks both programs used by a local Node site. Some systems
// (notably Debian) package npm separately from the Node executable.
func NodeToolchain(ctx context.Context) DependencyHealth {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	node := probeCommand(ctx, "node", "--version")
	if !node.Available {
		return node
	}
	if !supportedNode(node.Version) {
		node.Available = false
		node.Problem = "The starter needs Node.js 20.19.x or 22.12 and newer. Install a current LTS release with npm."
		return node
	}
	npm := probeCommand(ctx, "npm", "--version")
	if !npm.Available {
		node.Available = false
		node.Problem = "Node.js " + node.Version + " is installed. " + npm.Problem + "."
		return node
	}
	node.Version += " · npm " + npm.Version
	return node
}

func supportedNode(version string) bool {
	// Match the starter's Nuxt engine range (^20.19.0 || >=22.12.0),
	// including Debian's package suffix in an apt-cache candidate.
	var major, minor, patch int
	_, err := fmt.Sscanf(strings.TrimPrefix(version, "v"), "%d.%d.%d", &major, &minor, &patch)
	return err == nil && (major == 20 && minor >= 19 || major == 22 && minor >= 12 || major > 22)
}

func inspectNode(ctx context.Context, host repairHost) DependencyHealth {
	status := NodeToolchain(ctx)
	if status.Available || host.has("npm") {
		return status
	}
	var candidate string
	if status.Path == "" && host.system == "linux" && host.has("apt-cache") {
		query, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		cmd := exec.CommandContext(query, "apt-cache", "policy", "nodejs")
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		if output, err := cmd.Output(); err == nil {
			for line := range strings.Lines(string(output)) {
				if value, ok := strings.CutPrefix(strings.TrimSpace(line), "Candidate:"); ok {
					candidate = strings.TrimSpace(value)
					break
				}
			}
		}
	}
	host.nodeRepair(&status, candidate)
	return status
}

func (h repairHost) nodeRepair(status *DependencyHealth, candidate string) {
	// Never replace a custom installation or install an incompatible distro
	// package. An existing Debian system Node may only need the npm package.
	if status.Path != "" && (h.system != "linux" || status.Path != "/usr/bin/node" || !supportedNode(status.Version)) {
		return
	}
	if status.Path == "" && h.system == "linux" && !supportedNode(candidate) {
		return
	}
	var option DependencyHealth
	h.describe("node", &option)
	status.InstallMethod = option.InstallMethod
	if option.Problem != "" {
		status.Problem = option.Problem
	}
}

func installNode(ctx context.Context, reporter jobs.Reporter) error {
	status := inspectNode(ctx, inspectRepairHost(ctx))
	var script string
	switch status.InstallMethod {
	case "homebrew":
		reporter.Event("info", "node.brew", "Installing Node.js and npm with Homebrew")
		script = "brew install node"
	case "apt":
		reporter.Event("info", "node.update", "Updating package lists")
		if err := (webInstallRunner{}).Run(ctx, "bash", "-lc", "sudo apt update -y"); err != nil {
			return err
		}
		script = "sudo apt install -y --no-remove --no-upgrade --no-install-recommends -o APT::Status-Fd=1 nodejs npm"
		reporter.Event("info", "node.packages", "Preparing Node.js and npm packages")
	default:
		return errors.New("Node.js setup is no longer available")
	}
	runner := webInstallRunner{onOutput: aptprogress.For("Node.js and npm packages", func(stage, text string, percent int) {
		if ctx.Err() == nil {
			reporter.Progress("node."+stage, text, percent)
		}
	})}
	if err := runner.Run(ctx, "bash", "-lc", script); err != nil {
		return err
	}
	reporter.Event("info", "node.verify", "Checking Node.js and npm")
	if ready := NodeToolchain(ctx); !ready.Available {
		return errors.New("Node.js or npm failed its version check")
	} else {
		reporter.Event("success", "node.ready", "Node.js is ready ("+ready.Version+")")
	}
	return nil
}
