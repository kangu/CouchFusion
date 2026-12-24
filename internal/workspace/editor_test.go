package workspace

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/couchdb"
)

func editorResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

func editorFixture(t *testing.T, mode string, handle func(*http.Request) *http.Response) CreateSiteRequest {
	t.Helper()
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = authTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme+"://"+r.Host != couchdb.DefaultURL || r.URL.RawQuery != "" {
			t.Fatal("account setup left local CouchDB")
		}
		if r.URL.Path != "/_session" {
			if name, password, ok := r.BasicAuth(); !ok || name != "local" || password != "admin-secret" {
				t.Fatal("wrong provisioning credentials")
			}
		}
		switch r.URL.Path {
		case "/_node/_local/_config/chttpd_auth/secret":
			return editorResponse(200, `"test-secret"`), nil
		case "/_users/org.couchdb.user:local":
			return editorResponse(200, `{}`), nil
		case "/_node/_local/_config/admins/ac-writer":
			return editorResponse(404, `{}`), nil
		}
		return handle(r), nil
	})
	return CreateSiteRequest{
		Root: newWorkspaceFixture(t), Name: "demo", DBLoginPrefix: "ac", Modules: []string{"auth", "content"},
		Auth:   &AuthCredentials{Username: "local", Password: "admin-secret"},
		Editor: &EditorAccount{Mode: mode, Username: "writer", Password: " editor-secret-value "},
	}
}

func checkEditorLogin(t *testing.T, r *http.Request) {
	t.Helper()
	var body map[string]string
	if r.Method != "POST" || r.URL.Path != "/_session" || r.Header.Get("Authorization") != "" ||
		json.NewDecoder(r.Body).Decode(&body) != nil || body["name"] != "ac-writer" || body["password"] != " editor-secret-value " {
		t.Fatal("expected a password check for the scoped account only")
	}
}

func TestCreateSiteEditorAfterScaffolding(t *testing.T) {
	clone := &fakeClone{scaffoldSite: true}
	events := &recordingEventSink{}
	var writes, checks int
	request := editorFixture(t, "create", func(r *http.Request) *http.Response {
		if r.URL.Path == "/_session" {
			checkEditorLogin(t, r)
			checks++
			return editorResponse(200, `{"ok":true,"name":"ac-writer","roles":["editor"]}`)
		}
		if r.URL.Path != "/_users/org.couchdb.user:ac-writer" {
			t.Fatal("unexpected account lookup")
		}
		if r.Method == "GET" && clone.calls == 0 {
			return editorResponse(404, `{}`)
		}
		if _, err := os.Stat(filepath.Join(clone.target, "couchfusion.json")); err != nil || r.Method != "PUT" {
			t.Fatal("editor must only be created after the site is configured")
		}
		var doc map[string]any
		if json.NewDecoder(r.Body).Decode(&doc) != nil || !reflect.DeepEqual(doc, map[string]any{
			"_id": "org.couchdb.user:ac-writer", "name": "ac-writer", "password": " editor-secret-value ",
			"type": "user", "roles": []any{"editor"},
		}) {
			t.Fatal("expected a new, editor-only CouchDB user with no revision")
		}
		writes++
		return editorResponse(201, `{"ok":true,"id":"org.couchdb.user:ac-writer","rev":"1-abc"}`)
	})
	if err := CreateSite(t.Context(), testWorkspaceConfig(), request, Dependencies{Clone: clone.Clone, Events: events}); err != nil {
		t.Fatal(err)
	}
	if writes != 1 || checks != 1 {
		t.Fatal("editor was not created and verified exactly once")
	}
	report, _ := json.Marshal(events.events)
	if strings.Contains(string(report), "writer") || strings.Contains(string(report), "secret") {
		t.Fatal("credentials in job output")
	}
	for _, file := range []string{".env", "couchfusion.json", "docs/module_setup.json", "nuxt.config.ts"} {
		data, err := os.ReadFile(filepath.Join(clone.target, file))
		if err != nil || strings.Contains(string(data), "editor-secret") || strings.Contains(string(data), "writer") {
			t.Fatalf("unexpected editor data or missing file %s", file)
		}
	}
}

