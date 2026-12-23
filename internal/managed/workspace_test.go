//go:build linux || darwin

package managed

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/project"
)

func prepareSite(t *testing.T, s *server) string {
	t.Helper()
	root := s.cfg.AppDir("blog")
	putFile(t, filepath.Join(root, "package.json"), `{"name":"blog-demo","scripts":{"dev":"nuxt dev","registry:build":"rebuild"}}`)
	putFile(t, filepath.Join(root, "app/components/content/Hero.vue"), "<template>Hi</template>\n")
	ts := "export default []"
	putFile(t, filepath.Join(root, "app/content-builder/component-definitions.ts"), ts)
	putFile(t, filepath.Join(root, "app/content-builder/component-definitions.json"), fmt.Sprintf(`{"version":1,"typescriptSha256":"%x","components":[{"id":"hero","label":"Hero","source":"app/components/content/Hero.vue","propCount":2}]}`, sha256.Sum256([]byte(ts))))
	return root
}

func TestOnlyConfiguredSitesAndWorkspaceAreVisible(t *testing.T) {
	s := testServer(t)
	w := dataOf[project.Workspace](t, get(s, wsPath))
	if w.Available || w.Problem == "" || len(w.Sites) != 1 || w.Sites[0].Warnings[0].Code != "package_missing" {
		t.Fatal("missing workspace not reported")
	}
	prepareSite(t, s)
	putFile(t, filepath.Join(s.cfg.AppDir("unlisted"), "package.json"), `{"name":"hidden"}`)
	w = dataOf[project.Workspace](t, get(s, wsPath))
	if !w.Available || len(w.Sites) != 1 || w.Sites[0].ID != "blog" || w.Sites[0].PackageManager != "bun" || w.Sites[0].PackageName != "blog-demo" || len(w.Layers) != 0 {
		t.Fatalf("workspace %+v", w)
	}
	for _, path := range []string{api + "/workspaces/not-this-one", wsPath + "/sites/unlisted", wsPath + "/sites/unlisted/components", wsPath + "/sites/blog%2f..%2funlisted", api + "/jobs/unknown", api + "/jobs/unknown/events"} {
		checkError(t, get(s, path), 404, "not_found")
	}
}

func TestManagedRegistryRejectsEverySymlink(t *testing.T) {
	for _, name := range []string{"app/components/content/Hero.vue", "app/components", "app/content-builder/component-definitions.json", "app/content-builder/component-definitions.ts", "."} {
		t.Run(name, func(t *testing.T) {
			s := testServer(t)
			root := prepareSite(t, s)
			initial := dataOf[project.ComponentRegistry](t, get(s, sitePath+"/components"))
			if initial.Status != project.ComponentRegistryReady || len(initial.Components) != 1 {
				t.Fatal(initial)
			}
			src := filepath.Join(root, name)
			if err := os.Rename(src, src+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Base(src)+".old", src); err != nil {
				t.Fatal(err)
			}
			w := get(s, sitePath+"/components")
			if strings.Contains(w.Body.String(), `"id":"hero"`) || strings.Contains(w.Body.String(), ".old") {
				t.Fatalf("followed symlink %s", name)
			}
			if reg := dataOf[project.ComponentRegistry](t, w); reg.Status != project.ComponentRegistryInvalid {
				t.Fatalf("unsafe registry: %s", w.Body)
			}
		})
	}
}

func TestSavedJobVisibilityAndReplay(t *testing.T) {
	s := testServer(t)
	j := jobs.Snapshot{ID: "stored", Type: "example", SiteID: "blog", WorkspaceID: "demo", Status: jobs.Succeeded, CreatedAt: time.Now(), Events: []jobs.Event{{ID: 4}, {ID: 5}}}
	if err := s.store.Save(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if got := dataOf[jobs.Snapshot](t, get(s, api+"/jobs/stored")); len(got.Events) != 2 {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		cursor string
		n      int
	}{{"4", 1}, {"5", 0}, {"bad", 2}} {
		w := get(s, api+"/jobs/stored/events?after="+tc.cursor)
		if w.Code != 200 || strings.Count(w.Body.String(), "event: job") != tc.n {
			t.Fatalf("cursor %s: %q", tc.cursor, w.Body)
		}
	}
	j.ID = "foreign"
	j.SiteID = "unlisted"
	if err := s.store.Save(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	checkError(t, get(s, api+"/jobs/foreign"), 404, "not_found")
}
