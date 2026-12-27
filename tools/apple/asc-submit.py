#!/usr/bin/env python3
"""Sends an app's build to App Review again (docs/testflight.md).

  python3 tools/apple/asc-submit.py 0.3.202 com.hamzalabs.maktaba.player com.hamzalabs.maktaba.tv
  ... --go    # without it, nothing changes: it says what it would do

For each app: the version being prepared (rejected, or taken back from the queue) gets the
version number and that number's processed build, and goes to App Review. A submission still
waiting is taken back first. One Apple is reviewing right now is left alone. It writes no
message to App Review. The key comes from the environment, as in asc-status.py.
"""
import argparse
import importlib.util
import json
import pathlib
import sys
import time
import urllib.error
import urllib.request

_spec = importlib.util.spec_from_file_location("asc_status", pathlib.Path(__file__).with_name("asc-status.py"))
status = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(status)

EDITABLE = {"PREPARE_FOR_SUBMISSION", "REJECTED", "DEVELOPER_REJECTED", "METADATA_REJECTED", "INVALID_BINARY"}
OPEN = {"READY_FOR_REVIEW", "WAITING_FOR_REVIEW", "IN_REVIEW", "UNRESOLVED_ISSUES", "CANCELING", "COMPLETING"}


class Stop(Exception):
    """Why an app was not submitted."""


class Apps(status.Client):
    def __init__(self, go: bool) -> None:
        super().__init__()
        self.go = go

    def read(self, path: str, **params) -> list:
        answer = self.get(path, **params)
        if "refused" in answer:
            raise Stop(f"{path}: {answer['refused']}")
        return answer["data"]

    def write(self, what: str, method: str, path: str, data: dict) -> dict:
        print(f"  {'' if self.go else 'would '}{what}")
        if not self.go:
            return {"id": "dry-run"}
        request = urllib.request.Request(
            status.API + path, method=method, data=json.dumps({"data": data}).encode(),
            headers={"Authorization": f"Bearer {self.token}", "Content-Type": "application/json"},
        )
        try:
            with urllib.request.urlopen(request, timeout=60) as answer:
                return (json.loads(answer.read() or b"{}")).get("data") or {}
        except urllib.error.HTTPError as err:
            raise Stop(f"{what}: HTTP {err.code} {err.read().decode('utf-8', 'replace')[:1500]}") from err


def ref(kind: str, key: str) -> dict:
    return {"data": {"type": kind, "id": key}}


def submit(asc: Apps, bundle: str, number: str) -> None:
    print(f"\n== {bundle}")
    app = next((a for a in asc.read("/v1/apps", filter__bundleId=bundle) if a["attributes"]["bundleId"] == bundle), None)
    if app is None:
        raise Stop("no app record")
    builds = asc.read("/v1/builds", filter__app=app["id"], sort="-uploadedDate", limit=5,
                      **{"filter[preReleaseVersion.version]": number})
    build = next((b for b in builds if b["attributes"]["processingState"] == "VALID" and not b["attributes"]["expired"]), None)
    if build is None:
        raise Stop(f"no processed build of {number} ({len(builds)} uploaded)")
    print(f"  build {number} ({build['attributes']['version']})")

    versions = asc.read(f"/v1/apps/{app['id']}/appStoreVersions", limit=5)
    submissions = [s for s in asc.read("/v1/reviewSubmissions", filter__app=app["id"], limit=20)
                   if s["attributes"]["state"] in OPEN]
    if any(s["attributes"]["state"] in ("IN_REVIEW", "COMPLETING") for s in submissions):
        raise Stop("Apple is reviewing it now; left alone")

    # nothing below changes anything unless there is a version to send
    waiting = [s for s in submissions if s["attributes"]["state"] == "WAITING_FOR_REVIEW"]
    ready = {"WAITING_FOR_REVIEW"} | EDITABLE if waiting else EDITABLE
    version = next((v for v in versions if v["attributes"]["appVersionState"] in ready), None)
    if version is None:
        raise Stop(f"no version to change: {[v['attributes']['appVersionState'] for v in versions]}")
    platform = version["attributes"]["platform"]

    for s in waiting:
        asc.write("take the waiting submission back", "PATCH", f"/v1/reviewSubmissions/{s['id']}",
                  {"type": "reviewSubmissions", "id": s["id"], "attributes": {"canceled": True}})
        for _ in range(30 if asc.go else 0):
            state = asc.read(f"/v1/reviewSubmissions/{s['id']}")["attributes"]["state"]
            if state not in OPEN:
                break
            time.sleep(10)
        else:
            if asc.go:
                raise Stop("the submission is still being taken back; run this again")

    old = version["attributes"]["versionString"]
    asc.write(f"set version {old} to {number}", "PATCH", f"/v1/appStoreVersions/{version['id']}",
              {"type": "appStoreVersions", "id": version["id"], "attributes": {"versionString": number},
               "relationships": {"build": ref("builds", build["id"])}})

    again = next((s for s in submissions if s["attributes"]["state"] == "UNRESOLVED_ISSUES"), None)
    if again:
        for item in asc.read(f"/v1/reviewSubmissions/{again['id']}/items"):
            if item["attributes"]["state"] == "REJECTED":
                asc.write("mark the rejected item resolved", "PATCH", f"/v1/reviewSubmissionItems/{item['id']}",
                          {"type": "reviewSubmissionItems", "id": item["id"], "attributes": {"resolved": True}})
        key = again["id"]
    else:
        draft = next((s for s in submissions if s["attributes"]["state"] == "READY_FOR_REVIEW"), None)
        key = (draft or asc.write("start a submission", "POST", "/v1/reviewSubmissions", {
            "type": "reviewSubmissions", "attributes": {"platform": platform},
            "relationships": {"app": ref("apps", app["id"])}}))["id"]
        if draft is None or not asc.read(f"/v1/reviewSubmissions/{key}/items"):
            asc.write("add the version to it", "POST", "/v1/reviewSubmissionItems", {
                "type": "reviewSubmissionItems",
                "relationships": {"reviewSubmission": ref("reviewSubmissions", key),
                                  "appStoreVersion": ref("appStoreVersions", version["id"])}})
    asc.write("send it to App Review", "PATCH", f"/v1/reviewSubmissions/{key}",
              {"type": "reviewSubmissions", "id": key, "attributes": {"submitted": True}})
    if asc.go:
        print(f"  now {asc.read(f'/v1/reviewSubmissions/{key}')['attributes']['state']}")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("version")
    parser.add_argument("bundle", nargs="+", choices=status.BUNDLES)
    parser.add_argument("--go", action="store_true", help="change App Store Connect")
    args = parser.parse_args()
    asc, failed = Apps(args.go), False
    for bundle in args.bundle:
        try:
            submit(asc, bundle, args.version)
        except Stop as why:
            print(f"  STOPPED: {why}")
            failed = True
    return int(failed)


if __name__ == "__main__":
    sys.exit(main())
