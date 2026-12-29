package search

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/safego"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/textnorm"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/videotitle"
)

// maxVideoPassages bounds the passages one video's list reads (a transcript
// of a few hours has a few thousand segments).
const maxVideoPassages = 10000

// VideoCard is how both lists show a video.
type VideoCard struct {
	VideoID     string   `json:"video_id"`
	Title       string   `json:"title"`
	DurationSec *float64 `json:"duration_sec,omitempty"`
	LibraryID   string   `json:"library_id"`
	LibraryName string   `json:"library_name"`
	PosterURL   string   `json:"poster_url"`
}

// TitleVideo is one video of "In titles". Titles exist from the first scan
// (or import); transcripts only once Whisper has run, so without this a fresh
// library finds nothing at all.
type TitleVideo struct {
	VideoCard
	// Score is the title's match quality (Postgres: trigram similarity).
	Score float64 `json:"score"`
	// InTranscripts: the video is in "In transcripts" too.
	InTranscripts bool `json:"in_transcripts"`
	// TitleSnippet is the title with <mark> around the query's words.
	TitleSnippet string `json:"title_snippet"`
}

// Passage is one matching transcript segment of a video.
type Passage struct {
	SegmentID int64   `json:"segment_id"`
	StartSec  float64 `json:"start_sec"`
	EndSec    float64 `json:"end_sec"`
	Snippet   string  `json:"snippet"`
	Score     float64 `json:"score"`
}

// TranscriptVideo is one video of "In transcripts": one entry per video,
// whatever its number of matching passages.
type TranscriptVideo struct {
	VideoCard
	// BestScore is the video's match quality: its best passage's rank (FTS),
	// similarity (semantic), or the fused rank of the two (hybrid).
	BestScore float64 `json:"best_score"`
	// Matches counts the matching passages of the video's active transcript
	// (FTS: all of them; semantic: those among the top K).
	Matches int `json:"matches"`
	// Passages are the best rules.search.passages_per_video of them.
	Passages []Passage `json:"passages"`
	// InTitle: the video is in "In titles" too.
	InTitle bool `json:"in_title"`
}

// Response is the POST /api/search envelope: the first page of both lists.
type Response struct {
	// SearchID names the saved result set ("" when it is not kept: a caller
	// without a user, or save:false). Paging and passages read it.
	SearchID  string    `json:"search_id"`
	ExpiresAt time.Time `json:"expires_at,omitempty"`
	Q         string    `json:"q"`
	Mode      string    `json:"mode"`
	Filters   Filters   `json:"filters"`
	TookMs    ResponseT `json:"took_ms"`

	// Degraded is true when the semantic leg was abandoned (deadline
	// breach or backend error) and the request was served FTS-only
	// (Story 18.2 AC4 / HLB-333). Clients surface a "results may be
	// incomplete" banner. Omitted on the happy path.
	Degraded bool `json:"degraded,omitempty"`
	// Semantic is "off" when the semantic search component is off (story 51.09): the
	// semantic leg was skipped, not abandoned, and the results are keyword ones.
	Semantic string `json:"semantic,omitempty"`

	PageSize         int `json:"page_size"`
	PassagesPageSize int `json:"passages_page_size"`

	// Videos is "In titles", page 1.
	Videos      []TitleVideo `json:"videos"`
	VideosTotal int          `json:"videos_total"`
	// TranscriptVideos is "In transcripts", page 1.
	TranscriptVideos []TranscriptVideo `json:"transcript_videos"`
	TranscriptTotal  int               `json:"transcript_total"`

	// Hits and Total are deprecated: page 1's passages, best first, as the
	// pre-grouping flat list (at most the request's limit).
	Hits  []Hit `json:"hits"`
	Total int   `json:"total"`

	// YouTube is the optional "From YouTube" augmentation block (Story
	// 26.8). Present only when the caller passed include=["youtube"].
	YouTube *YTBlock `json:"youtube,omitempty"`

	// Sort is the order the results are in: relevance, newest or matches (story 49.8).
	Sort string `json:"sort"`
	// Facets count the videos found by library, language, speaker, year and duration
	// band (story 49.8; nil when no video was found).
	Facets *Facets `json:"facets,omitempty"`
	// DidYouMean is the query with its rare or unknown words replaced by the closest
	// frequent word of the caller's libraries, when the search found few videos
	// (story 49.8; empty: none).
	DidYouMean string `json:"did_you_mean,omitempty"`

	// Translations are the query's translations the keyword search also searched
	// (story 5.8; omitted: none). Clients show them quietly ("Also searched: ...").
	Translations []Translation `json:"translations,omitempty"`
	// TranslationSkipped says why the query was searched without its translation:
	// unavailable, loading, timeout or error (omitted: it was not skipped).
	TranslationSkipped string `json:"translation_skipped,omitempty"`
}

// savedSet is a search's ordered result, as search_runs keeps it.
type savedSet struct {
	Titles []savedTitle `json:"t"`
	Videos []savedVideo `json:"v"`
	// Sem are the meaning search's passages (semantic and hybrid), with their
	// text: their videos' passages are read from here, not from the index again.
	Sem []Hit `json:"s,omitempty"`
	// Tr are the query's translations the keyword legs also searched (story 5.8): a
	// video found by one has its passages read with it.
	Tr []Translation `json:"tr,omitempty"`
}

type savedTitle struct {
	V string  `json:"v"`
	S float64 `json:"s"`
}

type savedVideo struct {
	V string  `json:"v"`
	S float64 `json:"s"`
	N int     `json:"n"`
	// L: ranked by its search document (story 49.7), its matching lines not counted yet:
	// the page that shows it counts them (normalisedLines), not the search
	L bool `json:"l,omitempty"`
}

// run is one search: its query and its result set.
type run struct {
	ID      string
	Q       string
	Mode    string
	Filters Filters
	// Sort and Asked are how the search was asked: its order, and its filters before a
	// restricted account's libraries were put in (empty and nil on a search kept before
	// slot 0236)
	Sort     string
	Asked    *Filters
	Degraded bool
	// TranslationSkipped: why the search ran without its translation (the first
	// answer's only; not kept)
	TranslationSkipped string
	Set                savedSet
	ExpiresAt          time.Time

	once     sync.Once
	inTitles map[string]bool
	inVideos map[string]bool
}

