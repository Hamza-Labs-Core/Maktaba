"""tools/release/win-sign and the jobs that sign Windows releases with Maktaba's Certum certificate.

totp.py: the Windows release jobs sign in to SimplySign Desktop with a code computed from the
CERTUM_TOTP_SECRET seed. A wrong code locks nothing out but fails every signed release, so
the generator is checked against RFC 6238's own test vectors (appendix B: the SHA-1 seed is
the ASCII "12345678901234567890", 8 digits) and RFC 4226's HOTP values (appendix D, 6 digits),
and the seed forms people paste (lower case, spaces, no padding, an otpauth:// URI).

rezip.py puts the signed programs back in the server's Windows archive, every entry as it was
but its bytes; tauri_sign.py has tauri sign through sign.ps1. And the workflows: the CERTUM_*
secrets reach the certum-sign action only, in a tag's release jobs and sign-check.yml, never a
pull request's; a signed release checks what it signed.
"""

from __future__ import annotations

import base64
import importlib.util
import json
import os
import re
import shutil
import subprocess
import sys
import zipfile
from pathlib import Path
from typing import Any

import pytest
import yaml

ROOT = Path(__file__).resolve().parents[3]
SIGN = ROOT / "tools/release/win-sign"
SCRIPT = SIGN / "totp.py"
WORKFLOWS = ROOT / ".github/workflows"
ACTION = "./.github/actions/certum-sign"


def load(name: str) -> Any:
    spec = importlib.util.spec_from_file_location(name, SIGN / f"{name}.py")
    assert spec and spec.loader
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


totp_mod = load("totp")
rezip_mod = load("rezip")
tauri_sign_mod = load("tauri_sign")

RFC_KEY = b"12345678901234567890"
RFC_SEED = base64.b32encode(RFC_KEY).decode()  # GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ

# RFC 6238 appendix B, the SHA-1 column (8 digits, 30 s steps)
RFC6238_SHA1 = [
    (59, "94287082"),
    (1111111109, "07081804"),
    (1111111111, "14050471"),
    (1234567890, "89005924"),
    (2000000000, "69279037"),
    (20000000000, "65353130"),
]

# RFC 6238 appendix B, the SHA-256 column: its key is the 32-byte ASCII seed
RFC_KEY_256 = b"12345678901234567890123456789012"
RFC6238_SHA256 = [
    (59, "46119246"),
    (1111111109, "68084774"),
    (1111111111, "67062674"),
    (1234567890, "91819424"),
    (2000000000, "90698825"),
    (20000000000, "77737706"),
]

# RFC 4226 appendix D: HOTP(counter), 6 digits
RFC4226 = ["755224", "287082", "359152", "969429", "338314", "254676", "287922", "162583", "399871", "520489"]


@pytest.mark.parametrize(("at", "code"), RFC6238_SHA1)
def test_rfc6238_sha1_vectors(at: int, code: str) -> None:
    assert totp_mod.totp(RFC_KEY, at, digits=8, digest="sha1") == code


@pytest.mark.parametrize(("at", "code"), RFC6238_SHA256)
def test_rfc6238_sha256_vectors(at: int, code: str) -> None:
    assert totp_mod.totp(RFC_KEY_256, at, digits=8, digest="sha256") == code


@pytest.mark.parametrize(("at", "code"), RFC6238_SHA256)
def test_simplysign_codes_are_sha256_six_digits(at: int, code: str) -> None:
    # SimplySign refuses SHA-1 codes: the default is HMAC-SHA256, 6 digits (the low six)
    assert totp_mod.totp(RFC_KEY_256, at) == code[-6:]


@pytest.mark.parametrize(
    ("seed", "digest"),
    [
        (RFC_SEED, "sha256"),
        (f"otpauth://totp/Certum:someone?secret={RFC_SEED}&issuer=Certum", "sha256"),
        (f"otpauth://totp/Certum:someone?secret={RFC_SEED}&algorithm=SHA256", "sha256"),
        (f"otpauth://totp/Certum:someone?secret={RFC_SEED}&algorithm=SHA1", "sha1"),
        (f"otpauth://totp/Certum:someone?secret={RFC_SEED}&algorithm=sha512", "sha512"),
    ],
)
def test_the_digest_comes_from_the_seed(seed: str, digest: str) -> None:
    assert totp_mod.digest_of(seed) == digest


