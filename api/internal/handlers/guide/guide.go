package guide

import (
	"database/sql"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/parental"
)

// Handler bundles deps for the guide/EPG read surface.
type Handler struct {
	DB      *sql.DB
	NowFunc func() time.Time
	// StreamBase is the streaming service's LAN-reachable base
	// (MAKTABA_PUBLIC_BASE_URL): the XMLTV's programme icons point at its
	// image routes. Empty: they are the channel's logo.
	StreamBase string
	// Live is the parental filter over channels and programmes (Epic 57, story
	// 57.10; parental.go). The router always sets it; nil filters nothing.
	Live *parental.LiveTV
}

// Mount wires the guide routes. The static segments (guide / now / xmltv
// / playlist.m3u) are registered alongside the channels handler's
// `/api/channels/{id}` param route; chi matches the static segments with
// priority, so there is no conflict.
func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/channels/guide", h.Grid)
	r.Get("/api/channels/now", h.Now)
	r.Get("/api/channels/xmltv", h.XMLTV)
	r.Get("/api/channels/playlist.m3u", h.M3U)
	r.Get("/api/channels/{id}/guide", h.ChannelGuide)
}

func (h *Handler) repo() *repo { return &repo{db: h.DB} }

func (h *Handler) now() time.Time {
	if h.NowFunc != nil {
		return h.NowFunc()
	}
	return time.Now().UTC()
}

// defaultWindow is the guide range used when start/end are omitted.
const defaultWindow = 3 * time.Hour

// parseRange reads ?start=&end= (RFC3339). Missing start → now; missing
// end → start + defaultWindow. An unparseable value is a 400.
func (h *Handler) parseRange(r *http.Request) (time.Time, time.Time, *httperror.Error) {
	now := h.now()
	start := now
	if s := r.URL.Query().Get("start"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return time.Time{}, time.Time{}, httperror.InvalidQuery("start must be RFC3339")
		}
		start = t
	}
	end := start.Add(defaultWindow)
	if s := r.URL.Query().Get("end"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return time.Time{}, time.Time{}, httperror.InvalidQuery("end must be RFC3339")
		}
		end = t
	}
	if !end.After(start) {
		return time.Time{}, time.Time{}, httperror.InvalidQuery("end must be after start")
	}
	return start, end, nil
}

// visibleChannels returns the enabled channels (optionally category-
// filtered) the principal may read.
func (h *Handler) visibleChannels(r *http.Request, p *principal.Principal, category string) ([]ChannelMeta, error) {
	all, err := h.repo().channelsVisible(r.Context(), category)
	if err != nil {
		return nil, err
	}
	out := make([]ChannelMeta, 0, len(all))
	for _, c := range all {
		if canRead(p, c.LibraryID) {
			out = append(out, c)
		}
	}
	return out, nil
}

// Grid implements GET /api/channels/guide (AC1).
func (h *Handler) Grid(w http.ResponseWriter, r *http.Request) {
	p := principal.FromContext(r.Context())
	if p == nil {
		httperror.Write(w, r, httperror.Forbidden("", "auth required"))
		return
	}
	start, end, e := h.parseRange(r)
	if e != nil {
		httperror.Write(w, r, e)
		return
	}
	chans, err := h.visibleChannels(r, p, r.URL.Query().Get("category"))
	if err != nil {
		httperror.Write(w, r, httperror.Internal("list channels").Wrap(err))
		return
	}
	chans, lf, err := h.filter(r, p, chans, start, end)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("load parental policy").Wrap(err))
		return
	}
	ids := metaIDs(chans)
	rows, err := h.repo().programsOverlapping(r.Context(), ids, start, end)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("read programs").Wrap(err))
		return
	}
	now := h.now()
	links := h.links(r.Context(), p, rows)
	byChan := map[string][]Block{}
	for _, pr := range rows {
		byChan[pr.ChannelID] = append(byChan[pr.ChannelID], lf.block(pr, links, now))
	}
	// Filler collapse (rules tv.guide_*) defaults on (AC10); ?collapse=false|off|0 disables.
	collapse := true
	if v := r.URL.Query().Get("collapse"); v == "false" || v == "off" || v == "0" {
		collapse = false
	}
	type chanGuide struct {
		Channel ChannelHeader `json:"channel"`
		Blocks  []Block       `json:"blocks"`
	}
	var gr FillerRules
	if collapse {
		gr = loadFillerRules(r.Context(), h.DB)
	}
	out := make([]chanGuide, 0, len(chans))
	for _, c := range chans {
		blocks := byChan[c.ID]
		if collapse {
			blocks = collapseFiller(blocks, gr, c.Name, now)
		}
		if blocks == nil {
			blocks = []Block{}
		}
		out = append(out, chanGuide{Channel: toHeader(c), Blocks: blocks})
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{
		"server_time": now.UTC().Format(time.RFC3339),
		"start":       start.UTC().Format(time.RFC3339),
		"end":         end.UTC().Format(time.RFC3339),
		"channels":    out,
	})
}

