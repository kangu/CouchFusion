package couchdb

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	DefaultURL      = "http://127.0.0.1:5984"
	defaultAdmin    = "admin"
	envFileName     = "couchdb.env"
	envAdminAuthKey = "COUCHDB_ADMIN_AUTH"
)

type Credentials struct {
	URL             string
	AdminUser       string
	AdminAuth       string
	AcceptedVersion string
	AcceptedAt      time.Time
}

type Store struct {
	Path string
}

func DefaultStore() (Store, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Store{}, fmt.Errorf("unable to determine home directory: %w", err)
	}
	return Store{Path: filepath.Join(home, ".couchfusion", envFileName)}, nil
}

func (s Store) Load() (Credentials, bool, error) {
	if strings.TrimSpace(s.Path) == "" {
		return Credentials{}, false, errors.New("couchdb credential store path is empty")
	}

	f, err := os.Open(s.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Credentials{}, false, nil
		}
		return Credentials{}, false, fmt.Errorf("failed to open %s: %w", s.Path, err)
	}
	defer f.Close()

	return readCredentials(f)
}

// LoadLocalSiteLogin is used only after explicit consent for the bound
// site. Never follow a starter's .env link or use a site-defined address.
func LoadLocalSiteLogin(siteRoot string) (string, error) {
	root, err := os.OpenRoot(siteRoot)
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Lstat(".env")
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("no regular site environment file")
	}
	file, err := root.Open(".env")
	if err != nil {
		return "", err
	}
	defer file.Close()
	current, err := file.Stat()
	if err != nil || !os.SameFile(info, current) {
		return "", errors.New("site environment changed")
	}
	login, ok, err := readCredentials(file)
	if err != nil || !ok || login.URL != DefaultURL || login.AdminAuth == "" {
		return "", errors.New("no local CouchDB login for this site")
	}
	return login.AdminAuth, nil
}

func readCredentials(f *os.File) (Credentials, bool, error) {
	values := map[string]string{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		values[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	if err := scanner.Err(); err != nil {
		return Credentials{}, false, fmt.Errorf("failed to read %s: %w", f.Name(), err)
	}

	creds := Credentials{
		URL:             values["COUCHDB_URL"],
		AdminUser:       values["COUCHDB_ADMIN_USER"],
		AdminAuth:       values[envAdminAuthKey],
		AcceptedVersion: values["COUCHDB_ACCEPTED_VERSION"],
	}
	if creds.URL == "" {
		creds.URL = DefaultURL
	}
	if creds.AdminUser == "" {
		creds.AdminUser = defaultAdmin
	}
	if raw := values["COUCHDB_ACCEPTED_AT"]; raw != "" {
		acceptedAt, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return Credentials{}, false, fmt.Errorf("invalid COUCHDB_ACCEPTED_AT in %s: %w", f.Name(), err)
		}
		creds.AcceptedAt = acceptedAt
	}

	return creds, true, nil
}

func (s Store) Save(creds Credentials) error {
	if strings.TrimSpace(s.Path) == "" {
		return errors.New("couchdb credential store path is empty")
	}
	if creds.AcceptedAt.IsZero() {
		creds.AcceptedAt = time.Now().UTC()
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return fmt.Errorf("failed to create %s: %w", filepath.Dir(s.Path), err)
	}
	if err := os.WriteFile(s.Path, credentialsFile(creds), 0o600); err != nil {
		return fmt.Errorf("failed to write %s: %w", s.Path, err)
	}
	return os.Chmod(s.Path, 0o600)
}

func credentialsFile(creds Credentials) []byte {
	if creds.URL == "" {
		creds.URL = DefaultURL
	}
	if creds.AdminUser == "" {
		creds.AdminUser = defaultAdmin
	}
	var accepted string
	if !creds.AcceptedAt.IsZero() {
		accepted = creds.AcceptedAt.UTC().Format(time.RFC3339)
	}
	return []byte(strings.Join([]string{
		"COUCHDB_URL=" + creds.URL,
		"COUCHDB_ADMIN_USER=" + creds.AdminUser,
		envAdminAuthKey + "=" + creds.AdminAuth,
		"COUCHDB_ACCEPTED_VERSION=" + creds.AcceptedVersion,
		"COUCHDB_ACCEPTED_AT=" + accepted,
		"",
	}, "\n"))
}

func (s Store) pendingPath() string { return s.Path + ".pending" }

// HasPending checks only for the recovery record. Never use an unverified
// login in a health probe or to provision a site.
func (s Store) HasPending() bool {
	_, err := os.Lstat(s.pendingPath())
	return !errors.Is(err, os.ErrNotExist)
}

// Publish a complete, private file without following links or replacing
// another installer's credentials, even if they appeared after the probe.
func createLogin(path string, creds Credentials) (os.FileInfo, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, ".couchdb-login-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(credentialsFile(creds)); err != nil {
		return nil, err
	}
	if err := f.Sync(); err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return info, os.Link(f.Name(), path)
}

func (s Store) stageLogin(creds Credentials) (func(), error) {
	if _, err := os.Lstat(s.Path); !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("cannot establish that the CouchDB login is absent")
	}
	path := s.pendingPath()
	original, err := createLogin(path, creds)
	if err != nil {
		return nil, err
	}
	// Never discard a recovery record modified or replaced during setup.
	return func() {
		current, err := os.Lstat(path)
		if err != nil || !os.SameFile(original, current) {
			return
		}
		if data, err := os.ReadFile(path); err == nil && bytes.Equal(data, credentialsFile(creds)) {
			_ = os.Remove(path)
		}
	}, nil
}

func LoadAdminAuth(store Store) (string, bool, error) {
	if value := strings.TrimSpace(os.Getenv(envAdminAuthKey)); value != "" {
		return value, true, nil
	}

	creds, ok, err := store.Load()
	if err != nil || !ok || strings.TrimSpace(creds.AdminAuth) == "" {
		return "", false, err
	}
	return creds.AdminAuth, true, nil
}

func DecodeAdminAuth(auth string) (string, string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(auth))
	if err != nil {
		return "", "", fmt.Errorf("failed to decode COUCHDB_ADMIN_AUTH: %w", err)
	}
	username, password, ok := strings.Cut(string(raw), ":")
	if !ok || username == "" || password == "" {
		return "", "", errors.New("COUCHDB_ADMIN_AUTH must decode to username:password")
	}
	return username, password, nil
}

func EncodeAdminAuth(username, password string) string {
	return base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
}
