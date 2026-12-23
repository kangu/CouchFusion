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
	"unicode/utf8"

	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/managed/state"
)

const componentsURL = sitePath + "/components"
const heroSource = "app/components/content/Hero.vue"

func TestComponentSourceBoundariesAndUsage(t *testing.T) {
	s := testServer(t)
	root := testRepo(t, s)
	putFile(t, filepath.Join(root, "app/pages/Index.vue"), "<Hero/>\n<hero>\nconst a = resolveComponent('Hero')\nimport component from '../components/content/Hero.vue'\n")
	putFile(t, filepath.Join(root, "app/content-builder/excluded.ts"), "resolveComponent('Hero')")
	putFile(t, filepath.Join(root, "app/node_modules/excluded.vue"), "<Hero/>")
	use := dataOf[componentUsage](t, get(s, componentsURL+"/hero/usage"))
	if use.Git != "tracked_clean" || use.PageScan != "unavailable" || len(use.CodeReferences) != 4 || use.CodeReferences[3].Line != 4 || len(use.SHA256) != 64 || use.Source != heroSource {
		t.Fatalf("bad usage %+v", use)
	}
	source := strings.Repeat("x", 256*1024-1) + "猫 and more"
	putFile(t, filepath.Join(root, heroSource), source)
	got := dataOf[componentSource](t, get(s, componentsURL+"/hero/source"))
	if !got.Truncated || !utf8.ValidString(got.Content) || len(got.Content) != 256*1024-1 || got.Size != len(source) || got.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(source))) {
		t.Fatal("truncation cut a rune or changed the source digest")
	}
	checkError(t, get(s, componentsURL+"/unknown/source"), 404, "not_found")
	checkError(t, get(s, componentsURL+"/a%2fb/source"), 422, "validation")
}

func TestUsageScanSortsBeforeCappingMatches(t *testing.T) {
	s := testServer(t)
	root := prepareSite(t, s)
	for i := 210; i >= 0; i-- {
		putFile(t, filepath.Join(root, fmt.Sprintf("app/%03d.vue", i)), "<Hero/>")
	}
	use := dataOf[componentUsage](t, get(s, componentsURL+"/hero/usage"))
	if len(use.CodeReferences) != 200 || use.CodeReferences[0].Path != "app/000.vue" || use.CodeReferences[199].Path != "app/199.vue" {
		t.Fatal("wrong 200 matches")
	}
}

