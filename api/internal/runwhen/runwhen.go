// Package runwhen is when the home's background work runs (Epic 54, story 54.54): any time,
// or only while nobody is watching. One choice for every background part and one for each,
// in app_settings plugins.run_when; the pipeline's claim (engine/pace.py) reads the same key
// by the same rules.
package runwhen

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
)

// Key is the setting's app_settings key.
const Key = "plugins.run_when"

// The choices. A part with none of its own follows All.
const (
	Any   = "any"
	Quiet = "quiet"
)

// QuietAfter is how long after the last viewing the home counts as quiet.
const QuietAfter = 10 * time.Minute

// Setting is the stored choices.
type Setting struct {
	All   string            `json:"all"`
	Parts map[string]string `json:"parts"`
}

// Of is when component id's work runs.
func (s Setting) Of(id string) string {
	if c, ok := s.Parts[id]; ok {
		return c
	}
	return s.All
}

type querier interface {
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// Load reads the setting: any time when none was made.
func Load(ctx context.Context, q querier) (Setting, error) {
	s := Setting{All: Any, Parts: map[string]string{}}
	var raw []byte
	err := q.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = $1`, Key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, err
	}
	if s.All != Quiet {
		s.All = Any
	}
	if s.Parts == nil {
		s.Parts = map[string]string{}
	}
	return s, nil
}

// CanWait: the component's work may wait. It works in the background (what starts it and
// where its result goes say so), it has jobs, and it is not one that must always run.
func CanWait(c *components.Component) bool {
	return c != nil && c.Switchable && c.Response == components.ResponseBackground && len(c.Stages) > 0
}

// Watching: somebody watched a video or live TV in the last QuietAfter. The channels' own
// viewer counts cover people whose viewing is not recorded, while they watch.
func Watching(ctx context.Context, q querier, now time.Time) (bool, error) {
	var on bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM playback_state WHERE updated_at > $1)
		OR EXISTS (SELECT 1 FROM tv_watch_sessions WHERE last_seen_at > $1)
		OR EXISTS (SELECT 1 FROM channel_runtime WHERE viewer_count > 0 AND last_segment_at > $1)`,
		now.Add(-QuietAfter)).Scan(&on)
	return on, err
}

// Held are the stages of cat that start nothing new now, because somebody is watching.
func Held(ctx context.Context, q querier, cat *components.Catalog, now time.Time) (map[string]bool, error) {
	s, err := Load(ctx, q)
	if err != nil {
		return nil, err
	}
	held := map[string]bool{}
	for _, c := range cat.Components() {
		if CanWait(c) && s.Of(c.ID) == Quiet {
			for _, st := range c.Stages {
				held[st] = true
			}
		}
	}
	if len(held) == 0 {
		return nil, nil
	}
	if on, err := Watching(ctx, q, now); err != nil || !on {
		return nil, err
	}
	return held, nil
}
