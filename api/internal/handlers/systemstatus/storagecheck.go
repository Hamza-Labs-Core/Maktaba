package systemstatus

// Library storage: can each machine read its libraries through its path map?
// Every machine's pipeline checks it every 5 minutes (a sample of each
// library, through the map) and reports it: the home on
// instance_identity.storage, a node on its cluster_nodes row. A failed check
// names why per path-map folder (the mount point is gone, an empty mount
// point the share's mount left behind, no permission, files not there), how
// the folder is mounted when the machine learnt it, and whether the machine
// can remount it itself. The jobs that need those files wait parked
// (dependency:storage:<machine>) instead of failing, and come back by
// themselves once the check passes. The tile's Remount button posts
// /api/cluster/storage/remount (admin only).

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
)

// storageReportFresh: a report older than this (a machine switched off) is
// not shown as a problem.
const storageReportFresh = time.Hour

type storageRemount struct {
	Supported bool   `json:"supported"`
	Code      string `json:"code"`
}

type storageDiag struct {
	Prefix    *string           `json:"prefix"`
	Local     string            `json:"local"`
	Cause     string            `json:"cause"`
	Libraries []string          `json:"libraries"`
	Mount     *cluster.MountDef `json:"mount"`
	Remount   *storageRemount   `json:"remount"`
}

type storageReport struct {
	Read      string            `json:"read"`
	CheckedAt time.Time         `json:"checked_at"`
	Detail    *string           `json:"detail"`
	PathMap   map[string]string `json:"path_map"`
	Diagnosis []storageDiag     `json:"diagnosis"`
}

type storageMachine struct {
	id, name string
	report   storageReport
}

// storageCauses are the causes the catalog words (health.reason.storage_<cause>).
var storageCauses = map[string]string{
	"mount_missing":     "The folder %s is not there: the share is not mounted.",
	"empty_mount_point": "The folder %s is empty and not a mount point: the share's mount dropped.",
	"permission":        "The folder %s cannot be read: no permission.",
	"files_missing":     "The folder %s is there, but the libraries' files are not in it.",
}

func scanJSON(raw sql.NullString, into any) bool {
	if !raw.Valid || raw.String == "" {
		return false
	}
	return json.Unmarshal([]byte(raw.String), into) == nil
}

func storageMachines(ctx context.Context, db *sql.DB) ([]storageMachine, error) {
	var name, raw sql.NullString
	err := db.QueryRowContext(ctx, `SELECT name, storage FROM instance_identity WHERE id = 1`).Scan(&name, &raw)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	out := []storageMachine{}
	if err == nil {
		m := storageMachine{id: "home", name: name.String}
		if scanJSON(raw, &m.report) {
			out = append(out, m)
		}
	}
	rows, err := db.QueryContext(ctx,
		`SELECT id, name, storage FROM cluster_nodes WHERE state = 'approved' ORDER BY name`)
	if err != nil {
		return out, nil // a home without joined machines (SQLite): the home alone
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var nm, st sql.NullString
		if rows.Scan(&id, &nm, &st) != nil {
			continue
		}
		m := storageMachine{id: id, name: nm.String}
		if scanJSON(st, &m.report) {
			out = append(out, m)
		}
	}
	return out, rows.Err()
}

func remountRequests(ctx context.Context, db *sql.DB) map[string]*cluster.RemountRequest {
	out := map[string]*cluster.RemountRequest{}
	rows, err := db.QueryContext(ctx,
		`SELECT key, value FROM app_settings WHERE key LIKE 'storage.remount.%'`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var raw sql.NullString
		if rows.Scan(&key, &raw) != nil {
			continue
		}
		var r cluster.RemountRequest
		if scanJSON(raw, &r) {
			out[strings.TrimPrefix(key, "storage.remount.")] = &r
		}
	}
	return out
}

