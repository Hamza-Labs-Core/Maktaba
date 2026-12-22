package plugins

// Maktaba's own plugins from the store (stories 54.45 §3, 54.46): installing one downloads
// and checks its package (the supervisor's fppackage.CheckStore) and turns its component's
// want from absent to installed, exactly as taking it back from the release does. There is
// no plugin_installs row, no plugin.<id> component and no grant: its rights are its
// manifest's, its switch its component's. What is kept beside that is where it came from,
// one app_settings row per plugin.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	svc "github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
)

// StorePackageKey starts the app_settings key of a Maktaba plugin's store package.
const StorePackageKey = "plugins.package."

// StorePackage is the package a Maktaba plugin was last installed from the store with.
type StorePackage struct {
	Version        string     `json:"version"`
	Digest         string     `json:"digest"`
	Path           string     `json:"path"`
	ReviewLevel    string     `json:"review_level"`
	DeveloperKeyID string     `json:"developer_key_id"`
	ReviewedAt     *time.Time `json:"reviewed_at,omitempty"`
	InstalledAt    time.Time  `json:"installed_at"`
	By             string     `json:"by"`
}

// IsBundled says whether this release carries a Maktaba plugin, so that it can be taken back
// without the store.
func (l *Lifecycle) IsBundled(id string) bool { return l.Bundled == nil || l.Bundled(id) }

// storePackages are the store packages kept, by plugin.
func (l *Lifecycle) storePackages(ctx context.Context) (map[string]StorePackage, error) {
	out := map[string]StorePackage{}
	if l.DB == nil {
		return out, nil
	}
	err := l.each(ctx, `SELECT substr(key, length($1) + 1), value FROM app_settings WHERE left(key, length($1)) = $1`,
		StorePackageKey, func(scan func(...any) error) error {
			var id string
			var raw []byte
			if err := scan(&id, &raw); err != nil {
				return err
			}
			var p StorePackage
			if json.Unmarshal(raw, &p) == nil {
				out[id] = p
			}
			return nil
		})
	return out, err
}

// PublishedInstalled are the Maktaba plugins this home has (its component's want is not
// absent), each at this server's version: Browse marks them installed.
func (l *Lifecycle) PublishedInstalled(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	if l.Components == nil {
		return out, nil
	}
	lv, err := l.Components.List(ctx)
	if err != nil {
		return nil, err
	}
	want := map[string]string{}
	for _, c := range lv.Components {
		want[c.ID] = c.Want
	}
	for _, fp := range published() {
		if w := want[fp.Trusted.Component]; w != "" && w != components.WantAbsent {
			out[fp.ID] = l.publishedVersion(fp)
		}
	}
	return out, nil
}

// InstallPublished installs a Maktaba plugin from its store package. The package is checked
// and placed first, so a refused one changes nothing; then its component's want goes from
// absent to installed (a plugin that is here keeps its want) in one transaction with what is
// kept of the package and the audit, so a failure leaves neither; then it is enabled when
// asked. A refusal to turn it on leaves it installed, and is answered (EnableError).
func (l *Lifecycle) InstallPublished(ctx context.Context, req InstallRequest, actor svc.Actor) (*InstallResult, error) {
	if l.Sup == nil {
		return nil, problem(http.StatusServiceUnavailable, CodeNoSupervisor, "this server runs under no supervisor")
	}
	in, err := l.Sup.InstallMaktaba(ctx, req.Package)
	if err != nil {
		return nil, err
	}
	kept := false
	defer func() {
		if !kept {
			l.dropFailed(context.WithoutCancel(ctx), in)
		}
	}()
	if !IsPublished(in.PluginID) || (req.ExpectID != "" && in.PluginID != req.ExpectID) {
		return nil, problem(http.StatusBadRequest, CodeWrongPackage, "the package is %s, not %s", in.PluginID, req.ExpectID)
	}
	if l.Revoked != nil {
		if reason, revoked := l.Revoked(in.PluginID, in.Version, in.DeveloperKeyID); revoked {
			p := problem(http.StatusConflict, CodeRevoked, "the plugin store withdrew %s %s", in.PluginID, in.Version)
			p.Params = map[string]any{"reason": reason}
			return nil, p
		}
	}
	cid := ComponentOf(in.PluginID)
	cur, err := l.Components.Show(ctx, cid)
	if err != nil {
		return nil, err
	}
	res := &InstallResult{PluginID: in.PluginID, Version: in.Version}
	r := svc.Request{With: func(ctx context.Context, tx *sql.Tx) error { return keepPackage(ctx, tx, in, cid, actor) }}
	if cur.Want == components.WantAbsent {
		r.Changes = []svc.Change{{ID: cid, Want: components.WantInstalled}}
	} else {
		res.Already = in.Already
		res.Updated = !in.Already
		res.Enabled = cur.Want == components.WantEnabled
	}
	if _, err := l.Components.Apply(ctx, r, actor); err != nil {
		return nil, err
	}
	kept = true
	if req.Enable && !res.Enabled {
		if err := l.want(ctx, cid, components.WantEnabled, actor); err != nil {
			res.notEnabled(err)
		} else {
			res.Enabled = true
		}
	}
	return res, nil
}

