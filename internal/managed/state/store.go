// Package state owns the managed control plane's private SQLite database.
package state

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

const (
	LoginLifetime   = 10 * time.Minute
	SessionLifetime = 30 * 24 * time.Hour
	sessionIdle     = 7 * 24 * time.Hour
)

var ErrInvalidToken = errors.New("invalid or expired login link")

type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open is also used by login-url. Only the serving process may recover jobs.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(filepath.Clean(dir)); err != nil || !info.IsDir() {
		return nil, errors.New("managed state must be a directory, not a link")
	}
	path, err := filepath.Abs(filepath.Join(dir, "control.db"))
	if err != nil {
		return nil, err
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		info, err := os.Lstat(path + suffix)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("non-regular state file %s", info.Name())
		}
		if err = os.Chmod(path+suffix, 0600); err != nil {
			return nil, err
		}
	}
	// Create privately before WAL initialization, even with the service's 0002 umask.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw&_pragma=busy_timeout(5000)&_txlock=immediate"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err = initialize(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize managed state: %w", err)
	}
	return &Store{db: db, now: time.Now}, nil
}

func initialize(db *sql.DB) error {
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(schema); err != nil {
		return err
	}
	var hasColumn bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('trash') WHERE name='restored')").Scan(&hasColumn); err != nil {
		return err
	}
	if !hasColumn {
		if _, err = tx.Exec("ALTER TABLE trash ADD COLUMN restored INTEGER"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Close() error { return s.db.Close() }

func RandomToken() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func digest(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}

func (s *Store) IssueLogin(ctx context.Context) (string, error) {
	token := RandomToken()
	now := s.now()
	if _, err := s.db.ExecContext(ctx, "DELETE FROM login_tokens WHERE expires < ? OR used = 1", now.Unix()); err != nil {
		return "", err
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO login_tokens(hash,expires) VALUES(?,?)", digest(token), now.Add(LoginLifetime).Unix())
	if err != nil {
		return "", err
	}
	return token, nil
}

func (s *Store) Exchange(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", ErrInvalidToken
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	now := s.now().Unix()
	change, err := tx.ExecContext(ctx, "UPDATE login_tokens SET used=1 WHERE hash=? AND used=0 AND expires>=?", digest(token), now)
	if err != nil {
		return "", err
	}
	n, err := change.RowsAffected()
	if err != nil {
		return "", err
	}
	if n != 1 {
		return "", ErrInvalidToken
	}
	session := RandomToken()
	if _, err = tx.ExecContext(ctx, "INSERT INTO sessions(hash,created,last_seen) VALUES(?,?,?)", digest(session), now, now); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return session, nil
}

func (s *Store) Authenticated(ctx context.Context, session string) (bool, error) {
	if session == "" {
		return false, nil
	}
	key := digest(session)
	var created, last int64
	err := s.db.QueryRowContext(ctx, "SELECT created,last_seen FROM sessions WHERE hash=?", key).Scan(&created, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := s.now()
	if created < now.Add(-SessionLifetime).Unix() || last < now.Add(-sessionIdle).Unix() {
		_, err = s.db.ExecContext(ctx, "DELETE FROM sessions WHERE hash=?", key)
		return false, err
	}
	if now.Unix()-last > 60 {
		_, err = s.db.ExecContext(ctx, "UPDATE sessions SET last_seen=? WHERE hash=?", now.Unix(), key)
	}
	return err == nil, err
}

// Audit stores the route only. Bodies, query strings and bearer cookies never belong here.
func (s *Store) Audit(ctx context.Context, login, method, path string, status int) error {
	via := "tunnel"
	if login != "" {
		via = "tailnet"
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO audit(time,via,login,method,path,status) VALUES(?,?,nullif(?,''),?,?,?)", s.now().Unix(), via, login, method, path, status)
	return err
}