// mountCommand is what to run on the machine to mount d by hand: the command the
// pipeline would run, each argument quoted for the shell. A definition that fails the
// API's own check (a stored row is data, not trusted) gives no command.
func mountCommand(d *cluster.MountDef, root bool) string {
	if d == nil || d.Protocol != "nfs" {
		return ""
	}
	n, err := cluster.NormaliseMount(*d)
	if err != nil {
		return ""
	}
	local := strings.TrimSuffix(n.Local, "/")
	if local == "" {
		local = "/"
	}
	cmd := "mount -t nfs -o " + shellQuote(cluster.MountOptions(n)) + " " +
		shellQuote(n.Host+":"+n.Export) + " " + shellQuote(local)
	if root {
		cmd = "sudo " + cmd
	}
	return cmd
}

// shellQuote leaves a plain word as it is and single-quotes anything else.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789=,._/:-@") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// storageItem is one machine whose check fails.
func storageItem(m storageMachine, req *cluster.RemountRequest) Item {
	name := m.name
	if name == "" {
		name = m.id
	}
	it := base("storage_check:"+m.id, GroupDependencies, KindStorageCheck, name)
	it.LastChecked = m.report.CheckedAt
	it.Link = "/admin/machines"
	diag := m.report.Diagnosis
	sort.SliceStable(diag, func(i, j int) bool { return diag[i].Local < diag[j].Local })
	p := map[string]any{"machine": name}
	if m.id == "home" {
		p["home"] = true
	}
	d := map[string]any{"machine_id": m.id, "path_map": m.report.PathMap, "diagnosis": diag}
	if m.report.Detail != nil {
		p["detail"] = *m.report.Detail
	}
	if req != nil {
		d["remount_request"] = req
	}
	it.Details = d
	if len(diag) == 0 {
		it.set(StatusDown, "storage_unreadable", p,
			fmt.Sprintf("%s cannot read its libraries: %s", name, deref(m.report.Detail)))
		return it
	}
	first := diag[0]
	p["local"] = strings.TrimSuffix(first.Local, "/")
	if first.Prefix != nil {
		p["prefix"] = *first.Prefix
	}
	word, known := storageCauses[first.Cause]
	if !known {
		it.set(StatusDown, "storage_unreadable", p,
			fmt.Sprintf("%s cannot read its libraries through %s.", name, first.Local))
		return it
	}
	root := first.Remount != nil && first.Remount.Code == "needs_root"
	if c := mountCommand(first.Mount, root); c != "" {
		d["command"] = c
	}
	if first.Remount != nil {
		d["remount_supported"] = first.Remount.Supported
		d["remount_code"] = first.Remount.Code
	}
	it.set(StatusDown, "storage_"+first.Cause, p, name+": "+fmt.Sprintf(word, first.Local))
	return it
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func checkStorage(ctx context.Context, e *env) []Item {
	sum := base("storage_check", GroupDependencies, KindStorageCheck, "Library storage")
	if e.h.DB == nil {
		return nil
	}
	machines, err := storageMachines(ctx, e.h.DB)
	if err != nil {
		sum.set(StatusDegraded, "storage_check_unreadable", map[string]any{"detail": errText(err)},
			"The machines' storage checks cannot be read: "+errText(err))
		return one(sum)
	}
	reqs := remountRequests(ctx, e.h.DB)
	out := []Item{}
	checked := 0
	for _, m := range machines {
		if m.report.Read == "" || e.now.Sub(m.report.CheckedAt) > storageReportFresh {
			continue
		}
		checked++
		if m.report.Read == "error" {
			out = append(out, storageItem(m, reqs[m.id]))
		}
	}
	if len(out) > 0 {
		return out
	}
	if checked == 0 {
		return nil // no machine has checked yet: nothing to say
	}
	sum.set(StatusOK, "storage_check_ok", map[string]any{"total": checked},
		fmt.Sprintf("Every machine (%d) reads its libraries.", checked))
	return one(sum)
}
