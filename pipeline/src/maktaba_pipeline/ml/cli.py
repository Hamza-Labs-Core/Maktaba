"""``maktaba-pipeline ml`` command line (Epic 61, stories 61.04–61.08)."""

from __future__ import annotations

import argparse
import asyncio
import json
import os
import sys
from pathlib import Path
from typing import Any

from .asr_dataset import (
    DEFAULT_SOURCES,
    ASRExportConfig,
    ASRSegmentRow,
    export_asr_dataset,
    load_excluded_holdouts,
)
from .compare import compare_asr_hypotheses_ab, compare_embedders_ab, persist_ab_runs
from .embedder_dataset import (
    DEFAULT_OLLAMA_MODEL,
    EmbedderExportConfig,
    Passage,
    build_provider,
    export_embedder_dataset,
)
from .eval_sample import CandidateSegment, SampleConfig, persist_eval_set, sample_stratified
from .metrics import EvalSample, compare_hypotheses, evaluate_asr
from .model_import import import_custom_model, persist_custom_model
from .retrieval_eval import compare_retrieval, evaluate_retrieval, load_benchmark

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
    es.add_argument("--max-per-stratum-share", type=float, default=0.15)
    es.add_argument("--speaker-disjoint", action="store_true")
    es.add_argument("--database-url", default=os.getenv("MAKTABA_DATABASE_URL", ""))
    es.add_argument("--from-jsonl", type=Path, default=None, help="Offline candidate JSONL input.")
    es.add_argument("--out", type=Path, default=None, help="Write JSON snapshot of sampled items.")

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
        default=",".join(DEFAULT_SOURCES),
        help="Comma-separated sources: human_verified,whisper_cohere_agree,cohere_relabel.",
    )
    xa.add_argument("--max-hours", type=float, default=None)
    xa.add_argument("--max-agreement-wer", type=float, default=0.0)
    xa.add_argument("--min-avg-logprob", type=float, default=-0.4)
    xa.add_argument("--max-no-speech", type=float, default=0.3)
    xa.add_argument("--audio-format", choices=("flac", "wav"), default="flac")
    xa.add_argument("--format", choices=("auto", "parquet", "jsonl"), default="auto")
    xa.add_argument("--embed-audio", action="store_true")
    xa.add_argument("--no-cut-audio", action="store_true", help="Write metadata shards only.")
    xa.add_argument("--exclude-eval-speakers", action="store_true")
    xa.add_argument("--exclude-manifest", type=Path, default=None)
    xa.add_argument("--train-jsonl", type=Path, required=True, help="Candidate train JSONL rows.")
    xa.add_argument("--eval-jsonl", type=Path, default=None, help="Held-out eval JSONL rows.")

    xe = sub.add_parser(
        "export-embedder",
        help="Generate synthetic Arabic queries + hard negatives for embedder fine-tuning.",
    )
    xe.add_argument("--out", type=Path, required=True, help="Output directory.")
    xe.add_argument("--provider", choices=("ollama", "gemini", "openai-compat"), default="ollama")
    xe.add_argument("--model", default=DEFAULT_OLLAMA_MODEL)
    xe.add_argument("--base-url", default=None)
    xe.add_argument("--accept-provider-terms", action="store_true")
    xe.add_argument("--queries-per-passage", type=int, default=2)
    xe.add_argument("--hard-negatives", type=int, default=4)
    xe.add_argument("--max-neg-sim", type=float, default=0.88)
    xe.add_argument("--max-passages", type=int, default=None)
    xe.add_argument("--format", choices=("auto", "parquet", "jsonl"), default="auto")
    xe.add_argument("--exclude-manifest", type=Path, default=None)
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
    im.add_argument("--overwrite", action="store_true", help="Replace an existing slug install.")
    im.add_argument("--database-url", default=os.getenv("MAKTABA_DATABASE_URL", ""))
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
    cmp.add_argument("--out", type=Path, default=None)


def _read_jsonl(path: Path) -> list[dict[str, Any]]:
    rows: list[dict[str, Any]] = []
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if line:
            rows.append(json.loads(line))
    return rows


