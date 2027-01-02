package guide

// Where a programme leads in the library: its video, that video's series and its
// library. The guide's details and the apps' programme sheets open those pages.

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/parental"
)

// videoLink is a video's place in the library.
type videoLink struct {
	LibraryID   string
	LibraryName string
	// SeriesID is "" for a video in no series.
	SeriesID string
}

// videoLinks is the links of one read, by video id. It holds only the videos the
// caller may read, so a video that is not in it is never named in the answer.
type videoLinks map[string]videoLink

// links resolves the videos of rows for p in one query. Without an answer (a failed
// read) there is no library to check p against, so nothing is linked and the guide
// still shows.
func (h *Handler) links(ctx context.Context, p *principal.Principal, rows []ProgramRow) videoLinks {
	seen := map[string]bool{}
	ids := []string{}
	for _, r := range rows {
		if r.VideoID != "" && !isFiller(r.Kind) && !seen[r.VideoID] {
			seen[r.VideoID] = true
			ids = append(ids, r.VideoID)
		}
	}
	all, err := h.repo().videoLinks(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "guide: programme links unavailable", "err", err, "event", "guide_links_error")
		return nil
	}
	for id, l := range all {
		if !canRead(p, &l.LibraryID) {
			delete(all, id)
		}
	}
	return all
}

// add puts the row's links on its block. The caller has already judged the programme
// permitted (liveFilter.block); filler leads nowhere.
func (ls videoLinks) add(b *Block, r ProgramRow) {
	l, ok := ls[r.VideoID]
	if !ok || b.Restricted || isFiller(r.Kind) {
		return
	}
	b.VideoID, b.SeriesID = r.VideoID, l.SeriesID
	b.LibraryID, b.LibraryName = l.LibraryID, l.LibraryName
}

// maxLinkIDs bounds one statement's placeholders (SQLite takes 32766, Postgres 65535).
// A window of a few hours is far below it.
const maxLinkIDs = 30000

// videoLinks reads the library and series of the given videos. A removed video is
// not in the answer (its page is gone), nor one the account's parental limit hides
// even though the programme's own rating lets it through: its page would refuse.
func (rp *repo) videoLinks(ctx context.Context, ids []string) (videoLinks, error) {
	out := videoLinks{}
	for len(ids) > 0 {
		n := min(len(ids), maxLinkIDs)
		if err := rp.readVideoLinks(ctx, ids[:n], out); err != nil {
			return nil, err
		}
		ids = ids[n:]
	}
	return out, nil
}

func (rp *repo) readVideoLinks(ctx context.Context, ids []string, out videoLinks) error {
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i], args[i] = "$"+itoa(i+1), id
	}
	rows, err := rp.db.QueryContext(ctx, `
		SELECT v.id, v.library_id, l.name, se.series_id
		FROM videos v
		JOIN libraries l ON l.id = v.library_id
		LEFT JOIN series_episodes se ON se.video_id = v.id
		WHERE v.deleted_at IS NULL AND v.id IN (`+strings.Join(ph, ",")+`)`+parental.Where(ctx, "v"), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var l videoLink
		var series sql.NullString
		if err := rows.Scan(&id, &l.LibraryID, &l.LibraryName, &series); err != nil {
			return err
		}
		l.SeriesID = series.String
		out[id] = l
	}
	return rows.Err()
}
