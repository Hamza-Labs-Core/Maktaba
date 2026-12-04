"""``maktaba-pipeline ml`` command line (Epic 61, stories 61.04–61.08).

All heavy submodules are imported lazily inside command handlers so ``_build_parser()``
and ``maktaba-pipeline --version`` work in minimal wheel-only virtual environments without
optional ML extras (such as ``numpy``).
"""

from __future__ import annotations

import argparse
import asyncio
import json
import os
import sys
from pathlib import Path
from typing import Any

__all__ = ["add_parser", "main"]


def add_parser(subparsers: Any) -> None:
    ml = subparsers.add_parser(
        "ml",
        help="ML evaluation sets, dataset exports, and custom model import (Epic 61).",
    )
    sub = ml.add_subparsers(dest="ml_command", required=True)

    es = sub.add_parser(
        "eval-sample",
        help="Sample a stratified held-out Arabic eval set from active transcripts.",
    )
    es.add_argument("--name", required=True, help="Unique eval set name (e.g. ar-eval-v1).")
    es.add_argument("--hours", type=float, default=4.0, help="Target total duration in hours.")
    es.add_argument("--seed", type=int, default=42, help="Deterministic RNG seed.")
    es.add_argument("--language", default="ar", help="Transcript language filter.")
    es.add_argument("--min-sec", type=float, default=3.0)
    es.add_argument("--max-sec", type=float, default=25.0)
    es.add_argument("--max-no-speech", type=float, default=0.5)
    es.add_argument("--max-per-stratum-share", type=float, default=0.15)
    es.add_argument("--max-segments-per-video", type=int, default=12)
    es.add_argument("--batch-size", type=int, default=50, help="Videos per DB segment batch.")
    es.add_argument(
        "--speaker-disjoint",
        action="store_true",
        help="Record cross-video holdout units (voiceprint speaker, else channel/library).",
    )
    es.add_argument("--database-url", default=os.getenv("MAKTABA_DATABASE_URL", ""))
    es.add_argument(
        "--statement-timeout-ms",
        type=int,
        default=60_000,
        help="PostgreSQL statement_timeout in milliseconds.",
    )
    es.add_argument("--from-jsonl", type=Path, default=None, help="Offline candidate JSONL input.")
    es.add_argument("--out", type=Path, default=None, help="Write JSON snapshot of sampled items.")
    es.add_argument(
        "--persist",
        action="store_true",
        help="Persist sampled items into eval_sets/eval_items (default: read-only snapshot only).",
    )

    ea = sub.add_parser(
        "eval-asr",
        help="Compute strict and Arabic-normalized WER/CER on reference vs hypothesis JSONL.",
    )
    ea.add_argument(
        "--ref", type=Path, required=True, help="Reference JSONL ({id, text, stratum?})."
    )
    ea.add_argument("--hyp", type=Path, required=True, help="Hypothesis JSONL ({id, text}).")
    ea.add_argument(
        "--baseline", type=Path, default=None, help="Optional baseline JSONL for diffs."
    )
    ea.add_argument("--out", type=Path, default=None, help="Write JSON report.")

    xa = sub.add_parser(
        "export-asr",
        help="Export leakage-proof 16 kHz mono ASR training and eval shards.",
    )
    xa.add_argument("--out", type=Path, required=True, help="Output directory (e.g. Drive folder).")
    xa.add_argument(
        "--sources",
        default="human_verified,whisper_cohere_agree",
        help="Comma-separated sources: human_verified,whisper_cohere_agree,cohere_relabel.",
    )
    xa.add_argument("--max-hours", type=float, default=None)
    xa.add_argument(
        "--seed", type=int, default=42, help="Deterministic seed for max-hours sampling."
    )
    xa.add_argument("--max-agreement-wer", type=float, default=0.0)
    xa.add_argument("--min-avg-logprob", type=float, default=-0.4)
    xa.add_argument("--max-no-speech", type=float, default=0.3)
    xa.add_argument("--audio-format", choices=("flac", "wav"), default="flac")
    xa.add_argument("--format", choices=("auto", "parquet", "jsonl"), default="auto")
    xa.add_argument("--embed-audio", action="store_true")
    xa.add_argument("--no-cut-audio", action="store_true", help="Write metadata shards only.")
    xa.add_argument(
        "--exclude-eval-speakers",
        action=argparse.BooleanOptionalAction,
        default=True,
        help="Exclude eval speakers and cross-video holdout units (default: on).",
    )
    xa.add_argument("--exclude-manifest", type=Path, default=None)
    xa.add_argument(
        "--eval-set-id",
        action="append",
        default=None,
        help="Eval set ID(s) excluded from this export (recorded in manifest).",
    )
    xa.add_argument(
        "--no-holdout",
        action="store_true",
        help="Allow exporting with no holdout source (marks leakage_check_passed=false).",
    )
    xa.add_argument("--train-jsonl", type=Path, required=True, help="Candidate train JSONL rows.")
    xa.add_argument("--eval-jsonl", type=Path, default=None, help="Held-out eval JSONL rows.")

    xe = sub.add_parser(
        "export-embedder",
        help="Generate synthetic Arabic queries + hard negatives for embedder fine-tuning.",
    )
    xe.add_argument("--out", type=Path, required=True, help="Output directory.")
    xe.add_argument("--provider", choices=("ollama", "gemini", "openai-compat"), default="ollama")
    xe.add_argument("--model", default="qwen2.5:7b")
    xe.add_argument("--base-url", default=None)
    xe.add_argument("--accept-provider-terms", action="store_true")
    xe.add_argument("--queries-per-passage", type=int, default=2)
    xe.add_argument("--hard-negatives", type=int, default=4)
    xe.add_argument("--max-neg-sim", type=float, default=0.88)
    xe.add_argument("--max-passages", type=int, default=None)
    xe.add_argument("--format", choices=("auto", "parquet", "jsonl"), default="auto")
    xe.add_argument(
        "--exclude-eval-speakers",
        action=argparse.BooleanOptionalAction,
        default=True,
        help="Exclude eval speakers and cross-video holdout units (default: on).",
    )
    xe.add_argument("--exclude-manifest", type=Path, default=None)
    xe.add_argument(
        "--eval-set-id",
        action="append",
        default=None,
        help="Eval set ID(s) excluded from this export (recorded in manifest).",
    )
    xe.add_argument(
        "--no-holdout",
        action="store_true",
        help="Allow exporting with no holdout source (marks leakage_check_passed=false).",
    )
    xe.add_argument("--train-jsonl", type=Path, required=True)
    xe.add_argument("--eval-jsonl", type=Path, default=None)

    ee = sub.add_parser(
        "eval-embedder",
        help="Compute MRR@10, NDCG@10, and Recall@K on an eval/{queries,corpus,qrels} folder.",
    )
    ee.add_argument("--eval-dir", type=Path, required=True)
    ee.add_argument("--model", required=True, help="Candidate HF model id or local path.")
    ee.add_argument("--baseline-model", default=None, help="Optional baseline model for diffs.")
    ee.add_argument("--out", type=Path, default=None)

    im = sub.add_parser(
        "import-model",
        help="Verify maktaba-model.json SHA-256s and install a custom model into the local cache.",
    )
    im.add_argument(
        "source_dir", type=Path, help="Downloaded model directory with maktaba-model.json."
    )
    im.add_argument(
        "--cache-dir", type=Path, default=None, help="Override MAKTABA_MODEL_CACHE_DIR."
    )
    im.add_argument("--overwrite", action="store_true", help="Replace a non-active slug install.")
    im.add_argument("--database-url", default=os.getenv("MAKTABA_DATABASE_URL", ""))
    im.add_argument(
        "--statement-timeout-ms",
        type=int,
        default=60_000,
        help="PostgreSQL statement_timeout in milliseconds.",
    )
    im.add_argument(
        "--no-db", action="store_true", help="Install locally without writing custom_models."
    )

    cmp = sub.add_parser(
        "compare",
        help="Run A/B comparison (ASR or embedder) and optionally store eval_runs.",
    )
    cmp.add_argument("--kind", choices=("asr", "embedding"), required=True)
    cmp.add_argument("--baseline", required=True, help="Baseline model ref or path.")
    cmp.add_argument("--candidate", required=True, help="Candidate model ref (e.g. custom:slug).")
    cmp.add_argument("--ref", type=Path, default=None, help="ASR reference JSONL.")
    cmp.add_argument(
        "--baseline-hyp", type=Path, default=None, help="ASR baseline hypothesis JSONL."
    )
    cmp.add_argument(
        "--candidate-hyp", type=Path, default=None, help="ASR candidate hypothesis JSONL."
    )
    cmp.add_argument(
        "--eval-dir", type=Path, default=None, help="Embedding eval/{queries,corpus,qrels} dir."
    )
    cmp.add_argument(
        "--eval-set-id", default=None, help="Optional eval_sets.id for DB persistence."
    )
    cmp.add_argument(
        "--candidate-model-id", default=None, help="Optional custom_models.id for DB persistence."
    )
    cmp.add_argument("--database-url", default=os.getenv("MAKTABA_DATABASE_URL", ""))
    cmp.add_argument(
        "--statement-timeout-ms",
        type=int,
        default=60_000,
        help="PostgreSQL statement_timeout in milliseconds.",
    )
    cmp.add_argument("--out", type=Path, default=None)


