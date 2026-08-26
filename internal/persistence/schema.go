package persistence

const schema = `
PRAGMA foreign_keys = ON;
CREATE TABLE IF NOT EXISTS aggregate_snapshots (
  batch_id TEXT PRIMARY KEY,
  revision INTEGER NOT NULL CHECK (revision > 0),
  payload BLOB NOT NULL CHECK (length(payload) > 1),
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS command_results (
  request_id TEXT PRIMARY KEY,
  batch_id TEXT NOT NULL,
  fingerprint TEXT NOT NULL CHECK (length(fingerprint) = 64),
  response BLOB NOT NULL,
  created_at TEXT NOT NULL,
  FOREIGN KEY (batch_id) REFERENCES aggregate_snapshots(batch_id)
);
CREATE TABLE IF NOT EXISTS evidence_index (
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  evidence_id TEXT NOT NULL UNIQUE,
  batch_id TEXT NOT NULL,
  experiment_id TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  payload BLOB NOT NULL,
  payload_digest TEXT NOT NULL CHECK (length(payload_digest) = 64),
  submitted_by TEXT NOT NULL,
  submitted_at TEXT NOT NULL,
  previous_digest TEXT NOT NULL,
  record_digest TEXT NOT NULL UNIQUE CHECK (length(record_digest) = 64),
  archive_state TEXT NOT NULL,
  FOREIGN KEY (batch_id) REFERENCES aggregate_snapshots(batch_id)
);
CREATE INDEX IF NOT EXISTS evidence_batch_sequence ON evidence_index(batch_id, sequence);
CREATE INDEX IF NOT EXISTS commands_batch ON command_results(batch_id);
CREATE TABLE IF NOT EXISTS sealed_archives (
  batch_id TEXT PRIMARY KEY,
  final_revision INTEGER NOT NULL,
  body BLOB NOT NULL,
  archive_digest TEXT NOT NULL UNIQUE CHECK (length(archive_digest) = 64),
  evidence_count INTEGER NOT NULL,
  chain_head TEXT NOT NULL CHECK (length(chain_head) = 64),
  decision TEXT NOT NULL,
  sealed_at TEXT NOT NULL,
  UNIQUE(batch_id, final_revision),
  FOREIGN KEY (batch_id) REFERENCES aggregate_snapshots(batch_id)
);
`
