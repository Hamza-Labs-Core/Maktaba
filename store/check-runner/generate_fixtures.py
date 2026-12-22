"""Generated events for C8 (story 54.16): 50 videos with random metadata, as the harness's
fixtures file (the mock plugin API's answers, keyed `interface/function` as the WIT names them,
shared/plugins/wit, in the shapes the home answers, api/internal/plugins/routes.go).
`library/list` answers one page: its `more` is false, so a plugin that reads every page stops."""
import json
import random
import sys

random.seed(5416)
words = ["قصة", "story", "news", "أخبار", "match", "lecture", "درس", "music", "film", "حلقة"]
videos = []
for i in range(50):
    videos.append({
        "id": f"v{i}",
        "library_id": "l1",
        "title": " ".join(random.choice(words) for _ in range(random.randint(1, 6))),
        "display_title": None,
        "description": random.choice([None, " ".join(random.choice(words) for _ in range(12))]),
        "duration_sec": random.randint(1, 4 * 3600),
        "detected_language": random.choice(["ar", "en", None]),
        "published_at": random.choice([None, f"{random.randint(1990, 2026)}-01-01T00:00:00Z"]),
        "tags": random.sample(words, random.randint(0, 4)),
    })
page = {"items": [{"id": v["id"], "title": v["title"]} for v in videos], "more": False}
with open(sys.argv[1], "w", encoding="utf-8") as f:
    json.dump({"library/video": videos[0], "library/list": page, "transcript/segments": {"segments": []}}, f)
