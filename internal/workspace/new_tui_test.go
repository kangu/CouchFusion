package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/nuxt-apps/couchfusion/internal/config"
	"github.com/nuxt-apps/couchfusion/internal/homepage"
	"github.com/nuxt-apps/couchfusion/internal/ui"
)

func TestHomepagePickerAfterScaffolding(t *testing.T) {
	for _, key := range []tea.KeyType{tea.KeyEnter, tea.KeyEsc} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, homepage.File), []byte(`{"template":"pending","page":false}`), 0644); err != nil {
			t.Fatal(err)
		}
		model := newAppModelWithDefaults(t.Context(), &config.Config{}, "shop", nil, "ac", "", false, ui.NewLogBuffer(20))
		model.Update(newAppResultMsg{pendingAt: root})
		if model.step != stepHomepage || !strings.Contains(model.View(), "Empty site") || !strings.Contains(model.View(), "Forma") {
			t.Fatal("missing picker")
		}
		model.Update(tea.KeyMsg{Type: tea.KeyDown})
		model.Update(tea.KeyMsg{Type: tea.KeyDown})
		model.Update(tea.KeyMsg{Type: key})
		want := "forma"
		if key == tea.KeyEsc {
			want = homepage.Pending
		}
		if got := homepage.Inspect(root); got == nil || got.Template != want {
			t.Fatalf("setup = %#v", got)
		}
	}
}

func TestNewAppReviewsAndPropagatesBuildRequirement(t *testing.T) {
	cfg := testWorkspaceConfig()
	cfg.Repos["new"] = config.RepoConfig{URL: "https://github.com/kangu/CouchFusion-StarterApp.git"}
	var received CreateSiteRequest
	model := newAppModelWithOperation(t.Context(), cfg, "shop", []string{"content"}, "ac", "", false, ui.NewLogBuffer(20),
		func(_ context.Context, request CreateSiteRequest, _ *ui.LogBuffer) error {
			received = request
			return nil
		})
	model.step = stepSummary
	if !model.requireSplitBuilds || !strings.Contains(model.View(), "build:public") {
		t.Fatal("standard starter should require both builds")
	}
	key := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}}
	model.Update(key)
	if model.requireSplitBuilds || !strings.Contains(model.View(), "when supported") {
		t.Fatal("could not select custom starter mode")
	}
	model.Update(key)
	model.runCreateCmd()()
	if !received.RequireSplitBuilds || received.Name != "shop" {
		t.Fatalf("request = %#v", received)
	}
}

func TestNewAppRequiresAndPropagatesDatabasePrefix(t *testing.T) {
	cfg := &config.Config{Modules: map[string]config.ModuleConfig{}}
	var receivedPrefix string
	model := newAppModelWithOperation(context.Background(), cfg, "", nil, "", "main", false, ui.NewLogBuffer(20), func(_ context.Context, request CreateSiteRequest, _ *ui.LogBuffer) error {
		receivedPrefix = request.DBLoginPrefix
		return nil
	})

	if model.prefixInput.Value() != "" {
		t.Fatalf("initial prefix = %q, want blank", model.prefixInput.Value())
	}
	if model.prefixInput.CharLimit != 2 {
		t.Fatalf("prefix character limit = %d, want 2", model.prefixInput.CharLimit)
	}
	model.nameField = 1
	model.focusNameField()
	model.updateNameStep(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if model.aborted || model.prefixInput.Value() != "q" {
		t.Fatalf("typing q aborted=%v prefix=%q, want ordinary text input", model.aborted, model.prefixInput.Value())
	}

	model.nameInput.SetValue("catalog")
	model.prefixInput.SetValue("A1")
	model.updateNameStep(tea.KeyMsg{Type: tea.KeyEnter})
	if model.step != stepName {
		t.Fatalf("step = %v, want name step after invalid prefix", model.step)
	}

	model.prefixInput.SetValue("ac")
	model.updateNameStep(tea.KeyMsg{Type: tea.KeyEnter})
	if model.step != stepModules {
		t.Fatalf("step = %v, want modules step", model.step)
	}

	model.modules = []string{}
	model.step = stepSummary
	if summary := model.viewSummaryStep(); !strings.Contains(summary, "Database") || !strings.Contains(summary, "ac-") {
		t.Fatalf("summary does not show database prefix: %q", summary)
	}
	message := model.runCreateCmd()()
	if result, ok := message.(newAppResultMsg); !ok || result.err != nil {
		t.Fatalf("message = %#v", message)
	}
	if receivedPrefix != "ac" {
		t.Fatalf("operation prefix = %q, want ac", receivedPrefix)
	}
}