async def _load_db_candidates(
    database_url: str, language: str
) -> tuple[Any, list[CandidateSegment]]:
    from ..runtime import Database

    db = await Database.connect(database_url)
    rows = await db.fetch(
        "SELECT t.video_id, t.id AS transcript_id, s.seq, s.start_sec, s.end_sec,"
        " v.library_id, s.text, COALESCE(t.language, 'ar') AS language,"
        " (SELECT ss.speaker_id FROM segment_speakers ss"
        "   WHERE ss.segment_id = s.id LIMIT 1) AS speaker_id"
        " FROM transcript_segments s"
        " JOIN transcripts t ON t.id = s.transcript_id"
        " JOIN videos v ON v.id = t.video_id"
        " WHERE t.is_active AND COALESCE(t.language, 'ar') = $1",
        language,
    )
    cands = [
        CandidateSegment(
            video_id=str(r["video_id"]),
            transcript_id=str(r["transcript_id"]),
            segment_seq=int(r["seq"]),
            start_sec=float(r["start_sec"]),
            end_sec=float(r["end_sec"]),
            library_id=str(r["library_id"]),
            text=str(r["text"] or ""),
            speaker_id=str(r["speaker_id"]) if r["speaker_id"] else None,
            language=str(r["language"]),
        )
        for r in rows
    ]
    return db, cands


