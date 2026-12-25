package actions

// Postgres only (Epic 62 README §8.5, story 62.08): a screen or an action marked
// db = "postgres" (Find Similar, Fix everywhere, fix runs) needs what only Postgres has. On
// a SQLite home GET /api/plugin-screens leaves such a screen out, opening it answers
// 409 plugin_action_needs_postgres as such an action does, and a screen document leaves
// out the buttons bound to such an action, and its fix buttons (the app's Fix everywhere
// dialog, which calls fix.preview and fix.start) when those cannot run here or the plugin
// has none yet.

import (
	"encoding/json"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

// DBPostgres is the db of a screen or an action that needs Postgres.
const DBPostgres = "postgres"

// sqlite reports whether the home is a SQLite one.
func (d *Door) sqlite() bool {
	if d.SQLite != nil {
		return d.SQLite()
	}
	return store.IsSQLite(d.DB)
}

// runs reports whether an action of the plugin can run on this home.
func (d *Door) runs(fp *firstparty.FirstParty, name string) bool {
	a := actionOf(fp, name)
	return a != nil && (a.DB != DBPostgres || !d.sqlite())
}

// fixes reports whether the plugin's fix buttons can open the Fix everywhere dialog here:
// it has fix.start (story 62.09), and neither it nor fix.preview needs what the home lacks.
func (d *Door) fixes(fp *firstparty.FirstParty) bool {
	return d.runs(fp, FixStart) && (actionOf(fp, FixPreview) == nil || d.runs(fp, FixPreview))
}

// shown is a screen document without the buttons this home cannot run (the document as it
// is when it has none).
func (d *Door) shown(fp *firstparty.FirstParty, raw string) string {
	fixes := d.fixes(fp)
	drop := func(b map[string]any) bool {
		if _, ok := b["fix"]; ok {
			return !fixes
		}
		if name, ok := b["action"].(string); ok {
			return !d.runs(fp, name)
		}
		return false
	}
	var doc map[string]any
	if json.Unmarshal([]byte(raw), &doc) != nil {
		return raw
	}
	blocks, _ := doc["blocks"].([]any)
	changed := false
	for _, x := range blocks {
		block, ok := x.(map[string]any)
		if !ok {
			continue
		}
		if list, ok := block["buttons"].([]any); ok {
			kept := make([]any, 0, len(list))
			for _, y := range list {
				if b, ok := y.(map[string]any); ok && drop(b) {
					changed = true
					continue
				}
				kept = append(kept, y)
			}
			block["buttons"] = kept
		}
		if b, ok := block["submit"].(map[string]any); ok && drop(b) {
			delete(block, "submit")
			changed = true
		}
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return raw
	}
	return string(out)
}
