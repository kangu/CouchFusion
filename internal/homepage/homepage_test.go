package homepage

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func put(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func starterSite(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	site := filepath.Join(root, "apps", "test")
	put(t, filepath.Join(root, "layers/content/server/utils/starter-homepage.ts"), "export async function initializeStarterHomepage() {}")
	put(t, filepath.Join(site, "nuxt.config.ts"), "export default defineNuxtConfig({ runtimeConfig: { content: {\n            "+welcome+"\n        } } })\n")
	return site
}

func pendingSite(t *testing.T) string {
	t.Helper()
	site := starterSite(t)
	if prepared, err := Prepare(site, ""); err != nil || !prepared {
		t.Fatalf("Prepare = %t, %v", prepared, err)
	}
	return site
}

func TestHomepageCatalog(t *testing.T) {
	options := Options()
	if len(options) != 4 || options[0].ID != Empty {
		t.Fatal(options)
	}
	for _, opt := range options {
		t.Run(opt.ID, func(t *testing.T) {
			site := pendingSite(t)
			setup := Inspect(site)
			if setup == nil || setup.Template != Pending || !slices.Equal(setup.Choices, options) {
				t.Fatalf("pending = %#v", setup)
			}
			config := string(read(t, filepath.Join(site, "nuxt.config.ts")))
			if strings.Contains(config, welcome) || !strings.Contains(config, homepageImport) || !strings.Contains(config, "hasContent && starterHomepage.page") {
				t.Fatal(config)
			}
			if _, err := os.Stat(filepath.Join(site, "public/images")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("unexpected media before selection: %v", err)
			}
			if err := Choose(site, opt.ID); err != nil {
				t.Fatal(err)
			}
			setup = Inspect(site)
			if setup == nil || setup.Name != opt.Name || setup.Template != opt.ID || len(setup.Choices) > 0 {
				t.Fatalf("completed = %#v", setup)
			}
			saved := read(t, filepath.Join(site, File))
			if err := Choose(site, "offset"); !errors.Is(err, ErrConflict) {
				t.Fatalf("overwrite = %v", err)
			}
			if !bytes.Equal(saved, read(t, filepath.Join(site, File))) {
				t.Fatal("overwrote a completed choice")
			}
			var choice selection
			if err := json.Unmarshal(saved, &choice); err != nil {
				t.Fatal(err)
			}
			if opt.ID == Empty {
				if string(choice.Page) != "false" {
					t.Fatalf("empty page = %s", choice.Page)
				}
				if _, err := os.Stat(filepath.Join(site, "public/images")); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("media copied for empty site: %v", err)
				}
				return
			}
			var page struct {
				Title       string
				Description string
				Body        [][]json.RawMessage
				Meta        struct {
					Builder struct{ SectionNamesByID map[string]string }
				}
			}
			if err := json.Unmarshal(choice.Page, &page); err != nil {
				t.Fatal(err)
			}
			if page.Title != "Home" || page.Description == "" || len(page.Body) < 8 {
				t.Fatalf("incomplete page %q", page.Title)
			}
			registered := map[string]bool{}
			sections := map[string]bool{}
			for _, entry := range page.Body {
				if len(entry) != 2 {
					t.Fatalf("unexpected block %s", entry)
				}
				var id string
				if err := json.Unmarshal(entry[0], &id); err != nil {
					t.Fatal(err)
				}
				name := ""
				for _, word := range strings.Split(id, "-") {
					name += strings.ToUpper(word[:1]) + word[1:]
				}
				read(t, filepath.Join(site, "app/components/content", name+".vue"))
				registered[id] = true
				var props struct {
					Section string `json:"__builderSectionId"`
				}
				if err := json.Unmarshal(entry[1], &props); err != nil {
					t.Fatal(err)
				}
				if props.Section == "" || sections[props.Section] || page.Meta.Builder.SectionNamesByID[props.Section] == "" {
					t.Fatalf("missing or duplicate section %q", props.Section)
				}
				sections[props.Section] = true
			}
			if !registered["prompt-guide"] || !CanRender(opt.ID, func(id string) bool { return registered[id] }) {
				t.Error("page lacks registered blocks")
			}
			delete(registered, "story-split")
			if CanRender(opt.ID, func(id string) bool { return registered[id] }) {
				t.Error("accepted an incomplete registry")
			}
			assets, err := os.ReadDir(filepath.Join(site, "public/images/starter"))
			if err != nil || len(assets) == 0 {
				t.Fatalf("installed artwork: %v", err)
			}
			originals, err := files.ReadDir("media/" + opt.ID)
			if err != nil || len(assets) != len(originals) {
				t.Fatalf("copied the wrong media: %v", err)
			}
			for _, asset := range assets {
				if !bytes.Contains(choice.Page, []byte("/images/starter/"+asset.Name())) || !slices.Contains(choice.Images, "/images/starter/"+asset.Name()) {
					t.Errorf("unused image %q", asset.Name())
				}
			}
		})
	}
}

