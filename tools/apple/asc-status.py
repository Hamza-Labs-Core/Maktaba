#!/usr/bin/env python3
"""What App Store Connect says about Maktaba's Apple apps (docs/testflight.md). Reads only.

An upload that succeeded says nothing about whether a tester can install the build. For each
app this prints its App Store versions and review submissions, where it is for sale, its
TestFlight groups, and its newest builds' processing and testing states.

  APPLE_API_KEY_PATH=AuthKey_X.p8 APPLE_API_KEY_ID=X APPLE_API_ISSUER=... \\
      python3 tools/apple/asc-status.py

It never prints a tester's name, email or comment: CI's logs may be read by anyone.
"""
import base64
import collections
import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

API = "https://api.appstoreconnect.apple.com"
BUNDLES = [
    "com.hamzalabs.maktaba.player",
    "com.hamzalabs.maktaba.player.mac",
    "com.hamzalabs.maktaba.remote",
    "com.hamzalabs.maktaba.tv",
]


def b64(data: bytes) -> str:
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode()


def raw_signature(der: bytes) -> bytes:
    """An ECDSA P-256 signature from openssl's DER to the r || s a JWT carries."""
    if der[0] != 0x30:
        raise ValueError("not a DER sequence")
    at, out = 2, b""
    for _ in range(2):
        if der[at] != 0x02:
            raise ValueError("not a DER integer")
        size = der[at + 1]
        out += der[at + 2 : at + 2 + size].lstrip(b"\0").rjust(32, b"\0")
        at += 2 + size
    return out


def token() -> str:
    now = int(time.time())
    head = {"alg": "ES256", "kid": os.environ["APPLE_API_KEY_ID"], "typ": "JWT"}
    body = {"iss": os.environ["APPLE_API_ISSUER"], "iat": now, "exp": now + 900, "aud": "appstoreconnect-v1"}
    text = b64(json.dumps(head).encode()) + "." + b64(json.dumps(body).encode())
    der = subprocess.run(
        ["openssl", "dgst", "-sha256", "-sign", os.environ["APPLE_API_KEY_PATH"]],
        input=text.encode(), stdout=subprocess.PIPE, check=True,
    ).stdout
    return text + "." + b64(raw_signature(der))


class Client:
    def __init__(self) -> None:
        self.token = token()

    def get(self, path: str, **params) -> dict:
        """One GET; Apple's refusal comes back as {"refused": ...}, so the rest still prints."""
        query = urllib.parse.urlencode({k.replace("__", "[") + ("]" if "__" in k else ""): v for k, v in params.items()})
        request = urllib.request.Request(
            f"{API}{path}" + (f"?{query}" if query else ""),
            headers={"Authorization": f"Bearer {self.token}"},
        )
        try:
            with urllib.request.urlopen(request, timeout=60) as answer:
                return json.load(answer)
        except urllib.error.HTTPError as err:
            text = err.read().decode("utf-8", "replace")
            try:
                text = "; ".join(f"{e.get('code')}: {e.get('detail')}" for e in json.loads(text)["errors"])
            except (ValueError, KeyError):
                text = text[:200]
            return {"refused": f"HTTP {err.code} {text}", "data": []}


def rows(title: str, answer: dict, keys: list) -> None:
    print(f"  {title}:")
    if "refused" in answer:
        print(f"    refused: {answer['refused']}")
        return
    data = answer["data"] if isinstance(answer["data"], list) else [answer["data"]]
    for item in data:
        values = item.get("attributes") or {}
        print("    " + ", ".join(f"{k}={values.get(k)}" for k in keys))
    if not data:
        print("    none")


def sale(client: Client, app: str) -> None:
    """Where the app is for sale, and Apple's own reasons where it is not."""
    where = client.get(f"/v2/appAvailabilities/{app}/territoryAvailabilities", limit=200, include="territory")
    print("  for sale:")
    if "refused" in where:
        print(f"    refused: {where['refused']}")
        return
    on = [t for t in where["data"] if t["attributes"].get("available")]
    reasons = collections.Counter(r for t in where["data"] for r in t["attributes"].get("contentStatuses") or [])
    print(f"    {len(on)} of {len(where['data'])} territories; statuses {dict(reasons)}")
    off = [((t.get("relationships") or {}).get("territory") or {}).get("data", {}).get("id") for t in where["data"]
           if not t["attributes"].get("available")]
    print(f"    not in: {', '.join(map(str, off)) or 'none'}")


