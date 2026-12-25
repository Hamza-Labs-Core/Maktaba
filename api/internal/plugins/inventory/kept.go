package inventory

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

// CodeItemised refuses a purge of a plugin: removing a plugin never deletes its data, which
// is deleted item by item on its data page (story 62.06 §4).
const CodeItemised = "plugin_delete_itemised"

// DataPage is the web path of a plugin's data page.
func DataPage(id string) string { return "/settings/plugins/" + url.PathEscape(id) + "/data" }

// ItemisedRefusal is 409 plugin_delete_itemised for plugin id, naming its data page.
func ItemisedRefusal(id string) *httperror.Error {
	return problem(http.StatusConflict, CodeItemised,
		"removing "+id+" never deletes its data: see and delete it item by item on its data page, "+DataPage(id)).
		With("plugin", id).With("data_page", DataPage(id))
}

// checkBuiltinGroup answers why a built-in item cannot be asked for ("" when it can).
func checkBuiltinGroup(it Item) string {
	if it.Group == nil {
		return ""
	}
	g := *it.Group
	ok := false
	switch it.Category {
	case StoredData:
		if kind, found := strings.CutPrefix(g, GroupKindPfx); found {
			ok = kindRe.MatchString(kind)
		} else if rest, found := strings.CutPrefix(g, GroupKeyPfx); found {
			kind, key, cut := strings.Cut(rest, ":")
			ok = cut && kindRe.MatchString(kind) && key != "" && len(key) <= 200
		}
	case Suggestions:
		ok = g == GroupOpen || g == GroupDecided
	case Writes:
		ok = g == GroupUndone || g == GroupChanged
	case Files:
		ok = g == GroupUnused
	}
	if !ok {
		return "category " + it.Category + " has no group " + g
	}
	return ""
}

var kindRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// KeptPlugin is a plugin that is removed and left data.
type KeptPlugin struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// keptList is GET /api/plugins/data-kept: the plugins Settings → Plugins lists under
// Removed, data kept (story 62.06 §4).
func (s *Service) keptList(w http.ResponseWriter, r *http.Request) {
	ids, err := s.kept(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	lang := langOf(r)
	out := make([]KeptPlugin, 0, len(ids))
	for _, id := range ids {
		k := KeptPlugin{ID: id, Label: id}
		if fp := s.plugin(id); fp != nil {
			if strs, ok := fp.Manifest["strings"].(map[string]any); ok {
				if key, _ := strs["name"].(string); key != "" {
					k.Label = word(fp, lang, key)
				}
			}
		} else if s.Label != nil {
			if l := s.Label(r.Context(), id, lang); l != "" {
				k.Label = l
			}
		}
		out = append(out, k)
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugins": out})
}

// ClearData is the confirm of a preview of the plugin's stored data, which a rollback to a
// version that cannot read it clears (story 62.06 §4).
type ClearData struct {
	DeletionID string `json:"deletion_id"`
	Token      string `json:"token"`
}

// ErrClearToken is a rollback's clear without a good confirm: no preview of the whole stored
// data, another plugin's, not previewed, past its 10 minutes, or the wrong token.
var ErrClearToken = errors.New(CodeToken)

// ClearForRollback deletes the plugin's stored data in tx, the rollback's own transaction,
// on the confirm of a preview of exactly that (one item, stored_data, no group). The
// deletion row ends done with what it deleted, and one plugin.data_delete.finished audit
// row says so. It answers how many rows it deleted.
func ClearForRollback(ctx context.Context, tx *sql.Tx, plugin string, c *ClearData, now time.Time) (int64, error) {
	if c == nil || c.Token == "" {
		return 0, ErrClearToken
	}
	if _, err := uuid.Parse(c.DeletionID); err != nil {
		return 0, ErrClearToken
	}
	var state, items, by string
	var hash sql.NullString
	var prev nullTime
	err := tx.QueryRowContext(ctx, `SELECT state, items, token_hash, previewed_at, CAST(requested_by AS text)
		FROM plugin_data_deletions WHERE id = $1 AND plugin_id = $2`, c.DeletionID, plugin).Scan(&state, &items, &hash, &prev, &by)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrClearToken
	}
	if err != nil {
		return 0, err
	}
	var its []Item
	_ = json.Unmarshal([]byte(items), &its)
	if state != StatePreviewed || len(its) != 1 || its[0].Category != StoredData || its[0].Group != nil ||
		!hash.Valid || prev.ptr() == nil || now.Sub(*prev.ptr()) > TokenTTL ||
		subtle.ConstantTimeCompare([]byte(hashToken(c.Token)), []byte(hash.String)) != 1 {
		return 0, ErrClearToken
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM plugin_data WHERE plugin_id = $1`, plugin)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	deleted, _ := json.Marshal(map[string]map[string]int64{StoredData: {"plugin_data": n}})
	if _, err := tx.ExecContext(ctx, `UPDATE plugin_data_deletions SET state = 'done', deleted = $2, confirmed_at = $3,
		finished_at = $3 WHERE id = $1`, c.DeletionID, string(deleted), now.UTC()); err != nil {
		return 0, err
	}
	payload, _ := json.Marshal(map[string]any{"deletion_id": c.DeletionID, "state": StateDone, "items": its,
		"deleted": json.RawMessage(deleted), "by": "rollback"})
	// the requester, while the account exists (audit_log.actor_user_id -> users)
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_log (category, action, actor_user_id, actor_source, target_kind,
		target_id, payload) VALUES ('data', 'plugin.data_delete.finished', (SELECT id FROM users WHERE CAST(id AS text) = $1),
		'admin', 'plugin', $2, $3)`, by, plugin, string(payload)); err != nil {
		return 0, err
	}
	return n, nil
}
