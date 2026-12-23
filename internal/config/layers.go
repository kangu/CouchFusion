package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	yaml "gopkg.in/yaml.v3"
)

const WorkspaceConfigName = "couchfusion.yaml"

var (
	ErrInvalidConfig = errors.New("invalid CouchFusion configuration")
	ErrConfigChanged = errors.New("CouchFusion configuration changed since review")
)

type Source string

const (
	SourceEmbedded  Source = "embedded"
	SourceGlobal    Source = "global"
	SourceWorkspace Source = "workspace"
)

type SourceMap map[string]Source

type Effective struct {
	Config   Config    `json:"config"`
	Sources  SourceMap `json:"sources"`
	Revision string    `json:"revision,omitempty"`
}

type Override struct {
	// Revision is an optional edit precondition, never part of a YAML file.
	Revision  string                    `yaml:"-" json:"revision,omitempty"`
	Repos     map[string]RepoOverride   `yaml:"repos,omitempty" json:"repos,omitempty"`
	Modules   map[string]ModuleOverride `yaml:"modules,omitempty" json:"modules,omitempty"`
	Workspace *WorkspaceOverride        `yaml:"workspace,omitempty" json:"workspace,omitempty"`
	Prompts   *PromptOverride           `yaml:"prompts,omitempty" json:"prompts,omitempty"`
}

type RepoOverride struct {
	URL        *string `yaml:"url,omitempty" json:"url,omitempty"`
	Branch     *string `yaml:"branch,omitempty" json:"branch,omitempty"`
	Protocol   *string `yaml:"protocol,omitempty" json:"protocol,omitempty"`
	AuthPrompt *bool   `yaml:"authPrompt,omitempty" json:"authPrompt,omitempty"`
}

type ModuleOverride struct {
	Description *string `yaml:"description,omitempty" json:"description,omitempty"`
	Extends     *string `yaml:"extends,omitempty" json:"extends,omitempty"`
}

type WorkspaceOverride struct {
	DefaultRoot *string `yaml:"defaultRoot,omitempty" json:"defaultRoot,omitempty"`
}

type PromptOverride struct {
	DefaultLayerSelection *[]string `yaml:"defaultLayerSelection,omitempty" json:"defaultLayerSelection,omitempty"`
}

func LoadEffective(globalPath, workspaceRoot string) (Effective, error) {
	global, workspace, err := readLayers(globalPath, workspaceRoot)
	if err != nil {
		return Effective{}, err
	}
	effective, err := resolveLayers(global, workspace)
	if err != nil {
		return Effective{}, err
	}
	effective.Revision = configRevision(workspaceRoot, global, workspace)
	return effective, nil
}

// Include the target and both input files so a relink, an inherited change
// or an edit to an unknown YAML key invalidates the review.
func configRevision(root string, global, workspace []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q %t %d %t\n", root, global != nil, len(global), workspace != nil)
	h.Write(global)
	h.Write(workspace)
	return hex.EncodeToString(h.Sum(nil))
}

func readLayers(globalPath, workspaceRoot string) (global, workspace []byte, err error) {
	path, err := resolvePath(globalPath)
	if err != nil {
		return nil, nil, err
	}
	global, err = readOptionalFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("load global config: %w", err)
	}
	if strings.TrimSpace(workspaceRoot) != "" {
		workspace, err = readOptionalFile(filepath.Join(workspaceRoot, WorkspaceConfigName))
		if err != nil {
			return nil, nil, fmt.Errorf("load workspace config: %w", err)
		}
	}
	return global, workspace, nil
}

func readOptionalFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func resolveLayers(global, workspace []byte) (Effective, error) {
	base, sources, err := loadEmbeddedConfig()
	if err != nil {
		return Effective{}, err
	}
	for _, layer := range []struct {
		source Source
		data   []byte
	}{{SourceGlobal, global}, {SourceWorkspace, workspace}} {
		if layer.data == nil {
			continue
		}
		var override Override
		if err := yaml.Unmarshal(layer.data, &override); err != nil {
			return Effective{}, fmt.Errorf("%w: parse %s config: %v", ErrInvalidConfig, layer.source, err)
		}
		// Check the stored workspace layer before alias precedence can hide
		// a credential-bearing URL in a shadowed repository.
		if layer.source == SourceWorkspace {
			for key, repo := range override.Repos {
				if repo.URL != nil {
					if err := validateRepoURL(key, *repo.URL); err != nil {
						return Effective{}, err
					}
				}
			}
		}
		applyOverride(&base, sources, override, layer.source)
	}
	if err := validateEffective(&base); err != nil {
		return Effective{}, err
	}
	return Effective{Config: base, Sources: sources}, nil
}

