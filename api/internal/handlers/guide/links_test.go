package guide

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/parental"
)

var linksNow = time.Date(2026, 6, 14, 20, 0, 0, 0, time.UTC)

// linksGuide is the guide over SQLite: one channel open to every library, playing from
// linksNow an episode of library A, then a video of library B, then a removed video, then filler.
// without names a table the database lacks.
func linksGuide(t *testing.T, without string) chi.Router {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "guide.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for name, cols := range map[string]string{
		"channels": `id TEXT, library_id TEXT, number INTEGER, name TEXT, slug TEXT, logo_path TEXT, category TEXT,
			mode_config TEXT, enabled BOOLEAN, lifecycle TEXT, sort_order INTEGER`,
		"channel_programs_live": `channel_id TEXT, seq INTEGER, kind TEXT, start_at TIMESTAMP, end_at TIMESTAMP,
			title_snapshot TEXT, video_id TEXT`,
		"libraries":       `id TEXT, name TEXT`,
		"videos":          `id TEXT, library_id TEXT, deleted_at TEXT`,
		"series_episodes": `series_id TEXT, video_id TEXT UNIQUE`,
	} {
		exec(`CREATE TABLE ` + name + ` (` + cols + `)`)
	}
	exec(`INSERT INTO channels VALUES ('c1', NULL, 1, 'Mixed', 'mixed', NULL, '', '{}', true, 'live', 0)`)
	exec(`INSERT INTO libraries VALUES ('lib-a', 'Lessons'), ('lib-b', 'Films')`)
	exec(`INSERT INTO videos VALUES ('v-a', 'lib-a', NULL), ('v-b', 'lib-b', NULL), ('v-gone', 'lib-a', '2026-06-01'),
		('v-fill', 'lib-a', NULL)`)
	exec(`INSERT INTO series_episodes VALUES ('s-a', 'v-a')`)
	for i, b := range []struct{ kind, video string }{
		{"program", "v-a"}, {"program", "v-b"}, {"program", "v-gone"}, {"filler", "v-fill"},
	} {
		from := linksNow.Add(time.Duration(i) * 30 * time.Minute)
		exec(`INSERT INTO channel_programs_live VALUES ('c1', $1, $2, $3, $4, $5, $6)`,
			i, b.kind, from, from.Add(30*time.Minute), `{"title":"`+b.video+`"}`, b.video)
	}
	if without != "" {
		exec(`DROP TABLE ` + without)
	}
	r := chi.NewRouter()
	(&Handler{DB: db, NowFunc: func() time.Time { return linksNow.Add(time.Minute) }}).Mount(r)
	return r
}