// ChannelGuide implements GET /api/channels/{id}/guide (AC2) with a
// horizon_until marker.
func (h *Handler) ChannelGuide(w http.ResponseWriter, r *http.Request) {
	p := principal.FromContext(r.Context())
	if p == nil {
		httperror.Write(w, r, httperror.Forbidden("", "auth required"))
		return
	}
	id := chi.URLParam(r, "id")
	c, err := h.repo().oneChannel(r.Context(), id)
	if err != nil {
		httperror.Write(w, r, httperror.NotFound("channel "+id))
		return
	}
	if !canRead(p, c.LibraryID) {
		// not found, like an unknown id: the channel's existence does not leak
		httperror.Write(w, r, httperror.NotFound("channel "+id))
		return
	}
	start, end, e := h.parseRange(r)
	if e != nil {
		httperror.Write(w, r, e)
		return
	}
	kept, lf, err := h.filter(r, p, []ChannelMeta{c}, start, end)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("load parental policy").Wrap(err))
		return
	}
	if len(kept) == 0 {
		// a channel above the account's limit answers as one that does not exist
		httperror.Write(w, r, httperror.NotFound("channel "+id))
		return
	}
	rows, err := h.repo().programsOverlapping(r.Context(), []string{id}, start, end)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("read programs").Wrap(err))
		return
	}
	now := h.now()
	links := h.links(r.Context(), p, rows)
	blocks := make([]Block, 0, len(rows))
	for _, pr := range rows {
		blocks = append(blocks, lf.block(pr, links, now))
	}
	if v := r.URL.Query().Get("collapse"); v != "false" && v != "off" && v != "0" {
		blocks = collapseFiller(blocks, loadFillerRules(r.Context(), h.DB), c.Name, now)
	}
	resp := map[string]any{
		"server_time": now.UTC().Format(time.RFC3339),
		"channel":     toHeader(c),
		"blocks":      blocks,
	}
	if hu, ok := h.repo().horizonUntil(r.Context(), id); ok {
		resp["horizon_until"] = hu.UTC().Format(time.RFC3339)
	}
	common.WriteJSON(w, r, http.StatusOK, resp)
}

// Now implements GET /api/channels/now (AC3) — current+next per channel.
func (h *Handler) Now(w http.ResponseWriter, r *http.Request) {
	p := principal.FromContext(r.Context())
	if p == nil {
		httperror.Write(w, r, httperror.Forbidden("", "auth required"))
		return
	}
	chans, err := h.visibleChannels(r, p, r.URL.Query().Get("category"))
	if err != nil {
		httperror.Write(w, r, httperror.Internal("list channels").Wrap(err))
		return
	}
	now := h.now()
	// the current programme and the next: the next may start any time up to a day on
	chans, lf, err := h.filter(r, p, chans, now.Add(-nowLookback), now.Add(nowLookahead))
	if err != nil {
		httperror.Write(w, r, httperror.Internal("load parental policy").Wrap(err))
		return
	}
	type nowEntry struct {
		Channel ChannelHeader `json:"channel"`
		Current *Block        `json:"current"`
		Next    *Block        `json:"next"`
		// OnAir: the channel is encoding now on a streaming host (its
		// playlist is cheap to prefetch; Epic 32.9 / 34.6).
		OnAir bool `json:"on_air"`
	}
	live := h.onAir(r.Context(), now)
	// every channel's programmes first, so their links are one query
	type pair struct {
		c         ChannelMeta
		cur, next *ProgramRow
	}
	pairs := make([]pair, 0, len(chans))
	rows := make([]ProgramRow, 0, 2*len(chans))
	for _, c := range chans {
		cur, next, err := h.repo().currentAndNext(r.Context(), c.ID, now)
		if err != nil {
			continue
		}
		pairs = append(pairs, pair{c, cur, next})
		for _, pr := range []*ProgramRow{cur, next} {
			if pr != nil {
				rows = append(rows, *pr)
			}
		}
	}
	links := h.links(r.Context(), p, rows)
	out := make([]nowEntry, 0, len(pairs))
	for _, pn := range pairs {
		e := nowEntry{Channel: toHeader(pn.c), OnAir: live[strings.ToLower(pn.c.ID)]}
		if pn.cur != nil {
			b := lf.block(*pn.cur, links, now)
			e.Current = &b
		}
		if pn.next != nil {
			b := lf.block(*pn.next, links, now)
			e.Next = &b
		}
		out = append(out, e)
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{
		"server_time": now.UTC().Format(time.RFC3339),
		"channels":    out,
	})
}

