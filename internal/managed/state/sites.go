package state

import (
	"context"
	"database/sql"
	"errors"
)

// DevSession is private state. Only the server and its dev unit share Token.
type DevSession struct {
	Status       string
	Token        string `json:"-"`
	StartedAt    string
	NeedsRestart string
}

func (s *Store) Dev(ctx context.Context, site string) (DevSession, error) {
	var d DevSession
	err := s.db.QueryRowContext(ctx, "SELECT status,token,coalesce(started_at,''),coalesce(needs_restart,'') FROM dev_sessions WHERE site=?", site).Scan(&d.Status, &d.Token, &d.StartedAt, &d.NeedsRestart)
	if errors.Is(err, sql.ErrNoRows) {
		return DevSession{Status: "stopped"}, nil
	}
	return d, err
}

func (s *Store) SaveDev(ctx context.Context, site string, d DevSession) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO dev_sessions(site,status,token,started_at,needs_restart)
 VALUES(?,?,?,nullif(?,''),nullif(?,'')) ON CONFLICT(site) DO UPDATE SET
 status=excluded.status,token=excluded.token,started_at=excluded.started_at,needs_restart=excluded.needs_restart`,
		site, d.Status, d.Token, d.StartedAt, d.NeedsRestart)
	return err
}

type TrashRow struct {
	ID, Site, Source, Path, SHA256, Git string
	Created                             int64
	Restored                            *int64
}

func (s *Store) RecordTrash(ctx context.Context, r TrashRow) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO trash(job_id,site,source,trash_path,sha256,git,created) VALUES(?,?,?,?,?,?,?)", r.ID, r.Site, r.Source, r.Path, r.SHA256, r.Git, s.now().Unix())
	return err
}

const readTrash = `SELECT job_id,site,source,trash_path,sha256,git,created,restored FROM trash WHERE site=?`

func (r *TrashRow) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&r.ID, &r.Site, &r.Source, &r.Path, &r.SHA256, &r.Git, &r.Created, &r.Restored)
}

func (s *Store) Entry(ctx context.Context, site, id string) (*TrashRow, error) {
	var r TrashRow
	err := r.scan(s.db.QueryRowContext(ctx, readTrash+" AND job_id=?", site, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

func (s *Store) Trash(ctx context.Context, site string) ([]TrashRow, error) {
	rows, err := s.db.QueryContext(ctx, readTrash+" ORDER BY created DESC,rowid DESC", site)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []TrashRow
	for rows.Next() {
		var r TrashRow
		if err = r.scan(rows); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

func (s *Store) MarkRestored(ctx context.Context, site, id string) error {
	change, err := s.db.ExecContext(ctx, "UPDATE trash SET restored=? WHERE site=? AND job_id=? AND restored IS NULL", s.now().Unix(), site, id)
	if err != nil {
		return err
	}
	n, err := change.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return sql.ErrNoRows
	}
	return nil
}
