package videos

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

// A transcript longer than a page is read to its end by `next` (story 7.6 AC-2), each line
// once, from the transcript the first page read even when a newer one took its place.
func TestSegmentsPageToTheEnd(t *testing.T) {
	db := listDB(t, []string{"a"}, false)
	const video = "00000000-0000-0000-0000-000000000000"
	old, newer := "10000000-0000-0000-0000-000000000001", "10000000-0000-0000-0000-000000000002"
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`CREATE TABLE transcripts (id TEXT, video_id TEXT, is_active BOOLEAN, created_at TEXT)`)
	must(`CREATE TABLE transcript_segments (id INTEGER PRIMARY KEY, transcript_id TEXT, seq INTEGER,
		start_sec REAL, end_sec REAL, text TEXT, speaker TEXT)`)
	must(`INSERT INTO transcripts VALUES ($1, $2, TRUE, '1')`, old, video)
	for i := 0; i < 5; i++ {
		must(`INSERT INTO transcript_segments (transcript_id, seq, start_sec, end_sec, text) VALUES ($1,$2,$3,$4,$5)`,
			old, i, float64(i), float64(i)+1.5, fmt.Sprintf("line %d", i)) // each overlaps the next
	}
	r := chi.NewRouter()
	(&Handler{DB: db}).Mount(r)
	type page struct {
		Items      []Segment `json:"items"`
		Next       *string   `json:"next"`
		Transcript string    `json:"transcript_id"`
	}
	get := func(qs string) (page, int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/videos/"+video+"/segments?"+qs, nil)
		req = req.WithContext(principal.WithPrincipal(req.Context(),
			&principal.Principal{UserID: "u", IsAdmin: true, AccessAllLibraries: true}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var p page
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
		}
		return p, rec.Code
	}

	// a word with no confidence is still a word
	must(`CREATE TABLE transcript_words (segment_id INTEGER, seq INTEGER, start_sec REAL, end_sec REAL, text TEXT, confidence REAL)`)
	must(`INSERT INTO transcript_words VALUES (1, 0, 0, 1, 'line', NULL)`)
	if p, _ := get("limit=1&words=true"); len(p.Items) != 1 || len(p.Items[0].Words) != 1 {
		t.Fatalf("words: %+v", p)
	}

	p, _ := get("limit=2")
	if len(p.Items) != 2 || p.Next == nil || p.Transcript != old {
		t.Fatalf("the first page: %+v", p)
	}
	// the video is transcribed again while the caller pages
	must(`UPDATE transcripts SET is_active = FALSE`)
	must(`INSERT INTO transcripts VALUES ($1, $2, TRUE, '2')`, newer, video)
	got := []string{p.Items[0].Raw, p.Items[1].Raw}
	for p.Next != nil {
		if p, _ = get("limit=2&cursor=" + *p.Next); p.Transcript != old {
			t.Fatalf("a page of another transcript: %+v", p)
		}
		for _, s := range p.Items {
			got = append(got, s.Raw)
		}
	}
	if want := "[line 0 line 1 line 2 line 3 line 4]"; fmt.Sprint(got) != want {
		t.Fatalf("read %v, want %v", got, want)
	}
	for _, bad := range []string{"x", old, old + ".x", old + ".-1", "x.1"} {
		if _, code := get("cursor=" + bad); code != http.StatusBadRequest {
			t.Errorf("cursor %q answered %d", bad, code)
		}
	}
}