// keepPackage writes which package a Maktaba plugin came in, and the install's audit row.
func keepPackage(ctx context.Context, tx *sql.Tx, in *Installed, cid string, actor svc.Actor) error {
	raw, err := json.Marshal(StorePackage{Version: in.Version, Digest: in.Digest, Path: in.Path, ReviewLevel: in.ReviewLevel,
		DeveloperKeyID: in.DeveloperKeyID, ReviewedAt: in.ReviewedAt, InstalledAt: time.Now().UTC(), By: actor.By})
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, StorePackageKey+in.PluginID, string(raw)); err != nil {
		return err
	}
	return audit(ctx, tx, "plugin.install", cid, actor, nil, map[string]any{"plugin": in.PluginID, "version": in.Version,
		"digest": in.Digest, "review_level": in.ReviewLevel, "developer_key_id": in.DeveloperKeyID, "source": SourceStore}, nil)
}

// dropFailed takes back the files of an install that failed. A package this one replaced is
// gone with them, so its row goes too; one that was here already and is recorded stays.
func (l *Lifecycle) dropFailed(ctx context.Context, in *Installed) {
	key := StorePackageKey + in.PluginID
	if in.Already {
		var one int
		if err := l.DB.QueryRowContext(ctx, `SELECT 1 FROM app_settings WHERE key = $1`, key).Scan(&one); !errors.Is(err, sql.ErrNoRows) {
			return
		}
	} else if _, err := l.DB.ExecContext(ctx, `DELETE FROM app_settings WHERE key = $1`, key); err != nil {
		l.logger().WarnContext(ctx, "plugins: the package of a failed install is still recorded", "event", "plugin_package_left", "plugin", in.PluginID, "err", err)
	}
	l.removePackageFiles(ctx, in.PluginID)
}

// notEnabled is why "Install and turn on" left the plugin off: the refusal's code, and for a
// conflict what is in the way.
func (r *InstallResult) notEnabled(err error) {
	r.EnableError = err.Error()
	if ref, ok := svc.AsRefusal(err); ok {
		r.EnableError = ref.Code
		for _, id := range ref.Conflicts {
			r.EnableConflicts = append(r.EnableConflicts, NameComponent(id, ""))
		}
	}
}

func (l *Lifecycle) want(ctx context.Context, cid, want string, actor svc.Actor) error {
	_, err := l.Components.Apply(ctx, svc.Request{Changes: []svc.Change{{ID: cid, Want: want}}}, actor)
	return err
}

// DropStorePackage forgets a Maktaba plugin's store package once it is removed, or taken
// back from the release: its row and its files. A plugin with none is left alone. The files
// are never run, so they go at once, and a failure to delete them is only logged: the next
// install replaces them.
func (l *Lifecycle) DropStorePackage(ctx context.Context, id string) error {
	var one int
	err := l.DB.QueryRowContext(ctx, `DELETE FROM app_settings WHERE key = $1 RETURNING 1`, StorePackageKey+id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	l.removePackageFiles(ctx, id)
	return nil
}

func (l *Lifecycle) removePackageFiles(ctx context.Context, id string) {
	if l.Sup == nil {
		return
	}
	if err := l.Sup.RemoveMaktaba(ctx, id); err != nil {
		l.logger().WarnContext(ctx, "plugins: a store package's files are left", "event", "plugin_package_left", "plugin", id, "err", err)
	}
}
