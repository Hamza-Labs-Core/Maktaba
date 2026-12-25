#!/usr/bin/env python3
"""The one-time code SimplySign's mobile app shows, computed from its seed (RFC 6238).

SimplySign Desktop signs in with the account's e-mail and the current code from the
SimplySign app. The app's codes are TOTP: HMAC-SHA256 (not the usual SHA-1: SHA-1 codes are
refused), 6 digits, 30-second steps, from a base32 seed (the secret behind the QR code the account was paired with). The release
jobs keep that seed as the CERTUM_TOTP_SECRET secret and compute the code here, so no
phone is involved.

Usage: totp.py            reads the seed from CERTUM_TOTP_SECRET, prints the current code
       totp.py --next     the code of the next step (used when the current one is about
                          to expire: SimplySign refuses a code once its step has passed)
       totp.py --remaining  seconds left in the current step

The seed and the codes are secrets: the caller masks the code (::add-mask::) before it
can reach a log, and this script never prints the seed.
"""

from __future__ import annotations

import base64
import hashlib
import hmac
import os
import struct
import sys
import time

STEP = 30
DIGITS = 6
DIGEST = "sha256"  # SimplySign's codes; an otpauth:// seed's algorithm= overrides it


def decode_seed(seed: str) -> bytes:
    """A base32 seed as people copy it: any case, spaces or dashes, padding optional.

    A seed given in the otpauth:// URI form is accepted too (its secret= parameter)."""
    s = seed.strip()
    if s.lower().startswith("otpauth://"):
        from urllib.parse import parse_qs, urlparse

        q = parse_qs(urlparse(s).query)
        if "secret" not in q:
            raise ValueError("the otpauth URI has no secret")
        s = q["secret"][0]
    s = s.replace(" ", "").replace("-", "").upper().rstrip("=")
    if not s:
        raise ValueError("empty seed")
    s += "=" * (-len(s) % 8)
    try:
        return base64.b32decode(s)
    except Exception as e:  # binascii.Error: never echo the seed
        raise ValueError("the seed is not base32") from e


def digest_of(seed: str) -> str:
    """The HMAC an otpauth:// seed names (algorithm=SHA1/SHA256/SHA512), else SimplySign's SHA-256."""
    s = seed.strip()
    if s.lower().startswith("otpauth://"):
        from urllib.parse import parse_qs, urlparse

        algo = parse_qs(urlparse(s).query).get("algorithm", [""])[0].lower()
        if algo:
            if algo not in ("sha1", "sha256", "sha512"):
                raise ValueError("the otpauth URI names an unsupported algorithm")
            return algo
    return DIGEST


def hotp(key: bytes, counter: int, digits: int = DIGITS, digest: str = DIGEST) -> str:
    """RFC 4226: the dynamically truncated HMAC of the 8-byte big-endian counter."""
    mac = hmac.new(key, struct.pack(">Q", counter), getattr(hashlib, digest)).digest()
    off = mac[-1] & 0x0F
    code = struct.unpack(">I", mac[off : off + 4])[0] & 0x7FFFFFFF
    return str(code % 10**digits).zfill(digits)


def totp(key: bytes, at: float, step: int = STEP, digits: int = DIGITS, digest: str = DIGEST) -> str:
    """RFC 6238: HOTP over the number of whole steps since the Unix epoch."""
    return hotp(key, int(at // step), digits, digest)


def main(argv: list[str]) -> int:
    now = time.time()
    if argv[1:] == ["--remaining"]:
        print(STEP - int(now % STEP))
        return 0
    if argv[1:] not in ([], ["--next"]):
        print(__doc__.split("\n\n")[2], file=sys.stderr)
        return 2
    seed = os.environ.get("CERTUM_TOTP_SECRET", "")
    if not seed.strip():
        print("totp: CERTUM_TOTP_SECRET is not set", file=sys.stderr)
        return 1
    try:
        key = decode_seed(seed)
        digest = digest_of(seed)
    except ValueError as e:
        print(f"totp: {e}", file=sys.stderr)
        return 1
    print(totp(key, now + (STEP if argv[1:] == ["--next"] else 0), digest=digest))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
