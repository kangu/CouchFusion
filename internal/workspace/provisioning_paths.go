package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nuxt-apps/couchfusion/internal/gitutil"
)

var ErrUnsafePath = errors.New("provisioning requires ordinary files and directories")

type browserSetupKey struct{}

// ForBrowser opts the shared provisioning operations into unattended Git and
// strict destination checks. Terminal users may have deliberately linked roots.
func ForBrowser(ctx context.Context) context.Context {
	return context.WithValue(gitutil.WithoutPrompts(ctx), browserSetupKey{}, true)
}

// Inspect every directory before inspecting its children. Lstat also catches
// dangling links, which would otherwise look like new destinations.
func checkDirectories(ctx context.Context, dirs ...string) error {
	if ctx.Value(browserSetupKey{}) != true {
		return nil
	}
	for _, dir := range dirs {
		if err := checkEntry(dir, true); err != nil {
			return err
		}
	}
	return nil
}

func checkEntry(path string, directory bool) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if directory && info.IsDir() || !directory && info.Mode().IsRegular() {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrUnsafePath, path)
}

// A starter controls its checkout. Check the entire set of generated paths
// before removing Git history or writing even the first configuration file.
func checkStarter(ctx context.Context, target string) error {
	if ctx.Value(browserSetupKey{}) != true {
		return nil
	}
	if err := checkDirectories(ctx, filepath.Dir(target), target, filepath.Join(target, ".git"), filepath.Join(target, "docs")); err != nil {
		return err
	}
	for _, name := range []string{"package.json", "nuxt.config.ts", ".env", "couchfusion.json", "docs/module_setup.json"} {
		if err := checkEntry(filepath.Join(target, name), false); err != nil {
			return err
		}
	}
	return nil
}
