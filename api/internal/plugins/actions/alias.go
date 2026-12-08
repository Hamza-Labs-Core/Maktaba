package actions

// Aliases (Epic 62 story 62.08): an old route of a feature that became a plugin's screens
// (the review routes /api/review/*, /api/vocabulary, /api/libraries/{id}/word-review),
// kept for the Remote apps as an alias of one of the plugin's actions. The alias reads the
// old request into the action's input and runs it through the same checks as the action
// (signed in, the plugin on, the role, the input, the libraries) and the same audit; it
// answers the op's result with the old route's status, a file as the old route streamed it.

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

// MaxAliasBody is the most an old route's JSON body may be: the old routes read bodies a
// screen's 64 KiB would refuse (Fix checked's 500 matches).
const MaxAliasBody = 1 << 20

// Alias is one old route of an action.
type Alias struct {
	Plugin string
	Action string
	// Input reads the old request (its path, query and body) into the action's input.
	Input func(r *http.Request) (map[string]any, *httperror.Error)
	// Status is the answer's status when the action ran (0: 200).
	Status int
	// Upload: the request's body is the file the op reads (its upload_id), at most
	// MaxUpload.
	Upload bool
	// File: the op answers a file, which the alias streams instead of a download URL.
	File bool
}

// aliasCall is what an alias gives runHost: the file its body is, and where the file its
// op makes goes.
type aliasCall struct {
	upload []byte
	file   *download
	stream bool
}

// Alias serves an old route as its action.
func (d *Door) Alias(al Alias) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d.init()
		ctx := r.Context()
		p := signedIn(w, r)
		if p == nil {
			return
		}
		fp := d.plugin(al.Plugin)
		if fp == nil {
			httperror.Write(w, r, httperror.NotFound("no plugin "+al.Plugin))
			return
		}
		a := actionOf(fp, al.Action)
		if a == nil {
			httperror.Write(w, r, problem(http.StatusNotFound, CodeUnknown, "no action "+al.Action+" of "+al.Plugin))
			return
		}
		if reason := d.off(fp); reason != "" {
			httperror.Write(w, r, offProblem(fp, reason))
			return
		}
		if ref := d.allowed(ctx, p, a); ref != nil {
			httperror.Write(w, r, ref)
			return
		}
		call := &aliasCall{stream: al.File}
		if al.Upload {
			b, err := io.ReadAll(io.LimitReader(r.Body, MaxUpload))
			if err != nil {
				httperror.Write(w, r, problem(http.StatusUnprocessableEntity, CodeUploadInvalid, "the file did not arrive"))
				return
			}
			call.upload = b
		}
		input := map[string]any{}
		if al.Input != nil {
			in, ref := al.Input(r)
			if ref != nil {
				httperror.Write(w, r, ref)
				return
			}
			input = in
		}
		if al.Upload {
			input["upload_id"] = "body"
		}
		body, err := json.Marshal(input)
		if err != nil || len(body) > MaxAliasBody {
			httperror.Write(w, r, problem(http.StatusRequestEntityTooLarge, CodeInvalid, "the body is larger than 1 MiB"))
			return
		}
		ans, ref := d.run(r, p, fp, a, body, call)
		if ref != nil {
			httperror.Write(w, r, ref)
			return
		}
		if al.File {
			f := call.file
			if f == nil {
				httperror.Write(w, r, httperror.Internal("the op made no file"))
				return
			}
			h := w.Header()
			h.Set("Content-Type", f.contentType)
			h.Set("Content-Length", strconv.Itoa(len(f.body)))
			h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.name}))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(f.body)
			return
		}
		status := al.Status
		if status == 0 {
			status = http.StatusOK
		}
		writeJSON(w, status, ans.Result)
	}
}

// BodyInput reads the old request's JSON body, adding the path's and query's values (they
// win over the body's).
func BodyInput(r *http.Request, extra map[string]any) (map[string]any, *httperror.Error) {
	in := map[string]any{}
	b, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, MaxAliasBody))
	if err != nil {
		return nil, problem(http.StatusRequestEntityTooLarge, CodeInvalid, "the body is larger than 1 MiB")
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &in); err != nil || in == nil {
			return nil, httperror.BadRequest("a JSON body").With("code", "bad_body")
		}
	}
	for k, v := range extra {
		in[k] = v
	}
	return in, nil
}
