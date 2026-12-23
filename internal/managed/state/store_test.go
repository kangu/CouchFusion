package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

func openStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestStateDirectoryCannotBeASymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "state")
	if err := os.Symlink(dir, path); err != nil {
		t.Fatal(err)
	}
	if db, err := Open(path); err == nil {
		db.Close()
		t.Fatal("opened state through a symlink")
	}
	if _, err := os.Stat(filepath.Join(dir, "control.db")); !os.IsNotExist(err) {
		t.Fatal("created database outside state")
	}
}

func TestLoginLinksHaveOneWinnerAcrossConnectionsAndExpire(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	a, b := openStore(t, dir), openStore(t, dir)
	now := time.Now().UTC()
	a.now = func() time.Time { return now }
	b.now = a.now
	tok, err := a.IssueLogin(ctx)
	if err != nil || len(tok) != 43 {
		t.Fatalf("login token length: %d, %v", len(tok), err)
	}
	var success atomic.Int32
	var wg sync.WaitGroup
	sessions := make(chan string, 10)
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			session, err := []*Store{a, b}[i%2].Exchange(ctx, tok)
			switch {
			case err == nil:
				success.Add(1)
				sessions <- session
			case !errors.Is(err, ErrInvalidToken):
				t.Errorf("exchange: %v", err)
			}
		}()
	}
	wg.Wait()
	if success.Load() != 1 {
		t.Fatalf("%d successful exchanges", success.Load())
	}
	sess := <-sessions
	if len(sess) != 43 || sess == tok {
		t.Fatal("expected independent session")
	}
	for i := range 5 {
		if ok, err := b.Authenticated(ctx, sess); err != nil || !ok {
			t.Fatalf("valid session week %d: %v", i, err)
		}
		now = now.Add(6 * 24 * time.Hour)
	}
	now = now.Add(time.Hour)
	if ok, err := a.Authenticated(ctx, sess); err != nil || ok {
		t.Fatal("absolute expiry exceeded")
	}
	idle, err := a.IssueLogin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	other, err := b.Exchange(ctx, idle)
	if err != nil {
		t.Fatal(err)
	}
	old, err := b.IssueLogin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(8 * 24 * time.Hour)
	if ok, err := a.Authenticated(ctx, other); err != nil || ok {
		t.Fatal("idle session accepted")
	}
	if _, err := a.Exchange(ctx, old); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expired link accepted: %v", err)
	}
	for _, name := range []string{"control.db", "control.db-wal", "control.db-shm"} {
		path := filepath.Join(dir, name)
		stat, err := os.Stat(path)
		if err != nil || stat.Mode().Perm()&0077 != 0 {
			t.Fatalf("state file %s not private: %v (%v)", name, stat, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{tok, sess, other, old} {
			if strings.Contains(string(data), secret) {
				t.Fatalf("raw session credential saved in %s", name)
			}
		}
	}
}

func TestStateDoesNotFollowDatabaseSymlinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "target")
	if err := os.WriteFile(path, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, filepath.Join(dir, "control.db")); err != nil {
		t.Skip(err)
	}
	if s, err := Open(dir); err == nil {
		s.Close()
		t.Fatal("followed database symlink")
	}
	if stat, err := os.Stat(path); err != nil || stat.Mode().Perm() != 0644 {
		t.Fatal("touched linked file")
	}
}

func TestLegacyStateAndRestartRecovery(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// First-generation database, before the optional 'restored' column.
	db, err := sql.Open("sqlite", filepath.Join(dir, "control.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE trash (job_id TEXT PRIMARY KEY, site TEXT NOT NULL, source TEXT NOT NULL, trash_path TEXT NOT NULL, sha256 TEXT NOT NULL, git TEXT NOT NULL, created INTEGER NOT NULL);
 INSERT INTO trash VALUES('old','demo','src.vue','/trash/src.vue','sha','tracked',1);`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	s := openStore(t, dir)
	var restored sql.NullInt64
	if err = s.db.QueryRow("SELECT restored FROM trash WHERE job_id='old'").Scan(&restored); err != nil || restored.Valid {
		t.Fatalf("lost legacy trash: %v", err)
	}
	now := time.Now().UTC()
	running := jobs.Snapshot{ID: "first", WorkspaceID: "w", SiteID: "demo", Type: "llm.request", Status: jobs.Running, CreatedAt: now, Events: []jobs.Event{{ID: 1, Time: now, Stream: "stderr", Code: "run", Text: "working"}}, Result: json.RawMessage(`{"prompt":"demo"}`)}
	if err = s.Save(ctx, running); err != nil {
		t.Fatal(err)
	}
	second := running
	second.ID = "second"
	second.Status = jobs.Succeeded
	if err = s.Save(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err = s.Save(ctx, running); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	next := openStore(t, dir)
	if job, err := next.Job(ctx, "first"); err != nil || job == nil || job.Status != jobs.Running {
		t.Fatalf("opening store for login-url changed job: %v", err)
	}
	if err = next.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	history, err := next.History(ctx, "demo", "llm.request", 10)
	if err != nil || len(history) != 2 {
		t.Fatalf("history: %v %v", history, err)
	}
	if history[0].ID != "second" || history[0].Status != jobs.Succeeded || history[1].Status != jobs.Failed || history[1].Error == nil || history[1].CompletedAt.IsZero() || string(history[1].Result) != `{"prompt":"demo"}` {
		t.Fatalf("damaged order or job: %+v", history)
	}
	if len(history[0].Events) != 0 || len(history[1].Events) != 0 {
		t.Error("listing jobs materialized their event logs")
	}
	if job, err := next.Job(ctx, "first"); err != nil || job == nil || len(job.Events) != 1 || job.Events[0].Stream != "stderr" {
		t.Fatalf("event history lost after recovery: %+v %v", job, err)
	}
	if job, err := next.Job(ctx, "absent"); err != nil || job != nil {
		t.Fatalf("unknown job: %v %v", job, err)
	}
}

func TestIdempotencyBindsOneDurableJobForTenMinutes(t *testing.T) {
	ctx := context.Background()
	s := openStore(t, t.TempDir())
	now := time.Now().UTC()
	s.now = func() time.Time { return now }
	j := jobs.Snapshot{ID: "one", WorkspaceID: "example", SiteID: "a", Type: "component.generate", Status: jobs.Queued, CreatedAt: now, Events: []jobs.Event{}}
	if prior, err := s.Enqueue(ctx, j, "a:k"); err != nil || prior != nil {
		t.Fatalf("enqueue: %v %v", prior, err)
	}
	j.ID = "two"
	if prior, err := s.Enqueue(ctx, j, "a:k"); err != nil || prior == nil || prior.ID != "one" {
		t.Fatalf("replayed: %v %v", prior, err)
	}
	if job, err := s.Job(ctx, "two"); err != nil || job != nil {
		t.Fatal("retry created a second job")
	}
	now = now.Add(11 * time.Minute)
	if prior, err := s.Enqueue(ctx, j, "a:k"); err != nil || prior != nil {
		t.Fatalf("expired key reused old job: %v %v", prior, err)
	}
	if old, err := s.ByKey(ctx, "a:k"); err != nil || old == nil || old.ID != "two" {
		t.Fatalf("key lookup %v %v", old, err)
	}
}
