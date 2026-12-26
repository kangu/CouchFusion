package project

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSiteRuntimeDrivesAllLocalTasks(t *testing.T) {
	for _, tt := range []struct {
		name, runtime, manager, lock, exe string
	}{
		{"legacy defaults to Bun", "", "", "", "bun"},
		{"site choice wins over starter artifacts", "node", "bun@1.2.0", "bun.lock", "npm"},
		{"Bun choice wins over npm artifacts", "bun", "npm@10", "package-lock.json", "bun"},
		{"package manager", "", "npm@10.1.0", "bun.lock", "npm"},
		{"existing npm project", "", "", "package-lock.json", "npm"},
		{"existing bun project", "", "", "bun.lockb", "bun"},
		{"untrusted package manager", "", "/tmp/evil", "", "bun"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			app := filepath.Join(root, "apps", "example")
			if err := os.MkdirAll(app, 0700); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{
				"package.json":     `{"packageManager":"` + tt.manager + `","scripts":{"dev":"nuxt dev","build":"nuxt build","registry:build":"handled by the project"}}`,
				"couchfusion.json": `{"runtime":"` + tt.runtime + `"}`,
			}
			if tt.lock != "" {
				files[tt.lock] = ""
			}
			for name, content := range files {
				if err := os.WriteFile(filepath.Join(app, name), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			site, err := (Inspector{}).Site(t.Context(), root, "example")
			if err != nil {
				t.Fatal(err)
			}
			for _, task := range []string{"install", "script:dev", "script:build", "script:registry:build"} {
				command, err := (Catalog{}).Resolve(site, task)
				if err != nil || command.Executable != tt.exe || command.Dir != site.Root {
					t.Fatalf("%s: %+v, %v", task, command, err)
				}
				if tt.exe == "npm" && task == "script:dev" && !reflect.DeepEqual(command.Args, []string{"run", "dev"}) {
					t.Fatalf("npm script args = %v", command.Args)
				}
			}
		})
	}
}

func TestSplitBuildTasksAndPreviews(t *testing.T) {
	catalog := Catalog{}
	site := Site{SplitBuilds: true, Scripts: map[string]string{
		"build:public": "site build public", "build:admin": "site build admin",
		"preview:public": "site preview public", "preview:admin": "site preview admin",
	}}
	for _, runtime := range []string{"node", "bun"} {
		site.Runtime = runtime
		tasks := catalog.Tasks(site)
		if len(tasks) != 5 {
			t.Fatalf("unexpected tasks: %v", tasks)
		}
		for i, name := range []string{"build:public", "build:admin", "preview:public", "preview:admin"} {
			task := tasks[i+1]
			kind, _, _ := strings.Cut(name, ":")
			if task.ID != "script:"+name || task.Kind != kind || task.LongRunning != (kind == "preview") {
				t.Fatalf("incorrect task: %v", task)
			}
			manager, args := "npm", []string{"run", name}
			if runtime == "bun" {
				manager, args = "bun", []string{"run", "--bun", name}
			}
			cmd, err := catalog.Resolve(site, task.ID)
			if err != nil || cmd.Executable != manager || !reflect.DeepEqual(cmd.Args, args) {
				t.Fatalf("incorrect command: %+v, %v", cmd, err)
			}
		}
	}
	site.SplitBuilds = false
	for _, task := range catalog.Tasks(site)[1:] {
		if task.Kind != "script" || task.LongRunning {
			t.Fatalf("reclassified an unmarked custom script: %v", task)
		}
	}
}

func TestCatalogReturnsInstallThenStandardAndCustomScripts(t *testing.T) {
	site := Site{
		ID:   "shop",
		Root: filepath.Join(string(filepath.Separator), "workspace", "apps", "shop"),
		Scripts: map[string]string{
			"publish-site": "node publish.mjs",
			"test":         "vitest",
			"dev":          "nuxt dev",
			"build":        "nuxt build",
			"preview":      "nuxt preview",
		},
	}

	tasks := (Catalog{}).Tasks(site)

	got := make([]string, len(tasks))
	for index, task := range tasks {
		got[index] = task.ID
	}
	want := []string{"install", "script:dev", "script:build", "script:preview", "script:test", "script:publish-site"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("task IDs = %#v, want %#v", got, want)
	}
	if !tasks[1].LongRunning || !tasks[3].LongRunning || tasks[2].LongRunning {
		t.Fatalf("long-running flags = %#v", tasks)
	}
}

func TestCatalogResolvesCommandsWithoutUsingScriptBodies(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "workspace", "apps", "shop")
	site := Site{Root: root, Scripts: map[string]string{"dev": "nuxt dev --host 0.0.0.0"}}
	catalog := Catalog{}

	install, err := catalog.Resolve(site, "install")
	if err != nil {
		t.Fatal(err)
	}
	if install.Executable != "bun" || !reflect.DeepEqual(install.Args, []string{"install"}) || install.Dir != root {
		t.Fatalf("install command = %#v", install)
	}

	dev, err := catalog.Resolve(site, "script:dev")
	if err != nil {
		t.Fatal(err)
	}
	if dev.Executable != "bun" || !reflect.DeepEqual(dev.Args, []string{"run", "dev"}) || dev.Dir != root {
		t.Fatalf("dev command = %#v", dev)
	}
	if reflect.DeepEqual(dev.Args, []string{"nuxt", "dev", "--host", "0.0.0.0"}) {
		t.Fatalf("script body leaked into args: %#v", dev.Args)
	}
}

func TestCatalogRejectsUndeclaredAndMalformedTaskIDs(t *testing.T) {
	catalog := Catalog{}
	site := Site{Root: "/workspace/apps/shop", Scripts: map[string]string{"dev": "nuxt dev"}}

	for _, taskID := range []string{"script:publish", "dev", "script:", "script:../dev"} {
		if _, err := catalog.Resolve(site, taskID); !errors.Is(err, ErrTaskNotFound) {
			t.Errorf("Resolve(%q) error = %v, want ErrTaskNotFound", taskID, err)
		}
	}
}

func TestCatalogRejectsDeclaredScriptNameThatLooksLikeAnOption(t *testing.T) {
	site := Site{Root: "/workspace/apps/shop", Scripts: map[string]string{"--watch": "node watch.mjs"}}
	tasks := (Catalog{}).Tasks(site)
	if len(tasks) != 1 || tasks[0].ID != "install" {
		t.Fatalf("Tasks() = %#v, want install only", tasks)
	}

	_, err := (Catalog{}).Resolve(site, "script:--watch")

	if !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("Resolve() error = %v, want ErrTaskNotFound", err)
	}
}