func TestManagedTrashRestoreAndRegistryThroughDev(t *testing.T) {
	s := testServer(t)
	s.registryQuiet = 20 * time.Millisecond
	root := testRepo(t, s)
	fakeDev(t, s)
	startDev(t, s)
	usage := dataOf[componentUsage](t, get(s, componentsURL+"/hero/usage"))
	if usage.PageScan != "ok" || len(usage.Pages) != 0 {
		t.Fatalf("dev did not scan usage %+v", usage)
	}
	endpoint := componentsURL + "/hero"
	checkError(t, perform(s.control(true), tailRequest("DELETE", endpoint, `{"expectedSha256":"old","acknowledgeUsage":true}`)), 409, "conflict")
	putFile(t, filepath.Join(root, "app/pages/index.vue"), "<Hero/>")
	body := fmt.Sprintf(`{"expectedSha256":%q,"acknowledgeUsage":false}`, usage.SHA256)
	checkError(t, perform(s.control(true), tailRequest("DELETE", endpoint, body)), 409, "conflict")
	body = strings.Replace(body, "false", "true", 1)
	w := perform(s.control(true), tailRequest("DELETE", endpoint, body))
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	j := waitJob(t, s, dataOf[jobs.Snapshot](t, w).ID)
	if j.Status != jobs.Succeeded || !strings.Contains(string(j.Result), `"componentId":"hero"`) {
		t.Fatalf("delete: %+v", j.Error)
	}
	if _, err := os.Lstat(filepath.Join(root, heroSource)); !os.IsNotExist(err) {
		t.Fatal("source still present")
	}
	if _, err := os.Stat(s.marker("blog")); !os.IsNotExist(err) {
		t.Fatal("marker left behind")
	}
	list := dataOf[[]trashEntry](t, get(s, componentsURL+"/trash"))
	if len(list) != 1 || !list[0].Restorable || list[0].TrashID != j.ID || list[0].ComponentID != "hero" {
		t.Fatalf("bad trash %+v", list)
	}
	restore := componentsURL + "/trash/" + j.ID + "/restore"
	putFile(t, filepath.Join(root, heroSource), "other contents")
	checkError(t, post(s, restore, "{}"), 409, "conflict")
	if b, _ := os.ReadFile(filepath.Join(root, heroSource)); string(b) != "other contents" {
		t.Fatal("restore overwrote new file")
	}
	if err := os.Remove(filepath.Join(root, heroSource)); err != nil {
		t.Fatal(err)
	}
	restored := postJob(t, s, restore, "{}")
	if !strings.Contains(string(restored.Result), j.ID) {
		t.Fatal("missing trash ID")
	}
	for _, p := range []string{root, filepath.Join(s.cfg.Server.StateDir, "trash", j.ID)} {
		if b, err := os.ReadFile(filepath.Join(p, heroSource)); err != nil || string(b) != "<template>Hi</template>\n" {
			t.Fatal("lost original or trash copy")
		}
	}
	checkError(t, post(s, restore, "{}"), 409, "conflict")
	checkError(t, post(s, componentsURL+"/trash/missing/restore", "{}"), 404, "not_found")
	rebuild := postJob(t, s, componentsURL+"/registry/rebuild", "{}")
	if !strings.Contains(string(rebuild.Result), `"components":1`) {
		t.Fatal("bad rebuild result")
	}
}

func TestRestoreRejectsTamperedBackupAndEscapingDirectory(t *testing.T) {
	s := testServer(t)
	root := prepareSite(t, s)
	trash := filepath.Join(s.cfg.Server.StateDir, "trash", "one", heroSource)
	putFile(t, trash, "changed")
	row := state.TrashRow{Site: "blog", ID: "one", Path: trash, Source: heroSource, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("original")))}
	if err := s.store.RecordTrash(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, heroSource)); err != nil {
		t.Fatal(err)
	}
	endpoint := componentsURL + "/trash/one/restore"
	w := post(s, endpoint, "{}")
	if w.Code == 202 {
		j := waitJob(t, s, dataOf[jobs.Snapshot](t, w).ID)
		if j.Status != jobs.Failed {
			t.Fatal("restored corrupted backup")
		}
	} else {
		checkError(t, w, 409, "conflict")
	}
	putFile(t, trash, "original")
	outside := t.TempDir()
	parent := filepath.Dir(filepath.Join(root, heroSource))
	if err := os.Remove(parent); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, parent); err != nil {
		t.Fatal(err)
	}
	checkError(t, post(s, endpoint, "{}"), 409, "conflict")
	if _, err := os.Stat(filepath.Join(outside, "Hero.vue")); !os.IsNotExist(err) {
		t.Fatal("wrote outside site")
	}
}

func TestAtomicRestoreDoesNotOverwriteOrFollowLinks(t *testing.T) {
	s := testServer(t)
	root := prepareSite(t, s)
	files := s.appFiles("blog")
	if err := files.createExclusive(heroSource, []byte("overwrite"), 0664); err == nil {
		t.Fatal("overwrote a file")
	}
	original := filepath.Join(root, heroSource)
	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", original); err != nil {
		t.Fatal(err)
	}
	if err := files.createExclusive(heroSource, []byte("symlink"), 0664); err == nil {
		t.Fatal("followed a dangling symlink")
	}
	if err := files.createExclusive("../escape.vue", []byte("escape"), 0664); err == nil {
		t.Fatal("accepted parent traversal")
	}
}