func loadEmbeddedConfig() (Config, SourceMap, error) {
	var cfg Config
	if err := yaml.Unmarshal(embeddedDefaultConfig, &cfg); err != nil {
		return Config{}, nil, fmt.Errorf("parse embedded config: %w", err)
	}
	cfg.normalizeRepoKeys()
	if err := validateEffective(&cfg); err != nil {
		return Config{}, nil, err
	}
	return cfg, sourcesForConfig(cfg, SourceEmbedded), nil
}

func applyOverride(cfg *Config, sources SourceMap, override Override, source Source) {
	if cfg.Repos == nil {
		cfg.Repos = map[string]RepoConfig{}
	}
	for key, values := range override.Repos {
		if key == "create_app" {
			if _, explicit := override.Repos["new"]; explicit {
				continue
			}
			key = "new"
		}
		repo := cfg.Repos[key]
		if values.URL != nil {
			repo.URL = *values.URL
			sources["repos."+key+".url"] = source
		}
		if values.Branch != nil {
			repo.Branch = *values.Branch
			sources["repos."+key+".branch"] = source
		}
		if values.Protocol != nil {
			repo.Protocol = *values.Protocol
			sources["repos."+key+".protocol"] = source
		}
		if values.AuthPrompt != nil {
			repo.AuthPrompt = *values.AuthPrompt
			sources["repos."+key+".authPrompt"] = source
		}
		cfg.Repos[key] = repo
	}
	if cfg.Modules == nil {
		cfg.Modules = map[string]ModuleConfig{}
	}
	for key, values := range override.Modules {
		module := cfg.Modules[key]
		if values.Description != nil {
			module.Description = *values.Description
			sources["modules."+key+".description"] = source
		}
		if values.Extends != nil {
			module.Extends = *values.Extends
			sources["modules."+key+".extends"] = source
		}
		cfg.Modules[key] = module
	}
	if override.Workspace != nil && override.Workspace.DefaultRoot != nil {
		cfg.Workspace.DefaultRoot = *override.Workspace.DefaultRoot
		sources["workspace.defaultRoot"] = source
	}
	if override.Prompts != nil && override.Prompts.DefaultLayerSelection != nil {
		cfg.Prompts.DefaultLayerSelection = append([]string{}, (*override.Prompts.DefaultLayerSelection)...)
		sources["prompts.defaultLayerSelection"] = source
	}
}

func sourcesForConfig(cfg Config, source Source) SourceMap {
	sources := SourceMap{
		"workspace.defaultRoot":         source,
		"prompts.defaultLayerSelection": source,
	}
	for key := range cfg.Repos {
		prefix := "repos." + key + "."
		for _, field := range []string{"url", "branch", "protocol", "authPrompt"} {
			sources[prefix+field] = source
		}
	}
	for key := range cfg.Modules {
		prefix := "modules." + key + "."
		sources[prefix+"description"] = source
		sources[prefix+"extends"] = source
	}
	return sources
}

func validateEffective(cfg *Config) error {
	if err := cfg.validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	for _, module := range cfg.Prompts.DefaultLayerSelection {
		if _, ok := cfg.Modules[module]; !ok {
			return fmt.Errorf("%w: default module %q is not configured", ErrInvalidConfig, module)
		}
	}
	for key, repo := range cfg.Repos {
		if err := validateRepoURL(key, repo.URL); err != nil {
			return err
		}
	}
	return nil
}

func validateRepoURL(key, value string) error {
	parsed, err := url.Parse(value)
	if err != nil {
		return fmt.Errorf("%w: repo %q has invalid url", ErrInvalidConfig, key)
	}
	if parsed.User != nil {
		return fmt.Errorf("%w: repo %q URL must not contain credentials", ErrInvalidConfig, key)
	}
	return nil
}