def _read_jsonl(path: Path) -> list[dict[str, Any]]:
    rows: list[dict[str, Any]] = []
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if line:
            rows.append(json.loads(line))
    return rows


def _write_json(path: Path, payload: dict[str, Any]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(payload, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def _cmd_eval_sample(args: argparse.Namespace) -> int:
    from .db import connect_ml_db
    from .eval_sample import (
        CandidateSegment,
        SampleConfig,
        SampledEvalSet,
        persist_eval_set,
        sample_from_db,
        sample_stratified,
    )

    cfg = SampleConfig(
        target_hours=args.hours,
        min_sec=args.min_sec,
        max_sec=args.max_sec,
        max_no_speech=args.max_no_speech,
        max_per_stratum_share=args.max_per_stratum_share,
        max_segments_per_video=args.max_segments_per_video,
        seed=args.seed,
        speaker_disjoint=args.speaker_disjoint,
        language=args.language,
    )

    if args.persist and not args.database_url:
        sys.stderr.write("eval-sample --persist requires --database-url / MAKTABA_DATABASE_URL\n")
        return 2

    if args.from_jsonl:
        raw = _read_jsonl(args.from_jsonl)
        cands = [
            CandidateSegment(
                video_id=str(r["video_id"]),
                transcript_id=str(r.get("transcript_id", r["video_id"])),
                segment_seq=int(r.get("segment_seq", 0)),
                start_sec=float(r["start_sec"]),
                end_sec=float(r["end_sec"]),
                library_id=str(r["library_id"]),
                text=str(r["text"]),
                speaker_id=str(r["speaker_id"]) if r.get("speaker_id") else None,
                voiceprint_speaker_id=(
                    str(r["voiceprint_speaker_id"]) if r.get("voiceprint_speaker_id") else None
                ),
                channel_id=str(r["channel_id"]) if r.get("channel_id") else None,
                no_speech_prob=float(r.get("no_speech_prob", 0.0)),
                language=str(r.get("language", args.language)),
            )
            for r in raw
        ]
        sampled: SampledEvalSet = sample_stratified(cands, cfg)
    else:
        if not args.database_url:
            sys.stderr.write(
                "eval-sample needs --from-jsonl or --database-url / MAKTABA_DATABASE_URL\n"
            )
            return 2

        async def _sample_ro() -> SampledEvalSet:
            db = await connect_ml_db(
                args.database_url,
                read_only=True,
                statement_timeout_ms=args.statement_timeout_ms,
            )
            try:
                return await sample_from_db(db, cfg, batch_size=args.batch_size)
            finally:
                await db.close()

        sampled = asyncio.run(_sample_ro())

    payload = sampled.as_dict()
    payload["name"] = args.name
    if args.out:
        _write_json(args.out, payload)

    if args.persist:

        async def _persist() -> str:
            db = await connect_ml_db(
                args.database_url,
                read_only=False,
                statement_timeout_ms=args.statement_timeout_ms,
            )
            try:
                return await persist_eval_set(db, args.name, sampled)
            finally:
                await db.close()

        set_id = asyncio.run(_persist())
        payload["eval_set_id"] = set_id
        if args.out:
            _write_json(args.out, payload)
        sys.stdout.write(
            f"created eval_set {set_id}: {payload['total_items']} segments"
            f" ({payload['total_hours']} h)\n"
        )
        return 0

    sys.stdout.write(
        f"sampled {len(sampled.items)} segments ({sampled.total_sec / 3600:.2f} h)"
        f" across {len(sampled.per_stratum_sec)} strata ({len(sampled.video_ids)} videos)\n"
    )
    return 0


def _cmd_eval_asr(args: argparse.Namespace) -> int:
    from .metrics import EvalSample, compare_hypotheses, evaluate_asr

    ref_rows = _read_jsonl(args.ref)
    hyp_rows = {str(r["id"]): str(r.get("text", "")) for r in _read_jsonl(args.hyp)}

    if args.baseline:
        base_rows = {str(r["id"]): str(r.get("text", "")) for r in _read_jsonl(args.baseline)}
        refs = {
            str(r["id"]): (str(r.get("text", "")), str(r.get("stratum", "default")))
            for r in ref_rows
        }
        result = compare_hypotheses(refs, base_rows, hyp_rows)
        ov_b = result["baseline"]["overall"]
        ov_c = result["candidate"]["overall"]
        sys.stdout.write(
            f"baseline  WER(norm)={ov_b['wer_norm']:.4f} CER(norm)={ov_b['cer_norm']:.4f}\n"
            f"candidate WER(norm)={ov_c['wer_norm']:.4f} CER(norm)={ov_c['cer_norm']:.4f}\n"
            f"delta     WER(norm)={result['delta']['wer_norm']:+.4f}"
            f" CER(norm)={result['delta']['cer_norm']:+.4f}\n"
        )
    else:
        samples = [
            EvalSample(
                sample_id=str(r["id"]),
                reference=str(r.get("text", "")),
                hypothesis=hyp_rows.get(str(r["id"]), ""),
                stratum=str(r.get("stratum", "default")),
                duration_sec=float(r.get("duration_sec", 0.0)),
            )
            for r in ref_rows
        ]
        result = evaluate_asr(samples).as_dict()
        ov = result["overall"]
        sys.stdout.write(
            f"samples={ov['samples']} WER(strict)={ov['wer_strict']:.4f}"
            f" WER(norm)={ov['wer_norm']:.4f} CER(norm)={ov['cer_norm']:.4f}\n"
        )

    if args.out:
        _write_json(args.out, result)
    return 0


def _asr_row_from_dict(r: dict[str, Any], default_split: str) -> Any:
    from .asr_dataset import ASRSegmentRow

    return ASRSegmentRow(
        id=str(r["id"]),
        video_id=str(r["video_id"]),
        transcript_id=str(r.get("transcript_id", r["video_id"])),
        segment_seq=int(r.get("segment_seq", 0)),
        start_sec=float(r["start_sec"]),
        end_sec=float(r["end_sec"]),
        text=str(r["text"]),
        original_text=str(r.get("original_text", r["text"])),
        library_id=str(r["library_id"]),
        speaker_id=str(r["speaker_id"]) if r.get("speaker_id") else None,
        voiceprint_speaker_id=(
            str(r["voiceprint_speaker_id"]) if r.get("voiceprint_speaker_id") else None
        ),
        channel_id=str(r["channel_id"]) if r.get("channel_id") else None,
        series_id=str(r["series_id"]) if r.get("series_id") else None,
        language=str(r.get("language", "ar")),
        label_source=str(r.get("label_source", "human_verified")),
        split=str(r.get("split", default_split)),
        source_audio_path=str(r["source_audio_path"]) if r.get("source_audio_path") else None,
        whisper_text=str(r["whisper_text"]) if r.get("whisper_text") is not None else None,
        cohere_text=str(r["cohere_text"]) if r.get("cohere_text") is not None else None,
        avg_logprob=float(r["avg_logprob"]) if r.get("avg_logprob") is not None else None,
        no_speech_prob=float(r["no_speech_prob"]) if r.get("no_speech_prob") is not None else None,
        open_word_flags=int(r.get("open_word_flags", 0)),
    )


def _cmd_export_asr(args: argparse.Namespace) -> int:
    from .asr_dataset import ASRExportConfig, export_asr_dataset, load_holdout_spec

    sources = tuple(s.strip() for s in args.sources.split(",") if s.strip())
    excl_vids: set[str] = set()
    excl_spks: set[str] = set()
    excl_units: set[str] = set()
    excl_series: set[str] = set()
    eval_set_ids: list[str] = list(args.eval_set_id or ())
    if args.exclude_manifest:
        spec = load_holdout_spec(args.exclude_manifest)
        excl_vids.update(spec.video_ids)
        excl_spks.update(spec.speaker_ids)
        excl_units.update(spec.holdout_units)
        excl_series.update(spec.series_ids)
        for eid in spec.eval_set_ids:
            if eid not in eval_set_ids:
                eval_set_ids.append(eid)

    cfg = ASRExportConfig(
        sources=sources,
        max_agreement_wer=args.max_agreement_wer,
        min_avg_logprob=args.min_avg_logprob,
        max_no_speech=args.max_no_speech,
        max_hours=args.max_hours,
        seed=args.seed,
        exclude_eval_speakers=args.exclude_eval_speakers,
        allow_no_holdout=args.no_holdout,
        audio_format=args.audio_format,
        embed_audio=args.embed_audio,
        cut_audio=not args.no_cut_audio,
        output_format=args.format,
        eval_set_ids=tuple(eval_set_ids),
    )
    train_cands = [_asr_row_from_dict(r, "train") for r in _read_jsonl(args.train_jsonl)]
    eval_rows = (
        [_asr_row_from_dict(r, "eval") for r in _read_jsonl(args.eval_jsonl)]
        if args.eval_jsonl
        else []
    )

    manifest = export_asr_dataset(
        train_candidates=train_cands,
        eval_rows=eval_rows,
        out_dir=args.out,
        config=cfg,
        excluded_videos=excl_vids,
        excluded_speakers=excl_spks,
        excluded_holdout_units=excl_units,
        excluded_series=excl_series,
    )
    sys.stdout.write(
        f"exported ASR dataset ({manifest.format}) to {manifest.out_dir}: "
        f"train={manifest.train_count} ({manifest.hours_by_split['train']:.2f} h), "
        f"eval={manifest.eval_count} ({manifest.hours_by_split['eval']:.2f} h), "
        f"leakage_check_passed={manifest.leakage_check_passed}\n"
    )
    return 0


def _passage_from_dict(r: dict[str, Any], default_split: str) -> Any:
    from .embedder_dataset import Passage

    return Passage(
        id=str(r["id"]),
        video_id=str(r["video_id"]),
        library_id=str(r["library_id"]),
        text=str(r["text"]),
        speaker_id=str(r["speaker_id"]) if r.get("speaker_id") else None,
        voiceprint_speaker_id=(
            str(r["voiceprint_speaker_id"]) if r.get("voiceprint_speaker_id") else None
        ),
        channel_id=str(r["channel_id"]) if r.get("channel_id") else None,
        series_id=str(r["series_id"]) if r.get("series_id") else None,
        language=str(r.get("language", "ar")),
        split=str(r.get("split", default_split)),
    )


def _cmd_export_embedder(args: argparse.Namespace) -> int:
    from .asr_dataset import load_holdout_spec
    from .embedder_dataset import EmbedderExportConfig, build_provider, export_embedder_dataset

    excl_vids: set[str] = set()
    excl_spks: set[str] = set()
    excl_units: set[str] = set()
    excl_series: set[str] = set()
    eval_set_ids: list[str] = list(args.eval_set_id or ())
    if args.exclude_manifest:
        spec = load_holdout_spec(args.exclude_manifest)
        excl_vids.update(spec.video_ids)
        excl_spks.update(spec.speaker_ids)
        excl_units.update(spec.holdout_units)
        excl_series.update(spec.series_ids)
        for eid in spec.eval_set_ids:
            if eid not in eval_set_ids:
                eval_set_ids.append(eid)

    cfg = EmbedderExportConfig(
        provider=args.provider,
        model=args.model,
        queries_per_passage=args.queries_per_passage,
        hard_negatives=args.hard_negatives,
        max_neg_sim=args.max_neg_sim,
        max_passages=args.max_passages,
        exclude_eval_speakers=args.exclude_eval_speakers,
        allow_no_holdout=args.no_holdout,
        output_format=args.format,
        accept_provider_terms=args.accept_provider_terms,
        base_url=args.base_url,
        eval_set_ids=tuple(eval_set_ids),
    )
    provider = build_provider(cfg)
    train_p = [_passage_from_dict(r, "train") for r in _read_jsonl(args.train_jsonl)]
    eval_p = (
        [_passage_from_dict(r, "eval") for r in _read_jsonl(args.eval_jsonl)]
        if args.eval_jsonl
        else []
    )
    manifest = export_embedder_dataset(
        train_passages=train_p,
        eval_passages=eval_p,
        out_dir=args.out,
        provider=provider,
        config=cfg,
        excluded_videos=excl_vids,
        excluded_speakers=excl_spks,
        excluded_holdout_units=excl_units,
        excluded_series=excl_series,
    )
    sys.stdout.write(
        f"exported embedder dataset ({manifest.format}) to {manifest.out_dir}: "
        f"train_triplets={manifest.train_triplets}, eval_queries={manifest.eval_queries}, "
        f"leakage_check_passed={manifest.leakage_check_passed}\n"
    )
    return 0


def _cmd_eval_embedder(args: argparse.Namespace) -> int:
    from .retrieval_eval import compare_retrieval, evaluate_retrieval, load_benchmark

    bench = load_benchmark(args.eval_dir)
    cand = evaluate_retrieval(bench, args.model)
    if args.baseline_model:
        base = evaluate_retrieval(bench, args.baseline_model)
        comp = compare_retrieval(base, cand)
        payload: dict[str, Any] = comp.as_dict()
        sys.stdout.write(
            f"baseline  MRR@10={base.mrr_at_10:.4f} NDCG@10={base.ndcg_at_10:.4f} "
            f"Recall@10={base.recall_at_10:.4f}\n"
            f"candidate MRR@10={cand.mrr_at_10:.4f} NDCG@10={cand.ndcg_at_10:.4f} "
            f"Recall@10={cand.recall_at_10:.4f}\n"
            f"delta     MRR@10={comp.delta_mrr_at_10:+.4f} "
            f"NDCG@10={comp.delta_ndcg_at_10:+.4f} Recall@10={comp.delta_recall_at_10:+.4f}\n"
        )
    else:
        payload = cand.as_dict()
        sys.stdout.write(
            f"queries={cand.query_count} MRR@10={cand.mrr_at_10:.4f} "
            f"NDCG@10={cand.ndcg_at_10:.4f} Recall@10={cand.recall_at_10:.4f}\n"
        )
    if args.out:
        _write_json(args.out, payload)
    return 0


def _cmd_import_model(args: argparse.Namespace) -> int:
    from .db import connect_ml_db
    from .model_import import (
        ensure_slug_not_active,
        import_custom_model,
        load_and_verify_manifest,
        persist_custom_model,
    )

    manifest = load_and_verify_manifest(args.source_dir)
    if not args.no_db and args.database_url:

        async def _check_active() -> None:
            db = await connect_ml_db(
                args.database_url,
                read_only=True,
                statement_timeout_ms=args.statement_timeout_ms,
            )
            try:
                await ensure_slug_not_active(db, manifest.slug)
            finally:
                await db.close()

        asyncio.run(_check_active())

    imported = import_custom_model(
        args.source_dir, cache_dir=args.cache_dir, overwrite=args.overwrite
    )
    model_id: str | None = None
    if not args.no_db and args.database_url:

        async def _save() -> str:
            db = await connect_ml_db(
                args.database_url,
                read_only=False,
                statement_timeout_ms=args.statement_timeout_ms,
            )
            try:
                return await persist_custom_model(db, imported, overwrite=args.overwrite)
            finally:
                await db.close()

        model_id = asyncio.run(_save())

    payload = imported.as_dict()
    if model_id is not None:
        payload["id"] = model_id
    sys.stdout.write(json.dumps(payload, ensure_ascii=False, indent=2) + "\n")
    return 0


def _cmd_compare(args: argparse.Namespace) -> int:
    from .compare import compare_asr_hypotheses_ab, compare_embedders_ab, persist_ab_runs
    from .db import connect_ml_db
    from .retrieval_eval import load_benchmark

    if args.kind == "asr":
        if not (args.ref and args.baseline_hyp and args.candidate_hyp):
            sys.stderr.write(
                "compare --kind asr requires --ref, --baseline-hyp, and --candidate-hyp\n"
            )
            return 2
        refs = {
            str(r["id"]): (str(r.get("text", "")), str(r.get("stratum", "default")))
            for r in _read_jsonl(args.ref)
        }
        base_h = {str(r["id"]): str(r.get("text", "")) for r in _read_jsonl(args.baseline_hyp)}
        cand_h = {str(r["id"]): str(r.get("text", "")) for r in _read_jsonl(args.candidate_hyp)}
        rec = compare_asr_hypotheses_ab(
            baseline_ref=args.baseline,
            candidate_ref=args.candidate,
            references=refs,
            baseline_hyps=base_h,
            candidate_hyps=cand_h,
        )
    else:
        if not args.eval_dir:
            sys.stderr.write("compare --kind embedding requires --eval-dir\n")
            return 2
        bench = load_benchmark(args.eval_dir)
        rec = compare_embedders_ab(
            benchmark=bench,
            baseline_ref=args.baseline,
            candidate_ref=args.candidate,
            baseline_embedder=args.baseline,
            candidate_embedder=args.candidate,
        )

    out_dict = rec.as_dict()
    if args.out:
        _write_json(args.out, out_dict)

    if args.eval_set_id and args.database_url:

        async def _persist() -> tuple[str, str]:
            db = await connect_ml_db(
                args.database_url,
                read_only=False,
                statement_timeout_ms=args.statement_timeout_ms,
            )
            try:
                return await persist_ab_runs(
                    db,
                    eval_set_id=args.eval_set_id,
                    record=rec,
                    candidate_model_id=args.candidate_model_id,
                )
            finally:
                await db.close()

        base_id, cand_id = asyncio.run(_persist())
        out_dict["baseline_run_id"] = base_id
        out_dict["candidate_run_id"] = cand_id
        if args.out:
            _write_json(args.out, out_dict)

    sys.stdout.write(json.dumps(out_dict, ensure_ascii=False, indent=2) + "\n")
    return 0


def main(args: argparse.Namespace) -> int:
    if args.ml_command == "eval-sample":
        return _cmd_eval_sample(args)
    if args.ml_command == "eval-asr":
        return _cmd_eval_asr(args)
    if args.ml_command == "export-asr":
        return _cmd_export_asr(args)
    if args.ml_command == "export-embedder":
        return _cmd_export_embedder(args)
    if args.ml_command == "eval-embedder":
        return _cmd_eval_embedder(args)
    if args.ml_command == "import-model":
        return _cmd_import_model(args)
    if args.ml_command == "compare":
        return _cmd_compare(args)
    sys.stderr.write(f"unknown ml command: {args.ml_command}\n")
    return 2
