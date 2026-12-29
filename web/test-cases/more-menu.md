# More menu

- **Route:** `/more` (inside `RequireAuth` + `AppShell`; reached from the "More" tab on the phone tab bar)
- **Component:** `src/components/shell/MoreMenu.tsx` (`MoreMenu`); its links come from `moreEntries` in `src/nav/entries.ts`
- **API calls:** none of its own. Reads `useAuth()` (`GET /api/auth/me` → `{ user: { id, username, is_admin } }`), sign out calls `POST /api/auth/logout` and `purgeApiCacheOnLogout()` (`src/lib/sw.ts`) via `useAuth().logout` in `src/lib/auth.tsx`.
- **Access:** signed-in user (`RequireAuth`); the Manage link only for someone with a Manage entry (an admin, or a plugin's reviewer).
- **Existing tests:** `src/components/AppShell.cases.test.tsx` (MOR-01 to MOR-17); `src/components/AppShell.test.tsx` — the server's pages are not on a viewer's More page, and Manage is on an admin's; the dots; `src/nav/entries.test.ts` — the tab bar, More and Manage together reach every page.

## Summary

| ID     | Title                                                  | Category      | Priority | Covered by existing test?       |
| ------ | ------------------------------------------------------ | ------------- | -------- | ------------------------------- |
| MOR-01 | Normal user sees the account links, no server pages    | Happy path    | P1       | Yes (`AppShell.cases.test.tsx`) |
| MOR-02 | Normal user sees no Manage link                        | Permissions   | P1       | Yes (`AppShell.cases.test.tsx`) |
| MOR-03 | Admin has one Manage link, badged                      | Permissions   | P1       | Yes (`AppShell.cases.test.tsx`) |
| MOR-04 | User object without `is_admin` shows no Manage link    | Empty state   | P2       | Yes (`AppShell.cases.test.tsx`) |
| MOR-05 | "More" tab opens /more and is marked active            | Navigation    | P2       | Yes (`AppShell.cases.test.tsx`) |
| MOR-06 | Each link opens its page; Back returns to /more        | Navigation    | P2       | Yes (`AppShell.cases.test.tsx`) |
| MOR-07 | Sign out goes to /login and Back does not return       | Happy path    | P1       | Yes (`AppShell.cases.test.tsx`) |
| MOR-08 | Sign out still leaves when the server call fails       | Error         | P2       | Yes (`AppShell.cases.test.tsx`) |
| MOR-09 | Double-clicking Sign out sends one request             | Validation    | P3       | No                              |
| MOR-10 | Signed-out deep link to /more, then back after sign-in | Permissions   | P1       | Yes (`AppShell.cases.test.tsx`) |
| MOR-11 | Auth still loading on /more                            | Loading       | P3       | No                              |
| MOR-12 | Crash during render shows a fallback; Back recovers    | Error         | P1       | Yes (`AppShell.cases.test.tsx`) |
| MOR-13 | Phone width 375px                                      | Responsive    | P2       | No (e2e-only)                   |
| MOR-14 | Wide screen /more still works                          | Responsive    | P3       | No                              |
| MOR-15 | Arabic / RTL                                           | RTL           | P2       | Yes (`AppShell.cases.test.tsx`) |
| MOR-16 | Light and dark theme                                   | Theme         | P3       | No                              |
| MOR-17 | Headings, list semantics and keyboard                  | Accessibility | P2       | Yes (`AppShell.cases.test.tsx`) |

## Cases

### MOR-01 — Normal user sees the account links, no server pages

- **Priority:** P1
- **Category:** Happy path
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** `/api/auth/me` → `{ "user": { "id": "u2", "username": "viewer", "is_admin": false } }`.
- **Steps:**
  1. Open `/more`.
- **Expected:** `h1` "More". Links in this order: Series `/series`, Playlists `/playlists`, then the account's: Account, Devices, Connect an app, Sessions, API tokens, History, Preferences, Subscription, Cloud status, Help. A guardian has Family `/family` too; a restricted account has no API tokens. No Processing, Transcription or Settings link: those are the admins'. Then Theme, Language and a "Sign out" button.

### MOR-02 — Normal user sees no Manage link

- **Priority:** P1
- **Category:** Permissions
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** as MOR-01.
- **Steps:**
  1. Open `/more`.
- **Expected:** No link to `/manage`, and none whose `href` starts with `/admin/`.

### MOR-03 — Admin has one Manage link, badged

- **Priority:** P1
- **Category:** Permissions
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** `/me` → `{ "user": { "id": "u1", "username": "root", "is_admin": true } }`.
- **Steps:**
  1. Open `/more`.
- **Expected:** One link "Manage" to `/manage`, above the others, with the sum of what waits there and the health or update dot (health first). The pages themselves are on the Overview, by group, not here.

### MOR-04 — User object without `is_admin` shows no Manage link

- **Priority:** P2
- **Category:** Empty state
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** `/me` → `{ "user": { "id": "u3", "username": "x" } }` (no `is_admin`); then `"is_admin": null`. (MoreMenu reads no list fields from an API; the only fetched shape is the user.)
- **Steps:**
  1. Open `/more`.
- **Expected:** Renders like MOR-01; no Manage link; no crash.

### MOR-05 — "More" tab opens /more and is marked active

- **Priority:** P2
- **Category:** Navigation
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** full shell at `/library`.
- **Steps:**
  1. Click the "More" tab in the tab bar (second `navigation` named "Primary").
- **Expected:** Location `/more`; the More tab has `aria-current="page"`, Library tab does not. No other tab is current.

### MOR-06 — Each link opens its page; Back returns to /more

- **Priority:** P2
- **Category:** Navigation
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** signed in as admin; target pages' APIs mocked to empty.
- **Steps:**
  1. From `/more`, click "Manage"; press Back. 2. Click "Playlists"; press Back. 3. Click "Sessions"; press Back.
- **Expected:** Each page renders at its path; Back returns to `/more` with the list visible. (Page scrolls to top on PUSH, not on POP.)

### MOR-07 — Sign out goes to /login and Back does not return

- **Priority:** P1
- **Category:** Happy path
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** signed in; `POST /api/auth/logout` → `204`; `purgeApiCacheOnLogout` mocked.
- **Steps:**
  1. Click "Sign out". 2. Press browser Back.
- **Expected:** POST `/api/auth/logout` sent; cache purge called; location `/login` (replace). Back does not show `/more` with the old user; shell routes redirect to `/login`.

### MOR-08 — Sign out still leaves when the server call fails

- **Priority:** P2
- **Category:** Error
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** logout → `500`; then `fetch` rejects.
- **Steps:**
  1. Click "Sign out".
- **Expected:** Ends on `/login` with the local user cleared; `console.warn("auth: logout call failed", ...)`; no unhandled rejection.

### MOR-09 — Double-clicking Sign out sends one request

- **Priority:** P3
- **Category:** Validation
- **Covered by existing test?** No
- **Preconditions / data:** logout held pending.
- **Steps:**
  1. Click "Sign out" twice quickly.
- **Expected:** One `POST /api/auth/logout`; button disabled or busy while pending. (Currently the button has no pending state, so two POSTs are sent — minor, likely bug.)

### MOR-10 — Signed-out deep link to /more, then back after sign-in

- **Priority:** P1
- **Category:** Permissions
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** `/me` → 401; login → user.
- **Steps:**
  1. Open `/more`. 2. Sign in.
- **Expected:** 1: redirected to `/login` with `state.from = "/more"`; no menu shown. 2: lands on `/more`.

### MOR-11 — Auth still loading on /more

- **Priority:** P3
- **Category:** Loading
- **Covered by existing test?** No
- **Preconditions / data:** `/me` pending.
- **Steps:**
  1. Open `/more`; then resolve as admin.
- **Expected:** `role="status"` "Loading…" first (from `RequireAuth`); then the full menu with its Manage link, which never flashes in late after a non-admin render.

### MOR-12 — Crash during render shows a fallback; Back recovers

- **Priority:** P1
- **Category:** Error
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** `/me` → `{ "user": { "id": "u1", "username": "root", "is_admin": true } }`; wrap the `MoreMenu` route element in a test component that throws.
- **Steps:**
  1. Open `/library`, click the "More" tab.
  2. Press browser Back. 3. Crash again, then tap the "Library" tab.
- **Expected:** 1: route error fallback in the main area, tab bar still usable. 2 and 3: `/library` renders without a refresh.

### MOR-13 — Phone width 375px

- **Priority:** P2
- **Category:** Responsive
- **Covered by existing test?** No (e2e-only)
- **Preconditions / data:** e2e viewport 375x812, admin (longest list).
- **Steps:**
  1. Open `/more`; scroll to the bottom.
- **Expected:** No horizontal scroll (`scrollWidth <= 375`). Every link and "Sign out" can be scrolled into view above the fixed tab bar (not covered by it). Tap targets at least 44px tall.

### MOR-14 — Wide screen /more still works

- **Priority:** P3
- **Category:** Responsive
- **Covered by existing test?** No
- **Preconditions / data:** viewport 1280x800.
- **Steps:**
  1. Open `/more` directly.
- **Expected:** Menu renders in the main area next to the sidebar; links work. No layout break.

### MOR-15 — Arabic / RTL

- **Priority:** P2
- **Category:** RTL
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** `localStorage["mkt:locale"] = "ar"`, admin.
- **Steps:**
  1. Open `/more`.
- **Expected:** `dir="rtl"`. `h1` "المزيد"; "الإدارة", "المسلسلات", "قوائم التشغيل", "الحساب", "الأجهزة", "الجلسات", "رموز الـ API", "الاشتراك", "حالة السحابة"; button "تسجيل الخروج". Icons sit on the right of each label.

### MOR-16 — Light and dark theme

- **Priority:** P3
- **Category:** Theme
- **Covered by existing test?** No
- **Preconditions / data:** `mkt:theme` light / dark.
- **Steps:**
  1. Open `/more`, hover and focus a link.
- **Expected:** Text, dividers, hover/focus and active states readable in both; colours from tokens.

### MOR-17 — Headings, list semantics and keyboard

- **Priority:** P2
- **Category:** Accessibility
- **Covered by existing test?** Yes (`AppShell.cases.test.tsx`)
- **Preconditions / data:** admin.
- **Steps:**
  1. Tab through the page.
- **Expected:** One `h1` "More"; links inside `list`/`listitem`; icon spans `aria-hidden`, so link names equal labels (e.g. `getByRole("link", { name: "Sessions" })`). Tab order follows visual order and ends on "Sign out"; Enter/Space activate it; focus ring visible.
