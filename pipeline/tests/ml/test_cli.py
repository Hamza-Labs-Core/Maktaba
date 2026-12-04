"""CLI tests for ``maktaba-pipeline ml`` (Epic 61, story 61.04)."""

from __future__ import annotations

import json
from pathlib import Path

from maktaba_pipeline.__main__ import main as pipeline_main


def test_cli_eval_sample_and_eval_asr_offline(tmp_path: Path) -> None:
    cands_path = tmp_path / "cands.jsonl"
    cands_path.write_text(
        "\n".join(
            json.dumps(
                {
                    "video_id": f"v{i}",
                    "transcript_id": f"t{i}",
                    "segment_seq": 0,
                    "start_sec": 0.0,
                    "end_sec": 10.0,
                    "library_id": "l1",
                    "text": "الحمد لله رب العالمين",
                },
                ensure_ascii=False,
            )
            for i in range(4)
        )
        + "\n",
        encoding="utf-8",
    )
    sample_out = tmp_path / "sampled.json"
    rc = pipeline_main(
        [
            "ml",
            "eval-sample",
            "--name",
            "test-v1",
            "--hours",
            "0.01",
            "--from-jsonl",
            str(cands_path),
            "--out",
            str(sample_out),
        ]
    )
    assert rc == 0
    snap = json.loads(sample_out.read_text(encoding="utf-8"))
    assert snap["total_items"] >= 1

    ref_p = tmp_path / "ref.jsonl"
    hyp_p = tmp_path / "hyp.jsonl"
    base_p = tmp_path / "base.jsonl"
    rep_p = tmp_path / "report.json"
    ref_p.write_text(
        json.dumps({"id": "1", "text": "قال الإمام البخاري", "stratum": "s1"}, ensure_ascii=False)
        + "\n",
        encoding="utf-8",
    )
    base_p.write_text(
        json.dumps({"id": "1", "text": "قال الامام البخري"}, ensure_ascii=False) + "\n",
        encoding="utf-8",
    )
    hyp_p.write_text(
        json.dumps({"id": "1", "text": "قال الامام البخارى"}, ensure_ascii=False) + "\n",
        encoding="utf-8",
    )
    rc2 = pipeline_main(
        [
            "ml",
            "eval-asr",
            "--ref",
            str(ref_p),
            "--hyp",
            str(hyp_p),
            "--baseline",
            str(base_p),
            "--out",
            str(rep_p),
        ]
    )
    assert rc2 == 0
    rep = json.loads(rep_p.read_text(encoding="utf-8"))
    assert rep["candidate"]["overall"]["wer_norm"] == 0.0
    assert rep["delta"]["wer_norm"] < 0


def test_cli_export_asr_offline(tmp_path: Path) -> None:
    train_p = tmp_path / "train.jsonl"
    eval_p = tmp_path / "eval.jsonl"
    train_p.write_text(
        json.dumps(
            {
                "id": "t1",
                "video_id": "v1",
                "start_sec": 0.0,
                "end_sec": 4.0,
                "library_id": "l1",
                "text": "الحمد لله",
                "label_source": "human_verified",
            },
            ensure_ascii=False,
        )
        + "\n",
        encoding="utf-8",
    )
    eval_p.write_text(
        json.dumps(
            {
                "id": "e1",
                "video_id": "v2",
                "start_sec": 0.0,
                "end_sec": 5.0,
                "library_id": "l1",
                "text": "بسم الله",
                "label_source": "eval",
            },
            ensure_ascii=False,
        )
        + "\n",
        encoding="utf-8",
    )
    out_dir = tmp_path / "out-asr"
    rc = pipeline_main(
        [
            "ml",
            "export-asr",
            "--out",
            str(out_dir),
            "--train-jsonl",
            str(train_p),
            "--eval-jsonl",
            str(eval_p),
            "--no-cut-audio",
            "--format",
            "jsonl",
        ]
    )
    assert rc == 0
    manifest = json.loads((out_dir / "manifest.json").read_text(encoding="utf-8"))
    assert manifest["leakage_check_passed"] is True
    assert manifest["counts"] == {"train": 1, "eval": 1}