def test_an_unknown_algorithm_is_refused() -> None:
    with pytest.raises(ValueError):
        totp_mod.digest_of(f"otpauth://totp/x?secret={RFC_SEED}&algorithm=MD5")


@pytest.mark.parametrize(("counter", "code"), list(enumerate(RFC4226)))
def test_rfc4226_hotp_vectors(counter: int, code: str) -> None:
    assert totp_mod.hotp(RFC_KEY, counter, digest="sha1") == code


def test_the_step_boundary() -> None:
    # 59 is in step 1, 60 starts step 2
    assert totp_mod.totp(RFC_KEY, 59, digest="sha1") == RFC4226[1]
    assert totp_mod.totp(RFC_KEY, 60, digest="sha1") == RFC4226[2]


@pytest.mark.parametrize(
    "seed",
    [
        RFC_SEED,
        RFC_SEED.lower(),
        " ".join(RFC_SEED[i : i + 4] for i in range(0, len(RFC_SEED), 4)),
        RFC_SEED.rstrip("="),
        f"otpauth://totp/Certum:someone?secret={RFC_SEED}&issuer=Certum",
    ],
)
def test_seed_forms(seed: str) -> None:
    assert totp_mod.decode_seed(seed) == RFC_KEY


def test_unpadded_seed_of_odd_length() -> None:
    seed = base64.b32encode(b"0123456789").decode().rstrip("=")  # 16 chars, then one of 10 bytes
    assert totp_mod.decode_seed(seed) == b"0123456789"
    seed = base64.b32encode(b"abcdefg").decode()
    assert "=" in seed
    assert totp_mod.decode_seed(seed.rstrip("=")) == b"abcdefg"


@pytest.mark.parametrize("seed", ["", "   ", "not base32 !!", "otpauth://totp/x?issuer=y"])
def test_bad_seeds_are_refused_without_echo(seed: str) -> None:
    with pytest.raises(ValueError) as e:
        totp_mod.decode_seed(seed)
    if seed.strip():
        assert seed.strip() not in str(e.value)


def run(*args: str, seed: str | None) -> subprocess.CompletedProcess[str]:
    env = {k: v for k, v in os.environ.items() if k != "CERTUM_TOTP_SECRET"}
    if seed is not None:
        env["CERTUM_TOTP_SECRET"] = seed
    return subprocess.run([sys.executable, str(SCRIPT), *args], env=env, capture_output=True, text=True, check=False)


def test_the_cli_prints_six_digits_and_never_the_seed() -> None:
    for args in ((), ("--next",)):
        r = run(*args, seed=RFC_SEED)
        assert r.returncode == 0, r.stderr
        assert r.stdout.strip().isdigit() and len(r.stdout.strip()) == 6
        assert RFC_SEED not in r.stdout + r.stderr


def test_the_cli_remaining_seconds() -> None:
    r = run("--remaining", seed=None)
    assert r.returncode == 0
    assert 1 <= int(r.stdout) <= 30


def test_the_cli_without_a_seed_fails() -> None:
    r = run(seed=None)
    assert r.returncode == 1
    assert "CERTUM_TOTP_SECRET" in r.stderr


def test_the_cli_with_a_bad_seed_does_not_echo_it() -> None:
    r = run(seed="definitely-not-base32!")
    assert r.returncode == 1
    assert "definitely" not in r.stdout + r.stderr


# --- rezip.py ---------------------------------------------------------------------------------


def make_zip(path: Path) -> None:
    # as release.yml's Info-ZIP -X writes it: sorted, the commit's time, Unix modes
    with zipfile.ZipFile(path, "w") as z:
        for name, mode, data in [
            ("LICENSE", 0o644, b"MIT"),
            ("maktaba-api.exe", 0o755, b"MZ api"),
            ("maktaba-server.exe", 0o755, b"MZ server"),
        ]:
            info = zipfile.ZipInfo(name, date_time=(2026, 12, 1, 10, 20, 30))
            info.create_system = 3
            info.external_attr = (0o100000 | mode) << 16
            info.compress_type = zipfile.ZIP_DEFLATED
            z.writestr(info, data)


