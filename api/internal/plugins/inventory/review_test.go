package inventory

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
)

// Story 62.07: tv.maktaba.review's inventory, from the bundle this release embeds, lists
// its five categories (suspect words, correction rules, vocabulary, eval sets, and story
// 62.09's fix runs, the two with groups) and the action records every plugin has, in both
// languages.
func TestTheReviewPluginsInventory(t *testing.T) {
	review := firstparty.ByID("tv.maktaba.review")
	if review == nil {
		t.Fatal("tv.maktaba.review is not in the embedded bundle")
	}
	w := newWorld(t, sqliteDB(t))
	w.svc.Plugins = func() ([]*firstparty.FirstParty, error) { return []*firstparty.FirstParty{review}, nil }
	labels := map[string]string{}
	for _, lang := range []string{"en", "ar"} {
		code, out := w.do(t, "admin", "GET", "/api/plugins/tv.maktaba.review/data?lang="+lang, nil)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", lang, code, out)
		}
		var ids []string
		for _, c := range out["categories"].([]any) {
			cat := c.(map[string]any)
			ids = append(ids, cat["id"].(string))
			for _, k := range []string{"label", "what", "on_delete"} {
				if s, _ := cat[k].(string); s == "" || strings.HasPrefix(s, "data.") {
					t.Errorf("%s: %s's %s = %q", lang, cat["id"], k, s)
				}
			}
			if cat["id"] == "suspect_words" {
				labels[lang], _ = cat["label"].(string)
			}
			if got := cat["has_groups"]; got != (cat["id"] == "eval_sets" || cat["id"] == "fix_runs") {
				t.Errorf("%s: %s has_groups = %v", lang, cat["id"], got)
			}
		}
		if strings.Join(ids, ",") != "suspect_words,correction_rules,vocabulary,eval_sets,fix_runs" {
			t.Errorf("%s: categories %v", lang, ids)
		}
		var builtin []string
		for _, b := range out["builtin"].([]any) {
			builtin = append(builtin, b.(map[string]any)["id"].(string))
		}
		if !slices.Contains(builtin, "action_records") {
			t.Errorf("%s: builtin %v has no action records", lang, builtin)
		}
	}
	if labels["en"] != "Suspect words" || labels["ar"] != "الكلمات المشكوك فيها" {
		t.Errorf("the labels = %v", labels)
	}
}
