"""CLI tests for ``maktaba-pipeline ml`` (Epic 61, story 61.04)."""

from __future__ import annotations

import json
import sqlite3
import subprocess
import sys
from pathlib import Path
from uuid import uuid4

from maktaba_pipeline.__main__ import main as pipeline_main

_REPO_ROOT = Path(__file__).resolve().parents[3]
_MIGRATION_0242_SQLITE = _REPO_ROOT / "shared/db/migrations/0242_ml_training.sqlite.sql"


def _setup_cli_sqlite(db_path: Path) -> None:
    conn = sqlite3.connect(db_path)
    conn.executescript(
        """
        CREATE TABLE libraries (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE);
        CREATE TABLE videos (
            id TEXT PRIMARY KEY,
            library_id TEXT NOT NULL,
            duration_sec REAL,
            metadata TEXT NOT NULL DEFAULT '{}',
            deleted_at TEXT
        );
        CREATE TABLE transcripts (
            id TEXT PRIMARY KEY,
            video_id TEXT NOT NULL,
            language TEXT NOT NULL DEFAULT 'ar',
            is_active INTEGER NOT NULL DEFAULT 1
        );
        CREATE TABLE transcript_segments (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            transcript_id TEXT NOT NULL,
            seq INTEGER NOT NULL,
            start_sec REAL NOT NULL,
            end_sec REAL NOT NULL,
            text TEXT NOT NULL,
            metadata TEXT NOT NULL DEFAULT '{}'
        );
        CREATE TABLE speakers (
            id TEXT PRIMARY KEY,
            video_id TEXT,
            library_id TEXT,
            name TEXT NOT NULL,
            voiceprint BLOB
        );
        CREATE TABLE segment_speakers (
            segment_id INTEGER NOT NULL,
            speaker_id TEXT NOT NULL,
            confidence REAL,
            PRIMARY KEY (segment_id, speaker_id)
        );
        """
    )
    text = _MIGRATION_0242_SQLITE.read_text(encoding="utf-8")
    up_section = text.split("-- +goose Down", 1)[0]
    for block in up_section.split("-- +goose StatementBegin")[1:]:
        stmt = block.split("-- +goose StatementEnd", 1)[0].strip()
        if stmt:
            conn.executescript(stmt)
    lib_id, vid, tid = str(uuid4()), str(uuid4()), str(uuid4())
    conn.execute("INSERT INTO libraries (id, name) VALUES (?, ?)", (lib_id, "Default"))
    conn.execute(
        "INSERT INTO videos (id, library_id, duration_sec) VALUES (?, ?, ?)", (vid, lib_id, 60.0)
    )
    conn.execute(
        "INSERT INTO transcripts (id, video_id, language, is_active) VALUES (?, ?, 'ar', 1)",
        (tid, vid),
    )
    conn.execute(
        "INSERT INTO transcript_segments"
        " (transcript_id, seq, start_sec, end_sec, text, metadata)"
        " VALUES (?, 0, 0.0, 10.0, 'الحمد لله رب العالمين', '{\"no_speech\": 0.01}')",
        (tid,),
    )
    conn.commit()
    conn.close()


