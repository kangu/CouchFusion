-- Shared with the Rust server. Preserve column names, text encodings and rowid
-- ordering while each release can still be rolled back to the other.
CREATE TABLE IF NOT EXISTS sessions (hash TEXT PRIMARY KEY, created INTEGER NOT NULL, last_seen INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS login_tokens (hash TEXT PRIMARY KEY, expires INTEGER NOT NULL, used INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS jobs (id TEXT PRIMARY KEY, site TEXT, kind TEXT NOT NULL, status TEXT NOT NULL, snapshot TEXT NOT NULL, updated INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS idempotency (key TEXT PRIMARY KEY, job_id TEXT NOT NULL, created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS dev_sessions (site TEXT PRIMARY KEY, status TEXT NOT NULL, token TEXT NOT NULL, started_at TEXT, needs_restart TEXT);
CREATE TABLE IF NOT EXISTS audit (id INTEGER PRIMARY KEY AUTOINCREMENT, time INTEGER NOT NULL, via TEXT NOT NULL, login TEXT, method TEXT NOT NULL, path TEXT NOT NULL, status INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS trash (job_id TEXT PRIMARY KEY, site TEXT NOT NULL, source TEXT NOT NULL, trash_path TEXT NOT NULL, sha256 TEXT NOT NULL, git TEXT NOT NULL, created INTEGER NOT NULL, restored INTEGER);

