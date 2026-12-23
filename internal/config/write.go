package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/nuxt-apps/couchfusion/internal/dirlock"
	yaml "gopkg.in/yaml.v3"
)

// Serialize read-modify-write operations, including requests from older clients.
var writeMu sync.Mutex

func lockWorkspace(root string) (func(), error) {
	unlock, err := dirlock.Try(root)
	if errors.Is(err, dirlock.ErrBusy) {
		return nil, ErrConfigChanged
	}
	return unlock, err
}

func WriteGlobal(path string, cfg Config) error {
	if err := validateEffective(&cfg); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode global config: %w", err)
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return writeAtomic(path, data, nil)
}

func WriteGlobalOverride(globalPath string, override Override) error {
	return writeOverride(globalPath, "", override)
}

func WriteWorkspace(workspaceRoot, globalPath string, override Override) error {
	if override.Agent != nil || slices.Contains(override.Reset, "agent.provider") {
		return fmt.Errorf("%w: coding tools are configured globally", ErrInvalidConfig)
	}
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return fmt.Errorf("%w: workspace root is required", ErrInvalidConfig)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("%w: workspace root is unavailable", ErrInvalidConfig)
	}
	return writeOverride(globalPath, root, override)
}

// Edit only the target layer. Older workspace clients can still submit a
// partial update without a revision, but never a deletion or a global edit.
func writeOverride(globalPath, root string, override Override) error {
	if override.Revision == "" && (root == "" || len(override.Reset) > 0) {
		return fmt.Errorf("%w: review revision is required", ErrInvalidConfig)
	}
	if err := validateEdit(override); err != nil {
		return err
	}
	path, scope, err := editTarget(globalPath, root)
	if err != nil {
		return err
	}
	writeMu.Lock()
	defer writeMu.Unlock()

	parent := filepath.Dir(path)
	if scope == SourceGlobal {
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return fmt.Errorf("create config directory: %w", err)
		}
	}
	// Each launcher has its own writeMu. Keep other launchers out of the
	// entire read, validation and rename cycle, including first creation.
	unlock, err := lockWorkspace(parent)
	if err != nil {
		return fmt.Errorf("lock %s configuration: %w", scope, err)
	}
	defer unlock()

	if err := checkTarget(path); err != nil {
		return err
	}
	global, workspace, err := readLayers(globalPath, root)
	if err != nil {
		return err
	}
	revision := configRevision(path, global, workspace)
	if override.Revision != "" && override.Revision != revision {
		return ErrConfigChanged
	}
	current := workspace
	if scope == SourceGlobal {
		current = global
	}
	data, err := patchLayer(current, override, scope == SourceGlobal)
	if err != nil {
		return fmt.Errorf("%w: edit %s config: %v", ErrInvalidConfig, scope, err)
	}
	if scope == SourceGlobal {
		global = data
	} else {
		workspace = data
	}
	if _, err := resolveLayers(global, workspace); err != nil {
		return err
	}
	if bytes.Equal(data, current) {
		return nil
	}
	return writeAtomic(path, data, func() error {
		// An external editor may have saved while we validated and staged the update.
		if err := checkTarget(path); err != nil {
			return err
		}
		global, latest, err := readLayers(globalPath, root)
		if err != nil {
			return err
		}
		if configRevision(path, global, latest) != revision {
			return ErrConfigChanged
		}
		return nil
	})
}

func checkTarget(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: config must be a regular file", ErrInvalidConfig)
	}
	return nil
}

func writeAtomic(path string, data []byte, beforeRename func() error) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("config path is empty")
	}
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	temporary, err := os.CreateTemp(parent, ".couchfusion-config-*.yaml")
	if err != nil {
		return fmt.Errorf("create temporary config: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return fmt.Errorf("secure temporary config: %w", err)
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return fmt.Errorf("write temporary config: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("sync temporary config: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close temporary config: %w", err)
	}
	if beforeRename != nil {
		if err := beforeRename(); err != nil {
			return err
		}
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}
