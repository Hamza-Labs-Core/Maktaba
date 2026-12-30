---
schema: 1
kind: pr
pr: 2109
title: Every value on the review screens has words in English and Arabic
date: 2026-12-30
session: ce8bbcb1-433f-42a6-9d8b-da0897f48ba1
agent: claude-code
---

## What happened

- The word review pages showed states, reasons and sources as their identifiers ("open", "dictionary"), in Arabic too. Three causes at once: the plugin had no words for some values, the web app did not look some up, and the API did not send some.
- The plugin now names every value, the API sends the `header.`, `kv.`, `reason.` and `source.` words with a screen, and the web app shows an unknown value readable ("Auto apply").

## What we learned

- `web/e2e/screens/review.ui.spec.ts` answers a screen with the plugin's whole string table, but the API sends only the words a screen needs. A word the API leaves out passes the browser tests and is missing on a real home: `TestAScreensValuesHaveTheirWords` covers that side.
- A first-party plugin's version follows the server's, so a change to its strings needs no store release.
- The portal (`web/packages/devportal`) and the wiki app install with `npm ci`, not pnpm; its tests need `npm run build` first.

## Keep doing

- Read a value's possible answers from where they are made (a table's CHECK, a settings tuple) in the test that asks for their words, so a new value fails until it has them.
- Prove a new test by taking the fix out.