func TestChoiceIsCreateOnlyAcrossLaunchers(t *testing.T) {
	site := pendingSite(t)
	var wg sync.WaitGroup
	results := make(chan error, len(catalog))
	for _, option := range Options() {
		wg.Add(1)
		go func() { defer wg.Done(); results <- Choose(site, option.ID) }()
	}
	wg.Wait()
	close(results)
	count := 0
	for err := range results {
		if err == nil {
			count++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	if count != 1 {
		t.Fatalf("successful choices %d", count)
	}
}

func TestRejectInvalidOrChangedStarter(t *testing.T) {
	if ValidateChoice([]string{"auth"}, Empty) == nil {
		t.Error("allowed a choice without Content")
	}
	for _, id := range []string{"", Pending, "../offset", "other", "OFFSET"} {
		if Valid(id) || ValidateChoice([]string{"content"}, id) == nil {
			t.Fatalf("accepted id %q", id)
		}
	}
	site := starterSite(t)
	config := filepath.Join(site, "nuxt.config.ts")
	put(t, config, "export default { starterHomepage: myCustomHomepage }")
	if ok, err := Prepare(site, ""); ok || err != nil {
		t.Fatalf("custom app = %v, %v", ok, err)
	}
	if ok, err := Prepare(site, "forma"); ok || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unsupported explicit choice = %v, %v", ok, err)
	}
	if Inspect(site) != nil {
		t.Fatal("custom app offered a setup")
	}
	site = pendingSite(t)
	edit := `{"template":"pending","page":{"title":"Writer's draft"}}`
	put(t, filepath.Join(site, File), edit)
	if err := Choose(site, "stillwater"); !errors.Is(err, ErrConflict) || string(read(t, filepath.Join(site, File))) != edit {
		t.Fatal("changed seed replaced")
	}
}

func TestHandlesCRLFAndPreservesCustomBlocks(t *testing.T) {
	site := starterSite(t)
	cfg := filepath.Join(site, "nuxt.config.ts")
	put(t, cfg, strings.ReplaceAll(string(read(t, cfg)), "\n", "\r\n"))
	old := filepath.Join(site, "app/components/content/Parallax.vue")
	put(t, old, "<template>Custom parallax</template>")
	if ok, err := Prepare(site, "forma"); err != nil || !ok {
		t.Fatalf("explicit choice = %v, %v", ok, err)
	}
	if !strings.HasPrefix(string(read(t, cfg)), homepageImport+"\r\n") || Inspect(site).Template != "forma" {
		t.Fatal("lost line endings or explicit choice")
	}
	if string(read(t, old)) != "<template>Custom parallax</template>" {
		t.Fatal("customized block removed")
	}
}

func TestAssetCollisionAndRetry(t *testing.T) {
	site := pendingSite(t)
	name := filepath.Join(site, "public/images/starter/lake.webp")
	put(t, name, "custom image")
	if err := Choose(site, "stillwater"); !errors.Is(err, ErrConflict) {
		t.Fatalf("collision = %v", err)
	}
	if Inspect(site).Template != Pending || string(read(t, name)) != "custom image" {
		t.Fatal("partially committed homepage")
	}
	if entries, err := os.ReadDir(filepath.Dir(name)); err != nil || len(entries) != 1 {
		t.Fatalf("copied photos from a rejected template: %v, %v", entries, err)
	}
	// A retry after an interrupted copy can reuse intact starter files.
	photo, err := files.ReadFile("media/stillwater/boathouse.webp")
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(site, "public/images/starter/boathouse.webp"), string(photo))
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := Choose(site, "stillwater"); err != nil {
		t.Fatal(err)
	}
}

func TestRefusesSymlinkInStarter(t *testing.T) {
	for _, name := range []string{"app", "public", "public/images", "public/images/starter", File} {
		t.Run(name, func(t *testing.T) {
			site := starterSite(t)
			testPrepare := name == "app" || name == "public"
			if !testPrepare {
				if _, err := Prepare(site, ""); err != nil {
					t.Fatal(err)
				}
			}
			target := filepath.Join(site, name)
			if name == File {
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				t.Fatal(err)
			}
			outside := t.TempDir()
			if err := os.Symlink(outside, target); err != nil {
				t.Skip(err)
			}
			var err error
			if testPrepare {
				_, err = Prepare(site, "")
			} else {
				err = Choose(site, "offset")
			}
			if !errors.Is(err, ErrConflict) {
				t.Fatalf("symlink %s: %v", name, err)
			}
			entries, err := os.ReadDir(outside)
			if err != nil || len(entries) > 0 {
				t.Fatal("wrote through symlink")
			}
		})
	}
}
