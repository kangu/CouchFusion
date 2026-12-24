package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/nuxt-apps/couchfusion/internal/couchdb"
)

// EditorAccount exists only for the lifetime of the provisioning request.
// It is separate from the server login written to the site's private .env.
type EditorAccount struct {
	Mode     string `json:"mode"`
	Username string `json:"username"`
	Password string `json:"password"`
}

var (
	ErrEditorExists      = errors.New("editor username already in use")
	ErrEditorLogin       = errors.New("site editor sign-in failed")
	ErrEditorUnavailable = errors.New("could not reach local editor accounts")
	ErrEditorIncomplete  = errors.New("site created but editor setup could not be confirmed")
	ErrEditorSite        = errors.New("could not read local site editor settings")
	editorUsername       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._@+-]{0,63}$`)
)

// ValidateEditorAccount checks request fields before a job can start. Omitting
// editor preserves the original provisioning flow, including non-Auth sites.
func ValidateEditorAccount(modules []string, editor *EditorAccount) error {
	if editor == nil {
		return nil
	}
	if !slices.Contains(modules, "auth") || !slices.Contains(modules, "content") {
		return errors.New("Editor accounts require both Content and Auth")
	}
	if editor.Mode != "create" && editor.Mode != "existing" {
		return errors.New("Choose whether to create or verify an editor account")
	}
	if !editorUsername.MatchString(editor.Username) {
		return errors.New("Use 1–64 characters for the editor username, starting with a letter or digit and using only letters, digits or . _ @ + -")
	}
	if strings.TrimSpace(editor.Password) == "" || strings.ContainsAny(editor.Password, "\x00\r\n") {
		return errors.New("Enter an editor password")
	}
	if editor.Mode == "create" && utf8.RuneCountInString(editor.Password) < 12 {
		return errors.New("Use at least 12 characters for a new editor password")
	}
	return nil
}

type editorSetup struct {
	name   string
	editor EditorAccount
	login  AuthCredentials
}

// The Auth layer accepts a short username or its fully prefixed spelling.
// Never fall back to another site's username or an unprefixed server login.
func prepareEditor(ctx context.Context, prefix string, editor EditorAccount, login AuthCredentials) (*editorSetup, error) {
	short := strings.TrimPrefix(editor.Username, prefix+"-")
	if !editorUsername.MatchString(short) {
		return nil, ErrEditorLogin
	}
	setup := &editorSetup{name: prefix + "-" + short, editor: editor, login: login}
	if editor.Mode == "existing" {
		return nil, setup.verify(ctx)
	}
	// A CouchDB server administrator need not have a document in _users.
	for _, path := range []string{"/_node/_local/_config/admins/" + url.PathEscape(setup.name), setup.userPath()} {
		resp, err := setup.request(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, err
		}
		resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusNotFound:
		case http.StatusOK:
			return nil, ErrEditorExists
		default:
			return nil, ErrEditorUnavailable
		}
	}
	return setup, nil
}

func (s *editorSetup) userPath() string {
	return "/_users/" + url.PathEscape("org.couchdb.user:"+s.name)
}

func (s *editorSetup) request(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, ErrEditorUnavailable
		}
		payload = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, couchdb.DefaultURL+path, payload)
	if err != nil {
		return nil, ErrEditorUnavailable
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if path != "/_session" {
		req.SetBasicAuth(s.login.Username, s.login.Password)
	}
	resp, err := localAuthClient().Do(req)
	if err != nil {
		return nil, ErrEditorUnavailable
	}
	return resp, nil
}

func (s *editorSetup) verify(ctx context.Context) error {
	resp, err := s.request(ctx, http.MethodPost, "/_session", map[string]string{
		"name": s.name, "password": s.editor.Password,
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return ErrEditorLogin
	}
	var result struct {
		OK    bool     `json:"ok"`
		Name  string   `json:"name"`
		Roles []string `json:"roles"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&result) != nil {
		return ErrEditorUnavailable
	}
	if !result.OK || result.Name != s.name || (!slices.Contains(result.Roles, "editor") && !slices.Contains(result.Roles, "admin")) {
		return ErrEditorLogin
	}
	return nil
}

// No _rev is supplied. Even if another setup won the race after preflight,
// CouchDB will refuse the write rather than replace the other user's password.
func (s *editorSetup) create(ctx context.Context) error {
	resp, err := s.request(ctx, http.MethodPut, s.userPath(), map[string]any{
		"_id": "org.couchdb.user:" + s.name, "name": s.name, "type": "user",
		"roles": []string{"editor"}, "password": s.editor.Password,
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusConflict {
		return ErrEditorExists
	}
	var result struct {
		OK bool   `json:"ok"`
		ID string `json:"id"`
	}
	if (resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusAccepted) ||
		json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result) != nil || !result.OK || result.ID != "org.couchdb.user:"+s.name {
		return ErrEditorUnavailable
	}
	return s.verify(ctx)
}

// SetupSiteEditor handles a deferred setup or retry after explicit consent.
// Resolve both the prefix and login from the selected local site, never from
// a browser-supplied path, URL, or role.
func SetupSiteEditor(ctx context.Context, root string, modules []string, editor EditorAccount) error {
	if err := ValidateEditorAccount(modules, &editor); err != nil {
		return err
	}
	prefix, err := siteDBLoginPrefix(root)
	if err != nil {
		return ErrEditorSite
	}
	token, err := couchdb.LoadLocalSiteLogin(root)
	if err != nil {
		return ErrEditorSite
	}
	user, password, err := couchdb.DecodeAdminAuth(token)
	if err != nil {
		return ErrEditorSite
	}
	setup, err := prepareEditor(ctx, prefix, editor, AuthCredentials{Username: user, Password: password})
	if err != nil || setup == nil {
		return err
	}
	return setup.create(ctx)
}
