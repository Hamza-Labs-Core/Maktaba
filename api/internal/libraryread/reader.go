// Package libraryread reads the library for the commands run on the server's own machine:
// `maktaba-server videos` and `maktaba-server mcp` (Epic 7 story 7.23). It asks the same
// handlers the web app does (the list, the detail, the segments, the search), in this
// process, over database connections opened read only. Whoever may run the command
// may read the server's own settings, so there is no token: nothing listens on the network.
package libraryread

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/users"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/search"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/videos"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/pgdsn"
)

// The largest pages the handlers give.
const (
	MaxVideos = 200
	MaxCues   = 1000
	MaxHits   = 50
)

// Reader answers the library's reads.
type Reader struct {
	db     *sql.DB
	routes http.Handler
}

// Open is a Reader on dsn whose connections are read only: the database refuses a write the
// code above it makes. Nothing is dialled yet.
func Open(dsn string) (*Reader, error) {
	// bounded: a server that takes the connection and says nothing never outlasts the context
	c, err := pgdsn.BoundedConnector(pgdsn.WithParam(dsn, "default_transaction_read_only", "on"))
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(c)
	// an AI app may keep the command open all day: few connections, none kept idle
	db.SetMaxOpenConns(6)
	db.SetConnMaxIdleTime(30 * time.Second)
	return New(db), nil
}

// New is a Reader on db.
func New(db *sql.DB) *Reader {
	r := chi.NewRouter()
	v := &videos.Handler{DB: db, SkipFileCheck: true, EveryVideo: true}
	r.Get("/videos", v.List)
	r.Get("/videos/{id}", v.Detail)
	r.Get("/videos/{id}/segments", v.Segments)
	r.Get("/videos/{id}/subtitles", v.Subtitles)
	r.Get("/videos/{id}/chapters", v.Chapters)
	s := &search.Handler{DB: db, StateProbe: 10 * time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	r.Post("/search", s.Search)
	return &Reader{db: db, routes: r}
}

// Close closes the database.
func (r *Reader) Close() error { return r.db.Close() }

// Ping asks the server's database: ErrNotRunning when nothing answers or it is starting or
// stopping; a refusal (a password, a certificate) as it is.
func (r *Reader) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := r.db.PingContext(ctx)
	var refused *pq.Error
	var op *net.OpError
	var name *net.DNSError
	switch {
	case errors.As(err, &name), errors.Is(err, os.ErrPermission):
		return err // its settings are wrong, whether it runs or not
	case errors.As(err, &refused) && (refused.Code == "57P03" || refused.Code == "57P01"),
		errors.As(err, &op), errors.Is(err, context.DeadlineExceeded), errors.Is(err, driver.ErrBadConn), errors.Is(err, io.EOF):
		return ErrNotRunning
	}
	return err
}

// ErrNotRunning is a server whose database does not answer.
var ErrNotRunning = errors.New("the Maktaba server is not running (its database does not answer): start it, then try again")

