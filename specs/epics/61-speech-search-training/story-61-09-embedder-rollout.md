# Story 61.09 — Safe zero-drop custom embedder rollout via side table

> Epic 61 · Phase 4 · Depends on: 61.01, 61.06, 61.08

## Why

Story 61.08 ships custom embedder import (`maktaba-pipeline ml import-model`) and offline A/B retrieval evaluation (`maktaba-pipeline ml compare --kind embedding`), while intentionally returning `409 Conflict` (`embedder_activation_unsupported`) from `POST /api/ml/models/{id}/activate` for `kind = "embedding"`.

Attempting an in-place rollout on the live 34M-row `segment_embeddings` table (swapping its primary key to `(segment_id, model)`, mixing two models in one table, counting rows for cutover, and batch-pruning superseded rows) exposes multiple production hazards:

1. **Migration failure without pgvector:** an unconditional migration altering `segment_embeddings` fails on Postgres instances where pgvector (and therefore `segment_embeddings`) is not installed.
2. **Search blackout and 34M re-embeds on deactivation or switch:** toggling models in-place can drop videos from the serving vector space or trigger a full 34M-row re-embed immediately.
3. **New videos vanish during lazy rollout:** if newly ingested videos are indexed only under the candidate model while live search still serves the previous model, new videos disappear from semantic search until cutover completes.
4. **Terabytes of heap reads during batch pruning:** a bounded 10k-row `DELETE` loop filtering `WHERE model <> $1` rescans from block 0 on every batch across a 34M-row table, generating terabytes of I/O and table/index bloat.
5. **Downstream vector consumers diverge:** `topic_assign`, `topic_recluster`, `chapter_infer`, and related-video queries ignore the serving model unless coordinated with the active vector store.
6. **Machine-dependent fingerprints:** embedding raw filesystem cache paths in stage fingerprints or `segment_embeddings.model` causes cross-machine re-indexing across workers with different `MAKTABA_MODEL_CACHE_DIR` roots.
7. **Broken conflict target in `chroma_copy.py`:** changing `segment_embeddings`'s primary key breaks existing `ON CONFLICT (segment_id)` writers and regresses pgvector integration invariants (`has_vectors`, partial copy recovery, and `chapter_infer`).
8. **Unnecessary reconciler overhead on default homes:** pruning and coverage scans run even on homes that never activate a custom embedder.

A side-table rollout eliminates every one of these failure modes while leaving homes without a custom embedder completely untouched.

## Description

### 1. Zero-Touch Default Path
- Homes that do not activate a custom embedder never modify `segment_embeddings`, its primary key (`segment_id`), its HNSW index, its plugin SQL statements, `chroma_copy.py`, or the reconciler.
- No migration at install/upgrade time touches `segment_embeddings` or creates shadow tables.

### 2. Lazy Side-Table Creation (`segment_embeddings_next`)
- When an admin activates a custom embedding model (after passing the `mrr_at_10` non-regression A/B gate, or with `force: true`), the activation flow verifies pgvector readiness and lazily creates `segment_embeddings_next` with the exact same schema as `segment_embeddings` (`PRIMARY KEY (segment_id)`, `embedding halfvec(384)`) and its own HNSW index.
- Model identity recorded in rollout metadata uses the portable `custom:<slug>@<sha256_tree>` identifier (never a machine-local cache path).
- Rollout state (serving table/model, candidate table/model, target video count, backfilled video count, phase) is persisted on a small state row (in `semantic_store_state` or a dedicated single-row rollout table).

### 3. Dual-Write Indexing During Rollout
- While a rollout is active, the `index` stage writes vectors for every newly ingested or re-indexed video to **both** the serving table (`segment_embeddings`) using the serving model and `segment_embeddings_next` using the candidate model.
- Newly ingested videos remain immediately searchable in the serving vector space throughout the entire backfill, and are also already populated in `segment_embeddings_next`.
- Workers that do not have the candidate embedder installed locally defer the dual-write / backfill job (`JobDeferred`) and decline placement rather than failing jobs.

### 4. Bounded Per-Video Backfill & State-Row Coverage Tracking
- A dedicated bounded backfill worker/job populates `segment_embeddings_next` video by video (resumable, checkpointed, throttled so live search and transcription stay responsive).
- Live semantic search (`Embed` / `SemanticSearch` gRPC) continues reading exclusively from the serving table until every active video with a non-empty transcript has been covered in `segment_embeddings_next`.
- Coverage is measured **per video** and tracked incrementally on the rollout state row (never via row counts and never via `COUNT(*)` scans over `segment_embeddings`).

### 5. Atomic Cutover (`lock_timeout`) & `DROP TABLE` Reclamation
- Once per-video coverage reaches 100% of active videos, a short cutover transaction guarded by `SET LOCAL lock_timeout` atomically switches serving to the new table — either by swapping table names (`segment_embeddings` ↔ `segment_embeddings_old`, `segment_embeddings_next` → `segment_embeddings`) or by flipping the active-table pointer in `semantic_store_state`.
- If `lock_timeout` expires due to a long-running query, the cutover aborts cleanly and retries later without blocking live traffic.
- Once active readers on the old table drain, the superseded table is removed with a single `DROP TABLE` (instant metadata + filesystem unlink, zero heap rescan, zero bloat).

### 6. Reversible Deactivation & Downstream Alignment
- **Deactivation** (returning from a custom embedder to the built-in default) runs the exact same side-table rollout in reverse: create `segment_embeddings_next`, dual-write, backfill per video with the default embedder, cut over atomically, and `DROP TABLE` the old custom-model table. Search never empties during rollback.
- **Downstream consumers (`chapter_infer`, `topic_assign`, `topic_recluster`, related videos):** read from the currently serving table/model so segment embeddings, video mean embeddings, inferred chapters, and library topic clusters always come from one consistent vector space, and re-derive cleanly once cutover completes.

## Acceptance Criteria

- Homes with no custom embedder active execute the exact existing `segment_embeddings` schema, SQL, and reconciler paths with zero extra queries or tables.
- Activating a custom embedder on a Postgres instance without pgvector fails cleanly without breaking migrations or search.
- During an active rollout, newly ingested videos are immediately searchable in the serving vector space (dual-write) while the bounded backfill fills `segment_embeddings_next` per video.
- Cutover waits for 100% per-video coverage tracked on the rollout state row (no `COUNT(*)` over `segment_embeddings`), commits in a short transaction with `lock_timeout`, and reclaims old vectors via `DROP TABLE` (no batch `DELETE` loop).
- Deactivating a custom embedder executes the reverse side-table flow with zero search drop.
- `chapter_infer`, `topic_assign`, `topic_recluster`, and related-video queries consistently follow the serving model before and after cutover.
- `POST /api/ml/models/{id}/activate` and `/deactivate` support `kind = "embedding"` end to end (replacing Story 61.08's `409 embedder_activation_unsupported`) with full pgvector integration tests.
