package config

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/nuxt-apps/couchfusion/internal/jsruntime"
)

var (
	windowsRoot = regexp.MustCompile(`^(?:[A-Za-z]:[\\/]|\\\\[^\\/]+[\\/][^\\/]+)`)
	moduleKey   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	scpRemote   = regexp.MustCompile(`^git@[A-Za-z0-9][A-Za-z0-9.-]*:[^?#\s]+$`)
)

// Validate fields being changed, without invalidating unrelated settings from
// older files. The complete result is checked separately after the merge.
func validateEdit(edit Override) error {
	if edit.Agent != nil {
		if edit.Agent.Provider == nil {
			return fmt.Errorf("%w: missing coding tool", ErrInvalidConfig)
		}
		switch *edit.Agent.Provider {
		case "off", "codex", "claude":
		default:
			return fmt.Errorf("%w: unknown coding tool", ErrInvalidConfig)
		}
	}
	if edit.Workspace != nil && edit.Workspace.Runtime != nil && !jsruntime.Valid(*edit.Workspace.Runtime) {
		return fmt.Errorf("%w: choose Bun or Node.js", ErrInvalidConfig)
	}
	if edit.Workspace != nil && edit.Workspace.DefaultRoot != nil {
		root := *edit.Workspace.DefaultRoot
		if root != strings.TrimSpace(root) || strings.IndexFunc(root, unicode.IsControl) >= 0 ||
			(root != "." && !strings.HasPrefix(root, "/") && !windowsRoot.MatchString(root)) {
			return fmt.Errorf("%w: expected an absolute root or .", ErrInvalidConfig)
		}
	}
	for key, repo := range edit.Repos {
		if !starterKey(key) && key != "create_app" {
			return fmt.Errorf("%w: unknown starter", ErrInvalidConfig)
		}
		if repo.Branch != nil && !validBranch(*repo.Branch) {
			return fmt.Errorf("%w: invalid branch name", ErrInvalidConfig)
		}
		if repo.URL != nil && !validRemote(*repo.URL) {
			return fmt.Errorf("%w: expected an HTTPS, SSH or local repository", ErrInvalidConfig)
		}
		if repo.Protocol != nil && *repo.Protocol != "ssh" && *repo.Protocol != "https" {
			return fmt.Errorf("%w: unknown protocol", ErrInvalidConfig)
		}
	}
	for key, module := range edit.Modules {
		if !moduleKey.MatchString(key) || (module.Extends != nil && strings.IndexFunc(*module.Extends, unicode.IsControl) >= 0) {
			return fmt.Errorf("%w: invalid module", ErrInvalidConfig)
		}
	}
	if edit.Prompts != nil && edit.Prompts.DefaultLayerSelection != nil {
		seen := map[string]bool{}
		for _, name := range *edit.Prompts.DefaultLayerSelection {
			if seen[name] {
				return fmt.Errorf("%w: duplicate default module", ErrInvalidConfig)
			}
			seen[name] = true
		}
	}
	seen := map[string]bool{}
	for _, path := range edit.Reset {
		if seen[path] || !resettable(path) {
			return fmt.Errorf("%w: invalid reset field", ErrInvalidConfig)
		}
		seen[path] = true
	}
	return nil
}

func starterKey(key string) bool {
	return key == "init" || key == "new" || key == "create_layer"
}

func resettable(path string) bool {
	if path == "workspace.defaultRoot" || path == "workspace.runtime" || path == "prompts.defaultLayerSelection" || path == "agent.provider" {
		return true
	}
	parts := strings.Split(path, ".")
	switch parts[0] {
	case "repos":
		return len(parts) == 3 && starterKey(parts[1]) &&
			(parts[2] == "url" || parts[2] == "branch" || parts[2] == "protocol" || parts[2] == "authPrompt")
	case "modules":
		return len(parts) >= 2 && moduleKey.MatchString(parts[1]) &&
			(len(parts) == 2 || (len(parts) == 3 && (parts[2] == "description" || parts[2] == "extends")))
	}
	return false
}

func validRemote(value string) bool {
	if scpRemote.MatchString(value) || strings.HasPrefix(value, "/") || windowsRoot.MatchString(value) {
		return strings.IndexFunc(value, unicode.IsControl) < 0 && !strings.ContainsAny(value, "?#")
	}
	u, err := url.Parse(value)
	if err != nil || u.Path == "" || u.Path == "/" || validateRepoURL("starter", value) != nil {
		return false
	}
	return (u.Scheme == "file" && u.Host == "" && strings.HasPrefix(u.Path, "/")) ||
		((u.Scheme == "https" || u.Scheme == "ssh") && u.Hostname() != "" && !strings.ContainsAny(value, " \t"))
}

func validBranch(value string) bool {
	if value == "" || value == "@" || value == "HEAD" || strings.HasPrefix(value, "-") ||
		strings.HasSuffix(value, ".") || strings.Contains(value, "..") || strings.Contains(value, "@{") ||
		strings.ContainsAny(value, " ~^:?*[\\") || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return false
	}
	for part := range strings.SplitSeq(value, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