def systems(client: Client, app: str) -> None:
    """Each minimum system the builds had, and the last build that had it: a device older than
    the newest minimum is refused the update."""
    seen, answer = {}, client.get("/v1/builds", filter__app=app, sort="-uploadedDate", limit=200,
                                  include="preReleaseVersion")
    names = {i["id"]: i["attributes"]["version"] for i in answer.get("included", [])}
    for build in answer["data"]:
        a = build["attributes"]
        ref = (build["relationships"].get("preReleaseVersion") or {}).get("data") or {}
        seen.setdefault(a.get("minOsVersion"), (names.get(ref.get("id")), a["uploadedDate"], a["expired"]))
    print("  minimum systems, newest build of each:")
    for system, (version, date, expired) in seen.items():
        print(f"    {system}: {version}, uploaded {date}, expired={expired}")


def report(client: Client, bundle: str) -> None:
    found = client.get("/v1/apps", filter__bundleId=bundle)
    app = next((a for a in found["data"] if a["attributes"]["bundleId"] == bundle), None)
    print(f"\n== {bundle}")
    if app is None:
        print(f"  no app record ({found.get('refused', 'none listed')})")
        return
    base = f"/v1/apps/{app['id']}"
    print(f"  {app['attributes']['name']}")
    rows("App Store versions", client.get(f"{base}/appStoreVersions", limit=5),
         ["platform", "versionString", "appVersionState", "appStoreState", "createdDate"])
    rows("review submissions", client.get("/v1/reviewSubmissions", filter__app=app["id"], limit=5),
         ["platform", "state", "submittedDate"])
    sale(client, app["id"])
    groups = client.get(f"{base}/betaGroups", limit=50)
    rows("TestFlight groups", groups,
         ["name", "isInternalGroup", "hasAccessToAllBuilds", "publicLinkEnabled", "createdDate"])
    for group in groups["data"]:
        testers = client.get(f"/v1/betaGroups/{group['id']}/betaTesters", limit=200)
        states = collections.Counter(str(t["attributes"].get("state")) for t in testers["data"])
        print(f"    testers of {group['attributes']['name']}: {dict(states)} {testers.get('refused', '')}")
    builds = client.get("/v1/builds", filter__app=app["id"], sort="-uploadedDate", limit=5,
                        include="buildBetaDetail,preReleaseVersion")
    print("  newest builds:")
    if "refused" in builds:
        print(f"    refused: {builds['refused']}")
    extra = {(i["type"], i["id"]): i.get("attributes") or {} for i in builds.get("included", [])}
    for build in builds["data"]:
        def related(name: str) -> dict:
            ref = (build["relationships"].get(name) or {}).get("data") or {}
            return extra.get((ref.get("type"), ref.get("id")), {})
        a, beta = build["attributes"], related("buildBetaDetail")
        print(f"    {related('preReleaseVersion').get('version')} ({a['version']}) {a['processingState']}, "
              f"expired={a['expired']}, minOs={a.get('minOsVersion')}, audience={a.get('buildAudienceType')}, "
              f"encryption={a.get('usesNonExemptEncryption')}, internal={beta.get('internalBuildState')}, "
              f"external={beta.get('externalBuildState')}")
    systems(client, app["id"])
    crashes = client.get(f"{base}/betaFeedbackCrashSubmissions", limit=10, sort="-createdDate")
    rows("crashes testers sent", crashes, ["createdDate", "deviceModel", "osVersion", "appUptimeInMilliseconds"])


def main() -> int:
    client = Client()
    for bundle in BUNDLES:
        report(client, bundle)
    return 0


if __name__ == "__main__":
    sys.exit(main())
