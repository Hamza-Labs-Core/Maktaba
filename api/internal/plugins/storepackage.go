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
// absent to installed (a plugin that is here keeps its want), and to enabled when asked. A
// refusal to turn it on leaves it installed, and is answered (EnableError).
func (l *Lifecycle) InstallPublished(ctx context.Context, req InstallRequest, actor svc.Actor) (*InstallResult, error) {
	if l.Sup == nil {
		return nil, problem(http.StatusServiceUnavailable, CodeNoSupervisor, "this server runs under no supervisor")
	}
	in, err := l.Sup.InstallMaktaba(ctx, req.Package)
	if err != nil {
		return nil, err
	}
	ok := in.Already
	defer func() {
		if !ok {
			c := context.WithoutCancel(ctx)
			_, _ = l.DB.ExecContext(c, `DELETE FROM app_settings WHERE key = $1`, StorePackageKey+in.PluginID)
			l.removePackageFiles(c, in.PluginID)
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
	if cur.Want == components.WantAbsent {
		if err := l.want(ctx, cid, components.WantInstalled, actor); err != nil {
			return nil, err
		}
	} else {
		res.Already = in.Already
		res.Updated = !in.Already
		res.Enabled = cur.Want == components.WantEnabled
	}
	ok = true
	raw, err := json.Marshal(StorePackage{Version: in.Version, Digest: in.Digest, Path: in.Path, ReviewLevel: in.ReviewLevel,
		DeveloperKeyID: in.DeveloperKeyID, ReviewedAt: in.ReviewedAt, InstalledAt: time.Now().UTC(), By: actor.By})
	if err != nil {
		return nil, err
	}
	tx, err := l.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, StorePackageKey+in.PluginID, string(raw)); err != nil {
		return nil, err
	}
	if err := audit(ctx, tx, "plugin.install", cid, actor, nil, map[string]any{"plugin": in.PluginID, "version": in.Version,
		"digest": in.Digest, "review_level": in.ReviewLevel, "developer_key_id": in.DeveloperKeyID, "source": SourceStore}, nil); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if req.Enable && !res.Enabled {
		if err := l.want(ctx, cid, components.WantEnabled, actor); err != nil {
			res.EnableError = err.Error()
			var ref *svc.Refusal
			if errors.As(err, &ref) {
				res.EnableError = ref.Code
			}
		} else {
			res.Enabled = true
		}
	}
	return res, nil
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
