-- store-catalog (story 54.16 §1): when a submission's checks were last queued again, and when a
-- run took a flow to decide it (requeueStalled in web/checks.ts). NULL: not since checking_at,
-- and never.
ALTER TABLE submissions ADD COLUMN queued_at TEXT;
ALTER TABLE flow_submissions ADD COLUMN claimed_at TEXT;
