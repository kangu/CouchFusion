package workspace

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/couchdb"
	"github.com/nuxt-apps/couchfusion/internal/logging"
	"golang.org/x/term"
)

var (
	ErrCredentialsRequired = errors.New("couchdb admin credentials are required")
	ErrAuthUnavailable     = errors.New("could not verify local CouchDB access for Auth")
)

func prepareLayerParameters(ctx context.Context, modules []string, allowPrompts bool) (ApplyLayerParametersFunc, AuthCredentials, error) {
	if !slices.Contains(modules, "auth") {
		return nil, AuthCredentials{}, nil
	}
	login, err := authLogin(ctx, allowPrompts)
	if err != nil {
		return nil, AuthCredentials{}, err
	}
	secret, err := fetchCouchDBCookieSecret(ctx, login.Username, login.Password)
	if err != nil {
		return nil, AuthCredentials{}, err
	}
	// Cookie access alone does not establish access to _users. Finish
	// both checks before cloning or writing credentials into the site.
	if err := ensureCouchDBAdminUser(ctx, login.Username, login.Password); err != nil {
		return nil, AuthCredentials{}, ErrAuthUnavailable
	}
	return func(_ context.Context, targetDir string, _ []string) error {
		return configureAuthLayer(targetDir, login, secret)
	}, login, nil
}

func authLogin(ctx context.Context, allowPrompts bool) (AuthCredentials, error) {
	username := ""
	password := ""
	if creds, ok := credentialsFromContext(ctx); ok {
		username = strings.TrimSpace(creds.Username)
		password = creds.Password
		if !allowPrompts && (username == "" || strings.TrimSpace(password) == "" || strings.ContainsAny(username, ":\r\n")) {
			return AuthCredentials{}, ErrCredentialsRequired
		}
	}

	if username == "" || password == "" {
		if storedUser, storedPassword, ok := storedCouchDBCredentials(); ok {
			username = storedUser
			password = storedPassword
		}
	}

	var err error
	if username == "" {
		if !allowPrompts {
			return AuthCredentials{}, ErrCredentialsRequired
		}
		username, err = prompt("Enter CouchDB admin username: ")
		if err != nil {
			return AuthCredentials{}, err
		}
		username = strings.TrimSpace(username)
		if username == "" {
			return AuthCredentials{}, errors.New("couchdb admin username cannot be empty")
		}
	}

	if password == "" {
		if !allowPrompts {
			return AuthCredentials{}, ErrCredentialsRequired
		}
		password, err = promptSecret("Enter CouchDB admin password: ")
		if err != nil {
			return AuthCredentials{}, err
		}
		password = strings.TrimSpace(password)
		if password == "" {
			return AuthCredentials{}, errors.New("couchdb admin password cannot be empty")
		}
	}

	return AuthCredentials{Username: username, Password: password}, nil
}

func configureAuthLayer(targetDir string, login AuthCredentials, secret string) error {
	authHeader := base64.StdEncoding.EncodeToString([]byte(login.Username + ":" + login.Password))
	envPath := filepath.Join(targetDir, ".env")
	values := map[string]string{
		"COUCHDB_URL":           couchdb.DefaultURL,
		"COUCHDB_ADMIN_AUTH":    authHeader,
		"COUCHDB_COOKIE_SECRET": secret,
	}

	if err := ensureEnvEntries(envPath, values); err != nil {
		return err
	}

	logging.Infof("Updated %s with COUCHDB_ADMIN_AUTH and COUCHDB_COOKIE_SECRET.", envPath)
	return nil
}

func storedCouchDBCredentials() (string, string, bool) {
	store, err := couchdb.DefaultStore()
	if err != nil {
		return "", "", false
	}
	auth, ok, err := couchdb.LoadAdminAuth(store)
	if err != nil || !ok {
		return "", "", false
	}
	username, password, err := couchdb.DecodeAdminAuth(auth)
	if err != nil {
		return "", "", false
	}
	return username, password, true
}

