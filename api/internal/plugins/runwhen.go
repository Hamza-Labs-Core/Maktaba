package plugins

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	svc "github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/runwhen"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
)

// CodeRunWhen refuses a choice that is not one, or a part that never waits.
const CodeRunWhen = "plugin_run_when_invalid"

// RunWhen is GET /api/plugins/run-when: when the background work runs (story 54.54).
type RunWhen struct {
	All string `json:"all"`
	// Watching: somebody is, so what waits for a quiet home is waiting now.
	Watching bool          `json:"watching"`
	Parts    []RunWhenPart `json:"parts"`
}

// RunWhenPart is one background part. Choice is its own ("all": it follows the one for
// all). Its words are TitleKey's, or Names for an installed plugin.
type RunWhenPart struct {
	ID       string            `json:"id"`
	TitleKey string            `json:"title_key"`
	Names    map[string]string `json:"names,omitempty"`
	Choice   string            `json:"choice"`
	Starts   []string          `json:"starts"`
	Gives    []string          `json:"gives"`
}

// followAll is the choice of a part that has none of its own.
const followAll = "all"

// RunWhen answers the choices and the parts they are for.
func (l *Lifecycle) RunWhen(ctx context.Context) (*RunWhen, error) {
	s, err := runwhen.Load(ctx, l.DB)
	if err != nil {
		return nil, err
	}
	out := &RunWhen{All: s.All, Parts: []RunWhenPart{}}
	if out.Watching, err = runwhen.Watching(ctx, l.DB, time.Now()); err != nil {
		return nil, err
	}
	for _, c := range components.Live().Components() {
		if !runwhen.CanWait(c) {
			continue
		}
		p := RunWhenPart{ID: c.ID, TitleKey: c.TitleKey, Choice: followAll, Starts: c.Starts, Gives: c.Gives}
		if own, ok := s.Parts[c.ID]; ok {
			p.Choice = own
		}
		if components.IsPlugin(c.ID) {
			p.Names = l.Names(c.ID)["name"]
		}
		out.Parts = append(out.Parts, p)
	}
	return out, nil
}

// SetRunWhen saves one choice, audited: part's ("" is the one for all). "all" takes a
// part's own choice away.
func (l *Lifecycle) SetRunWhen(ctx context.Context, part, choice string, actor svc.Actor) error {
	valid := choice == runwhen.Any || choice == runwhen.Quiet || (part != "" && choice == followAll)
	if part != "" {
		c, ok := components.Live().Get(part)
		valid = valid && ok && runwhen.CanWait(c)
	}
	if !valid {
		return problem(http.StatusUnprocessableEntity, CodeRunWhen, "%q is not when %q can run", choice, part)
	}
	tx, err := l.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// one row to lock, so that two admins' choices are both kept
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_settings (key, value) VALUES ($1, '{"all":"any","parts":{}}')
		ON CONFLICT (key) DO UPDATE SET updated_at = now()`, runwhen.Key); err != nil {
		return err
	}
	s, err := runwhen.Load(ctx, tx)
	if err != nil {
		return err
	}
	before := s.All
	target := runwhen.Key
	switch {
	case part == "":
		s.All = choice
	default:
		target = part
		before = followAll
		if own, ok := s.Parts[part]; ok {
			before = own
		}
		if choice == followAll {
			delete(s.Parts, part)
		} else {
			s.Parts[part] = choice
		}
	}
	if before == choice {
		return nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE app_settings SET value = $2, updated_at = now() WHERE key = $1`, runwhen.Key, string(b)); err != nil {
		return err
	}
	if err := audit(ctx, tx, "plugin.run_when", target, actor, before, choice, nil); err != nil {
		return err
	}
	return tx.Commit()
}