def test_rezip_replaces_the_bytes_and_keeps_the_rest(tmp_path: Path) -> None:
    archive = tmp_path / "maktaba-server-1.2.3-windows-amd64.zip"
    make_zip(archive)
    before = {i.filename: i for i in zipfile.ZipFile(archive).infolist()}
    src = tmp_path / "win"
    zipfile.ZipFile(archive).extractall(src)
    (src / "maktaba-server.exe").write_bytes(b"MZ server, signed")
    (src / "maktaba-api.exe").write_bytes(b"MZ api, signed")
    assert rezip_mod.rezip(archive, src) == ["LICENSE", "maktaba-api.exe", "maktaba-server.exe"]
    with zipfile.ZipFile(archive) as z:
        after = z.infolist()
        assert [i.filename for i in after] == list(before)
        for i in after:
            old = before[i.filename]
            assert (i.date_time, i.external_attr, i.create_system) == (old.date_time, old.external_attr, old.create_system)
        assert z.read("maktaba-server.exe") == b"MZ server, signed"
        assert z.read("LICENSE") == b"MIT"
    assert not (tmp_path / (archive.name + ".tmp")).exists()


def test_rezip_is_deterministic(tmp_path: Path) -> None:
    out = []
    for n in range(2):
        d = tmp_path / str(n)
        d.mkdir()
        archive = d / "a.zip"
        make_zip(archive)
        zipfile.ZipFile(archive).extractall(d / "win")
        rezip_mod.rezip(archive, d / "win")
        out.append(archive.read_bytes())
    assert out[0] == out[1]


def test_rezip_refuses_a_file_the_archive_lacks(tmp_path: Path) -> None:
    archive = tmp_path / "a.zip"
    make_zip(archive)
    zipfile.ZipFile(archive).extractall(tmp_path / "win")
    (tmp_path / "win/extra.exe").write_bytes(b"MZ")
    with pytest.raises(SystemExit, match="extra.exe"):
        rezip_mod.rezip(archive, tmp_path / "win")


def test_rezip_refuses_a_missing_file(tmp_path: Path) -> None:
    archive = tmp_path / "a.zip"
    make_zip(archive)
    zipfile.ZipFile(archive).extractall(tmp_path / "win")
    (tmp_path / "win/LICENSE").unlink()
    with pytest.raises(SystemExit, match="LICENSE"):
        rezip_mod.rezip(archive, tmp_path / "win")
    assert zipfile.ZipFile(archive).read("LICENSE") == b"MIT"


# --- tauri_sign.py ----------------------------------------------------------------------------


def overlay(tmp_path: Path) -> Path:
    # the shape tools/release/win-app/payload.sh writes
    p = tmp_path / "tauri.win-app.conf.json"
    doc = {
        "build": {"beforeBuildCommand": ""},
        "bundle": {
            "targets": ["nsis"],
            "resources": {"D:/a/server/": "server/"},
            "windows": {"nsis": {"installMode": "currentUser", "installerHooks": "D:/a/hooks.nsh"}},
        },
    }
    p.write_text(json.dumps(doc))
    return p


def test_tauri_sign_adds_the_command_with_the_file_placeholder(tmp_path: Path) -> None:
    p = overlay(tmp_path)
    tauri_sign_mod.add(p, r"D:\a\Maktaba\tools\release\win-sign\sign.ps1")
    doc = json.loads(p.read_text())
    cmd = doc["bundle"]["windows"]["signCommand"]
    assert cmd["cmd"] == "powershell.exe"
    assert cmd["args"][-1] == "%1"
    assert cmd["args"][-2].endswith("sign.ps1")
    assert "-File" in cmd["args"]
    # the rest of the overlay is untouched
    assert doc["bundle"]["windows"]["nsis"]["installMode"] == "currentUser"
    assert doc["bundle"]["resources"] == {"D:/a/server/": "server/"}


def test_tauri_sign_refuses_twice(tmp_path: Path) -> None:
    p = overlay(tmp_path)
    tauri_sign_mod.add(p, "sign.ps1")
    with pytest.raises(SystemExit, match="signCommand"):
        tauri_sign_mod.add(p, "sign.ps1")


# --- the workflows ----------------------------------------------------------------------------


def workflows() -> dict[str, dict[str, Any]]:
    return {p.name: yaml.safe_load(p.read_text(encoding="utf-8")) for p in sorted(WORKFLOWS.glob("*.yml"))}