func localAuthClient() *http.Client {
	return &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func fetchCouchDBCookieSecret(ctx context.Context, username, password string) (string, error) {
	client := localAuthClient()
	read := func() (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, couchdb.DefaultURL+"/_node/_local/_config/chttpd_auth/secret", nil)
		if err != nil {
			return nil, err
		}
		req.SetBasicAuth(username, password)
		return client.Do(req)
	}
	resp, err := read()
	if err != nil {
		return "", ErrAuthUnavailable
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		// A new standalone CouchDB can create this setting on its first
		// successful cookie login. Never replace an existing secret.
		body, err := json.Marshal(map[string]string{"name": username, "password": password})
		if err != nil {
			return "", ErrAuthUnavailable
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, couchdb.DefaultURL+"/_session", bytes.NewReader(body))
		if err != nil {
			return "", ErrAuthUnavailable
		}
		req.Header.Set("Content-Type", "application/json")
		login, err := client.Do(req)
		if err != nil {
			return "", ErrAuthUnavailable
		}
		login.Body.Close()
		if login.StatusCode != http.StatusOK {
			return "", ErrAuthUnavailable
		}
		resp, err = read()
		if err != nil {
			return "", ErrAuthUnavailable
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", ErrAuthUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	var secret string
	if err != nil || len(data) > 4096 || json.Unmarshal(data, &secret) != nil || strings.TrimSpace(secret) == "" || strings.ContainsAny(secret, "\x00\r\n") {
		return "", ErrAuthUnavailable
	}
	return secret, nil
}

func ensureEnvEntries(path string, values map[string]string) error {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return errors.New("site environment must be a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	existing := []string{}
	if data, err := os.ReadFile(path); err == nil {
		existing = strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("failed to read %s: %w", path, err)
	}

	updatedKeys := map[string]bool{}
	result := make([]string, 0, len(existing)+len(values))

	for _, line := range existing {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			result = append(result, line)
			continue
		}

		keyVal := strings.SplitN(line, "=", 2)
		if len(keyVal) != 2 {
			result = append(result, line)
			continue
		}

		key := strings.TrimSpace(keyVal[0])
		if strings.HasPrefix(key, "export ") || strings.HasPrefix(key, "export\t") {
			key = strings.TrimSpace(key[len("export"):])
		}
		if val, ok := values[key]; ok {
			if updatedKeys[key] {
				continue
			}
			result = append(result, fmt.Sprintf("%s=%s", key, val))
			updatedKeys[key] = true
		} else {
			result = append(result, line)
		}
	}

	for key, val := range values {
		if updatedKeys[key] {
			continue
		}
		result = append(result, fmt.Sprintf("%s=%s", key, val))
	}

	content := strings.Join(result, "\n")
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}

	// Replacing a private temporary file avoids following links, writing
	// through hard links, or inheriting a starter's broad permissions.
	temp, err := os.CreateTemp(filepath.Dir(path), ".env-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.WriteString(content); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

func promptSecret(message string) (string, error) {
	fmt.Print(message)
	bytes, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(bytes)), nil
}

func ensureCouchDBAdminUser(ctx context.Context, username, password string) error {
	userID := fmt.Sprintf("org.couchdb.user:%s", username)
	userURL := couchdb.DefaultURL + "/_users/" + url.PathEscape(userID)

	client := localAuthClient()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userURL, nil)
	if err != nil {
		return fmt.Errorf("failed to build user lookup request: %w", err)
	}
	req.SetBasicAuth(username, password)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to query couchdb user document: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		logging.Infof("CouchDB admin user already exists.")
		return nil
	case http.StatusNotFound:
		// proceed to creation
	default:
		return fmt.Errorf("unexpected response checking CouchDB user: %d", resp.StatusCode)
	}

	payload := map[string]any{
		"_id":      userID,
		"name":     username,
		"roles":    []string{"admin"},
		"type":     "user",
		"password": password,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal couchdb user payload: %w", err)
	}

	putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, userURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to build user creation request: %w", err)
	}
	putReq.Header.Set("Content-Type", "application/json")
	putReq.SetBasicAuth(username, password)

	putResp, err := client.Do(putReq)
	if err != nil {
		return fmt.Errorf("failed to create couchdb user: %w", err)
	}
	defer putResp.Body.Close()

	if putResp.StatusCode < 200 || putResp.StatusCode >= 300 {
		return fmt.Errorf("couchdb user creation failed (%d)", putResp.StatusCode)
	}

	logging.Infof("Created CouchDB admin user.")
	return nil
}