func (rn *run) index() {
	rn.once.Do(func() {
		rn.inTitles = make(map[string]bool, len(rn.Set.Titles))
		for _, t := range rn.Set.Titles {
			rn.inTitles[t.V] = true
		}
		rn.inVideos = make(map[string]bool, len(rn.Set.Videos))
		for _, v := range rn.Set.Videos {
			rn.inVideos[v.V] = true
		}
	})
}

func (rn *run) hasTitle(id string) bool { rn.index(); return rn.inTitles[id] }
func (rn *run) hasVideo(id string) bool { rn.index(); return rn.inVideos[id] }

func (h *Handler) now() time.Time {
	if h.NowFunc != nil {
		return h.NowFunc()
	}
	return time.Now()
}

// isSQLite reports whether db is the SQLite backend (no tsvector, no ILIKE).
func isSQLite(db *sql.DB) bool {
	return strings.Contains(strings.ToLower(fmt.Sprintf("%T", db.Driver())), "sqlite")
}

// Search implements POST /api/search.
func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	var req Request
	if e := common.ReadJSON(r, &req, 32<<10); e != nil {
		httperror.Write(w, r, e)
		return
	}
	req.Q = strings.TrimSpace(req.Q)
	if req.Q == "" {
		httperror.Write(w, r, &httperror.Error{
			Type:   httperror.Type("invalid-query"),
			Title:  "invalid query",
			Status: http.StatusBadRequest,
			Detail: "q must be non-empty",
		})
		return
	}
	if len(req.Q) > 1024 {
		req.Q = req.Q[:1024]
	}
	switch req.Mode {
	case "fts", "semantic", "hybrid":
	default:
		req.Mode = "hybrid"
	}
	// story 51.09: semantic search off answers keyword results at once
	semOff := h.semanticOff()
	if semOff && req.Mode == "semantic" {
		req.Mode = "fts"
	}
	if req.Limit <= 0 || req.Limit > 200 {
		req.Limit = 50
	}
	switch req.Sort {
	case SortNewest, SortMatches:
	default:
		req.Sort = SortRelevance
	}

	// the filters as asked, kept with the search so it reopens with them (the library
	// scope below is the account's, not a choice)
	asked := req.Filters.clone()

	// Authz scope: non-admin restricted to their library set.
	p := principal.FromContext(r.Context())
	if p == nil {
		httperror.Write(w, r, httperror.Forbidden("", "auth required"))
		return
	}
	ctx := r.Context()
	rl := h.rules(ctx)
	if !p.AccessAllLibraries {
		// Intersect requested library filter with principal's libraries.
		allowed := map[string]bool{}
		for _, l := range p.Libraries {
			allowed[l] = true
		}
		if len(req.Filters.LibraryID) == 0 {
			req.Filters.LibraryID = p.Libraries
		} else {
			intersected := []string{}
			for _, lid := range req.Filters.LibraryID {
				if allowed[lid] {
					intersected = append(intersected, lid)
				}
			}
			req.Filters.LibraryID = intersected
		}
		if len(req.Filters.LibraryID) == 0 {
			common.WriteJSON(w, r, http.StatusOK, Response{
				Q: req.Q, Mode: req.Mode, Sort: req.Sort, Filters: req.Filters, Hits: []Hit{},
				Videos: []TitleVideo{}, TranscriptVideos: []TranscriptVideo{},
				PageSize: rl.pageSize(req.View), PassagesPageSize: rl.PassagesPageSize,
			})
			return
		}
	}

	rn, took, err := h.compute(ctx, req, rl)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("").Wrap(err))
		return
	}
	rn.Sort, rn.Asked = req.Sort, &asked
	// story 49.8: the order asked for, kept with the search so every page follows it
	if err := h.sortRun(ctx, rn, req.Q, req.Sort); err != nil {
		httperror.Write(w, r, httperror.Internal("sort").Wrap(err))
		return
	}
	facets, err := h.facets(ctx, rn)
	if err != nil {
		// the results are still answered, with no facets
		h.log().WarnContext(ctx, "search: no facets", "event", "search_facets_failed", "err", err)
		facets = &Facets{}
	}
	didYouMean, err := h.didYouMean(ctx, req.Q, req.Filters.LibraryID, len(resultIDs(rn, fewResults)))
	if err != nil {
		// the results are still answered, with no suggestion
		h.log().WarnContext(ctx, "search: no did-you-mean", "event", "search_did_you_mean_failed", "err", err)
		didYouMean = ""
	}
	if h.DB != nil && p.UserID != "" && req.save() {
		if err := h.saveRun(ctx, p.UserID, rn, rl); err != nil {
			// The results are still answered; they just cannot be paged by id.
			h.log().WarnContext(r.Context(), "search: could not keep the results", "event", "search_save_failed", "err", err)
			rn.ID = ""
		}
	}

	pageSize := rl.pageSize(req.View)
	if n, ok := ctx.Value(pageSizeKey{}).(int); ok && n > 0 {
		pageSize = n
	}
	titles, err := h.titlePage(ctx, p, rn, 0, pageSize)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("titles").Wrap(err))
		return
	}
	videos, err := h.transcriptPage(ctx, p, rn, 0, pageSize, rl.PassagesPerVideo)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("passages").Wrap(err))
		return
	}
	hits := flatHits(videos, req.Limit)
	resp := Response{
		SearchID: rn.ID, Q: req.Q, Mode: req.Mode, Sort: req.Sort, Filters: req.Filters, TookMs: took,
		DidYouMean: didYouMean,
		Degraded:   rn.Degraded, PageSize: pageSize, PassagesPageSize: rl.PassagesPageSize,
		Videos: titles, VideosTotal: len(rn.Set.Titles),
		TranscriptVideos: videos, TranscriptTotal: len(rn.Set.Videos),
		Hits: hits, Total: len(hits),
		Translations: rn.Set.Tr, TranslationSkipped: rn.TranslationSkipped,
	}
	if semOff {
		resp.Semantic = "off"
	}
	if facets.Videos > 0 {
		resp.Facets = facets
	}
	if rn.ID != "" {
		resp.ExpiresAt = rn.ExpiresAt.UTC()
	}
	// Story 26.8: the YouTube augmentation is purely additive and never
	// blocks or mutates the local results computed above.
	if req.includes("youtube") {
		if limited(ctx) {
			// story 57.03: a restricted account does not search YouTube
			resp.YouTube = &YTBlock{Items: []YTItem{}, Reason: "disabled"}
		} else {
			resp.YouTube = h.fetchYouTube(ctx, req.Q, youtubeInlineTimeout)
		}
	}
	common.WriteJSON(w, r, http.StatusOK, resp)
}