def _cmd_eval_sample(args: argparse.Namespace) -> int:
    cfg = SampleConfig(
        target_hours=args.hours,
        min_sec=args.min_sec,
        max_sec=args.max_sec,
        max_per_stratum_share=args.max_per_stratum_share,
        seed=args.seed,
        speaker_disjoint=args.speaker_disjoint,
        language=args.language,
    )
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
                no_speech_prob=float(r.get("no_speech_prob", 0.0)),
                language=str(r.get("language", args.language)),
            )
            for r in raw
        ]
        sampled = sample_stratified(cands, cfg)
        payload = sampled.as_dict()
        if args.out:
            args.out.write_text(
                json.dumps(payload, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
            )
        sys.stdout.write(
            f"sampled {len(sampled.items)} segments ({sampled.total_sec / 3600:.2f} h)"
            f" across {len(sampled.per_stratum_sec)} strata ({len(sampled.video_ids)} videos)\n"
        )
        return 0

    if not args.database_url:
        sys.stderr.write(
            "eval-sample needs --from-jsonl or --database-url / MAKTABA_DATABASE_URL\n"
        )
        return 2

    async def _run() -> dict[str, Any]:
        db, cands = await _load_db_candidates(args.database_url, args.language)
        try:
            sampled = sample_stratified(cands, cfg)
            set_id = await persist_eval_set(db, args.name, sampled)
            out = sampled.as_dict()
            out["eval_set_id"] = set_id
            return out
        finally:
            await db.close()

    payload = asyncio.run(_run())
    if args.out:
        args.out.write_text(
            json.dumps(payload, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
    sys.stdout.write(
        f"created eval_set {payload['eval_set_id']}: {payload['total_items']} segments"
        f" ({payload['total_hours']} h)\n"
    )
    return 0


def _cmd_eval_asr(args: argparse.Namespace) -> int:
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
        args.out.write_text(
            json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
    return 0


def _asr_row_from_dict(r: dict[str, Any], default_split: str) -> ASRSegmentRow:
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
    sources = tuple(s.strip() for s in args.sources.split(",") if s.strip())
    cfg = ASRExportConfig(
        sources=sources,
        max_agreement_wer=args.max_agreement_wer,
        min_avg_logprob=args.min_avg_logprob,
        max_no_speech=args.max_no_speech,
        max_hours=args.max_hours,
        exclude_eval_speakers=args.exclude_eval_speakers,
        audio_format=args.audio_format,
        embed_audio=args.embed_audio,
        cut_audio=not args.no_cut_audio,
        output_format=args.format,
    )
    train_cands = [_asr_row_from_dict(r, "train") for r in _read_jsonl(args.train_jsonl)]
    eval_rows = (
        [_asr_row_from_dict(r, "eval") for r in _read_jsonl(args.eval_jsonl)]
        if args.eval_jsonl
        else []
    )
    excl_vids: set[str] = set()
    excl_spks: set[str] = set()
    if args.exclude_manifest:
        excl_vids, excl_spks = load_excluded_holdouts(args.exclude_manifest)

    manifest = export_asr_dataset(
        train_candidates=train_cands,
        eval_rows=eval_rows,
        out_dir=args.out,
        config=cfg,
        excluded_videos=excl_vids,
        excluded_speakers=excl_spks,
    )
    sys.stdout.write(
        f"exported ASR dataset ({manifest.format}) to {manifest.out_dir}: "
        f"train={manifest.train_count} ({manifest.hours_by_split['train']:.2f} h), "
        f"eval={manifest.eval_count} ({manifest.hours_by_split['eval']:.2f} h), "
        f"leakage_check_passed={manifest.leakage_check_passed}\n"
    )
    return 0


def _passage_from_dict(r: dict[str, Any], default_split: str) -> Passage:
    return Passage(
        id=str(r["id"]),
        video_id=str(r["video_id"]),
        library_id=str(r["library_id"]),
        text=str(r["text"]),
        speaker_id=str(r["speaker_id"]) if r.get("speaker_id") else None,
        series_id=str(r["series_id"]) if r.get("series_id") else None,
        language=str(r.get("language", "ar")),
        split=str(r.get("split", default_split)),
    )


def _cmd_export_embedder(args: argparse.Namespace) -> int:
    cfg = EmbedderExportConfig(
        provider=args.provider,
        model=args.model,
        queries_per_passage=args.queries_per_passage,
        hard_negatives=args.hard_negatives,
        max_neg_sim=args.max_neg_sim,
        max_passages=args.max_passages,
        output_format=args.format,
        accept_provider_terms=args.accept_provider_terms,
        base_url=args.base_url,
    )
    provider = build_provider(cfg)
    train_p = [_passage_from_dict(r, "train") for r in _read_jsonl(args.train_jsonl)]
    eval_p = (
        [_passage_from_dict(r, "eval") for r in _read_jsonl(args.eval_jsonl)]
        if args.eval_jsonl
        else []
    )
    excl_vids: set[str] = set()
    if args.exclude_manifest:
        excl_vids, _ = load_excluded_holdouts(args.exclude_manifest)
    manifest = export_embedder_dataset(
        train_passages=train_p,
        eval_passages=eval_p,
        out_dir=args.out,
        provider=provider,
        config=cfg,
        excluded_videos=excl_vids,
    )
    sys.stdout.write(
        f"exported embedder dataset ({manifest.format}) to {manifest.out_dir}: "
        f"train_triplets={manifest.train_triplets}, eval_queries={manifest.eval_queries}, "
        f"leakage_check_passed={manifest.leakage_check_passed}\n"
    )
    return 0


def _cmd_eval_embedder(args: argparse.Namespace) -> int:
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
        args.out.write_text(
            json.dumps(payload, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
    return 0


def _cmd_import_model(args: argparse.Namespace) -> int:
    imported = import_custom_model(
        args.source_dir, cache_dir=args.cache_dir, overwrite=args.overwrite
    )
    model_id: str | None = None
    if not args.no_db and args.database_url:
        from ..runtime import Database

        async def _save() -> str:
            db = await Database.connect(args.database_url)
            try:
                return await persist_custom_model(db, imported)
            finally:
                await db.close()

        model_id = asyncio.run(_save())

    payload = imported.as_dict()
    if model_id is not None:
        payload["id"] = model_id
    sys.stdout.write(json.dumps(payload, ensure_ascii=False, indent=2) + "\n")
    return 0


def _cmd_compare(args: argparse.Namespace) -> int:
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
    if args.eval_set_id and args.database_url:
        from ..runtime import Database

        async def _persist() -> tuple[str, str]:
            db = await Database.connect(args.database_url)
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
        args.out.write_text(
            json.dumps(out_dict, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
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
