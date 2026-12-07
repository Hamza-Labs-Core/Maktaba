package actions

// The screens (README §5.5): GET /api/plugin-screens lists the screens a person may open,
// with their path, apps and navigation entry; an admin also sees the screens of plugins that
// are off (state "off"). GET /api/plugins/{id}/screens/{screen}?lang= answers one screen@1
// document, read through shared/plugins/pluginscreen, with the words of every key it names
// in the person's language.

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginscreen"
)

// NavView is a screen's place in the navigation, its label in the person's language.
type NavView struct {
	Section string `json:"section"`
	Label   string `json:"label"`
	Text    string `json:"text"`
	Icon    string `json:"icon,omitempty"`
	Order   int    `json:"order"`
	Badge   string `json:"badge,omitempty"`
}

// ScreenView is one screen in the list.
type ScreenView struct {
	Plugin  string   `json:"plugin"`
	ID      string   `json:"id"`
	Path    string   `json:"path"`
	Apps    []string `json:"apps"`
	Role    string   `json:"role"`
	DB      string   `json:"db"`
	Version string   `json:"version"`
	State   string   `json:"state"`
	Nav     *NavView `json:"nav,omitempty"`
}

// lang is the person's language for a plugin's words: ?lang=, else Accept-Language, else en
// (as the panels read it).
func lang(r *http.Request) string {
	l := r.URL.Query().Get("lang")
	if l == "" {
		l = r.Header.Get("Accept-Language")
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(l)), "ar") {
		return "ar"
	}
	return "en"
}

func word(fp *firstparty.FirstParty, language, key string) string {
	if s := fp.Strings[language][key]; s != "" {
		return s
	}
	return fp.Strings["en"][key]
}

// sees reports whether the person is shown a screen: an admin every one (with its state),
// anyone else the screens of plugins that are on whose role they hold.
func (d *Door) sees(ctx context.Context, p *principal.Principal, fp *firstparty.FirstParty, s firstparty.Screen) (bool, error) {
	if p.IsAdmin {
		return true, nil
	}
	if d.off(fp) != "" {
		return false, nil
	}
	return d.hasRole(ctx, p, s.Role)
}

func (d *Door) listScreens(w http.ResponseWriter, r *http.Request) {
	p := signedIn(w, r)
	if p == nil {
		return
	}
	language := lang(r)
	out := []ScreenView{}
	for _, fp := range d.plugins() {
		state := "on"
		if d.off(fp) != "" {
			state = "off"
		}
		for _, s := range fp.Trusted.Screens {
			ok, err := d.sees(r.Context(), p, fp, s)
			if err != nil {
				httperror.Write(w, r, httperror.Internal("rights").Wrap(err))
				return
			}
			if !ok {
				continue
			}
			v := ScreenView{Plugin: fp.ID, ID: s.ID, Path: s.Path, Apps: s.Apps, Role: s.Role, DB: s.DB, Version: fp.Version, State: state}
			if v.DB == "" {
				v.DB = "any"
			}
			if s.Nav != nil {
				v.Nav = &NavView{Section: s.Nav.Section, Label: s.Nav.Label, Text: word(fp, language, s.Nav.Label),
					Icon: s.Nav.Icon, Order: s.Nav.Order, Badge: s.Nav.Badge}
			}
			out = append(out, v)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Plugin != out[j].Plugin {
			return out[i].Plugin < out[j].Plugin
		}
		return out[i].Path < out[j].Path
	})
	writeJSON(w, http.StatusOK, map[string]any{"screens": out})
}

// parsedScreen is a screen read through pluginscreen, once per bundle.
type parsedScreen struct {
	raw    string
	screen *pluginscreen.Screen
}

func (d *Door) parse(fp *firstparty.FirstParty, s firstparty.Screen) (*parsedScreen, error) {
	key := fp.ID + "@" + fp.Digest + "/" + s.ID
	if v, ok := d.parsed.Load(key); ok {
		return v.(*parsedScreen), nil
	}
	raw, ok := fp.Files[s.File]
	if !ok {
		return nil, &pluginscreen.Error{Code: pluginscreen.CodeBadScreen}
	}
	ctx := pluginscreen.Context{Actions: map[string]bool{}, Screens: map[string]bool{}, Params: map[string]bool{}}
	for _, a := range fp.Trusted.Actions {
		ctx.Actions[a.Name] = true
	}
	for _, x := range fp.Trusted.Screens {
		ctx.Screens[x.ID] = true
	}
	for _, part := range strings.Split(s.Path, "/") {
		if name, ok := strings.CutPrefix(part, ":"); ok {
			ctx.Params[name] = true
		}
	}
	parsed, err := pluginscreen.Parse([]byte(raw), ctx)
	if err != nil {
		return nil, err
	}
	ps := &parsedScreen{raw: raw, screen: parsed}
	d.parsed.Store(key, ps)
	return ps, nil
}

func (d *Door) screen(w http.ResponseWriter, r *http.Request) {
	p := signedIn(w, r)
	if p == nil {
		return
	}
	id, sid := chi.URLParam(r, "id"), chi.URLParam(r, "screen")
	fp := d.plugin(id)
	var s *firstparty.Screen
	if fp != nil {
		for i := range fp.Trusted.Screens {
			if fp.Trusted.Screens[i].ID == sid {
				s = &fp.Trusted.Screens[i]
			}
		}
	}
	if s == nil {
		httperror.Write(w, r, httperror.NotFound("no screen "+sid+" of "+id))
		return
	}
	state := "on"
	if reason := d.off(fp); reason != "" {
		state = "off"
		if !p.IsAdmin {
			httperror.Write(w, r, offProblem(fp, reason))
			return
		}
	}
	if ok, err := d.hasRole(r.Context(), p, s.Role); err != nil {
		httperror.Write(w, r, httperror.Internal("rights").Wrap(err))
		return
	} else if !ok {
		httperror.Write(w, r, problem(http.StatusForbidden, CodeForbidden, "screen "+sid+" needs the "+s.Role+" role"))
		return
	}
	ps, err := d.parse(fp, *s)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("the screen does not read").Wrap(err))
		return
	}
	language := lang(r)
	words := map[string]string{}
	keys := append([]string{}, ps.screen.Keys...)
	for _, name := range ps.screen.Actions() {
		if a := actionOf(fp, name); a != nil && a.Confirm != "" {
			keys = append(keys, a.Confirm)
		}
	}
	for _, k := range keys {
		words[k] = word(fp, language, k)
	}
	dir := "ltr"
	if language == "ar" {
		dir = "rtl"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin": fp.ID, "id": s.ID, "path": s.Path, "role": s.Role, "apps": s.Apps, "version": fp.Version,
		"state": state, "lang": language, "dir": dir, "document": rawJSON(ps.raw), "strings": words,
	})
}

type rawJSON string

func (r rawJSON) MarshalJSON() ([]byte, error) { return []byte(r), nil }
