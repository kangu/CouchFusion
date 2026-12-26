package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/homepage"
	"github.com/nuxt-apps/couchfusion/internal/onboarding"
	"github.com/nuxt-apps/couchfusion/internal/processes"
	"github.com/nuxt-apps/couchfusion/internal/project"
)

func TestHomepageSetupRequiresInstalledPendingContentSite(t *testing.T) {
	deps := validOnboardingDependencies(nil)
	site := &deps.Projects.(*projectFake).site
	site.Root = t.TempDir()
	service := newServiceForTest(t, deps)
	choose := func(id string, want ErrorCode) {
		t.Helper()
		if _, err := service.SetupHomepage(t.Context(), "w1", "shop", id); errorCode(err) != want {
			t.Fatalf("choose %q = %v, want %s", id, err, want)
		}
	}
	choose("../forma", ErrorValidation)
	choose("forma", ErrorConflict)
	if err := os.WriteFile(filepath.Join(site.Root, homepage.File), []byte(`{"template":"pending","page":false}`), 0644); err != nil {
		t.Fatal(err)
	}
	site.Homepage = homepage.Inspect(site.Root)
	choose("empty", ErrorConflict)
	site.DependenciesInstalled = true
	for _, task := range []string{"script:dev", "script:preview", "script:build", "script:generate",
		"script:build:public", "script:build:admin", "script:preview:public", "script:preview:admin"} {
		if _, _, _, err := service.resolveTask(t.Context(), "w1", "shop", task); errorCode(err) != ErrorConflict {
			t.Fatalf("started %q before setup: %v", task, err)
		}
	}
	if _, err := service.StartComponentPreviewHost(t.Context(), "w1", "shop"); errorCode(err) != ErrorConflict {
		t.Fatalf("started preview host before setup: %v", err)
	}
	choose("forma", ErrorConflict) // A ready registry with only "hero" is insufficient.
	registry := &deps.Components.(*componentServiceFake).registry
	for _, id := range []string{"site-masthead", "product-switch", "story-split", "image-choices", "panoramic-story", "detail-rows", "prompt-guide", "contact-band"} {
		registry.Components = append(registry.Components, project.ComponentDefinition{ID: id})
	}
	registry.Status = project.ComponentRegistryStale
	choose("forma", ErrorConflict)
	registry.Status = project.ComponentRegistryReady
	result, err := service.SetupHomepage(t.Context(), "w1", "shop", "forma")
	if err != nil || result.Homepage == nil || result.Homepage.Name != "Forma" || len(result.Homepage.Choices) > 0 {
		t.Fatalf("setup: %#v %v", result, err)
	}
	choose("empty", ErrorConflict) // A stale client still sees the pending choice.
	if homepage.Inspect(site.Root).Template != "forma" {
		t.Fatal("lost template")
	}
}

func TestFinishSiteRequiresRunningServerAndCommittedChoice(t *testing.T) {
	for _, id := range []string{"empty", "offset"} {
		t.Run(id, func(t *testing.T) {
			deps := validOnboardingDependencies(nil)
			site := &deps.Projects.(*projectFake).site
			store := &onboardingStoreFake{state: onboarding.State{Version: 1, Status: onboarding.StatusActive, WorkspaceID: "w1", SiteID: "shop"}}
			manager := &processManagerFake{}
			deps.Onboarding, deps.Processes = store, manager
			service := newServiceForTest(t, deps)
			finish := func() error {
				_, err := service.UpdateOnboarding(t.Context(), onboarding.Action{Type: onboarding.ActionFinishSite})
				return err
			}
			site.Homepage = &homepage.Setup{Template: homepage.Pending}
			site.DependenciesInstalled = true
			if err := finish(); errorCode(err) != ErrorValidation {
				t.Fatal("finished before selecting a homepage")
			}
			site.Homepage = homepage.Selected(id)
			if err := finish(); errorCode(err) != ErrorValidation {
				t.Fatal("finished before starting dev")
			}
			manager.found = processes.Snapshot{ID: "dev-1", Status: processes.Running, TaskID: "script:dev"}
			store.state.ActiveJobID = "install"
			if err := finish(); errorCode(err) != ErrorValidation {
				t.Fatal("finished with an active job")
			}
			store.state.ActiveJobID = ""
			if err := finish(); err != nil {
				t.Fatal(err)
			}
			got := store.state
			if got.Status != onboarding.StatusCompleted || got.CompletedAt == nil || got.PlacementConfirmedAt != nil || got.PreviewConfirmedAt != nil || got.ComponentID != "" {
				t.Fatalf("completed journey: %+v", got)
			}
		})
	}
}
