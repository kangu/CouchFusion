package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

const keyLifetime = 10 * time.Minute

func scanJob(row *sql.Row) (*jobs.Snapshot, error) {
	var raw []byte
	if err := row.Scan(&raw); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var job jobs.Snapshot
	if err := json.Unmarshal(raw, &job); err != nil {
		return nil, fmt.Errorf("read saved job: %w", err)
	}
	return &job, nil
}

func (s *Store) Job(ctx context.Context, id string) (*jobs.Snapshot, error) {
	return scanJob(s.db.QueryRowContext(ctx, "SELECT snapshot FROM jobs WHERE id=?", id))
}

// History returns job summaries without event logs. A single history request
// can list hundreds of snapshots. Job still reads every event for SSE replay.
func (s *Store) History(ctx context.Context, site, kind string, limit int) ([]jobs.Snapshot, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT json_remove(snapshot, '$.events') FROM jobs
 WHERE site=? AND kind=? ORDER BY rowid DESC LIMIT ?`, site, kind, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []jobs.Snapshot{}
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var job jobs.Snapshot
		if err = json.Unmarshal(raw, &job); err != nil {
			return nil, err
		}
		result = append(result, job)
	}
	return result, rows.Err()
}

const insertJob = `INSERT INTO jobs(id,site,kind,status,snapshot,updated) VALUES(?,?,?,?,?,?)`

func (s *Store) Save(ctx context.Context, j jobs.Snapshot) error {
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	// Updating in place preserves the creation order used by request history.
	_, err = s.db.ExecContext(ctx, insertJob+` ON CONFLICT(id) DO UPDATE SET
 status=excluded.status,snapshot=excluded.snapshot,updated=excluded.updated`, j.ID, j.SiteID, j.Type, j.Status, string(data), s.now().Unix())
	return err
}

const loadByKey = `SELECT j.snapshot FROM idempotency i JOIN jobs j ON j.id=i.job_id WHERE i.key=? AND i.created>=?`

func (s *Store) ByKey(ctx context.Context, key string) (*jobs.Snapshot, error) {
	if key == "" {
		return nil, nil
	}
	return scanJob(s.db.QueryRowContext(ctx, loadByKey, key, s.now().Add(-keyLifetime).Unix()))
}

// Enqueue records the initial job and its optional retry key as one change.
// A replay returns the prior job without starting another operation.
func (s *Store) Enqueue(ctx context.Context, j jobs.Snapshot, key string) (*jobs.Snapshot, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := s.now()
	if key != "" {
		cutoff := now.Add(-keyLifetime).Unix()
		if prior, err := scanJob(tx.QueryRowContext(ctx, loadByKey, key, cutoff)); err != nil || prior != nil {
			return prior, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM idempotency WHERE created<?", cutoff); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO idempotency(key,job_id,created) VALUES(?,?,?)", key, j.ID, now.Unix()); err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, insertJob, j.ID, j.SiteID, j.Type, j.Status, string(data), now.Unix()); err != nil {
		return nil, err
	}
	return nil, tx.Commit()
}

func (s *Store) Recover(ctx context.Context) error {
	// A surviving systemd unit is reconciled separately. Never replay a mutation.
	now := s.now().UTC()
	_, err := s.db.ExecContext(ctx, `UPDATE jobs SET status='failed',updated=?,
 snapshot=json_set(snapshot, '$.status', 'failed', '$.completedAt', ?,
 '$.error', json_object('code','internal','message','Interrupted: the control plane restarted while this job was running.'))
 WHERE status IN ('queued','running')`, now.Unix(), now.Format(time.RFC3339Nano))
	return err
}