def triggers(doc: dict[str, Any]) -> set[str]:
    on = doc.get(True, doc.get("on"))  # PyYAML reads `on:` as True
    return set(on) if isinstance(on, dict) else {on} if isinstance(on, str) else set(on or [])


SIGNERS = {
    ("desktop-release.yml", "desktop"),
    ("desktop-release.yml", "player"),
    ("release.yml", "sign-windows-archive"),
    ("sign-check.yml", "sign"),
}


def certum_steps() -> list[tuple[str, str, dict[str, Any]]]:
    found = []
    for name, doc in workflows().items():
        for job_name, job in (doc.get("jobs") or {}).items():
            for step in job.get("steps") or []:
                if step.get("uses") == ACTION:
                    found.append((name, job_name, step))
    return found


def test_the_certum_secrets_reach_only_the_action() -> None:
    for p in sorted(WORKFLOWS.glob("*.yml")):
        for n, line in enumerate(p.read_text(encoding="utf-8").splitlines(), 1):
            if "secrets.CERTUM_" in line:
                assert line.strip().startswith(("username:", "totp-secret:")), f"{p.name}:{n}: {line.strip()}"


def test_each_windows_release_job_signs() -> None:
    assert {(w, j) for w, j, _ in certum_steps()} == SIGNERS


def test_signing_is_for_tags_and_the_manual_check_only() -> None:
    docs = workflows()
    for name, job_name, step in certum_steps():
        on = triggers(docs[name])
        assert "pull_request" not in on and "pull_request_target" not in on, name
        assert on <= {"push", "workflow_dispatch"}, (name, on)
        if name == "sign-check.yml":
            assert on == {"workflow_dispatch"}
            assert docs[name]["jobs"][job_name]["if"] == "github.ref == 'refs/heads/main'"
        else:
            assert "startsWith(github.ref, 'refs/tags/v')" in step.get("if", ""), (name, job_name)
        assert step["with"]["username"] == "${{ secrets.CERTUM_USERNAME }}"
        assert step["with"]["totp-secret"] == "${{ secrets.CERTUM_TOTP_SECRET }}"


def test_no_reusable_workflow_signs() -> None:
    # the _*.yml workflows run for pull requests (ci.yml calls them)
    assert not [w for w, _, _ in certum_steps() if w.startswith("_")]


def test_the_release_publishes_the_signed_windows_archive() -> None:
    rel = workflows()["release.yml"]["jobs"]
    job = rel["sign-and-release"]
    assert "sign-windows-archive" in job["needs"]
    assert "needs.sign-windows-archive.result == 'success'" in job["if"]
    assemble = next(s for s in job["steps"] if s.get("name") == "Assemble release tree")["run"]
    assert assemble.index("cp staged/archives/* dist/") < assemble.index("cp staged/archive-windows/*.zip dist/")


def test_the_desktop_leg_signs_before_tauri_and_checks_after() -> None:
    steps = workflows()["desktop-release.yml"]["jobs"]["desktop"]["steps"]
    names = [s.get("name", "") for s in steps]
    signin = names.index("Sign in to SimplySign, sign the payload's programs")
    tauri = names.index("tauri signs the Windows app")
    build = names.index("Build the Tauri bundles")
    check = names.index("Check the Windows signatures")
    stage = names.index("Stage the checked bundles")
    assert names.index("Build the server payload") < signin < tauri < build < check < stage
    assert "tauri_sign.py" in steps[tauri]["run"]
    assert "tools/release/win-sign/check-desktop.ps1" in steps[check]["run"]
    text = (SIGN / "check-desktop.ps1").read_text(encoding="utf-8")
    assert "$env:MAKTABA_WIN_SIGN_VERIFY_ONLY = '1'" in text


def test_the_player_leg_signs_the_msi_before_its_updater_signature() -> None:
    steps = workflows()["desktop-release.yml"]["jobs"]["player"]["steps"]
    names = [s.get("name", "") for s in steps]
    assert (
        names.index("Sign in to SimplySign")
        < names.index("Build and check the installers")
        < names.index("Stage the checked installers")
        < names.index("Authenticode-sign the .msi")
        < names.index("Sign the installers for the updater")
    )
    assert "maktaba.winSign" in steps[names.index("Build and check the installers")]["run"]
    # the .msi installs the signed launcher of the app image, checked before the updater signs it
    assert "tools/release/win-sign/sign-msi.ps1" in steps[names.index("Authenticode-sign the .msi")]["run"]
    assert "check-msi.ps1" in (SIGN / "sign-msi.ps1").read_text(encoding="utf-8")


