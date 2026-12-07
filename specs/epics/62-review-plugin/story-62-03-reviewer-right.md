# Story 62.03 — The review right: correcting transcripts without being an admin

> Epic 62 · Phase 1 · Depends on: Epic 10 (users), slot 0072 (`library_acl.role`) · Needed by: 62.02, 62.04

## Why

Only home admins can review today: `CanReview(p) = p.IsAdmin`
(`api/internal/handlers/review/access.go:13`), and users have no right but `is_admin`
(`shared/db/migrations/0029_users.sql`). A household that wants someone to correct
transcripts must give them the whole server. The plugin's actions name a `reviewer` role;
this story gives it meaning.

## Description

### 1. Data

`user_rights` (README §7): one row per user and right; the only right is `review`. Admins
hold every right implicitly and never get a row.

### 2. Rule

A principal is a **reviewer** of library L when it is an admin, or it holds `review` and its
`library_acl.role` for L is `write` or `admin` (`api/internal/auth/authz/acl.go`). The rule
is one function, `authz.CanReview(ctx, principal, library)`, used by the action door
(62.02) and the `/api/review/*` aliases (replacing `access.go:13`). Whether `read` should
be enough is open question Q1 of the epic.

### 3. API

- `GET /api/users/{id}/rights` → `{"rights": ["review"]}` (admin).
- `PUT /api/users/{id}/rights/review`, `DELETE /api/users/{id}/rights/review` (admin), each
  with an `audit_log` row (category `admin`, action `user.right.grant` / `user.right.revoke`).
- The signed-in user's own rights come in the existing session answer as
  `rights: ["review"]`, so the apps can show the nav entry.

### 4. Web

Settings → Users: a "Can review and correct transcripts" switch per user, with the sentence
"They can correct transcripts in the libraries they can change." in English and Arabic,
and a link to the library access matrix. The switch is shown only while a plugin that
declares a `reviewer` screen is installed.

## Acceptance criteria

- **Given** a user with `review` and `write` on library A, **then** `/api/plugin-screens`
  lists the review screens and their actions work for A's items.
- **Given** the right revoked, **then** the next action answers `403` and the nav entry goes
  on the next screen-list refresh (at most 60 s, or at once on the `user.rights` event).
- **Given** a user deleted, **then** their rights rows go with them (cascade) and their
  past edits keep their `user_id`.
- Only admins can grant or revoke; an attempt by a reviewer answers `403`.

## Test plan

- Go: `authz.CanReview` table (admin, reviewer with write, with admin, with read, without
  the right, cloud-linked principal).
- Migration test on Postgres and SQLite: the table, its check, the cascade.
- Web: `UsersPage` switch test in English and Arabic; audit row written.
