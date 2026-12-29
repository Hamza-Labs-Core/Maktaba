# Settings: the old Sessions address

- **Route:** `/settings/sessions` → `/account/sessions` (`Navigate`, replace)
- **Component:** `src/pages/Settings.tsx` (the redirect); the page is `src/pages/Profile/Sessions.tsx`.
- **API calls:** the page's own (`GET /api/me/sessions`, `DELETE /api/me/sessions/{id}`).
- **Access:** signed-in user (`RequireAuth`). No admin gate.
- **Existing tests:** `src/pages/Settings.test.tsx`.

The tab this file described only linked to the Sessions page, which is in the account menu; the address still opens it. SSE-02, 03 and 06 to 09 described the tab's own text and went with it.

## Summary

| ID     | Title                                        | Category    | Priority | Covered by existing test? |
| ------ | -------------------------------------------- | ----------- | -------- | ------------------------- |
| SSE-01 | The old address opens the account's Sessions | Navigation  | P1       | Yes (`Settings.test.tsx`) |
| SSE-04 | Signed-out deep link redirects to /login     | Permissions | P1       | Yes (`Settings.test.tsx`) |
| SSE-05 | Back skips the old address                   | Navigation  | P2       | Yes (`Settings.test.tsx`) |

## Cases

### SSE-01 — The old address opens the account's Sessions

- **Priority:** P1
- **Category:** Navigation
- **Covered by existing test?** Yes (`Settings.test.tsx`)
- **Preconditions / data:** signed in, an admin and then someone who is not.
- **Steps:**
  1. Open `/settings/sessions`.
- **Expected:** Location `/account/sessions`; the Sessions page renders.

### SSE-04 — Signed-out deep link redirects to /login

- **Priority:** P1
- **Category:** Permissions
- **Covered by existing test?** Yes (`Settings.test.tsx`)
- **Preconditions / data:** full app; `GET /api/auth/me` → 401.
- **Steps:**
  1. Open `/settings/sessions`.
- **Expected:** Redirect to `/login` with `state.from = "/settings/sessions"`. No Settings content.

### SSE-05 — Back skips the old address

- **Priority:** P2
- **Category:** Navigation
- **Covered by existing test?** Yes (`Settings.test.tsx`)
- **Preconditions / data:** start at `/settings`.
- **Steps:**
  1. Open `/settings/sessions`; press Back.
- **Expected:** `/settings`, not a loop back to Sessions.
