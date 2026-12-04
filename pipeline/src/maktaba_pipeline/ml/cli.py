"""``maktaba-pipeline ml`` command line (Epic 61, stories 61.04–61.08)."""

from __future__ import annotations

import argparse
import asyncio
import json
import os
import sys
from pathlib import Path
from typing import Any

from .eval_sample import CandidateSegment, SampleConfig, persist_eval_set, sample_stratified
from .metrics import EvalSample, compare_hypotheses, evaluate_asr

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


def main(args: argparse.Namespace) -> int:
    if args.ml_command == "eval-sample":
        return _cmd_eval_sample(args)
    if args.ml_command == "eval-asr":
        return _cmd_eval_asr(args)
    sys.stderr.write(f"unknown ml command: {args.ml_command}\n")
    return 2
