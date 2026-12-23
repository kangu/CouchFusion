package state

import (
	"testing"
	"time"
)

func TestSiteStatePreservesRestartMetadataAndTrashRows(t *testing.T) {
	s := openStore(t, t.TempDir())
	ctx := t.Context()
	s.now = func() time.Time { return time.Unix(42, 0) }
	row := DevSession{Status: "ready", Token: RandomToken(), StartedAt: "2026-10-29T12:00:00Z", NeedsRestart: "changed env"}
	if err := s.SaveDev(ctx, "blog", row); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Dev(ctx, "blog"); err != nil || got != row {
		t.Fatal("dev metadata mismatch")
	}
	if err := s.SaveDev(ctx, "blog", DevSession{Status: "stopped"}); err != nil {
		t.Fatal(err)
	}
	var cleared bool
	if err := s.db.QueryRow("SELECT token='' AND started_at IS NULL AND needs_restart IS NULL FROM dev_sessions WHERE site='blog'").Scan(&cleared); err != nil || !cleared {
		t.Fatal("old secrets or restart reasons retained")
	}
	for _, id := range []string{"a", "b"} {
		entry := TrashRow{ID: id, Site: "blog", Source: "app/Hero.vue", Path: "file", SHA256: "abc", Git: "tracked"}
		if err := s.RecordTrash(ctx, entry); err != nil {
			t.Fatal(err)
		}
		if err := s.RecordTrash(ctx, entry); err == nil {
			t.Fatal("silently rewrote a trash entry")
		}
	}
	if err := s.MarkRestored(ctx, "blog", "a"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkRestored(ctx, "else", "b"); err == nil {
		t.Fatal("cross-site restore")
	}
	rows, err := s.Trash(ctx, "blog")
	if err != nil || len(rows) != 2 || rows[0].ID != "b" || rows[0].Restored != nil || rows[1].Restored == nil || *rows[1].Restored != 42 {
		t.Fatalf("bad trash history %+v: %v", rows, err)
	}
	if row, err := s.Entry(ctx, "else", "a"); err != nil || row != nil {
		t.Fatal("cross-site trash lookup")
	}
}