// flatHits is the deprecated flat list: the page's passages, best first.
func flatHits(videos []TranscriptVideo, limit int) []Hit {
	out := []Hit{}
	for _, v := range videos {
		for _, p := range v.Passages {
			out = append(out, Hit{
				SegmentID: p.SegmentID, VideoID: v.VideoID, StartSec: p.StartSec,
				EndSec: p.EndSec, Snippet: p.Snippet, Score: p.Score,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// compute runs a search: the title matches, the transcript matches grouped
// per video (the legs run at the same time), fused for hybrid.
func (h *Handler) compute(ctx context.Context, req Request, rl Rules) (*run, ResponseT, error) {
	rn := &run{Q: req.Q, Mode: req.Mode, Filters: req.Filters}
	var (
		took             ResponseT
		wg               sync.WaitGroup
		titles           []savedTitle
		ftsVideos        []savedVideo
		sem              []Hit
		errTitles, errFT error
	)
	t0 := time.Now()
	// story 5.8: the query's translation, once per search, while the original query's
	// legs run; the keyword legs then search it too (the same filters and limits)
	var (
		trs     []Translation
		trSkip  string
		trReady = make(chan struct{})
	)
	if h.DB != nil && h.Translator != nil && (req.Mode == "fts" || req.Mode == "hybrid") {
		go func() {
			defer close(trReady)
			defer safego.Recover(nil, "search_translate")
			trs, trSkip = h.translateQuery(ctx, req.Q)
		}()
	} else {
		close(trReady)
	}
	if h.DB != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safego.Recover(nil, "search_titles")
			errTitles = errSearchPanicked
			titles, errTitles = h.runTitles(ctx, req.Q, rl.MaxVideos, req.Filters)
			if errTitles != nil {
				return
			}
			<-trReady
			var extra [][]savedTitle
			for _, tr := range trs {
				more, err := h.runTitles(ctx, tr.Text, rl.MaxVideos, req.Filters)
				if err != nil {
					h.log().WarnContext(ctx, "search: translated titles failed", "event", "search_translate_leg_failed", "err", err)
					continue
				}
				extra = append(extra, more)
			}
			titles = mergeTranslated(titles, extra, titleID, titleScore, rl.MaxVideos)
		}()
		if req.Mode == "fts" || req.Mode == "hybrid" {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer safego.Recover(nil, "search_fts")
				errFT = errSearchPanicked
				ftsVideos, errFT = h.keywordVideos(ctx, req.Q, rl.MaxVideos, req.Filters)
				if errFT == nil {
					<-trReady
					var extra [][]savedVideo
					for _, tr := range trs {
						more, err := h.keywordVideos(ctx, tr.Text, rl.MaxVideos, req.Filters)
						if err != nil {
							h.log().WarnContext(ctx, "search: translated keyword search failed", "event", "search_translate_leg_failed", "err", err)
							continue
						}
						extra = append(extra, more)
					}
					ftsVideos = mergeTranslated(ftsVideos, extra, videoID, videoScore, rl.MaxVideos)
				}
				took.FTS = time.Since(t0).Milliseconds()
			}()
		}
	}
	if (req.Mode == "semantic" || req.Mode == "hybrid") && h.Semantic != nil && !h.semanticOff() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safego.Recover(nil, "search_semantic")
			t1 := time.Now()
			sem, rn.Degraded = h.runSemantic(ctx, req.Q, rl.SemanticTopK, req.Filters)
			took.Semantic = time.Since(t1).Milliseconds()
		}()
	}
	wg.Wait()
	<-trReady
	rn.TranslationSkipped = trSkip
	if errTitles != nil {
		return nil, took, fmt.Errorf("titles: %w", errTitles)
	}
	if errFT != nil {
		return nil, took, fmt.Errorf("fts: %w", errFT)
	}
	// story 57.03: the meaning search's index knows no limit; its passages are
	// kept for the videos the account may see (the SQL legs carry the clause)
	var errSem error
	if sem, errSem = h.allowedHits(ctx, sem); errSem != nil {
		return nil, took, fmt.Errorf("semantic: %w", errSem)
	}

	t2 := time.Now()
	if titles == nil {
		titles = []savedTitle{}
	}
	rn.Set.Titles = titles
	rn.Set.Sem = sem
	rn.Set.Tr = trs
	switch req.Mode {
	case "fts":
		rn.Set.Videos = ftsVideos
	case "semantic":
		rn.Set.Videos = groupSemantic(sem)
	default:
		matched, err := h.ftsMatching(ctx, req.Q, sem)
		if err != nil {
			return nil, took, fmt.Errorf("hybrid: %w", err)
		}
		wFTS, wSem := h.weights(ctx)
		rn.Set.Videos = fuseVideos(ftsVideos, sem, matched, wFTS, wSem)
	}
	if rn.Set.Videos == nil {
		rn.Set.Videos = []savedVideo{}
	}
	if err := h.tiesByAdded(ctx, rn); err != nil {
		return nil, took, fmt.Errorf("ties: %w", err)
	}
	if len(rn.Set.Videos) > rl.MaxVideos {
		rn.Set.Videos = rn.Set.Videos[:rl.MaxVideos]
	}
	took.Fusion = time.Since(t2).Milliseconds()
	return rn, took, nil
}

// sortVideos orders videos by match quality, then by their number of matches.
func sortVideos(vs []savedVideo) {
	sort.SliceStable(vs, func(i, j int) bool {
		if vs[i].S != vs[j].S {
			return vs[i].S > vs[j].S
		}
		if vs[i].N != vs[j].N {
			return vs[i].N > vs[j].N
		}
		return vs[i].V < vs[j].V
	})
}

