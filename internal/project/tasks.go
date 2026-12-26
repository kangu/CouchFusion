package project

import (
	"errors"
	"sort"
	"strings"

	"github.com/nuxt-apps/couchfusion/internal/jsruntime"
)

var ErrTaskNotFound = errors.New("site task was not found")

type Task struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	LongRunning bool   `json:"longRunning"`
}

type Command struct {
	Executable  string
	Args        []string
	Dir         string
	Environment map[string]string
}

type Catalog struct{}

func (Catalog) Tasks(site Site) []Task {
	tasks := []Task{{ID: "install", Name: "Install dependencies", Kind: "install"}}
	standard := []string{"dev", "build", "preview", "test"}
	if site.SplitBuilds {
		standard = []string{"dev", "build", "build:public", "build:admin", "preview", "preview:public", "preview:admin", "test"}
	}
	seen := map[string]struct{}{}
	for _, name := range standard {
		if site.Scripts[name] == "" {
			continue
		}
		seen[name] = struct{}{}
		tasks = append(tasks, scriptTask(name, scriptKind(name)))
	}
	custom := make([]string, 0, len(site.Scripts))
	for name := range site.Scripts {
		if _, exists := seen[name]; !exists && validScriptName(name) {
			custom = append(custom, name)
		}
	}
	sort.Strings(custom)
	for _, name := range custom {
		tasks = append(tasks, scriptTask(name, "script"))
	}
	return tasks
}

func (Catalog) Resolve(site Site, taskID string) (Command, error) {
	manager := "bun"
	if site.Runtime == jsruntime.Node {
		manager = "npm"
	}
	if taskID == "install" {
		args := []string{"install"}
		if site.Runtime == jsruntime.Node {
			for _, dependency := range site.Dependencies {
				if strings.HasPrefix(dependency, "file:../../layers/") {
					// npm otherwise links local layers without their dependencies.
					args = append(args, "--install-links")
					break
				}
			}
		}
		return Command{Executable: manager, Args: args, Dir: site.Root}, nil
	}
	name, ok := strings.CutPrefix(taskID, "script:")
	if !ok || !validScriptName(name) || site.Scripts[name] == "" {
		return Command{}, ErrTaskNotFound
	}
	args := []string{"run", name}
	if site.Runtime == jsruntime.Bun {
		// Respect an explicit Bun choice even for a Node shebang on a
		// machine with both tools. Leave pre-choice sites unchanged.
		args = []string{"run", "--bun", name}
	}
	return Command{Executable: manager, Args: args, Dir: site.Root}, nil
}

func scriptTask(name, kind string) Task {
	return Task{
		ID:          "script:" + name,
		Name:        name,
		Kind:        kind,
		LongRunning: kind == "dev" || kind == "preview",
	}
}

func scriptKind(name string) string {
	switch name {
	case "dev", "build", "preview", "test":
		return name
	case "build:public", "build:admin":
		return "build"
	case "preview:public", "preview:admin":
		return "preview"
	default:
		return "script"
	}
}

func validScriptName(name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && name != "." && name != ".." && !strings.HasPrefix(name, "-") && !strings.ContainsAny(name, `/\`) && !strings.ContainsAny(name, "\r\n\t ")
}