// Library is one library.
type Library struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Video is a video's information.
type Video struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	LibraryID   string     `json:"library_id"`
	Description string     `json:"description,omitempty"`
	Language    string     `json:"language,omitempty"`
	DurationSec float64    `json:"duration_sec,omitempty"`
	State       string     `json:"state"`
	Path        string     `json:"path,omitempty"`
	Tags        []string   `json:"tags,omitempty"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// Track is a subtitle file the library knows for a video.
type Track struct {
	Language string `json:"language"`
	Format   string `json:"format"`
	Source   string `json:"source"`
}

// Chapter is one chapter.
type Chapter struct {
	Start float64  `json:"start"`
	End   *float64 `json:"end,omitempty"`
	Title string   `json:"title"`
}

// Detail is a video with its subtitle files and its chapters.
type Detail struct {
	Video
	HasTranscript bool      `json:"has_transcript"`
	SubtitleFiles []Track   `json:"subtitle_files"`
	Chapters      []Chapter `json:"chapters,omitempty"`
}

// Word is one word of a cue.
type Word struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// Cue is one timed subtitle; the times are seconds from the start of the video.
type Cue struct {
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Text    string  `json:"text"`
	Speaker string  `json:"speaker,omitempty"`
	Words   []Word  `json:"words,omitempty"`
}

// Hit is a video whose transcript says the words searched for.
type Hit struct {
	VideoID  string `json:"video_id"`
	Title    string `json:"title"`
	Library  string `json:"library"`
	Matches  int    `json:"matches"`
	Passages []Cue  `json:"passages"`
}

// Filter picks the videos listed.
type Filter struct {
	Query    string // words in the title or the description
	Library  string // a library's name or id
	Language string // the spoken language, as ar or en
	Sort     string
	Limit    int
	Cursor   string
}

// Libraries lists the libraries by name.
func (r *Reader) Libraries(ctx context.Context) ([]Library, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, name FROM libraries ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Library{}
	for rows.Next() {
		var l Library
		if err := rows.Scan(&l.ID, &l.Name); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// libraryID is the id of a library given by its name or its id.
func (r *Reader) libraryID(ctx context.Context, name string) (string, error) {
	libs, err := r.Libraries(ctx)
	if err != nil {
		return "", err
	}
	var names []string
	for _, l := range libs {
		if l.ID == name || strings.EqualFold(l.Name, name) {
			return l.ID, nil
		}
		names = append(names, l.Name)
	}
	return "", fmt.Errorf("no library is named %q (the libraries: %s)", name, strings.Join(names, ", "))
}

// Videos is one page of the videos f picks, and the cursor of the next one ("" at the end).
func (r *Reader) Videos(ctx context.Context, f Filter) ([]Video, string, error) {
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	if f.Library != "" {
		id, err := r.libraryID(ctx, f.Library)
		if err != nil {
			return nil, "", err
		}
		q.Set("library", id)
	}
	set("q", f.Query)
	set("language", f.Language)
	set("sort", f.Sort)
	set("cursor", f.Cursor)
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	var page struct {
		Items []videos.Video `json:"items"`
		Next  *string        `json:"next"`
	}
	if err := r.ask(ctx, http.MethodGet, "/videos?"+q.Encode(), nil, &page); err != nil {
		return nil, "", err
	}
	out := make([]Video, 0, len(page.Items))
	for _, v := range page.Items {
		out = append(out, videoOf(v))
	}
	return out, deref(page.Next), nil
}

// Video is one video, with its subtitle files and chapters.
func (r *Reader) Video(ctx context.Context, id string) (*Detail, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("%q is not a video's id", id)
	}
	var v videos.Video
	if err := r.ask(ctx, http.MethodGet, "/videos/"+id, nil, &v); err != nil {
		return nil, err
	}
	d := &Detail{Video: videoOf(v), HasTranscript: v.LatestTrans != nil, SubtitleFiles: []Track{}}
	var subs struct {
		Items []videos.Subtitle `json:"items"`
	}
	if err := r.ask(ctx, http.MethodGet, "/videos/"+id+"/subtitles", nil, &subs); err != nil {
		return nil, err
	}
	for _, s := range subs.Items {
		d.SubtitleFiles = append(d.SubtitleFiles, Track{Language: s.Language, Format: s.Format, Source: s.Source})
	}
	var chapters struct {
		Items []videos.Chapter `json:"items"`
	}
	if err := r.ask(ctx, http.MethodGet, "/videos/"+id+"/chapters", nil, &chapters); err != nil {
		return nil, err
	}
	for _, c := range chapters.Items {
		d.Chapters = append(d.Chapters, Chapter{Start: c.StartSec, End: c.EndSec, Title: c.Title})
	}
	return d, nil
}

// Window picks a part of a transcript.
type Window struct {
	From, To float64 // seconds; To 0 is the end
	Words    bool    // each word's times too
	Limit    int
	Cursor   string
}

// Cues is one page of a video's timed subtitles (its transcript), and the cursor of the next
// one. A video with no transcript has none.
func (r *Reader) Cues(ctx context.Context, id string, w Window) ([]Cue, string, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, "", fmt.Errorf("%q is not a video's id", id)
	}
	q := url.Values{"from": {seconds(w.From)}}
	if w.To > 0 {
		q.Set("to", seconds(w.To))
	}
	if w.Words {
		q.Set("words", "true")
	}
	if w.Limit > 0 {
		q.Set("limit", strconv.Itoa(w.Limit))
	}
	if w.Cursor != "" {
		q.Set("cursor", w.Cursor)
	}
	var page struct {
		Items []videos.Segment `json:"items"`
		Next  *string          `json:"next"`
	}
	if err := r.ask(ctx, http.MethodGet, "/videos/"+id+"/segments?"+q.Encode(), nil, &page); err != nil {
		return nil, "", err
	}
	out := make([]Cue, 0, len(page.Items))
	for _, s := range page.Items {
		// Raw is the stored text; Text carries the marks the web page isolates it with
		c := Cue{Start: s.StartSec, End: s.EndSec, Text: strings.TrimSpace(s.Raw), Speaker: deref(s.Speaker)}
		for _, x := range s.Words {
			c.Words = append(c.Words, Word{Start: x.StartSec, End: x.EndSec, Text: x.Text})
		}
		out = append(out, c)
	}
	return out, deref(page.Next), nil
}

// AllCues is every page of a window.
func (r *Reader) AllCues(ctx context.Context, id string, w Window) ([]Cue, error) {
	w.Limit = MaxCues
	out := []Cue{}
	for {
		page, next, err := r.Cues(ctx, id, w)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if next == "" {
			return out, nil
		}
		w.Cursor = next
	}
}

// Search is the videos whose transcripts say q, best first (keyword search: the Arabic forms
// and the ranking are the Search page's; the search is not kept in anyone's history).
func (r *Reader) Search(ctx context.Context, q string, limit int) ([]Hit, error) {
	if strings.TrimSpace(q) == "" {
		return nil, errors.New("nothing to search for")
	}
	if limit < 1 || limit > MaxHits {
		limit = 20
	}
	keep := false
	var res search.Response
	if err := r.ask(search.WithPageSize(ctx, limit), http.MethodPost, "/search",
		search.Request{Q: q, Mode: "fts", Limit: limit, Save: &keep}, &res); err != nil {
		return nil, err
	}
	out := []Hit{}
	for _, v := range res.TranscriptVideos {
		if len(out) == limit {
			break
		}
		h := Hit{VideoID: v.VideoID, Title: v.Title, Library: v.LibraryName, Matches: v.Matches, Passages: []Cue{}}
		for _, p := range v.Passages {
			h.Passages = append(h.Passages, Cue{Start: p.StartSec, End: p.EndSec, Text: plain(p.Snippet)})
		}
		out = append(out, h)
	}
	return out, nil
}

// ask runs one request through the handlers as this machine's administrator.
func (r *Reader) ask(ctx context.Context, method, target string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	ctx = principal.WithPrincipal(ctx, &principal.Principal{UserID: users.SentinelAdminID,
		IsAdmin: true, AccessAllLibraries: true, Source: principal.SourceAdminToken})
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := &recorder{header: http.Header{}, code: http.StatusOK}
	r.routes.ServeHTTP(rec, req)
	if rec.code != http.StatusOK {
		var p struct{ Title, Detail string }
		_ = json.Unmarshal(rec.body.Bytes(), &p)
		msg := p.Detail
		if msg == "" {
			msg = p.Title
		}
		if msg == "" {
			msg = http.StatusText(rec.code)
		}
		return errors.New(msg)
	}
	return json.Unmarshal(rec.body.Bytes(), out)
}

// recorder keeps a handler's answer.
type recorder struct {
	header http.Header
	body   bytes.Buffer
	code   int
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) Write(b []byte) (int, error) { return r.body.Write(b) }
func (r *recorder) WriteHeader(code int)        { r.code = code }

func videoOf(v videos.Video) Video {
	out := Video{ID: v.ID, Title: deref(v.Title), LibraryID: v.LibraryID, Description: deref(v.Description),
		Language: deref(v.DetectedLang), State: v.State, Path: v.Path, Tags: v.Tags, PublishedAt: v.PublishedAt,
		CreatedAt: v.CreatedAt}
	if v.DurationSec != nil {
		out.DurationSec = *v.DurationSec
	}
	if out.Title == "" {
		out.Title = v.Filename
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func seconds(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// plain is a search snippet without its <mark> tags and its isolation marks.
func plain(s string) string {
	return strings.NewReplacer("<mark>", "", "</mark>", "", "\u2068", "", "\u2069", "").Replace(s)
}