def test_the_action_warns_and_goes_on_without_the_secrets() -> None:
    action = yaml.safe_load((ROOT / ".github/actions/certum-sign/action.yml").read_text())
    connect = action["runs"]["steps"][0]["run"]
    assert "::warning" in connect and "signed=false" in connect
    assert "connect.ps1" in connect


def test_no_trace_near_the_secrets() -> None:
    for p in [*SIGN.glob("*.ps1"), ROOT / ".github/actions/certum-sign/action.yml"]:
        text = p.read_text(encoding="utf-8")
        assert "Set-PSDebug" not in text and "set -x" not in text, p.name


def test_connect_pins_simplysign_and_masks_the_code() -> None:
    text = (SIGN / "connect.ps1").read_text(encoding="utf-8")
    assert "https://files.certum.eu/software/SimplySignDesktop/Windows/$SimplySignVersion/" in text
    assert "$SimplySignSha256 = '" in text and "Get-FileHash" in text and "Get-AuthenticodeSignature" in text
    assert 'Write-Host "::add-mask::$code"' in text
    # each mask comes before the value's first other use
    assert text.index('"::add-mask::$seed"') < text.index("$totp = Join-Path")


# --- sign.ps1's file lists (v0.3.188: nine paths reached it as one argument) --------------------

# `& <sign.ps1> @(...)` is an array expression, which hands the script one argument: the jobs
# splat a variable (`& $env:MAKTABA_WIN_SIGN @list`)
ARRAY_EXPRESSION_CALL = re.compile(r"&\s*(\S*(MAKTABA_WIN_SIGN|sign(-files)?\.ps1)\S*|\$sign)\s+@\(")


def signing_texts() -> list[Path]:
    return [
        *sorted(WORKFLOWS.glob("*.yml")),
        ROOT / ".github/actions/certum-sign/action.yml",
        *sorted(SIGN.glob("*.ps1")),
        ROOT / "apps/desktop-player/check-msi.ps1",
    ]


def test_no_job_hands_sign_ps1_an_array_expression() -> None:
    for p in signing_texts():
        if p.name == "check-args.ps1":
            continue  # it calls the old form on purpose, to prove sign.ps1 still flattens it
        for n, line in enumerate(p.read_text(encoding="utf-8").splitlines(), 1):
            if line.lstrip().startswith("#"):
                continue  # a comment naming the form
            assert not ARRAY_EXPRESSION_CALL.search(line), f"{p.name}:{n}: {line.strip()}"


def test_the_pattern_catches_v0_3_188s_call() -> None:
    assert ARRAY_EXPRESSION_CALL.search("& $env:MAKTABA_WIN_SIGN @($paths | Sort-Object -Unique)")
    assert ARRAY_EXPRESSION_CALL.search("& $sign @($made)")
    assert not ARRAY_EXPRESSION_CALL.search("& $env:MAKTABA_WIN_SIGN @list")


def test_the_action_signs_through_sign_files() -> None:
    action = yaml.safe_load((ROOT / ".github/actions/certum-sign/action.yml").read_text())
    step = action["runs"]["steps"][1]
    assert step["name"] == "Sign the files"
    assert "sign-files.ps1" in step["run"] and step["env"]["FILES"] == "${{ inputs.files }}"
    text = (SIGN / "sign-files.ps1").read_text(encoding="utf-8")
    assert "& (Join-Path $PSScriptRoot 'sign.ps1') @list" in text


def test_sign_ps1_flattens_its_arguments_and_has_a_dry_run() -> None:
    text = (SIGN / "sign.ps1").read_text(encoding="utf-8")
    assert "function Expand-SignArgs" in text and "Expand-SignArgs $args" in text
    # a dry run stops before the certificate and signtool are needed
    assert text.index("if ($dryRun)") < text.index("$thumb = ") < text.index("signtool.exe")


