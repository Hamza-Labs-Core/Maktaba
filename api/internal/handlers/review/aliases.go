package review

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/actions"
)

// alias is one old route of the review plugin's actions.
type alias struct {
	method, path, action string
	input                func(r *http.Request) (map[string]any, *httperror.Error)
	status               int
	upload, file         bool
}

// param is a query parameter's kind.
type param struct {
	name string
	kind byte // s: text, i: an integer, b: true or false
}

// query reads the query's parameters (those set) and the path's, into an input.
func query(params []param, path ...string) func(r *http.Request) (map[string]any, *httperror.Error) {
	return func(r *http.Request) (map[string]any, *httperror.Error) {
		in := pathOf(r, path...)
		q := r.URL.Query()
		for _, p := range params {
			v := q.Get(p.name)
			if v == "" {
				continue
			}
			switch p.kind {
			case 'i':
				n, err := strconv.Atoi(v)
				if err != nil {
					return nil, httperror.InvalidQuery(p.name + " must be an integer")
				}
				in[p.name] = n
			case 'b':
				in[p.name] = v == "true"
			default:
				in[p.name] = v
			}
		}
		return in, nil
	}
}

// body reads the JSON body with the path's parameters.
func body(path ...string) func(r *http.Request) (map[string]any, *httperror.Error) {
	return func(r *http.Request) (map[string]any, *httperror.Error) {
		return actions.BodyInput(r, pathOf(r, path...))
	}
}

// pathOf reads path parameters: "id" or "id=name" (the URL's {id} as the input's name).
func pathOf(r *http.Request, path ...string) map[string]any {
	in := map[string]any{}
	for _, p := range path {
		url, name := p, p
		for i := 0; i < len(p); i++ {
			if p[i] == '=' {
				url, name = p[:i], p[i+1:]
			}
		}
		in[name] = chi.URLParam(r, url)
	}
	return in
}

// aliases are the review plugin's old routes, each one of its actions (the action names
// are the plugin manifest's, plugins/first-party/review/manifest.toml).
var aliases = []alias{
	{method: "GET", path: "/api/review/flags", action: "flags.list", input: query([]param{
		{"status", 's'}, {"library", 's'}, {"video", 's'}, {"language", 's'}, {"reason", 's'}, {"kind", 's'},
		{"show_locked", 'b'}, {"limit", 'i'}, {"cursor", 's'}})},
	{method: "GET", path: "/api/review/flags/{id}", action: "flags.get", input: query(nil, "id")},
	{method: "GET", path: "/api/review/flags/{id}/clip", action: "flags.clip", input: query(nil, "id")},
	{method: "POST", path: "/api/review/flags/{id}/resolve", action: "flags.resolve", input: body("id")},
	{method: "GET", path: "/api/review/summary", action: "summary", input: query([]param{{"library", 's'}})},
	{method: "GET", path: "/api/review/corrections/export", action: "corrections.export",
		input: query([]param{{"library", 's'}}), file: true},
	{method: "GET", path: "/api/review/eval-sets", action: "eval.sets"},
	{method: "POST", path: "/api/review/eval-sets", action: "eval.create", input: body(), status: http.StatusCreated},
	{method: "GET", path: "/api/review/eval-sets/{id}/items", action: "eval.items",
		input: query([]param{{"status", 's'}, {"limit", 'i'}}, "id=set")},
	{method: "POST", path: "/api/review/eval-sets/{id}/items/{itemId}/verify", action: "eval.verify",
		input: body("id=set", "itemId=item")},
	{method: "POST", path: "/api/review/eval-sets/{id}/items/{itemId}/undo", action: "eval.undo",
		input: body("id=set", "itemId=item")},
	{method: "POST", path: "/api/review/similar/search", action: "similar.search", input: body()},
	{method: "POST", path: "/api/review/similar/apply", action: "similar.apply", input: body()},
	{method: "GET", path: "/api/review/rules", action: "rules.list", input: query([]param{
		{"scope", 's'}, {"language", 's'}, {"action", 's'}, {"enabled", 's'}, {"q", 's'}})},
	{method: "POST", path: "/api/review/rules", action: "rules.create", input: body(), status: http.StatusCreated},
	{method: "PUT", path: "/api/review/rules/{id}", action: "rules.update", input: body("id")},
	{method: "DELETE", path: "/api/review/rules/{id}", action: "rules.delete", input: query(nil, "id")},
	{method: "GET", path: "/api/libraries/{id}/word-review", action: "settings.get", input: query(nil, "id=library")},
	{method: "PUT", path: "/api/libraries/{id}/word-review", action: "settings.put", input: body("id=library")},
	{method: "GET", path: "/api/vocabulary", action: "vocabulary.list", input: query([]param{
		{"q", 's'}, {"kind", 's'}, {"language", 's'}, {"scope", 's'}, {"library", 's'}})},
	{method: "POST", path: "/api/vocabulary", action: "vocabulary.add", input: body(), status: http.StatusCreated},
	{method: "PUT", path: "/api/vocabulary/{id}", action: "vocabulary.edit", input: body("id")},
	{method: "DELETE", path: "/api/vocabulary/{id}", action: "vocabulary.delete", input: query(nil, "id")},
	{method: "POST", path: "/api/vocabulary/import", action: "vocabulary.import",
		input: query([]param{{"scope", 's'}, {"library", 's'}}), upload: true},
	{method: "GET", path: "/api/vocabulary/export", action: "vocabulary.export", file: true},
}
