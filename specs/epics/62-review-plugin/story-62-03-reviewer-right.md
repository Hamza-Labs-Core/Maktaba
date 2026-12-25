# Story 62.03 — The review right: correcting transcripts without being an admin

> Epic 62 · Phase 1 · Slot 0245 · Depends on: Epic 10 (users), slot 0072 (`library_acl.role`) · Needed by: 62.02, 62.04

## Why

Only home admins can review today: `CanReview(p) = p.IsAdmin`
(`api/internal/handlers/review/access.go:13`), and users have no right but `is_admin`
(`shared/db/migrations/0029_users.sql`). A household that wants someone to correct
transcripts must give them the whole server.

## Description

### 1. Data (slot 0245)

`user_rights (user_id UUID REFERENCES users(id) ON DELETE CASCADE, name TEXT NOT NULL CHECK
(name IN ('review')), granted_by UUID, granted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
PRIMARY KEY (user_id, name))`, with a `.sqlite.sql` twin. Admins hold every right implicitly
and get no row.

### 2. Rule (decided)

A principal may review library L when it is an admin, or it holds `review` and its
`library_acl.role` for L is `write` or `admin` (`api/internal/auth/authz/acl.go`). One
function, `authz.CanReview(ctx, principal, library)`, used by the action door (62.02) and
the `/api/review/*` aliases (replacing `access.go:13`); `authz.ReviewLibraries(ctx,
principal)` gives the session scope's set.

### 3. API

- `GET /api/users/{id}/rights` → `{"rights": ["review"]}` (admin).
- `PUT /api/users/{id}/rights/review`, `DELETE /api/users/{id}/rights/review` (admin), each
  with an `audit_log` row (category `admin`, action `user.right.grant` or
  `user.right.revoke`).
- The session answer gains `rights: ["review"]`, so the apps can show the nav entry.

### 4. Web

Settings → Users: a switch "Can review and correct transcripts" per user, with "They can
correct transcripts in the libraries they can change." in English and Arabic, shown while a
plugin with a `reviewer` screen is installed.

## Acceptance criteria

- **Given** a user with `review` and `write` on A, **then** `/api/plugin-screens` lists the
  review screens and their actions work on A's items.
- **Given** `read` only on A, **then** A is not in their scope.
- **Given** the right revoked, **then** the next action answers `403`, and the nav entry
  goes on the `user.rights` event.
- **Given** the user deleted, **then** their rights rows go (cascade) and their edits keep
  their `user_id`.

## Test plan

- Go: `authz.CanReview` and `ReviewLibraries` tables (admin, write, admin role, read, no
  right, cloud-linked principal).
- Migration test on Postgres and SQLite; the web switch in both languages.