def test_no_release_job_signs_as_a_dry_run() -> None:
    for p in [*sorted(WORKFLOWS.glob("*.yml")), ROOT / ".github/actions/certum-sign/action.yml"]:
        text = p.read_text(encoding="utf-8")
        if "MAKTABA_WIN_SIGN_DRY_RUN" in text:
            assert p.name == "_desktop-player.yml", p.name


def test_a_pull_request_signs_the_player_with_a_throwaway_certificate() -> None:
    # v0.3.189: the launcher hook failed on the tag after passing every pull request as a dry run
    job = workflows()["_desktop-player.yml"]["jobs"]["desktop-player"]
    assert {"label": "windows", "os": "windows-latest", "tasks": "packageMsi", "jbr": "windows-x64", "mpv": "windows-x64"} in job[
        "strategy"
    ]["matrix"]["include"]
    names = [s.get("name", "") for s in job["steps"]]
    steps = {s.get("name", ""): s for s in job["steps"]}
    cert = steps["A throwaway code-signing certificate"]
    assert cert["if"] == "runner.os == 'Windows'" and "tools/release/win-sign/test-cert.ps1" in cert["run"]
    build = steps["Tests, installers"]
    assert '-Pmaktaba.winSign=${MAKTABA_WIN_SIGN}' in build["run"]
    assert "MAKTABA_WIN_SIGN_DRY_RUN" not in json.dumps(build)
    msi = steps["Sign the .msi as a release does"]
    assert msi["if"] == "runner.os == 'Windows'" and "tools/release/win-sign/sign-msi.ps1" in msi["run"]
    launch = steps["The .msi installs the app image's launcher, and it starts"]
    assert launch["if"] == "runner.os == 'Windows'" and "check-msi.ps1" in launch["run"] and "-Launch" in launch["run"]
    assert (
        names.index("A throwaway code-signing certificate")
        < names.index("Tests, installers")
        < names.index("Sign the .msi as a release does")
        < names.index("The .msi installs the app image's launcher, and it starts")
    )
    forms = steps["Signing's file lists (dry run)"]
    assert forms["if"] == "runner.os == 'Windows'" and forms["env"]["MAKTABA_WIN_SIGN_DRY_RUN"] == "1"
    assert "tools/release/win-sign/check-args.ps1" in forms["run"]


def test_a_pull_request_signs_the_desktop_app_with_a_throwaway_certificate() -> None:
    # v0.3.189: Maktaba.exe failed the tag's signature check after passing every pull request
    job = workflows()["_win-app.yml"]["jobs"]["win-app"]
    names = [s.get("name", "") for s in job["steps"]]
    cert = names.index("A throwaway code-signing certificate")
    build = names.index("Build the Windows app with the payload, sign it, and check it")
    assert cert < build
    assert "tools/release/win-sign/test-cert.ps1" in job["steps"][cert]["run"]
    assert job["steps"][build]["run"] == "make win-app"
    # build-app.sh signs as the release's desktop leg does, with the same scripts, in its order
    text = (ROOT / "tools/release/win-app/build-app.sh").read_text(encoding="utf-8")
    text = text[text.index("set -euo pipefail") :]  # the code, not the header's prose
    order = ["MAKTABA_WIN_SIGN_THUMB", "sign-files.ps1", "tauri_sign.py", "MAKTABA_WIN_SIGN_SKIP_UNDER", "tauri build", "check.sh\" --installer", "check-desktop.ps1"]
    at = [text.index(w) for w in order]
    assert at == sorted(at), dict(zip(order, at))


def test_the_throwaway_certificate_is_for_pull_requests_only() -> None:
    for name in ("_desktop-player.yml", "_win-app.yml"):
        assert "secrets." not in (WORKFLOWS / name).read_text(encoding="utf-8"), name
    for p in sorted(WORKFLOWS.glob("*.yml")):
        if p.name.startswith("_"):
            continue
        for n, line in enumerate(p.read_text(encoding="utf-8").splitlines(), 1):
            if not line.lstrip().startswith("#"):
                assert "test-cert.ps1" not in line, f"{p.name}:{n}: {line.strip()}"
    text = (SIGN / "test-cert.ps1").read_text(encoding="utf-8")
    assert "$env:GITHUB_ACTIONS -ne 'true'" in text and "New-SelfSignedCertificate -Type CodeSigningCert" in text
    assert "Cert:\\CurrentUser\\My" in text


