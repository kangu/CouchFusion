package config

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkspaceEditWhileAnotherLauncherHoldsLock(t *testing.T) {
	const childRoot = "COUCHFUSION_TEST_CONFIG_LOCK_ROOT"
	if root := os.Getenv(childRoot); root != "" {
		value := "/second"
		err := WriteWorkspace(root, filepath.Join(root, "global.yaml"), Override{Workspace: &WorkspaceOverride{DefaultRoot: &value}})
		if !errors.Is(err, ErrConfigChanged) {
			t.Fatalf("concurrent edit returned %v, want a conflict", err)
		}
		return
	}

	root := t.TempDir()
	path := filepath.Join(root, WorkspaceConfigName)
	const original = "workspace: {defaultRoot: /first}\n"
	writeConfigFixture(t, path, original)
	unlock, err := lockWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkspaceEditWhileAnotherLauncherHoldsLock$")
	cmd.Env = append(os.Environ(), childRoot+"="+root)
	output, err := cmd.CombinedOutput()
	unlock()
	if err != nil {
		t.Fatalf("other launcher: %v\n%s", err, output)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != original {
		t.Fatalf("concurrent writer replaced the file: %q, %v", data, err)
	}
	value := "/retry"
	if err := WriteWorkspace(root, filepath.Join(root, "global.yaml"), Override{Workspace: &WorkspaceOverride{DefaultRoot: &value}}); err != nil {
		t.Fatalf("retry after unlock: %v", err)
	}
}
