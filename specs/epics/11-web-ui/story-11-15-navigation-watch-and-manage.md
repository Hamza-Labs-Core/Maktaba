# Story 11.15 — Navigation: watching and managing

The web app has two jobs: watching, and running the home. One flat menu held both. An admin's
side menu had more than forty links, Settings had thirteen tabs more, and several of those
repeated the account's pages.

The app now has two areas, **Watch** and **Manage**, each with its own side menu. The account's
pages are in a menu of their own. This story owns the shell's navigation; the pages it leads to,
and every address, stay as they are.

**Anchors:** Stories 11.6 (Settings), 11.7 (responsive design), 11.11 (accessibility), 11.12
(Arabic, right to left); Story 13.10 (the desktop app's window title bar); Epic 62 (plugin
screens in the menu); Epic 57 (parental controls).

## AC

### One list

- `web/src/nav/entries.ts` holds every entry once: its path, its words, its icon and who sees it.
  The side menu, the phone's tab bar, More, the Overview and the breadcrumb all read it.
- Exactly one entry is current at a time: the one with the longest path that holds the page. A
  nested page with no entry of its own (`/queue/failures`, `/admin/logs/settings`,
  `/admin/errors/{fingerprint}`, `/admin/enrichment`) belongs to its parent's entry.
- A person sees only what they may open. The API stays the enforcer: a hidden link is not a
  permission.
- A plugin's screen at a core page's path takes that page's entry. One at a new path joins the
  group its path belongs to, else Plugins.

### Header

- The home's title, then **Watch | Manage**, the search box, the big-screen button, the
  notifications bell and the account button. The switch shows only to someone with a Manage entry:
  an admin, or a reviewer with a plugin's Manage screen.
- It is still the desktop app's title bar, in both directions, down to a window 960 px wide.
- The area follows the page: a link straight to a Manage page opens with the Manage menu. The
  switch goes back to the area's last page in this visit, else to Home or the Overview. Pages of
  neither area (the account's, help) keep the area the person was in.

### Account menu

- Account, Devices, Connect an app, Sessions, API tokens, History, Preferences, Family (a guardian
  who is not an admin), Subscription and Cloud status (anyone who is not an admin), Help; then
  Theme and Language; then Sign out. A restricted account has no API tokens.
- A sign-out the home did not confirm keeps the person signed in and says so.

### Watch

- Home, Libraries, Series, Playlists, TV Guide (when Live TV may be watched) and Search, then the
  pinned libraries.

### Manage

- A filter field, **Overview**, and seven groups that open and close:

| Group | Entries |
|---|---|
| Library | Manage libraries, Library access, Library dashboard, Detected ratings |
| Processing | Processing, Transcription, plugin screens such as Word review, Models, Rules |
| Live TV | Channels, Filler pools, Live TV access, TV changes, Broadcast access (while broadcasting is on) |
| People | Users, Family, All devices |
| Plugins | Installed plugins, Extensions, Components, any other plugin screen |
| System | System health, Machines, This machine, Storage, Updates, Subscription, Cloud status, Settings |
| Logs and reports | Errors, Logs, Audit log, Problem reports, Analytics, Dashboards |

- The group of the page on screen opens by itself. The others are as the person left them in this
  browser; with its storage blocked they still open and close.
- A closed group shows the sum of its entries' counts and their update and health dots.
- The filter matches a page's name and its group's, in the language on screen, opens what matches,
  and says when nothing does.
- Every Manage page has a breadcrumb, **Manage / group**, above its own title.

### Overview

- `/manage` lists every Manage page by group. What needs attention comes first: a part of the
  system that is down, new errors, requests that wait, an update. It uses what the shell already
  reads; there is no new API.

### Settings

- Every `/settings/*` address still opens something.
- An admin's tabs are what has no Manage entry: This home, Usage data, Advanced and About. The
  panels with an entry are pages of their own, without the tabs.
- Anyone else keeps Models, Rules and Subscription as tabs, to read.
- `/settings/sessions`, `/settings/appearance` and, for anyone but an admin, `/settings/privacy`
  open the account's pages.

### Phone and narrow windows

- At 640 px and under, the tab bar is Home, Libraries, TV Guide, Search and More. More lists
  Series, Playlists and the account's entries, and for a manager one **Manage** link to the
  Overview, with a badge.
- From 641 to 1024 px the side menu stays, narrower, with nothing cut off.

### Look

- Colours, fonts and spacing come from the design tokens, so the light, dark and high-contrast
  themes and compact density all apply. Icons are inline drawings in one line style. Layout uses
  logical properties, so Arabic mirrors it.
- WCAG AA contrast, a visible focus ring, and targets of 44 px on a touch screen.

## TC

- For a viewer, a guardian, a restricted account, a plugin's reviewer and an admin: every page
  their old menu had is still reachable, on a wide screen and on a phone.
- On every Manage page and every nested page, one entry is current.
- Open `/admin/health`, press Watch, open Series, press Manage: `/admin/health` again.
- Open two groups, reload: both open. Open a page of a third: it opens too.
- Type a page's name, a group's name and nonsense in the filter, in English and in Arabic.
- The account menu by keyboard: Enter, the arrows, Home, End, a letter, Escape, Tab.
- In Arabic the side menu is at the right and the arrows point left.

## EC

- The browser's storage is blocked: areas and groups work, without a memory.
- Another person signs in on the same browser: the first one's last pages are not used.
- A non-admin opens a Manage page's address: the Watch menu stays, and the page says it is for
  admins.
- A plugin is turned off while its screen is on: its entry goes, and the core entry it replaced
  comes back.