// The window the parental filter judges for /now: the programme on air may have
// started long ago and the next may be far off; one the window misses is masked.
const (
	nowLookback  = 24 * time.Hour
	nowLookahead = 48 * time.Hour
)

// ChannelHeader is the channel descriptor embedded in guide payloads.
type ChannelHeader struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Name   string `json:"name"`
	Slug   string `json:"slug"`
	Logo   string `json:"logo,omitempty"`
	// LogoURL is the servable logo (GET /api/channels/{id}/logo).
	LogoURL string `json:"logo_url,omitempty"`
	// WatermarkPosition is the corner the channel's logo is burned into the
	// picture (top-right, top-left, bottom-right, bottom-left); absent when
	// the channel airs none. The TV apps keep their banner clear of it.
	WatermarkPosition string `json:"watermark_position,omitempty"`
}

func toHeader(c ChannelMeta) ChannelHeader {
	h := ChannelHeader{ID: c.ID, Number: c.Number, Name: c.Name, Slug: c.Slug, WatermarkPosition: c.Watermark}
	if c.LogoPath != nil && strings.TrimSpace(*c.LogoPath) != "" {
		// a file logo is only ever named by its URL, never its server path
		if p := strings.TrimSpace(*c.LogoPath); isURL(p) {
			h.Logo = p
		}
		h.LogoURL = "/api/channels/" + url.PathEscape(c.ID) + "/logo"
	}
	return h
}

// toBlock maps a channel_programs row to the guide payload, computing
// is_live / progress from the shared clock (AC3/AC7).
func toBlock(p ProgramRow, now time.Time) Block {
	b := Block{
		ChannelID: p.ChannelID,
		Kind:      p.Kind,
		Start:     p.StartAt.UTC().Format(time.RFC3339),
		Stop:      p.EndAt.UTC().Format(time.RFC3339),
		Title:     p.Snapshot.Title,
		SubTitle:  p.Snapshot.EpisodeTitle,
		Desc:      p.Snapshot.Description,
		Poster:    p.Snapshot.Poster,
		Genre:     p.Snapshot.Genre,
		Rating:    p.Snapshot.Rating,
		Series:    p.Snapshot.Series,
		Season:    p.Snapshot.Season,
		Episode:   p.Snapshot.Episode,

		OnAir:        p.Snapshot.OnAir,
		StripTitle:   p.Snapshot.StripTitle,
		StripSeries:  p.Snapshot.StripSeries,
		StripEpisode: p.Snapshot.StripEpisode,
		StripRef:     p.Snapshot.StripRef,
	}
	// the planner keeps no picture in the snapshot; the programme's video has
	// one (its poster or the pipeline's thumbnail), served by the videos API
	if b.Poster == "" && p.VideoID != "" {
		b.Poster = "/api/videos/" + url.PathEscape(p.VideoID) + "/poster"
	}
	if !now.Before(p.StartAt) && now.Before(p.EndAt) {
		b.IsLive = true
		b.Progress = progress(p.StartAt, p.EndAt, now)
	}
	return b
}

// progress is the fraction (0..1) of the block elapsed at `now`.
func progress(start, end, now time.Time) float64 {
	total := end.Sub(start).Seconds()
	if total <= 0 {
		return 0
	}
	f := now.Sub(start).Seconds() / total
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return f
}

// canRead mirrors the channels handler's ACL rule: admins / all-library
// principals see everything; a multi-library (nil) channel is visible to
// any authenticated user; a library-scoped one needs that library.
func canRead(p *principal.Principal, libraryID *string) bool {
	if p.AccessAllLibraries || p.IsAdmin {
		return true
	}
	if libraryID == nil {
		return true
	}
	return p.HasLibrary(*libraryID)
}

func metaIDs(cs []ChannelMeta) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.ID
	}
	return out
}
