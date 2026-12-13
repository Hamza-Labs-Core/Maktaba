package libraries

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/libpaths"
)

// sharesDB is manageDB with what the home's worker reports and the mounts' settings.
func sharesDB(t *testing.T, storage string, settings map[string]string) *sql.DB {
	t.Helper()
	db := manageDB(t)
	mustExec(t, db, `CREATE TABLE IF NOT EXISTS app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
	mustExec(t, db, `CREATE TABLE IF NOT EXISTS instance_identity (id INTEGER PRIMARY KEY, storage TEXT)`)
	mustExec(t, db, `INSERT INTO instance_identity (id, storage) VALUES (1, $1)`, storage)
	for k, v := range settings {
		mustExec(t, db, `INSERT INTO app_settings (key, value) VALUES ($1, $2)`, k, v)
	}
	return db
}

func mountsJSON(local, origin string) string {
	return `{"mounts":[{"local":"` + local + `/","protocol":"nfs","host":"192.168.1.10","export":"/volume1/Media","options":"rw,nolocks","origin":"` + origin + `"}]}`
}

func getPlaces(t *testing.T, db *sql.DB) PlacesResponse {
	t.Helper()
	rec := call(t, &Handler{DB: db}, "GET", "/api/libraries/folders", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("places: %d %s", rec.Code, rec.Body.String())
	}
	var got PlacesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func placeAt(places []Place, local string) *Place {
	for i := range places {
		if places[i].LocalPath == local {
			return &places[i]
		}
	}
	return nil
}

// fakeLooks stands in for the mounts of this machine.
func fakeLooks(t *testing.T, at map[string]lookState) {
	t.Helper()
	old := lookFolder
	lookFolder = func(local string) lookState {
		if s, ok := at[local]; ok {
			return s
		}
		return old(local)
	}
	t.Cleanup(func() { lookFolder = old })
}

const macReport = `{"mounting":{"supported":true,"code":"ok","root":"/Users/x/maktaba-network/"}}`

func posixOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("mount points are POSIX folders")
	}
}

// The share's mount dropped and left its empty folder: the picker says so instead of
// showing an empty folder, and its folders are refused as not connected.
func TestADroppedShareIsNotAnEmptyFolder(t *testing.T) {
	posixOnly(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), nil, 0o600); err != nil {
		t.Fatal(err) // Finder looked at it: still an empty mount point
	}
	t.Setenv(libpaths.EnvPathMap, "/Volumes/NAS/="+root+"/")
	t.Setenv("HOME", t.TempDir())
	db := sharesDB(t, macReport, map[string]string{
		"storage.mounts.home":  mountsJSON(root, "learned"),
		"storage.remount.home": `{"id":"r1","local":"` + root + `/","state":"failed","code":"mount_failed","message":"refused","requested_by":"auto","requested_at":"2026-12-13T10:00:00.123456Z"}`,
	})
	got := getPlaces(t, db)
	p := placeAt(got.Places, root)
	if p == nil || p.Share == nil {
		t.Fatalf("places = %+v", got.Places)
	}
	s := p.Share
	if p.Path != "/Volumes/NAS" || s.State != shareDisconnected || !s.Supported || s.Network || s.Mount == nil ||
		s.Mount.Host != "192.168.1.10" || s.Command != "" || s.Request == nil || s.Request.Code != "mount_failed" {
		t.Fatalf("share = %+v", s)
	}
	if !got.Network.Available || !got.Network.Auto {
		t.Errorf("network = %+v", got.Network)
	}
	for _, q := range []string{"/Volumes/NAS", "/Volumes/NAS/Lectures"} {
		rec := call(t, &Handler{DB: db}, "GET", "/api/libraries/folders?path="+q, "")
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"reason":"share_disconnected"`) {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body.String())
		}
	}

	// mounted again: an ordinary place
	fakeLooks(t, map[string]lookState{root: lookMounted})
	if p := placeAt(getPlaces(t, db).Places, root); p == nil || p.Share.State != shareConnected || p.Share.Request != nil {
		t.Errorf("mounted: %+v", p)
	}
	// files of this machine in it: not a dropped share
	fakeLooks(t, map[string]lookState{root: lookFiles})
	if p := placeAt(getPlaces(t, db).Places, root); p == nil || p.Share != nil {
		t.Errorf("with files: %+v", p)
	}
}

