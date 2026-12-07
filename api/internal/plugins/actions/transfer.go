package actions

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

// mayUse: the plugin exists and is on, and the person holds the role of one of its actions
// (an upload is only ever read by one of them).
func (d *Door) mayUse(w http.ResponseWriter, r *http.Request) (string, bool) {
	p := signedIn(w, r)
	if p == nil {
		return "", false
	}
	id := chi.URLParam(r, "id")
	fp := d.plugin(id)
	if fp == nil || len(fp.Trusted.Actions) == 0 {
		httperror.Write(w, r, httperror.NotFound("no plugin "+id+" with actions"))
		return "", false
	}
	if reason := d.off(fp); reason != "" {
		httperror.Write(w, r, offProblem(fp, reason))
		return "", false
	}
	for _, a := range fp.Trusted.Actions {
		ok, err := d.hasRole(r.Context(), p, a.Role)
		if err != nil {
			httperror.Write(w, r, httperror.Internal("rights").Wrap(err))
			return "", false
		}
		if ok {
			return fp.ID, true
		}
	}
	httperror.Write(w, r, problem(http.StatusForbidden, CodeForbidden, "none of "+id+"'s actions is yours to run"))
	return "", false
}

// upload: one text/csv file of at most 8 MiB, as the part "file" of a multipart form.
func (d *Door) upload(w http.ResponseWriter, r *http.Request) {
	plugin, ok := d.mayUse(w, r)
	if !ok {
		return
	}
	p := signedIn(w, r)
	invalid := func(detail string) {
		httperror.Write(w, r, problem(http.StatusUnprocessableEntity, CodeUploadInvalid, detail))
	}
	if d.DataDir == "" {
		httperror.Write(w, r, (&httperror.Error{Type: httperror.TypeUnavailable, Title: "unavailable",
			Status: http.StatusServiceUnavailable, Detail: "this home keeps no uploads"}).With("code", "unavailable"))
		return
	}
	// the form's own headers on top of the file
	r.Body = http.MaxBytesReader(w, r.Body, MaxUpload+64<<10)
	mr, err := r.MultipartReader()
	if err != nil {
		invalid("send a multipart form with the file as the part named file")
		return
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			invalid("no part named file")
			return
		}
		if err != nil {
			invalid("the file is larger than 8 MiB, or the form is broken")
			return
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		ct, _, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if ct != "text/csv" {
			invalid("the file is " + ct + ", not text/csv")
			return
		}
		body, err := io.ReadAll(io.LimitReader(part, MaxUpload+1))
		if err != nil || len(body) > MaxUpload {
			invalid("the file is larger than 8 MiB")
			return
		}
		now := d.now()
		id, err := d.files.keep(d.DataDir, p.UserID, plugin, body, now)
		if err != nil {
			httperror.Write(w, r, httperror.Internal("the upload was not kept").Wrap(err))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"upload_id": id,
			"expires_at": now.Add(UploadTTL).UTC().Format(time.RFC3339)})
		return
	}
}

// download serves a file an action made: the person's own, once, within 5 minutes; 404
// otherwise.
func (d *Door) download(w http.ResponseWriter, r *http.Request) {
	p := signedIn(w, r)
	if p == nil {
		return
	}
	token := chi.URLParam(r, "token")
	if !idRe.MatchString(token) {
		httperror.Write(w, r, httperror.NotFound("no such download"))
		return
	}
	f, ok := d.files.fetch(token, p.UserID, chi.URLParam(r, "id"), d.now())
	if !ok {
		httperror.Write(w, r, httperror.NotFound("no such download: it expired, was used, or is another person's"))
		return
	}
	h := w.Header()
	h.Set("Content-Type", f.contentType)
	h.Set("Content-Length", strconv.Itoa(len(f.body)))
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.name}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.body)
}