def test_the_signing_gates_run_on_a_signing_change() -> None:
    paths = yaml.safe_load((ROOT / ".github/ci-paths.yml").read_text(encoding="utf-8"))
    for flt in ("win_app", "desktop_player"):
        assert "tools/release/win-sign/**" in paths[flt], flt
    assert ".github/actions/certum-sign/**" in paths["win_app"]


def test_the_player_msi_is_packed_from_the_signed_app_image() -> None:
    text = (ROOT / "apps/desktop-player/build.gradle.kts").read_text(encoding="utf-8")
    msi = text.index('it.name == "packageMsi"')
    assert "dependsOn(createDistributable)" in text[msi:] and "appImage.set(createDistributable" in text[msi:]
    hook = text.index('providers.gradleProperty("maktaba.winSign")')
    assert 'it.name == "createDistributable"' in text[hook:] and "doLast" in text[hook:]
    # v0.3.188: packageMsi's appImage had no value (compose packs from the jars on Windows)
    assert "appImage.get()" not in text


@pytest.mark.skipif(
    shutil.which("pwsh") is None and not os.environ.get("GITHUB_ACTIONS"),
    reason="PowerShell 7 (pwsh) is not installed; the CI runners have it",
)
def test_sign_ps1_sees_each_file_of_every_call_form() -> None:
    pwsh = shutil.which("pwsh")
    assert pwsh, "pwsh not found on a CI runner"
    env = {**os.environ, "MAKTABA_WIN_SIGN_DRY_RUN": "1"}
    env.pop("MAKTABA_WIN_SIGN_THUMB", None)
    out = subprocess.run(
        [pwsh, "-NoProfile", "-NonInteractive", "-File", str(SIGN / "check-args.ps1")],
        env=env,
        capture_output=True,
        text=True,
        timeout=120,
    )
    assert out.returncode == 0, out.stdout + out.stderr
    assert "every call form handed sign.ps1 its files one by one" in out.stdout


# --- v0.3.189's two failures (Desktop Release run 50568647181) ---------------------------------


def test_the_launcher_hook_runs_pwsh_and_logs_sign_ps1s_output() -> None:
    text = (ROOT / "apps/desktop-player/build.gradle.kts").read_text(encoding="utf-8")
    hook = text[text.index('providers.gradleProperty("maktaba.winSign")') :]
    hook = "\n".join(line for line in hook.splitlines() if not line.lstrip().startswith("//"))
    assert 'listOf("pwsh",' in hook and '"powershell.exe"' not in hook
    # through inheritIO the output went to the Gradle daemon's streams, not the job's log
    assert "inheritIO" not in hook and "redirectErrorStream(true)" in hook and "logger.lifecycle(" in hook
    # jpackage's launcher is read-only: signtool's "Access is denied" (v0.3.189)
    assert hook.index("setWritable(true)") < hook.index("ProcessBuilder(cmd)") < hook.index("setReadOnly()")


def test_sign_ps1_always_prints_signtools_reason() -> None:
    text = (SIGN / "sign.ps1").read_text(encoding="utf-8")
    assert "function Invoke-Signtool" in text and "2>&1" in text
    # every signtool run goes through it
    assert len(re.findall(r"&\s*\$signtool\b", text)) == 1
    assert "Invoke-Signtool (@('sign'" in text and "Invoke-Signtool @('verify', '/pa'" in text


def test_the_desktop_check_reads_the_installers_own_files() -> None:
    # tauri puts the unsigned build back in target\release after packing the signed copy
    text = (SIGN / "check-desktop.ps1").read_text(encoding="utf-8")
    assert "7z" in text and "'-ir!Maktaba.exe'" in text
    assert "target" not in text.split("param(", 1)[1].split("$files = ", 1)[1].split("\n", 1)[0]
    steps = workflows()["desktop-release.yml"]["jobs"]["desktop"]["steps"]
    names = [s.get("name", "") for s in steps]
    portable = names.index("Sign the portable Maktaba.exe")
    assert names.index("Build the Tauri bundles") < portable < names.index("Check the Windows signatures")
    assert portable < names.index("Package Windows portable .zip")
    assert steps[portable]["if"] == "env.WIN_SIGNED == 'true'"
    assert "-Portable apps/desktop/src-tauri/target/release/Maktaba.exe" in steps[names.index("Check the Windows signatures")]["run"]
