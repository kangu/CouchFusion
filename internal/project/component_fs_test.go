package project

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

func TestComponentRegistryWorksWithRootedFileSystems(t *testing.T) {
	const base = "app/content-builder/component-definitions"
	for _, tc := range []struct {
		id     string
		expect ComponentRegistryStatus
	}{{"hero", ComponentRegistryReady}, {".", ComponentRegistryInvalid}, {"..", ComponentRegistryInvalid}, {strings.Repeat("x", 257), ComponentRegistryInvalid}} {
		manifest := fmt.Sprintf(`{"version":1,"typescriptSha256":"%x","components":[{"id":%q,"label":"hero","source":"Hero.vue","propCount":0}]}`, sha256.Sum256(nil), tc.id)
		files := fstest.MapFS{base + ".json": {Data: []byte(manifest)}, base + ".ts": {}, "Hero.vue": {}}
		got := (ComponentInspector{}).InspectFS(t.Context(), files)
		if got.Status != tc.expect {
			t.Fatalf("registry for %q: %+v", tc.id, got)
		}
	}
}