// A path map folder nobody ever saw mounted: disconnected when a library is stored
// there (its address is asked), else the empty folder it is.
func TestAShareWithNoKnownAddress(t *testing.T) {
	posixOnly(t)
	root := t.TempDir()
	gone := filepath.Join(t.TempDir(), "gone")
	t.Setenv(libpaths.EnvPathMap, "/Volumes/NAS/="+root+"/;/Volumes/Gone/="+gone+"/")
	t.Setenv("HOME", t.TempDir())
	db := sharesDB(t, macReport, nil)
	got := getPlaces(t, db).Places
	if p := placeAt(got, root); p == nil || p.Share != nil {
		t.Errorf("an empty folder without a library: %+v", p)
	}
	if p := placeAt(got, gone); p != nil {
		t.Errorf("a folder that is not there: %+v", p)
	}
	addLibrary(t, db, libBig, "Big", t0, "/Volumes/NAS/Lectures/Chan", "/Volumes/Gone/x")
	got = getPlaces(t, db).Places
	for _, local := range []string{root, gone} {
		p := placeAt(got, local)
		if p == nil || p.Share == nil || p.Share.State != shareDisconnected || p.Share.Supported || p.Share.Code != "no_definition" {
			t.Errorf("%s = %+v", local, p)
		}
	}
}

// A mount that hangs never holds the page: it is said once the time is up, and the
// pages that follow wait on the same look.
func TestAShareThatHangs(t *testing.T) {
	posixOnly(t)
	root := t.TempDir()
	t.Setenv(libpaths.EnvPathMap, "/Volumes/NAS/="+root+"/")
	t.Setenv("HOME", t.TempDir())
	release := make(chan struct{})
	started := make(chan struct{}, 8)
	old, oldTimeout := lookFolder, placeLookTimeout
	lookFolder = func(local string) lookState {
		if local == root {
			started <- struct{}{}
			<-release
		}
		return lookEmpty
	}
	placeLookTimeout = 50 * time.Millisecond
	t.Cleanup(func() { lookFolder, placeLookTimeout = old, oldTimeout })
	db := sharesDB(t, macReport, map[string]string{"storage.mounts.home": mountsJSON(root, "learned")})
	for range 3 {
		p := placeAt(getPlaces(t, db).Places, root)
		if p == nil || p.Share == nil || p.Share.State != shareNotAnswering {
			t.Fatalf("hung: %+v", p)
		}
	}
	if len(started) != 1 {
		t.Errorf("%d looks hang on one mount, want 1", len(started))
	}
	close(release)
}

// Where the server cannot mount by itself the picker shows what to run.
func TestAServerThatCannotMountSaysWhatToRun(t *testing.T) {
	posixOnly(t)
	root := t.TempDir()
	network := root + "/net/"
	t.Setenv(libpaths.EnvPathMap, "")
	t.Setenv("HOME", t.TempDir())
	db := sharesDB(t, `{"mounting":{"supported":false,"code":"needs_root","root":"`+network+`"}}`,
		map[string]string{"storage.mounts.home": mountsJSON(network+"Media", "admin"), "storage.auto_remount": `{"on":false}`})
	got := getPlaces(t, db)
	p := placeAt(got.Places, network+"Media")
	if p == nil || p.Share == nil || !p.Share.Network || p.Share.State != shareDisconnected {
		t.Fatalf("places = %+v", got.Places)
	}
	want := "sudo mkdir -p " + network + "Media && sudo mount -t nfs -o rw,nolocks,nosuid,nodev 192.168.1.10:/volume1/Media " + network + "Media"
	if p.Share.Command != want || p.Share.Supported {
		t.Errorf("command = %q, want %q", p.Share.Command, want)
	}
	if got.Network.Auto {
		t.Error("the automatic reconnect is off")
	}
}

// A stored definition is data: a folder the worker would never mount is no place.
func TestOnlyTheWorkersFoldersArePlaces(t *testing.T) {
	posixOnly(t)
	other := t.TempDir()
	t.Setenv(libpaths.EnvPathMap, "")
	t.Setenv("HOME", t.TempDir())
	db := sharesDB(t, macReport, map[string]string{"storage.mounts.home": mountsJSON(other, "admin")})
	if p := placeAt(getPlaces(t, db).Places, other); p != nil {
		t.Errorf("place = %+v", p)
	}
}