// tiesByAdded orders the matches of equal quality (and, for the transcript
// matches, of as many matches) newest-added first, then by id: a search
// ranks by relevance, and its ties follow the order of every list of videos.
func (h *Handler) tiesByAdded(ctx context.Context, rn *run) error {
	if h.DB == nil || (len(rn.Set.Titles) == 0 && len(rn.Set.Videos) == 0) {
		return nil
	}
	seen := map[string]bool{}
	ids := []string{}
	// on Postgres a semantic hit's id that is no UUID would fail the whole
	// statement: it is left out and ends its ties
	pg := !isSQLite(h.DB)
	for _, t := range rn.Set.Titles {
		if !seen[t.V] {
			seen[t.V] = true
			ids = append(ids, t.V)
		}
	}
	for _, v := range rn.Set.Videos {
		if !seen[v.V] {
			seen[v.V] = true
			ids = append(ids, v.V)
		}
	}
	if pg {
		kept := ids[:0]
		for _, id := range ids {
			if _, err := uuid.Parse(id); err == nil {
				kept = append(kept, id)
			}
		}
		ids = kept
	}
	if len(ids) == 0 {
		return nil
	}
	idCol := "id::text"
	if isSQLite(h.DB) {
		idCol = "id"
	}
	var args []any
	rows, err := h.DB.QueryContext(ctx, `SELECT `+idCol+` FROM videos WHERE id IN (`+placeholders(ids, &args)+`)
		ORDER BY created_at DESC, id DESC`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	newer := make(map[string]int, len(ids)) // 0 is the most recently added
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		newer[id] = len(newer)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// a video gone since is last among its ties
	at := func(id string) int {
		if n, ok := newer[id]; ok {
			return n
		}
		return len(ids)
	}
	ts := rn.Set.Titles
	sort.SliceStable(ts, func(i, j int) bool {
		if ts[i].S != ts[j].S {
			return ts[i].S > ts[j].S
		}
		return at(ts[i].V) < at(ts[j].V)
	})
	vs := rn.Set.Videos
	sort.SliceStable(vs, func(i, j int) bool {
		if vs[i].S != vs[j].S {
			return vs[i].S > vs[j].S
		}
		if vs[i].N != vs[j].N {
			return vs[i].N > vs[j].N
		}
		return at(vs[i].V) < at(vs[j].V)
	})
	return nil
}

// groupSemantic groups the meaning search's passages per video: its best
// similarity and its number of passages among the top K.
func groupSemantic(sem []Hit) []savedVideo {
	byVideo := map[string]*savedVideo{}
	out := []savedVideo{}
	order := []string{}
	for _, hit := range sem {
		v, ok := byVideo[hit.VideoID]
		if !ok {
			v = &savedVideo{V: hit.VideoID, S: hit.Score}
			byVideo[hit.VideoID] = v
			order = append(order, hit.VideoID)
		}
		v.N++
		if hit.Score > v.S {
			v.S = hit.Score
		}
	}
	for _, id := range order {
		out = append(out, *byVideo[id])
	}
	sortVideos(out)
	return out
}

// fuseVideos is the hybrid list: each video scores wFTS/(60+rank) in the FTS
// video ranking plus wSem/(60+rank) in the semantic one (weighted RRF, as the
// passages are fused). Its matches are its FTS matches plus its semantic
// passages the FTS did not match (matched: those it did).
func fuseVideos(fts []savedVideo, sem []Hit, matched map[int64]bool, wFTS, wSem float64) []savedVideo {
	const k = 60
	semVideos := groupSemantic(sem)
	extra := map[string]int{}
	for _, hit := range sem {
		if !matched[hit.SegmentID] {
			extra[hit.VideoID]++
		}
	}
	byVideo := map[string]*savedVideo{}
	order := []string{}
	get := func(id string) *savedVideo {
		v, ok := byVideo[id]
		if !ok {
			v = &savedVideo{V: id}
			byVideo[id] = v
			order = append(order, id)
		}
		return v
	}
	for rank, v := range fts {
		f := get(v.V)
		f.S += wFTS / float64(k+rank+1)
		f.N += v.N
		f.L = f.L || v.L
	}
	for rank, v := range semVideos {
		f := get(v.V)
		f.S += wSem / float64(k+rank+1)
		f.N += extra[v.V]
	}
	out := make([]savedVideo, 0, len(order))
	for _, id := range order {
		out = append(out, *byVideo[id])
	}
	sortVideos(out)
	return out
}

// whereVideos adds the library and language filters on videos v.
func whereVideos(f Filters, args *[]any) []string {
	where := []string{}
	if len(f.LibraryID) > 0 {
		ph := make([]string, len(f.LibraryID))
		for i, lid := range f.LibraryID {
			*args = append(*args, lid)
			ph[i] = "$" + strconv.Itoa(len(*args))
		}
		where = append(where, "v.library_id IN ("+strings.Join(ph, ",")+")")
	}
	if len(f.Language) > 0 {
		ph := make([]string, len(f.Language))
		for i, l := range f.Language {
			*args = append(*args, l)
			ph[i] = "$" + strconv.Itoa(len(*args))
		}
		where = append(where, "v.detected_language IN ("+strings.Join(ph, ",")+")")
	}
	// story 49.8: the facets' filters (a speaker, a duration band, a year)
	if len(f.Speaker) > 0 {
		where = append(where, "EXISTS (SELECT 1 FROM speakers sp WHERE sp.video_id = v.id AND sp.unknown_index IS NULL AND sp.name IN ("+
			placeholders(f.Speaker, args)+"))")
	}
	if d := f.DurationSec; d != nil {
		if d.Gte != nil {
			*args = append(*args, *d.Gte)
			where = append(where, "v.duration_sec >= $"+strconv.Itoa(len(*args)))
		}
		if d.Lte != nil {
			*args = append(*args, *d.Lte)
			where = append(where, "v.duration_sec <= $"+strconv.Itoa(len(*args)))
		}
		if d.Lt != nil {
			*args = append(*args, *d.Lt)
			where = append(where, "v.duration_sec < $"+strconv.Itoa(len(*args)))
		}
	}
	if d := f.Date; d != nil {
		// the date a video shows: published, else added. Compared as a timestamp on
		// Postgres, as canonical ISO text on SQLite (a date "2024-01-01" sorts before
		// every time of that day, so lte a date leaves that day out: lt the next day)
		if d.Gte != "" {
			*args = append(*args, d.Gte)
			where = append(where, "COALESCE(v.published_at, v.created_at) >= $"+strconv.Itoa(len(*args)))
		}
		if d.Lte != "" {
			*args = append(*args, d.Lte)
			where = append(where, "COALESCE(v.published_at, v.created_at) <= $"+strconv.Itoa(len(*args)))
		}
		if d.Lt != "" {
			*args = append(*args, d.Lt)
			where = append(where, "COALESCE(v.published_at, v.created_at) < $"+strconv.Itoa(len(*args)))
		}
	}
	return where
}

// placeholders appends vals to args and returns their "$n" list.
func placeholders[T any](vals []T, args *[]any) string {
	ph := make([]string, len(vals))
	for i, v := range vals {
		*args = append(*args, v)
		ph[i] = "$" + strconv.Itoa(len(*args))
	}
	return strings.Join(ph, ",")
}

// sqliteScore is SQLite's stand-in for ts_rank: how many times the query
// occurs in the segment ($2 is the lowercased query).
const sqliteScore = `((length(lower(s.text)) - length(replace(lower(s.text), $2, ''))) * 1.0 / max(length($2), 1))`

// ftsCandidates caps the matching segments one keyword search ranks. A word in
// millions of segments (الله in a lecture library) would otherwise rank them all
// and take a minute; a rarer word has fewer matches and loses none.
var ftsCandidates = 5000

// runFTSVideos groups the full-text matches per video: the matching segments of
// every video's active transcript are counted (up to ftsCandidates of them), the
// best rank is the video's match quality. Postgres: the GIN index on
// search_tsv finds the segments; SQLite: LIKE on the text.
func (h *Handler) runFTSVideos(ctx context.Context, q string, limit int, f Filters) ([]savedVideo, error) {
	return h.runFTSVideosWhere(ctx, q, limit, f, "")
}

// runFTSVideosWhere is runFTSVideos with one more condition on the transcript t (Postgres
// only; "": none): the videos with no search document yet, while story 49.6's backfill runs.
func (h *Handler) runFTSVideosWhere(ctx context.Context, q string, limit int, f Filters, also string) ([]savedVideo, error) {
	var query string
	var args []any
	if isSQLite(h.DB) {
		n := sqliteNeedle(q)
		args = []any{"%" + escapeLike(n) + "%", n}
		where := append([]string{`lower(s.text) LIKE $1 ESCAPE '\'`}, whereVideos(f, &args)...)
		where = append(where, limitWhere(ctx)...)
		args = append(args, limit)
		query = `
			SELECT t.video_id, count(*), max(` + sqliteScore + `) AS best
			FROM transcript_segments s
			JOIN transcripts t ON t.id = s.transcript_id AND t.is_active
			JOIN videos v ON v.id = t.video_id AND v.deleted_at IS NULL
			WHERE ` + strings.Join(where, " AND ") + `
			GROUP BY t.video_id
			ORDER BY best DESC, count(*) DESC, max(v.created_at) DESC, t.video_id
			LIMIT $` + strconv.Itoa(len(args))
	} else {
		args = []any{q}
		where := append([]string{`s.search_tsv @@ plainto_tsquery('maktaba_search', $1)`}, whereVideos(f, &args)...)
		where = append(where, limitWhere(ctx)...)
		if also != "" {
			where = append(where, also)
		}
		args = append(args, limit)
		args = append(args, ftsCandidates)
		query = `
			SELECT m.video_id::text, count(*),
			       max(ts_rank(m.search_tsv, plainto_tsquery('maktaba_search', $1))) AS best
			FROM (
				SELECT t.video_id, v.created_at, s.search_tsv
				FROM transcript_segments s
				JOIN transcripts t ON t.id = s.transcript_id AND t.is_active
				JOIN videos v ON v.id = t.video_id AND v.deleted_at IS NULL
				WHERE ` + strings.Join(where, " AND ") + `
				LIMIT $` + strconv.Itoa(len(args)) + `
			) m
			GROUP BY m.video_id
			ORDER BY best DESC, count(*) DESC, max(m.created_at) DESC, m.video_id
			LIMIT $` + strconv.Itoa(len(args)-1)
	}
	rows, err := h.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []savedVideo{}
	for rows.Next() {
		var v savedVideo
		var best sql.NullFloat64
		if err := rows.Scan(&v.V, &v.N, &best); err != nil {
			return nil, err
		}
		v.S = best.Float64
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortVideos(out) // already in this order; ties stay put
	return out, nil
}

// ftsMatching is which of the meaning search's passages the full-text query
// matches too (they count once in a hybrid video's matches).
func (h *Handler) ftsMatching(ctx context.Context, q string, sem []Hit) (map[int64]bool, error) {
	out := map[int64]bool{}
	if h.DB == nil || len(sem) == 0 {
		return out, nil
	}
	ids := make([]int64, len(sem))
	for i, hit := range sem {
		ids[i] = hit.SegmentID
	}
	var args []any
	var query string
	if isSQLite(h.DB) {
		args = []any{"%" + escapeLike(sqliteNeedle(q)) + "%"}
		query = `SELECT id FROM transcript_segments s WHERE lower(s.text) LIKE $1 ESCAPE '\' AND s.id IN (` + placeholders(ids, &args) + `)`
	} else {
		args = []any{q}
		query = `SELECT id FROM transcript_segments s WHERE s.search_tsv @@ plainto_tsquery('maktaba_search', $1) AND s.id IN (` + placeholders(ids, &args) + `)`
	}
	rows, err := h.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// runTitles matches video titles by substring (case-insensitive), most similar
// first, then the most recently added. On Postgres the trigram index (0098) serves the
// ILIKE of a Latin query; SQLite scans with LIKE, shortest title first.
//
// Similarity is pg_trgm's over the title and the query folded (maktaba_normalize, lower
// case) with their Arabic letters spelled in ASCII (story 49.15): the bundled server's
// database is --locale=C, where pg_trgm finds no trigram in an Arabic word, and similarity
// gave every Arabic title 0. The spelling is search_terms.trgm's (slot 0235); a Latin
// title's letters pass through it as they are.
//
// The substring is the query's content words (contentQuery), as the keyword ranking and
// the line counts match them: "the prayer" finds "On Patience and Prayer" as "prayer"
// does. A query of stop words only, or with operators, stays as typed. The similarity is
// still the whole query's, so the title closest to what was typed comes first.
func (h *Handler) runTitles(ctx context.Context, q string, limit int, f Filters) ([]savedTitle, error) {
	args := []any{"%" + escapeLike(contentQuery(q)) + "%", q}
	where := append([]string{"v.deleted_at IS NULL"}, whereVideos(f, &args)...)
	where = append(where, limitWhere(ctx)...)
	args = append(args, limit)
	var query string
	if isSQLite(h.DB) {
		query = `SELECT v.id, 1.0 / (1 + length(v.title)) + 0 * length($2) AS score FROM videos v
			WHERE v.title LIKE $1 ESCAPE '\' AND ` + strings.Join(where, " AND ") + `
			ORDER BY length(v.title), v.created_at DESC, v.id LIMIT $` + strconv.Itoa(len(args))
	} else {
		query = `SELECT v.id::text, similarity(` + asciiTrgm("v.title") + `, ` + asciiTrgm("$2::text") + `) AS score FROM videos v
			WHERE v.title ILIKE $1 ESCAPE '\' AND ` + strings.Join(where, " AND ") + `
			ORDER BY score DESC, v.created_at DESC, v.id LIMIT $` + strconv.Itoa(len(args))
	}
	rows, err := h.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []savedTitle{}
	for rows.Next() {
		var t savedTitle
		if err := rows.Scan(&t.V, &t.S); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// sqliteNeedle is what SQLite's line search looks for in a line's lower-cased text: q lower
// cased, or the core of a one-word Arabic query (textnorm.Core), so الصلاة finds the lines
// saying للصلاة, والصلاة or صلاته. SQLite has no stemmed index; Postgres finds a word's forms
// by maktaba_stem (slot 0240). The core is part of the word, so no line the word found is lost.
func sqliteNeedle(q string) string {
	lower := strings.ToLower(q)
	if ws := strings.Fields(lower); len(ws) == 1 {
		if c := textnorm.Core(ws[0]); c != ws[0] {
			return c
		}
	}
	return lower
}

// sqliteMarks are the words of the lines that hold the needle inside them, when it is a
// word's core (sqliteNeedle): a line saying للصلاة marks للصلاة for الصلاة. Nil otherwise.
func sqliteMarks(q string, lines map[string][]Hit) map[int64][]string {
	n := sqliteNeedle(q)
	if n == strings.ToLower(q) {
		return nil
	}
	marks := map[int64][]string{}
	for _, hits := range lines {
		for _, hit := range hits {
			words, _ := lineWords(hit.Snippet)
			for _, w := range words {
				if strings.Contains(strings.ToLower(w), n) {
					marks[hit.SegmentID] = append(marks[hit.SegmentID], w)
				}
			}
		}
	}
	return marks
}

// escapeLike makes q literal inside a LIKE pattern (ESCAPE '\\').
func escapeLike(q string) string {
	return strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q)
}

// cards reads the videos' cards, leaving out a video deleted since the search
// or in a library the caller may no longer see (the saved set was made with
// the caller's libraries; they are checked again on every read).
func (h *Handler) cards(ctx context.Context, p *principal.Principal, ids []string) (map[string]VideoCard, error) {
	out := make(map[string]VideoCard, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	if h.DB == nil {
		for _, id := range ids {
			out[id] = VideoCard{VideoID: id, PosterURL: posterURL(id)}
		}
		return out, nil
	}
	var args []any
	where := []string{"v.id IN (" + placeholders(ids, &args) + ")", "v.deleted_at IS NULL"}
	if p != nil && !p.AccessAllLibraries {
		if len(p.Libraries) == 0 {
			return out, nil
		}
		where = append(where, "v.library_id IN ("+placeholders(p.Libraries, &args)+")")
	}
	where = append(where, limitWhere(ctx)...) // story 57.03: a hidden video has no card
	idCol, libCol := "v.id::text", "COALESCE(v.library_id::text, '')"
	if isSQLite(h.DB) {
		idCol, libCol = "v.id", "COALESCE(v.library_id, '')"
	}
	rows, err := h.DB.QueryContext(ctx, `
		SELECT `+idCol+`, COALESCE(`+videotitle.SQL("v.title", "v.filename")+`, ''), v.duration_sec,
		       `+libCol+`, COALESCE(l.name, '')
		FROM videos v LEFT JOIN libraries l ON l.id = v.library_id
		WHERE `+strings.Join(where, " AND "), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c VideoCard
		var dur sql.NullFloat64
		if err := rows.Scan(&c.VideoID, &c.Title, &dur, &c.LibraryID, &c.LibraryName); err != nil {
			return nil, err
		}
		if dur.Valid {
			d := dur.Float64
			c.DurationSec = &d
		}
		c.PosterURL = posterURL(c.VideoID)
		out[c.VideoID] = c
	}
	return out, rows.Err()
}

func posterURL(id string) string { return "/api/videos/" + id + "/poster" }

// window clamps [offset, offset+limit) to n.
func window(n, offset, limit int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	if offset > n {
		offset = n
	}
	end := offset + limit
	if end > n || limit < 0 {
		end = n
	}
	return offset, end
}

// titlePage is a page of "In titles".
func (h *Handler) titlePage(ctx context.Context, p *principal.Principal, rn *run, offset, limit int) ([]TitleVideo, error) {
	from, to := window(len(rn.Set.Titles), offset, limit)
	page := rn.Set.Titles[from:to]
	ids := make([]string, len(page))
	for i, t := range page {
		ids[i] = t.V
	}
	cards, err := h.cards(ctx, p, ids)
	if err != nil {
		return nil, err
	}
	out := make([]TitleVideo, 0, len(page))
	for _, t := range page {
		c, ok := cards[t.V]
		if !ok {
			continue
		}
		out = append(out, TitleVideo{
			VideoCard: c, Score: t.S, InTranscripts: rn.hasVideo(t.V),
			TitleSnippet: titleSnippet(c.Title, rn),
		})
	}
	return out, nil
}

// titleSnippet is the title with the query's words marked, or a translation's when the
// title has none of the query's (a title found by the translation; story 5.8).
func titleSnippet(title string, rn *run) string {
	out := highlightSnippet(title, rn.Q, 500)
	if strings.Contains(out, "<mark>") {
		return out
	}
	for _, tr := range rn.Set.Tr {
		if t := highlightSnippet(title, tr.Text, 500); strings.Contains(t, "<mark>") {
			return t
		}
	}
	return out
}

// transcriptPage is a page of "In transcripts", each video with its best
// passages.
func (h *Handler) transcriptPage(ctx context.Context, p *principal.Principal, rn *run, offset, limit, perVideo int) ([]TranscriptVideo, error) {
	from, to := window(len(rn.Set.Videos), offset, limit)
	page := rn.Set.Videos[from:to]
	ids := make([]string, len(page))
	for i, v := range page {
		ids[i] = v.V
	}
	cards, err := h.cards(ctx, p, ids)
	if err != nil {
		return nil, err
	}
	visible := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := cards[id]; ok {
			visible = append(visible, id)
		}
	}
	// the BM25 videos' matching lines are counted for this page only (story 49.7), as
	// their passages are read: normalised, and by the word's forms
	passages, lines, err := h.passagesOf(ctx, rn, visible, perVideo)
	if err != nil {
		return nil, err
	}
	out := make([]TranscriptVideo, 0, len(page))
	for _, v := range page {
		c, ok := cards[v.V]
		if !ok {
			continue
		}
		ps := passages[v.V]
		if ps == nil {
			ps = []Passage{}
		}
		out = append(out, TranscriptVideo{
			VideoCard: c, BestScore: v.S, Matches: v.N + linesOf(v, lines), Passages: ps, InTitle: rn.hasTitle(v.V),
		})
	}
	return out, nil
}

// linesOf is a BM25 video's matching lines as the page counted them (savedVideo.L; 0 for
// a video the search counted itself).
func linesOf(v savedVideo, counts map[string]int) int {
	if !v.L {
		return 0
	}
	return counts[v.V]
}

// passagesOf ranks each video's matching passages, best first, and keeps
// the first perVideo of each (0: all of them, up to maxVideoPassages).
//
// With the BM25 indexes ready (story 49.7) the lines are matched as the videos were
// ranked: normalised, and by their word forms (normalisedLines), and counts holds each
// video's matching lines then (nil: the line path's passages, counted by the search).
func (h *Handler) passagesOf(ctx context.Context, rn *run, videoIDs []string, perVideo int) (map[string][]Passage, map[string]int, error) {
	out := map[string][]Passage{}
	if len(videoIDs) == 0 {
		return out, nil, nil
	}
	if perVideo <= 0 || perVideo > maxVideoPassages {
		perVideo = maxVideoPassages
	}
	var fts map[string][]Hit
	var counts map[string]int
	var marks map[int64][]string
	// the query each passage is highlighted by: the search's, or the translation that
	// found its video (story 5.8)
	hl := map[int64]string{}
	if rn.Mode != "semantic" && h.DB != nil {
		var err error
		if fts, counts, marks, err = h.keywordLines(ctx, rn, rn.Q, videoIDs, perVideo); err != nil {
			return nil, nil, err
		}
		// a video the query's translation found has no line of the query: its lines are
		// the translation's
		for _, tr := range rn.Set.Tr {
			var missing []string
			for _, id := range videoIDs {
				if len(fts[id]) == 0 {
					missing = append(missing, id)
				}
			}
			if len(missing) == 0 {
				break
			}
			f2, c2, m2, err := h.keywordLines(ctx, rn, tr.Text, missing, perVideo)
			if err != nil {
				return nil, nil, err
			}
			if fts == nil {
				fts = map[string][]Hit{}
			}
			for id, hits := range f2 {
				fts[id] = hits
				for _, hit := range hits {
					hl[hit.SegmentID] = tr.Text
				}
			}
			if len(c2) > 0 && counts == nil {
				counts = map[string]int{}
			}
			for id, n := range c2 {
				counts[id] = n
			}
			if len(m2) > 0 && marks == nil {
				marks = map[int64][]string{}
			}
			for seg, m := range m2 {
				marks[seg] = m
			}
		}
	}
	want := map[string]bool{}
	for _, id := range videoIDs {
		want[id] = true
	}
	sem := map[string][]Hit{}
	if rn.Mode != "fts" {
		for _, hit := range rn.Set.Sem {
			if want[hit.VideoID] {
				sem[hit.VideoID] = append(sem[hit.VideoID], hit)
			}
		}
	}
	wFTS, wSem := 1.0, 1.0
	if rn.Mode == "hybrid" {
		wFTS, wSem = h.weights(ctx)
	}
	for _, id := range videoIDs {
		var ranked []Hit
		switch rn.Mode {
		case "fts":
			ranked = fts[id]
		case "semantic":
			ranked = append([]Hit(nil), sem[id]...)
			sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].Score > ranked[j].Score })
		default:
			ranked = RRFuseWeighted(fts[id], sem[id], 60, wFTS, wSem)
		}
		if len(ranked) > perVideo {
			ranked = ranked[:perVideo]
		}
		ps := make([]Passage, len(ranked))
		for i, hit := range ranked {
			ps[i] = Passage{
				SegmentID: hit.SegmentID, StartSec: hit.StartSec, EndSec: hit.EndSec,
				Snippet: highlightSnippetWith(hit.Snippet, highlightQuery(rn.Q, hl, hit.SegmentID), marks[hit.SegmentID], 240), Score: hit.Score,
			}
		}
		out[id] = ps
	}
	return out, counts, nil
}

// highlightQuery is the query a passage is highlighted by: the translation that found it,
// else the search's own.
func highlightQuery(q string, by map[int64]string, segment int64) string {
	if t, ok := by[segment]; ok {
		return t
	}
	return q
}

// keywordLines are the videos' lines matching q, best first, at most perVideo each, with
// each video's count and each line's marked words (nil: the line path's, which the search
// counted itself).
//
// With the BM25 indexes ready (story 49.7) the lines are matched as the videos were
// ranked: normalised, and by their word forms (normalisedLines); otherwise, or past their
// budget, by the line path (ftsPassages).
func (h *Handler) keywordLines(ctx context.Context, rn *run, q string, videoIDs []string, perVideo int) (map[string][]Hit, map[string]int, map[int64][]string, error) {
	if ready, _ := h.bm25Now(ctx); ready {
		// the lines matched as the videos were ranked: a word prefixed by و that no
		// document holds, without it (withoutConjunctions; story 49.9)
		// and by its content words, as the documents were ranked (contentQuery)
		cq := contentQuery(h.withoutConjunctions(ctx, q, rn.Filters.LibraryID))
		hits, n, m, ok, err := h.normalisedLines(ctx, cq, videoIDs, perVideo)
		if err != nil {
			return nil, nil, nil, err
		}
		if ok {
			return hits, n, m, nil
		}
	}
	// Hybrid: a passage outside a video's FTS top perVideo that the meaning
	// search did not find ranks below all of them, so perVideo is enough.
	//
	// The line path counts the lines too: a video BM25 ranked by its document (L) has
	// no count of its own, and without one it read "0 matches" whenever the normalised
	// lines ran past their budget (a loaded home: every page). Its lines are matched as
	// broadly as its document was (lineQuery): a line need not say every word.
	fts, counts, err := h.ftsPassages(ctx, q, videoIDs, perVideo, rn.hasLines())
	if err != nil {
		return nil, nil, nil, err
	}
	// SQLite matches a line by a substring: the words holding it are marked (sqliteMarks)
	var marks map[int64][]string
	if isSQLite(h.DB) {
		marks = sqliteMarks(q, fts)
	}
	return fts, counts, marks, nil
}

// hasLines reports whether a video of the search was ranked by its search document
// (savedVideo.L): its matching lines are the page's to count.
func (rn *run) hasLines() bool {
	for _, v := range rn.Set.Videos {
		if v.L {
			return true
		}
	}
	return false
}

// lineQuery is the tsquery the line path matches a line by, on $1 (Postgres). Not broad:
// the line says every word of the query (plainto_tsquery), as runFTSVideos counts. Broad,
// for the videos BM25 ranked by their documents: that, or the line says one of the query's
// content words (any; each of them for a query of stop words only), on content (the parameter
// holding contentQuery's text: the words the documents were ranked by, stop words dropped),
// and, prefix, any word that starts with one: pray, prayer, praying. The document matched
// the words anywhere in the video, so a line holding only "pray" of "how to pray", or only
// one of two content words, is one of its matches, not none.
//
// prefix is for a page's own lines only: through the lines' GIN index a prefix of a common
// word reads millions of entries (seconds for الصلاة:* on the home).
func lineQuery(broad, prefix bool, content string, anyWord bool) string {
	exact := `plainto_tsquery('maktaba_search', $1)`
	if !broad {
		return exact
	}
	star := ``
	if prefix {
		star = ` || ':*'`
	}
	join := ` & `
	if anyWord {
		join = ` | `
	}
	return `COALESCE(` + exact + ` || NULLIF(array_to_string(ARRAY(
		SELECT quote_literal(l)` + star + ` FROM unnest(tsvector_to_array(to_tsvector('maktaba_search', ` + content + `))) l),
		'` + join + `'), '')::tsquery, ` + exact + `)`
}

// ftsPassages reads the videos' full-text matching segments of their active
// transcripts, best rank first, at most perVideo per video, and how many segments of
// each video match (broad: lineQuery's).
func (h *Handler) ftsPassages(ctx context.Context, q string, videoIDs []string, perVideo int, broad bool) (map[string][]Hit, map[string]int, error) {
	var args []any
	var query string
	if isSQLite(h.DB) {
		n := sqliteNeedle(q)
		args = []any{"%" + escapeLike(n) + "%", n}
		vids := placeholders(videoIDs, &args)
		args = append(args, perVideo)
		query = `
			SELECT id, video_id, start_sec, end_sec, text, score, n FROM (
				SELECT s.id, t.video_id, s.start_sec, s.end_sec, s.text, ` + sqliteScore + ` AS score,
				       row_number() OVER (PARTITION BY t.video_id ORDER BY ` + sqliteScore + ` DESC, s.id) AS rn,
				       count(*) OVER (PARTITION BY t.video_id) AS n
				FROM transcripts t JOIN transcript_segments s ON s.transcript_id = t.id
				WHERE t.video_id IN (` + vids + `) AND t.is_active AND lower(s.text) LIKE $1 ESCAPE '\'
			) x WHERE rn <= $` + strconv.Itoa(len(args)) + ` ORDER BY video_id, rn`
	} else {
		args = []any{q}
		vids := placeholders(videoIDs, &args)
		args = append(args, perVideo)
		perArg := len(args)
		if !broad {
			query = `
			SELECT id, video_id, start_sec, end_sec, text, score, n FROM (
				SELECT s.id, t.video_id::text AS video_id, s.start_sec, s.end_sec, s.text,
				       ts_rank(s.search_tsv, plainto_tsquery('maktaba_search', $1)) AS score,
				       row_number() OVER (PARTITION BY t.video_id
				           ORDER BY ts_rank(s.search_tsv, plainto_tsquery('maktaba_search', $1)) DESC, s.id) AS rn,
				       count(*) OVER (PARTITION BY t.video_id) AS n
				FROM transcripts t JOIN transcript_segments s ON s.transcript_id = t.id
				WHERE t.video_id IN (` + vids + `) AND t.is_active
				  AND s.search_tsv @@ plainto_tsquery('maktaba_search', $1)
			) x WHERE rn <= $` + strconv.Itoa(len(args)) + ` ORDER BY video_id, rn`
		} else {
			// the page's lines are read whole (MATERIALIZED: not through the GIN index, where a
			// prefix of a common word costs seconds), a few thousand a video; a line that says
			// every word ranks above one that says some of them
			args = append(args, contentQuery(q))
			query = `
			WITH q AS (SELECT plainto_tsquery('maktaba_search', $1) AS e, ` + lineQuery(true, true, "$"+strconv.Itoa(len(args)), !stopOnly(q)) + ` AS m),
			lines AS MATERIALIZED (
				SELECT s.id, t.video_id, s.search_tsv
				  FROM transcripts t JOIN transcript_segments s ON s.transcript_id = t.id
				 WHERE t.video_id IN (` + vids + `) AND t.is_active)
			SELECT x.id, x.video_id::text, s.start_sec, s.end_sec, s.text, x.score, x.n FROM (
				SELECT l.id, l.video_id, ts_rank(l.search_tsv, q.m) AS score,
				       row_number() OVER (PARTITION BY l.video_id
				           ORDER BY l.search_tsv @@ q.e DESC, ts_rank(l.search_tsv, q.m) DESC, l.id) AS rn,
				       count(*) OVER (PARTITION BY l.video_id) AS n
				  FROM q, lines l
				 WHERE l.search_tsv @@ q.m
			) x JOIN transcript_segments s ON s.id = x.id
			WHERE x.rn <= $` + strconv.Itoa(perArg) + ` ORDER BY x.video_id, x.rn`
		}
	}
	rows, err := h.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := map[string][]Hit{}
	counts := map[string]int{}
	for rows.Next() {
		var hit Hit
		var n int
		if err := rows.Scan(&hit.SegmentID, &hit.VideoID, &hit.StartSec, &hit.EndSec, &hit.Snippet, &hit.Score, &n); err != nil {
			return nil, nil, err
		}
		out[hit.VideoID] = append(out[hit.VideoID], hit)
		counts[hit.VideoID] = n
	}
	return out, counts, rows.Err()
}
