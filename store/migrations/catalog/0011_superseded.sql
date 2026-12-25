-- store-catalog (story 54.16 §3): a version that waits for a person is superseded once a newer
-- version of the same plugin has passed its checks: it is no longer decided, and the queue
-- shows the newer one. A new terminal status, 'superseded', and the submission that replaced
-- it.
--
-- SQLite cannot widen a CHECK, so the table is rebuilt with every column it has (0001, 0002,
-- 0003, 0008, 0009, 0010) and the same defaults and checks, then superseded_by. Nothing
-- references submissions, and its rows are copied as they are. The previous Worker still reads
-- and writes this table (the columns are the same, the CHECK only allows more), so a rollback
-- needs nothing undone.
CREATE TABLE submissions_next (
  id            TEXT PRIMARY KEY,
  plugin        TEXT NOT NULL,
  version       TEXT NOT NULL,
  uploaded_by   TEXT NOT NULL,
  package_key   TEXT NOT NULL,
  source_key    TEXT NOT NULL,
  package_sha256 TEXT NOT NULL,
  package_size  INTEGER NOT NULL,
  source_size   INTEGER NOT NULL,
  status        TEXT NOT NULL DEFAULT 'uploading' CHECK (status IN ('uploading', 'checking', 'in_review', 'asked', 'approved', 'rejected', 'withdrawn', 'superseded')),
  report_key    TEXT NOT NULL DEFAULT '',
  flags         TEXT NOT NULL DEFAULT '[]',
  reviewer      TEXT NOT NULL DEFAULT '',
  decision      TEXT NOT NULL DEFAULT '',
  reasons       TEXT NOT NULL DEFAULT '[]',
  notes         TEXT NOT NULL DEFAULT '',
  created       TEXT NOT NULL,
  checked_at    TEXT,
  decided_at    TEXT,
  first_version INTEGER NOT NULL DEFAULT 0,
  route         TEXT NOT NULL DEFAULT '',
  route_reasons TEXT NOT NULL DEFAULT '[]',
  runner_state  TEXT NOT NULL DEFAULT '',
  question      TEXT NOT NULL DEFAULT '',
  answer        TEXT NOT NULL DEFAULT '',
  asked_at      TEXT,
  paused_ms     INTEGER NOT NULL DEFAULT 0,
  reproducible  TEXT NOT NULL DEFAULT '',
  backlog_mailed_at TEXT,
  flow_submission TEXT,
  flow_sha256   TEXT NOT NULL DEFAULT '',
  flow_state    TEXT NOT NULL DEFAULT '',
  checking_at   TEXT,
  channel       TEXT NOT NULL DEFAULT 'session' CHECK (channel IN ('session', 'release')),
  queued_at     TEXT,
  superseded_by TEXT                                -- the newer submission that replaced it
);

INSERT INTO submissions_next (
  id, plugin, version, uploaded_by, package_key, source_key, package_sha256, package_size, source_size, status,
  report_key, flags, reviewer, decision, reasons, notes, created, checked_at, decided_at, first_version, route,
  route_reasons, runner_state, question, answer, asked_at, paused_ms, reproducible, backlog_mailed_at,
  flow_submission, flow_sha256, flow_state, checking_at, channel, queued_at
)
SELECT
  id, plugin, version, uploaded_by, package_key, source_key, package_sha256, package_size, source_size, status,
  report_key, flags, reviewer, decision, reasons, notes, created, checked_at, decided_at, first_version, route,
  route_reasons, runner_state, question, answer, asked_at, paused_ms, reproducible, backlog_mailed_at,
  flow_submission, flow_sha256, flow_state, checking_at, channel, queued_at
FROM submissions;

DROP TABLE submissions;
ALTER TABLE submissions_next RENAME TO submissions;
CREATE INDEX IF NOT EXISTS submissions_status ON submissions (status, created);
-- a plugin's versions that wait, for superseding
CREATE INDEX IF NOT EXISTS submissions_plugin ON submissions (plugin, status);
CREATE INDEX IF NOT EXISTS submissions_superseded_by ON submissions (superseded_by);