// blocksAt asks a guide route as p and returns its blocks in time order.
func blocksAt(t *testing.T, r http.Handler, p *principal.Principal, path string) []Block {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req.WithContext(principal.WithPrincipal(req.Context(), p)))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s = %d: %s", path, rec.Code, rec.Body)
	}
	var body struct {
		Blocks   []Block
		Channels []struct {
			Blocks        []Block
			Current, Next *Block
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	out := body.Blocks
	for _, c := range body.Channels {
		out = append(out, c.Blocks...)
		for _, b := range []*Block{c.Current, c.Next} {
			if b != nil {
				out = append(out, *b)
			}
		}
	}
	return out
}

func linkOf(b Block) [4]string {
	return [4]string{b.VideoID, b.SeriesID, b.LibraryID, b.LibraryName}
}

// Each guide route names a programme's video, series and library, and only to a caller
// who may read that library. A removed video and filler lead nowhere.
func TestGuideLinksProgrammesToTheLibrary(t *testing.T) {
	r := linksGuide(t, "")
	episode := [4]string{"v-a", "s-a", "lib-a", "Lessons"}
	film := [4]string{"v-b", "", "lib-b", "Films"}
	none := [4]string{}
	grid := "?collapse=off&end=" + linksNow.Add(2*time.Hour).Format(time.RFC3339)
	for who, c := range map[string]struct {
		p    *principal.Principal
		a, b [4]string
	}{
		"admin":               {&principal.Principal{IsAdmin: true}, episode, film},
		"every library":       {&principal.Principal{AccessAllLibraries: true}, episode, film},
		"reader of library A": {&principal.Principal{Libraries: []string{"lib-a"}}, episode, none},
		"reader of library B": {&principal.Principal{Libraries: []string{"lib-b"}}, none, film},
		"reader of none":      {&principal.Principal{}, none, none},
	} {
		for path, want := range map[string][][4]string{
			"/api/channels/guide" + grid:    {c.a, c.b, none, none},
			"/api/channels/c1/guide" + grid: {c.a, c.b, none, none},
			"/api/channels/now":             {c.a, c.b},
		} {
			got := blocksAt(t, r, c.p, path)
			if len(got) != len(want) {
				t.Errorf("%s %s: %d blocks, want %d: %+v", who, path, len(got), len(want), got)
				continue
			}
			for i, w := range want {
				if linkOf(got[i]) != w {
					t.Errorf("%s %s: %q links %q, want %q", who, path, got[i].Title, linkOf(got[i]), w)
				}
			}
		}
	}
}

// Collapsed filler keeps the programme's own links, and its own block has none.
func TestGuideLinksSurviveTheFillerCollapse(t *testing.T) {
	r := linksGuide(t, "")
	got := blocksAt(t, r, &principal.Principal{IsAdmin: true},
		"/api/channels/guide?end="+linksNow.Add(2*time.Hour).Format(time.RFC3339))
	if len(got) != 4 || got[0].VideoID != "v-a" || got[3].Kind != "filler" || linkOf(got[3]) != [4]string{} {
		t.Errorf("collapsed guide: %+v", got)
	}
}

// When the links cannot be read there is no library to check the caller against: the
// guide still answers and names no video.
func TestGuideAnswersWithoutLinksWhenTheyCannotBeRead(t *testing.T) {
	for _, table := range []string{"videos", "libraries", "series_episodes"} {
		got := blocksAt(t, linksGuide(t, table), &principal.Principal{IsAdmin: true}, "/api/channels/now")
		if len(got) != 2 || got[0].Title != "v-a" || linkOf(got[0]) != [4]string{} {
			t.Errorf("without %s: %+v", table, got)
		}
	}
}

// A video the account's own limit hides is not linked, whatever the programme says.
func TestGuideLinksFollowTheAccountsVideoFilter(t *testing.T) {
	r := linksGuide(t, "")
	limited := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		e := &parental.Effective{Restricted: true, MaxTier: parental.NothingAllowed, AllowOnly: true}
		r.ServeHTTP(w, req.WithContext(parental.With(req.Context(), e)))
	})
	got := blocksAt(t, limited, &principal.Principal{Libraries: []string{"lib-a", "lib-b"}}, "/api/channels/now")
	if len(got) != 2 || linkOf(got[0]) != [4]string{} || linkOf(got[1]) != [4]string{} {
		t.Errorf("links under a limit that allows nothing: %+v", got)
	}
}

// A programme above the account's parental limit names no video, series or library.
func TestRestrictedBlockCarriesNoLinks(t *testing.T) {
	row := ProgramRow{ChannelID: "c1", Seq: 1, Kind: "program", StartAt: linksNow, EndAt: linksNow.Add(time.Hour),
		VideoID: "v-a", Snapshot: Snapshot{Title: "Ep"}}
	links := videoLinks{"v-a": {LibraryID: "lib-a", LibraryName: "Lessons", SeriesID: "s-a"}}

	var open *liveFilter
	if b := open.block(row, links, linksNow); linkOf(b) != [4]string{"v-a", "s-a", "lib-a", "Lessons"} {
		t.Fatalf("permitted block: %+v", b)
	}
	masked := &liveFilter{progs: &parental.ProgrammeVerdicts{}} // permits no programme
	b := masked.block(row, links, linksNow)
	if !b.Restricted || linkOf(b) != [4]string{} {
		t.Fatalf("restricted block: %+v", b)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"v-a", "s-a", "lib-a", "Lessons", "video_id", "series_id", "library_id", "library_name"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("restricted block names %s: %s", leak, raw)
		}
	}
	// a block already marked restricted stays without links
	marked := Block{Restricted: true}
	links.add(&marked, row)
	if linkOf(marked) != [4]string{} {
		t.Errorf("links added to a restricted block: %+v", marked)
	}
}