def test_cli_parser_and_version_import_without_numpy() -> None:
    """``maktaba-pipeline --version`` and ``_build_parser`` must not import numpy."""
    probe = (
        "import sys\n"
        "class _BlockNumpy:\n"
        "    def find_spec(self, name, path, target=None):\n"
        "        if name == 'numpy' or name.startswith('numpy.'):\n"
        "            raise ModuleNotFoundError('numpy blocked for wheel-only check')\n"
        "        return None\n"
        "sys.meta_path.insert(0, _BlockNumpy())\n"
        "from maktaba_pipeline.__main__ import _build_parser, main\n"
        "parser = _build_parser()\n"
        "assert parser is not None\n"
        "assert main(['--version']) == 0\n"
        "assert 'numpy' not in sys.modules\n"
    )
    proc = subprocess.run(
        [sys.executable, "-c", probe],
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc.returncode == 0, f"stdout={proc.stdout}\nstderr={proc.stderr}"


def test_cli_eval_sample_db_read_only_by_default_and_opt_in_persist(tmp_path: Path) -> None:
    db_path = tmp_path / "cli.sqlite"
    _setup_cli_sqlite(db_path)

    snap_ro = tmp_path / "snap_ro.json"
    rc = pipeline_main(
        [
            "ml",
            "eval-sample",
            "--name",
            "ro-test-v1",
            "--hours",
            "0.01",
            "--database-url",
            f"sqlite:///{db_path}",
            "--out",
            str(snap_ro),
        ]
    )
    assert rc == 0
    assert snap_ro.exists()
    data_ro = json.loads(snap_ro.read_text(encoding="utf-8"))
    assert data_ro["total_items"] == 1
    assert "eval_set_id" not in data_ro

    # Default run must NOT write any eval_sets or eval_items rows
    conn = sqlite3.connect(db_path)
    assert conn.execute("SELECT COUNT(*) FROM eval_sets").fetchone()[0] == 0
    assert conn.execute("SELECT COUNT(*) FROM eval_items").fetchone()[0] == 0
    conn.close()

    # Explicit --persist writes snapshot AND persists rows
    snap_rw = tmp_path / "snap_rw.json"
    rc2 = pipeline_main(
        [
            "ml",
            "eval-sample",
            "--name",
            "rw-test-v1",
            "--hours",
            "0.01",
            "--database-url",
            f"sqlite:///{db_path}",
            "--out",
            str(snap_rw),
            "--persist",
        ]
    )
    assert rc2 == 0
    data_rw = json.loads(snap_rw.read_text(encoding="utf-8"))
    assert data_rw["eval_set_id"]

    conn = sqlite3.connect(db_path)
    assert conn.execute("SELECT COUNT(*) FROM eval_sets").fetchone()[0] == 1
    assert conn.execute("SELECT COUNT(*) FROM eval_items").fetchone()[0] == 1
    conn.close()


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
                "speaker_id": "spk-train",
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
                "speaker_id": "spk-eval",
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
            "--eval-set-id",
            "es-cli-1",
            "--no-cut-audio",
            "--format",
            "jsonl",
        ]
    )
    assert rc == 0
    manifest = json.loads((out_dir / "manifest.json").read_text(encoding="utf-8"))
    assert manifest["leakage_check_passed"] is True
    assert manifest["eval_set_ids_excluded"] == ["es-cli-1"]
    assert manifest["counts"] == {"train": 1, "eval": 1}


def test_cli_import_model_and_compare_parse_without_numpy() -> None:
    """Story 61.08: ``ml import-model`` and ``ml compare`` are wired into the parser, which
    still loads without numpy, and ``compare`` takes only the two kinds it can score."""
    probe = (
        "import sys\n"
        "class _BlockNumpy:\n"
        "    def find_spec(self, name, path, target=None):\n"
        "        if name == 'numpy' or name.startswith('numpy.'):\n"
        "            raise ModuleNotFoundError('numpy blocked')\n"
        "        return None\n"
        "sys.meta_path.insert(0, _BlockNumpy())\n"
        "from maktaba_pipeline.__main__ import _build_parser\n"
        "p = _build_parser()\n"
        "a = p.parse_args(['ml', 'compare', '--kind', 'asr', '--baseline', 'b',"
        " '--candidate', 'custom:whisper-ar-v1'])\n"
        "assert (a.kind, a.candidate) == ('asr', 'custom:whisper-ar-v1')\n"
        "try:\n"
        "    p.parse_args(['ml', 'compare', '--kind', 'tts',"
        " '--baseline', 'b', '--candidate', 'c'])\n"
        "except SystemExit as e:\n"
        "    assert e.code == 2\n"
        "else:\n"
        "    raise AssertionError('an unknown --kind is refused')\n"
        "try:\n"
        "    p.parse_args(['ml', 'import-model', '--help'])\n"
        "except SystemExit as e:\n"
        "    assert e.code == 0\n"
        "assert 'numpy' not in sys.modules\n"
    )
    proc = subprocess.run(
        [sys.executable, "-c", probe], capture_output=True, text=True, check=False
    )
    assert proc.returncode == 0, f"stdout={proc.stdout}\nstderr={proc.stderr}"
