---
schema: 1
kind: pr
pr: 1878
title: "Epic 61: tools to correct transcripts, build datasets and train speech and search models on Colab"
date: 2026-12-04
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
prs: [1879, 1880, 1881, 1882, 1883, 1884, 1885]
---

## What happened
- Goal: improve speech-to-text and search with the library's own data, training on Google
  Colab (Google AI Ultra includes Colab compute and Gemini API credit). The live home has
  148,592 videos (about 36,900 hours, all Arabic), 53M transcript segments, 5.8M word flags
  and 34M segment embeddings, and no human-verified transcript (`transcript_edits` had 0 rows).
  So a corrected test set comes first.
- The spec and the stories were written and built by Gemini 4 Neon (through Antigravity) as
  delegated tasks; each PR then had independent reviews in Claude Code, up to four rounds,
  before merging.
- #1878 (merge ba9216ad4): the Epic 61 spec, stories 61.01-61.08, and the wiki pages.
- #1879 (merge 732ce9639): migration 0242 — `correction_rules`, `eval_sets`, `eval_items`,
  `custom_models`, `eval_runs`.
- #1880 (merge 8f8c308db): the listen-and-correct studio (`/review/studio`): signed 30 s segment
  clips (`cm` claim, so `mode=segment` cannot be widened), keyboard-first RTL editing, eval-item
  verification and undo.
- #1881 (merge 241edd410): Find Similar everywhere, batch apply and undo, scoped correction
  rules applied in the transcription stages; migrations 0243 (`transcript_edits.batch_seq`) and
  0244 (`fp_roles`, the transcription role's grants on `correction_rules` and `speakers`).
- #1882 (merge 14cc48716): `maktaba-pipeline ml eval-sample` (two-pass, read-only, seeded,
  holdout by voiceprint, channel or library) and `eval-asr` (strict and Arabic-normalised
  WER/CER).
- #1883 (merge 2fef73262): `export-asr` (human-verified, Whisper/Cohere agreement and relabel
  sources; fail-closed holdout guard; per-shard 16 kHz FLAC; HF `datasets` layout),
  `export-embedder` (Ollama by default; Gemini only with `--accept-provider-terms`; listed in
  `ports.Outbound` and refused offline) and `eval-embedder`.
- #1884 (merge 859b9d948): resumable Colab notebooks for Whisper large-v3 turbo (LoRA and
  full, CTranslate2 and MLX export) and multilingual-e5-small, with a CI validator.
- #1885 (merge 71e98d1f3): `ml import-model` (safetensors only, sha256 tree, embedding
  dim 384, path kept inside the models root), offline `ml compare` A/B runs into `eval_runs`,
  and `/api/ml/*`: a custom speech model is activated through the normal rules write path only
  when its A/B run does not regress (or with `force`); a worker without it declines the job.
  Live embedder activation answers 409 `embedder_activation_unsupported` (story 61.09). With
  no custom model, search, indexing and the transcribe fingerprint are unchanged from before.

## What we learned
- The first build looked complete and passed CI, but review found it largely non-functional:
  auto-apply rules had no caller, Find Similar read only the first ~2,000 segments, the model
  import's SQL did not match the merged 0242 schema (its tests built their own wrong schema),
  activation wrote settings nothing read, `eval-sample` loaded every segment and wrote to the
  live database, and the hard-negative miner was quadratic.
- Stacked PRs run almost no CI (`ci.yml` triggers on PRs to `main`), so a stack can look
  green while broken; each fix round also brought new defects (a second 53M-row GIN index
  built automatically at API start; a cross-table `OR` that defeats every index; a missing
  roles migration that would have failed every transcription; a primary-key swap on the
  34M-row `segment_embeddings` that broke without pgvector and could empty search).
- In Postgres a statement timeout aborts the whole transaction: a lookup that "ignores" a
  timeout must run in its own savepoint, or the next statement fails with 25P02 (a 500).
- `TestOutboundHostsAreListed` requires every outbound host in `ports.Outbound` with its off
  switch, and the affected-tests gate then asks for a changed test beside `outbound.go`.
- Two parallel delegates claimed the same migration slot (0243); slot ownership must be
  assigned when the work is split.

## Keep doing
- Review a delegated build independently against the real schema and live-scale numbers
  (53M segments) before merging; re-review every fix round.
- Cut a feature that keeps failing review into its own story rather than iterate on it in
  place (live embedder activation became story 61.09).

## Stop doing
- Trusting a stacked PR's green checks: retarget to `main` (and push) so the full CI runs.

## Open
- Story 61.09: live embedder activation through a side table (`segment_embeddings_next`).
- Find Similar: the GIN fallback CTE has no inner limit (common words time out to 503 before
  BM25 is ready); the cross-page flag dedupe preload is unbounded; the page does not refresh
  after a partial apply or an undo; the EXPLAIN tests run with `enable_seqscan = off` on small
  tables, so run one EXPLAIN on real data.
- Confirm the Cohere Arabic model's licence and Gemini's terms before training on their
  outputs; the first real step is correcting the 3-5 hour test set in the studio.
