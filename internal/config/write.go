package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	yaml "gopkg.in/yaml.v3"
)

// Serialize read-modify-write operations, including requests from older clients.
var writeMu sync.Mutex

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

// WriteWorkspace updates only fields present in the submitted override. The
// document on disk must remain a sparse layer, never a copy of the defaults.
func WriteWorkspace(workspaceRoot, globalPath string, override Override) error {
	writeMu.Lock()
	defer writeMu.Unlock()

	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return fmt.Errorf("%w: workspace root is required", ErrInvalidConfig)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("%w: workspace root is unavailable", ErrInvalidConfig)
	}
	// Each launcher has its own writeMu. Keep other launchers out of the
	// entire read, validation and rename cycle, including first creation.
	unlock, err := lockWorkspace(root)
	if err != nil {
		return fmt.Errorf("lock workspace configuration: %w", err)
	}
	defer unlock()

	path := filepath.Join(root, WorkspaceConfigName)
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: workspace config must be a regular file", ErrInvalidConfig)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	global, current, err := readLayers(globalPath, root)
	if err != nil {
		return err
	}
	revision := configRevision(root, global, current)
	if override.Revision != "" && override.Revision != revision {
		return ErrConfigChanged
	}
	data, err := patchWorkspace(current, override)
	if err != nil {
		return fmt.Errorf("%w: edit workspace config: %v", ErrInvalidConfig, err)
	}
	if _, err := resolveLayers(global, data); err != nil {
		return err
	}
	if bytes.Equal(data, current) {
		return nil
	}
	return writeAtomic(path, data, func() error {
		// An external editor may have saved while we validated and staged the update.
		global, latest, err := readLayers(globalPath, root)
		if err != nil {
			return err
		}
		if configRevision(root, global, latest) != revision {
			return ErrConfigChanged
		}
		return nil
	})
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
