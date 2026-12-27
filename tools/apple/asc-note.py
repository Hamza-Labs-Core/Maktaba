"""Adds a paragraph to the Mac app's App Review notes. Never prints the notes (they hold the
reviewers' sign-in). Run once, from this branch only."""
import importlib.util
import pathlib

spec = importlib.util.spec_from_file_location("s", pathlib.Path(__file__).with_name("asc-submit.py"))
s = importlib.util.module_from_spec(spec)
spec.loader.exec_module(s)
NOTE = """com.apple.security.network.server entitlement: Maktaba Player uses it to play video. It plays videos from the user's own Maktaba home server, which requires a sign-in token on every request. AVPlayer cannot renew that token during a long video, so the app runs a small local proxy (Network framework, NWListener) that AVPlayer reads from. The proxy adds the current token and forwards each request to the user's server.

For normal playback it listens only on 127.0.0.1. When the user sends a video to an AirPlay receiver that cannot verify the home server's certificate, the app listens on the Mac's local network address, for that one video only, until AirPlay ends. Every address contains a random secret, and other requests are refused.

To see it: sign in, open any video and press Play. Without this entitlement, videos do not play."""
asc = s.Apps(True)
app = next(a for a in asc.read("/v1/apps", **{"filter[bundleId]": "com.hamzalabs.maktaba.player.mac"})
           if a["attributes"]["bundleId"] == "com.hamzalabs.maktaba.player.mac")
version = next(v for v in asc.read(f"/v1/apps/{app['id']}/appStoreVersions", limit=5)
               if v["attributes"]["appVersionState"] in s.EDITABLE)
print("version", version["attributes"]["versionString"], version["attributes"]["appVersionState"])
where = f"/v1/appStoreVersions/{version['id']}/appStoreReviewDetail"
detail = asc.read(where)
old = detail["attributes"].get("notes") or ""
if "network.server" in old:
    print("the notes already say it")
else:
    new = (old.rstrip() + "\n\n" + NOTE).strip()
    print(f"notes: {len(old)} characters, with the paragraph {len(new)}")
    if len(new) > 4000:
        raise SystemExit("too long for the notes (4000)")
    asc.write("add the paragraph to the notes", "PATCH", f"/v1/appStoreReviewDetails/{detail['id']}",
              {"type": "appStoreReviewDetails", "id": detail["id"], "attributes": {"notes": new}})
    now = asc.read(where)["attributes"].get("notes") or ""
    print("kept what was there:", now.startswith(old.rstrip()), "| paragraph there:", NOTE in now)
