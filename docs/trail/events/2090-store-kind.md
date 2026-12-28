---
schema: 1
kind: pr
pr: 2090
title: The store says whether someone waits on a plugin (story 54.54)
date: 2026-12-28
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened

- At verification the store works out from the signed manifest whether a plugin is realtime or background, by the home's rule, and the signed catalog carries it. One list of cases holds the Go and the TypeScript to the same answers.
- Reviews found that a stored manifest of the wrong shape stopped the whole catalog, and that one kind for a listing was wrong for an older home, which installs an older version. The kind is now each version's, and an unreadable manifest gets none.

## What we learned

- What the store publishes per plugin has to be per version when homes of different ages read it.
- A lookup by a name from a manifest needs `Object.hasOwn`: `constructor` is a valid component name and finds an inherited property.
- A new path in a `ci-paths.yml` filter changes the lists in `tools/ci/tests/test_ci_paths.py`.
- The store's worker tests need `store/build/store.wasm`. On a Mac with Homebrew's Rust first on the PATH the build needs rustup's stable toolchain put before it.