func TestExistingEditorIsVerifiedBeforeCloneAndNeverChanged(t *testing.T) {
	for _, test := range []struct {
		name    string
		code    int
		body    string
		allowed bool
	}{
		{"editor", 200, `{"ok":true,"name":"ac-writer","roles":["editor"]}`, true},
		{"existing site admin", 200, `{"ok":true,"name":"ac-writer","roles":["admin"]}`, true},
		{"different site", 200, `{"ok":true,"name":"zz-writer","roles":["editor"]}`, false},
		{"no role", 200, `{"ok":true,"name":"ac-writer","roles":["auth"]}`, false},
		{"wrong password", 401, `{"reason":"editor-secret"}`, false},
		{"malformed", 200, `{"ok":true}`, false},
		{"redirect", 307, `{}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			clone := &fakeClone{scaffoldSite: true}
			checks := 0
			request := editorFixture(t, "existing", func(r *http.Request) *http.Response {
				checkEditorLogin(t, r)
				if clone.calls > 0 {
					t.Fatal("login was checked too late")
				}
				checks++
				return editorResponse(test.code, test.body)
			})
			err := CreateSite(t.Context(), testWorkspaceConfig(), request, Dependencies{Clone: clone.Clone})
			if (err == nil) != test.allowed || (clone.calls == 1) != test.allowed || checks != 1 ||
				(err != nil && strings.Contains(err.Error(), "secret")) {
				t.Fatal("login verification did not match site, role and password")
			}
		})
	}
}

func TestEditorConflictAndCloneFailureNeverReplaceAnAccount(t *testing.T) {
	for _, stage := range []string{"already exists", "bad starter", "concurrent create"} {
		t.Run(stage, func(t *testing.T) {
			clone := &fakeClone{scaffoldSite: stage != "bad starter"}
			request := editorFixture(t, "create", func(r *http.Request) *http.Response {
				if r.Method == "GET" {
					if stage == "already exists" {
						return editorResponse(200, `{"_rev":"1-existing"}`)
					}
					return editorResponse(404, `{}`)
				}
				if r.Method != "PUT" || stage != "concurrent create" {
					t.Fatal("unexpected write")
				}
				return editorResponse(409, `{"reason":"editor-secret"}`)
			})
			events := &recordingEventSink{}
			err := CreateSite(t.Context(), testWorkspaceConfig(), request, Dependencies{Clone: clone.Clone, Events: events})
			if err == nil || strings.Contains(err.Error(), "secret") {
				t.Fatal("expected safe setup failure")
			}
			if stage == "already exists" && (clone.calls != 0 || !errors.Is(err, ErrEditorExists)) {
				t.Fatal("duplicate account cloned a site")
			}
			if stage == "concurrent create" && !errors.Is(err, ErrEditorIncomplete) {
				t.Fatal("missing recovery for the new site")
			}
			created := false
			for _, event := range events.events {
				created = created || event.Code == "site.editor.incomplete"
				if event.Code == "provision.partial" && stage == "concurrent create" {
					t.Fatal("complete site was marked as a partial clone")
				}
			}
			if created != (stage == "concurrent create") {
				t.Fatal("recovery action must only be available after the site is fully written")
			}
		})
	}
}

func TestSetupEditorLaterUsesOnlyGeneratedSiteSettings(t *testing.T) {
	checks := 0
	request := editorFixture(t, "existing", func(r *http.Request) *http.Response {
		checkEditorLogin(t, r)
		checks++
		return editorResponse(200, `{"ok":true,"name":"ac-writer","roles":["editor"]}`)
	})
	root := t.TempDir()
	path := filepath.Join(root, "nuxt.config.ts")
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func() error { return SetupSiteEditor(t.Context(), root, request.Modules, *request.Editor) }
	write(path, `export default { runtimeConfig: { dbLoginPrefix: "ac-" } }`)
	write(filepath.Join(root, ".env"), "COUCHDB_URL=https://other.invalid\nCOUCHDB_ADMIN_AUTH="+couchdb.EncodeAdminAuth("local", "admin-secret"))
	if run() == nil {
		t.Fatal("used a remote site login")
	}
	if err := configureAuthLayer(root, *request.Auth, "cookie-secret"); err != nil {
		t.Fatal(err)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	write(path, `export default { runtimeConfig: { dbLoginPrefix: process.env.PREFIX } }`)
	if run() == nil {
		t.Fatal("guessed a dynamic prefix")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "nuxt.config.ts")
	write(outside, `export default { runtimeConfig: { dbLoginPrefix: 'ac-' } }`)
	if err := os.Symlink(outside, path); err != nil {
		t.Skip(err)
	}
	if run() == nil || checks != 1 {
		t.Fatal("used untrusted site settings")
	}
}
