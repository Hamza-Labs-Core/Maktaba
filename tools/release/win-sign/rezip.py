#!/usr/bin/env python3
"""Puts signed files back into a zip, keeping every entry's name, order, time and attributes.

    rezip.py <archive.zip> <dir>

release.yml packs the server's Windows archive (maktaba-server-<v>-windows-amd64.zip) on
Linux, deterministically (sorted names, the commit's time, Info-ZIP's -X). The Windows job
that signs its programs extracts it, signs the .exe files in <dir>, and calls this: each
entry is rewritten from <dir> with the original entry's metadata, so the archive differs
only in the signed bytes. A file in <dir> with no entry in the archive, or an entry with no
file, is an error.
"""

from __future__ import annotations

import sys
import zipfile
from pathlib import Path


def rezip(archive: Path, src: Path) -> list[str]:
    with zipfile.ZipFile(archive) as z:
        infos = z.infolist()
    names = {i.filename for i in infos}
    extra = sorted(
        p.relative_to(src).as_posix() for p in src.rglob("*") if p.is_file() and p.relative_to(src).as_posix() not in names
    )
    if extra:
        raise SystemExit(f"rezip: files that are not in {archive.name}: {', '.join(extra)}")
    tmp = archive.with_suffix(archive.suffix + ".tmp")
    written = []
    with zipfile.ZipFile(tmp, "w") as out:
        for old in infos:
            if old.is_dir():
                out.writestr(old, b"")
                continue
            f = src / old.filename
            if not f.is_file():
                tmp.unlink()
                raise SystemExit(f"rezip: {old.filename} is not in {src}")
            new = zipfile.ZipInfo(old.filename, date_time=old.date_time)
            new.compress_type = zipfile.ZIP_DEFLATED
            new.create_system = old.create_system
            new.external_attr = old.external_attr
            new.internal_attr = old.internal_attr
            new.flag_bits = old.flag_bits & 0x800  # keep only the UTF-8 name flag
            out.writestr(new, f.read_bytes(), compresslevel=6)
            written.append(old.filename)
    tmp.replace(archive)
    return written


def main(argv: list[str]) -> int:
    if len(argv) != 3:
        print(__doc__.split("\n\n")[1], file=sys.stderr)
        return 2
    for name in rezip(Path(argv[1]), Path(argv[2])):
        print(name)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
