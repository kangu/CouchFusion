package workspace

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/couchdb"
)

type authTransport func(*http.Request) (*http.Response, error)

func (f authTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestAuthReadinessBeforeClone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	original, stdin := http.DefaultTransport, os.Stdin
	input, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = input
	t.Cleanup(func() {
		http.DefaultTransport, os.Stdin = original, stdin
		input.Close()
	})

	explicit := &AuthCredentials{Username: "test-admin", Password: "sample-password"}
	for _, test := range []struct {
		name        string
		credentials *AuthCredentials
		stored      bool
		code        int
		secret      string
		wantOK      bool
	}{
		{"missing credentials", nil, false, 0, "", false},
		{"incomplete override", &AuthCredentials{Username: "only"}, true, 0, "", false},
		{"rejected login", explicit, false, 401, "sample-password", false},
		{"no cookie secret", nil, true, 404, "sample-password", false},
		{"empty cookie secret", explicit, false, 200, `""`, false},
		{"malformed cookie secret", explicit, false, 200, `"first\nSECOND=value"`, false},
		{"stored login", nil, true, 200, `"local-test-secret"`, true},
		{"one site login", explicit, false, 200, `"local-test-secret"`, true},
		{"first login", explicit, false, 404, "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := newWorkspaceFixture(t)
			clone := &fakeClone{scaffoldSite: true}
			header := couchdb.EncodeAdminAuth(explicit.Username, explicit.Password)
			if test.stored {
				t.Setenv("COUCHDB_ADMIN_AUTH", header)
			} else {
				t.Setenv("COUCHDB_ADMIN_AUTH", "")
			}
			checks, logins := 0, 0
			http.DefaultTransport = authTransport(func(r *http.Request) (*http.Response, error) {
				if test.code == 0 {
					t.Fatal("did not reject missing or partial credentials")
				}
				if r.URL.Path == "/_session" && r.Method == http.MethodPost {
					logins++
					body, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(body), explicit.Password) || clone.calls != 0 {
						t.Fatal("invalid first login")
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
				}
				user, password, ok := r.BasicAuth()
				if !ok || user != explicit.Username || password != explicit.Password {
					t.Fatal("wrong credentials used")
				}
				if strings.HasSuffix(r.URL.Path, "/chttpd_auth/secret") {
					checks++
					if clone.calls > 0 {
						t.Error("Auth checked after cloning")
					}
					if logins == 1 && test.wantOK {
						return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`"local-test-secret"`))}, nil
					}
					return &http.Response{StatusCode: test.code, Body: io.NopCloser(strings.NewReader(test.secret))}, nil
				}
				if !strings.HasPrefix(r.URL.Path, "/_users/") {
					t.Fatal("unexpected CouchDB request")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			})
			err := CreateSite(context.Background(), testWorkspaceConfig(), CreateSiteRequest{
				Root: root, Name: "studio", DBLoginPrefix: "ac", Modules: []string{"auth", "content"}, Auth: test.credentials,
			}, Dependencies{Clone: clone.Clone})
			site := filepath.Join(root, "apps", "studio")
			if (test.code == 404 && logins != 1) || (test.code != 404 && logins != 0) {
				t.Fatalf("unexpected login count: %d", logins)
			}
			if !test.wantOK {
				if err == nil || strings.Contains(err.Error(), explicit.Password) || clone.calls != 0 {
					t.Fatal("unsafe or late Auth failure")
				}
				if _, err := os.Stat(site); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("failed Auth created a site directory")
				}
				return
			}
			if err != nil || checks != 1+logins || clone.calls != 1 {
				t.Fatalf("expected one preflight and one clone: %v", err)
			}
			data, err := os.ReadFile(filepath.Join(site, ".env"))
			if err != nil || !strings.Contains(string(data), "COUCHDB_ADMIN_AUTH="+header) || !strings.Contains(string(data), "COUCHDB_COOKIE_SECRET=local-test-secret") {
				t.Fatal("site environment was not initialized")
			}
		})
	}
}

func TestAuthSitePinsLocalLoginToLocalURL(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".env")
	if err := os.WriteFile(path, []byte("KEEP=yes\nexport COUCHDB_URL = https://starter.invalid\nCOUCHDB_URL=https://other.invalid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := configureAuthLayer(root, AuthCredentials{Username: "local", Password: "vm-only"}, "test-secret"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), ".invalid") || !strings.Contains(string(data), "COUCHDB_URL="+couchdb.DefaultURL) || !strings.Contains(string(data), "KEEP=yes") {
		t.Error("left an untrusted destination for a local admin login")
	}
}

func TestAuthUserFailureLeavesNoSiteAndAllowsRetry(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	for _, denied := range []string{http.MethodGet, http.MethodPut} {
		t.Run(denied, func(t *testing.T) {
			root := newWorkspaceFixture(t)
			clone := &fakeClone{scaffoldSite: true}
			blocked := true
			http.DefaultTransport = authTransport(func(r *http.Request) (*http.Response, error) {
				code, body := 200, `"test-secret"`
				if strings.HasPrefix(r.URL.Path, "/_users/") {
					if r.Method == http.MethodGet && denied == http.MethodPut {
						code = 404
					}
					if blocked && r.Method == denied {
						code = 403
					}
				}
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			request := CreateSiteRequest{Root: root, Name: "studio", DBLoginPrefix: "ac", Modules: []string{"auth", "content"}, Auth: &AuthCredentials{Username: "local", Password: "private-value"}}
			create := func() error {
				return CreateSite(t.Context(), testWorkspaceConfig(), request, Dependencies{Clone: clone.Clone})
			}
			if err := create(); err == nil || strings.Contains(err.Error(), "private-value") {
				t.Fatal("missing or unsafe error")
			}
			if _, err := os.Stat(filepath.Join(root, "apps", "studio")); !errors.Is(err, os.ErrNotExist) || clone.calls != 0 {
				t.Fatal("failed Auth left a partially created site")
			}
			blocked = false
			if err := create(); err != nil || clone.calls != 1 {
				t.Fatalf("cannot retry same path: %v", err)
			}
		})
	}
}

func TestAuthEnvironmentRejectsLinkedFilesAndKeepsSettingsPrivate(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(dir, "other")
	env := filepath.Join(dir, ".env")
	if err := os.WriteFile(outside, []byte("untouched"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, env); err != nil {
		t.Skip(err)
	}
	values := map[string]string{"COUCHDB_ADMIN_AUTH": "test-only"}
	if err := ensureEnvEntries(env, values); err == nil {
		t.Fatal("followed a linked .env")
	}
	if data, _ := os.ReadFile(outside); string(data) != "untouched" {
		t.Fatal("changed linked file")
	}
	if err := os.Remove(env); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(env, []byte("KEEP=true\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := ensureEnvEntries(env, values); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(env)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("site credentials are not private")
	}
	if data, _ := os.ReadFile(env); !strings.Contains(string(data), "KEEP=true") {
		t.Fatal("removed unrelated environment setting")
	}
}
