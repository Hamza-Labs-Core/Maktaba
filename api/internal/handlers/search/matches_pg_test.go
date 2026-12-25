package search

// A video BM25 ranked by its search document (savedVideo.L) has its matching lines
// counted by the page. When the normalised lines run past their budget (a loaded home:
// every page) the page reads the line path's passages, and those count the lines too, as
// broadly as the document matched: never "0 matches" for a video found by its transcript.

import (
	"context"
	"net/http"
	"testing"
)

// The line path alone (no BM25 index on this server): a video ranked by its document
// counts the lines that say the query's words, not only those that say every one of them.
func TestLinePath_CountsDocumentRankedVideos(t *testing.T) {
	db := pgSearchDB(t)
	va, vb := pgUUID(301), pgUUID(302)
	ta := pgVideo(t, db, va, libA, "Lesson one")
	pgTranscript(t, db, pgUUID(401), va, ta, true,
		"how are you", "we pray at dawn", "the prayers are five", "nothing here")
	tb := pgVideo(t, db, vb, libA, "Lesson two")
	pgTranscript(t, db, pgUUID(402), vb, tb, true, "how to pray at home", "and we pray")
	h := &Handler{DB: db}
	for _, mode := range []string{"fts", "hybrid"} {
		rn := &run{Q: "how to pray", Mode: mode, Degraded: mode == "hybrid", Set: savedSet{Videos: []savedVideo{
			{V: va, S: 2, L: true}, // ranked by its document: the page counts its lines
			{V: vb, S: 1, N: 1},    // found by its lines: the search counted it
		}}}
		got, err := h.transcriptPage(context.Background(), adminB, rn, 0, 10, 3)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 {
			t.Fatalf("%s: %d videos", mode, len(got))
		}
		// pray and prayers: lines that say "pray" (or a word it starts) of "how to pray"
		if got[0].VideoID != va || got[0].Matches != 2 || len(got[0].Passages) != 2 {
			t.Fatalf("%s: the document's video has %d matches, %d passages: want 2 and 2", mode, got[0].Matches, len(got[0].Passages))
		}
		// the line path's own video keeps the search's count
		if got[1].VideoID != vb || got[1].Matches != 1 {
			t.Fatalf("%s: the lines' video has %d matches: want its own 1", mode, got[1].Matches)
		}
		// a line that says every word ranks first
		if mode == "fts" {
			ps, _, err := h.passagesOf(context.Background(), rn, []string{vb}, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(ps[vb]) != 2 || ps[vb][0].StartSec != 0 {
				t.Fatalf("passages of %s: %+v, want the line saying every word first", vb, ps[vb])
			}
		}
	}

	// a search of stop words only matches lines saying them all, as before
	rn := &run{Q: "how to", Mode: "fts", Set: savedSet{Videos: []savedVideo{{V: va, S: 1, L: true}, {V: vb, S: 1, L: true}}}}
	got, err := h.transcriptPage(context.Background(), adminB, rn, 0, 10, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range got {
		if want := map[string]int{va: 0, vb: 1}[v.VideoID]; v.Matches != want {
			t.Fatalf("how to: %s has %d matches, want %d", v.VideoID, v.Matches, want)
		}
	}
}

// With the BM25 indexes, a video with a document and one with no document yet (the
// keyword index still building) both show their real counts when the page's normalised
// lines run past their budget, in keyword search and in a hybrid search whose meaning leg
// failed (degraded: the keyword results stand, counted).
func TestBM25_OverBudgetPageStillCounts(t *testing.T) {
	db := bm25DB(t)
	va, vb := pgUUID(311), pgUUID(312)
	ta := pgVideo(t, db, va, libA, "Lesson one")
	pgTranscript(t, db, pgUUID(411), va, ta, true,
		"how are you", "we pray at dawn", "the prayers are five", "pray with them", "nothing here")
	pgDoc(t, db, va)
	tb := pgVideo(t, db, vb, libA, "Lesson two") // no document yet: found by its lines
	pgTranscript(t, db, pgUUID(412), vb, tb, true, "how to pray at home", "a talk")
	buildIndexes(t, db)

	was := passageBudget
	passageBudget = 0 // past it at once: the line path's passages and counts
	t.Cleanup(func() { passageBudget = was })

	cases := []struct {
		mode     string
		h        *Handler
		degraded bool
	}{
		{"fts", &Handler{DB: db}, false},
		{"hybrid", &Handler{DB: db, Semantic: failingSemantic{}}, true},
	}
	for _, c := range cases {
		if ready, missing := c.h.bm25Now(context.Background()); !ready || !missing {
			t.Fatalf("bm25Now = %v, %v: want ready, a video missing its document", ready, missing)
		}
		resp := decode[Response](t, call(t, router(c.h), adminB, http.MethodPost, "/api/search",
			`{"q":"how to pray","mode":"`+c.mode+`","view":"list"}`), 200)
		if resp.Degraded != c.degraded {
			t.Fatalf("%s: degraded %v, want %v", c.mode, resp.Degraded, c.degraded)
		}
		want := map[string]int{va: 3, vb: 1}
		if len(resp.TranscriptVideos) != 2 {
			t.Fatalf("%s: %v, want %s and %s", c.mode, order(resp.TranscriptVideos), va, vb)
		}
		for _, v := range resp.TranscriptVideos {
			if v.Matches != want[v.VideoID] || len(v.Passages) == 0 {
				t.Fatalf("%s: %s has %d matches and %d passages, want %d and some", c.mode, v.VideoID, v.Matches, len(v.Passages), want[v.VideoID])
			}
		}
		// sorted by matches, the document's video counts its lines that say the word (2)
		resp = decode[Response](t, call(t, router(c.h), adminB, http.MethodPost, "/api/search",
			`{"q":"how to pray","mode":"`+c.mode+`","sort":"matches","view":"list"}`), 200)
		if got := order(resp.TranscriptVideos); len(got) != 2 || got[0] != va {
			t.Fatalf("%s by matches: %v, want %s (2 lines) before %s (1)", c.mode, got, va, vb)
		}
	}
}
