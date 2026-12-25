package cluster

import (
	"net/http"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
)

const nfsBody = `{"local":"/Users/x/nas-nfs","host":"192.168.50.94","export":"/volume1/Originals","options":"rw,nolocks"}`

// A remount runs mount on the machine: only an admin may define a mount or ask for one,
// whatever the page shows. Every other caller is refused and nothing is written.
func TestRemountIsAdminOnly(t *testing.T) {
	f := newFixture(t)
	mem := &cluster.MemoryMounts{Defs: map[string][]cluster.MountDef{"home": {{
		Local: "/Users/x/nas-nfs/", Protocol: "nfs", Host: "192.168.50.94", Export: "/volume1/Originals",
		Options: "rw,nolocks", Origin: "learned",
	}}}}
	f.h.Mounts = mem
	callers := map[string]*principal.Principal{
		"no one":                    nil,
		"viewer":                    viewer(),
		"viewer with every library": {UserID: "u3", AccessAllLibraries: true},
	}
	for name, p := range callers {
		if rec := f.do("POST", "/api/cluster/storage/remount", `{"machine":"home","local":"/Users/x/nas-nfs"}`, p); rec.Code != http.StatusForbidden {
			t.Errorf("%s: remount %d", name, rec.Code)
		}
		if rec := f.do("PUT", "/api/cluster/storage/mounts/home", nfsBody, p); rec.Code != http.StatusForbidden {
			t.Errorf("%s: put mount %d", name, rec.Code)
		}
	}
	if len(mem.Request) != 0 {
		t.Fatalf("a refused caller wrote a request: %+v", mem.Request)
	}
	if mem.Defs["home"][0].Origin != "learned" {
		t.Fatalf("a refused caller changed the mount: %+v", mem.Defs["home"])
	}

	var got struct {
		Machine string                 `json:"machine"`
		Remount cluster.RemountRequest `json:"remount"`
	}
	decode(t, f.do("POST", "/api/cluster/storage/remount", `{"machine":"home","local":"/Users/x/nas-nfs"}`, admin()),
		http.StatusAccepted, &got)
	if got.Machine != "home" || got.Remount.State != "requested" || got.Remount.Local != "/Users/x/nas-nfs/" ||
		got.Remount.RequestedBy != "user:u1" || got.Remount.ID == "" {
		t.Fatalf("request %+v", got)
	}
	// one at a time: a second press while the machine has not taken it is a conflict
	problemOf(t, f.do("POST", "/api/cluster/storage/remount", `{"machine":"home","local":"/Users/x/nas-nfs"}`, admin()),
		http.StatusConflict, "conflict")
	// a request the machine never took stops holding the button
	f.now = f.now.Add(cluster.RemountStale + time.Minute)
	decode(t, f.do("POST", "/api/cluster/storage/remount", `{"machine":"home","local":"/Users/x/nas-nfs"}`, admin()),
		http.StatusAccepted, &got)
}

func TestRemountNeedsAKnownMachineAndMount(t *testing.T) {
	f := newFixture(t)
	f.h.Mounts = &cluster.MemoryMounts{}
	problemOf(t, f.do("POST", "/api/cluster/storage/remount", `{"machine":"home","local":"/Users/x/nas-nfs"}`, admin()),
		http.StatusNotFound, "not_found")
	problemOf(t, f.do("POST", "/api/cluster/storage/remount", `{"machine":"nobody","local":"/x"}`, admin()),
		http.StatusNotFound, "not_found")
	problemOf(t, f.do("PUT", "/api/cluster/storage/mounts/nobody", nfsBody, admin()), http.StatusNotFound, "not_found")
	if rec := f.do("POST", "/api/cluster/storage/remount", `{"machine":"home","local":"relative"}`, admin()); rec.Code != http.StatusBadRequest {
		t.Fatalf("relative folder: %d", rec.Code)
	}
}

func TestAnAdminDefinesTheMount(t *testing.T) {
	f := newFixture(t)
	mem := &cluster.MemoryMounts{}
	f.h.Mounts = mem
	var got struct {
		Mounts []cluster.MountDef `json:"mounts"`
	}
	decode(t, f.do("PUT", "/api/cluster/storage/mounts/home", nfsBody, admin()), http.StatusOK, &got)
	if len(got.Mounts) != 1 || got.Mounts[0].Local != "/Users/x/nas-nfs/" || got.Mounts[0].Origin != "admin" ||
		got.Mounts[0].Protocol != "nfs" || got.Mounts[0].Options != "rw,nolocks" {
		t.Fatalf("mounts %+v", got.Mounts)
	}
	for _, bad := range []string{
		`{"local":"/a","host":"nas; reboot","export":"/v"}`,
		`{"local":"/a","host":"nas","export":"volume1"}`,
		`{"local":"/a","host":"nas","export":"/v","options":"rw nolocks"}`,
		`{"local":"a","host":"nas","export":"/v"}`,
		`{"local":"/a/../etc","host":"nas","export":"/v"}`,
		`{"local":"/a","host":"nas","export":"/v","options":"rw,suid"}`,
		`{"local":"/a","host":"nas","export":"/v$(reboot)"}`,
	} {
		if rec := f.do("PUT", "/api/cluster/storage/mounts/home", bad, admin()); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	if len(mem.Defs["home"]) != 1 {
		t.Fatalf("a refused definition was stored: %+v", mem.Defs["home"])
	}
}

func TestNoMountStoreAnswers404(t *testing.T) {
	f := newFixture(t)
	if rec := f.do("POST", "/api/cluster/storage/remount", `{"machine":"home","local":"/x"}`, admin()); rec.Code != http.StatusNotFound {
		t.Fatalf("%d", rec.Code)
	}
}

const macMounting = `{"mounting":{"supported":true,"code":"ok","root":"/Users/x/maktaba-network/"}}`

func networkFixture(t *testing.T, report string) (*fixture, *cluster.MemoryMounts, *cluster.MemoryStorage) {
	t.Helper()
	f := newFixture(t)
	mem, st := &cluster.MemoryMounts{}, &cluster.MemoryStorage{Storage: []byte(report)}
	f.h.Mounts, f.h.Storage = mem, st
	return f, mem, st
}

// The home's folders are mounted from a network address the caller gives: admins only.
func TestNetworkFoldersAreAdminOnly(t *testing.T) {
	f, mem, _ := networkFixture(t, macMounting)
	for name, p := range map[string]*principal.Principal{
		"no one": nil, "viewer": viewer(), "every library": {UserID: "u3", AccessAllLibraries: true},
	} {
		for _, c := range [][3]string{
			{"POST", "/api/cluster/storage/network-folders", `{"host":"192.168.1.10","export":"/volume1/Media"}`},
			{"DELETE", "/api/cluster/storage/network-folders?local=/Users/x/maktaba-network/Media", ""},
			{"PUT", "/api/cluster/storage/auto-remount", `{"on":false}`},
		} {
			if rec := f.do(c[0], c[1], c[2], p); rec.Code != http.StatusForbidden {
				t.Errorf("%s: %s %s: %d", name, c[0], c[1], rec.Code)
			}
		}
	}
	if len(mem.Defs) != 0 || len(mem.Request) != 0 || mem.AutoOff {
		t.Fatalf("a refused caller changed something: %+v", mem)
	}
}

func TestAnAdminAddsANetworkFolder(t *testing.T) {
	f, mem, st := networkFixture(t, macMounting)
	const path = "/api/cluster/storage/network-folders"
	add := func(body string) (local string, req *cluster.RemountRequest) {
		t.Helper()
		var got struct {
			Local   string                  `json:"local"`
			Remount *cluster.RemountRequest `json:"remount"`
		}
		decode(t, f.do("POST", path, body, admin()), http.StatusAccepted, &got)
		return got.Local, got.Remount
	}
	local, req := add(`{"host":"192.168.1.10","export":"/volume1/My.Media","options":"rw"}`)
	if local != "/Users/x/maktaba-network/My.Media/" || req == nil || req.State != "requested" || req.Local != local {
		t.Fatalf("local %q request %+v", local, req)
	}
	if d := mem.Defs["home"]; len(d) != 1 || d[0].Origin != "admin" || d[0].Options != "rw" {
		t.Fatalf("defs %+v", d)
	}
	// nothing is stored while another mount waits
	problemOf(t, f.do("POST", path, `{"host":"nas2","export":"/v"}`, admin()), http.StatusConflict, "conflict")
	mem.Request = nil
	// the same export again is the same folder; another NAS's of the same name is its own
	if again, _ := add(`{"host":"192.168.1.10","export":"/volume1/My.Media/"}`); again != local {
		t.Errorf("again = %q", again)
	}
	mem.Request = nil
	if other, _ := add(`{"host":"192.168.1.11","export":"/volume1/My.Media"}`); other != "/Users/x/maktaba-network/My.Media-2/" {
		t.Errorf("other = %q", other)
	}
	mem.Request = nil
	for _, bad := range []string{
		`{"host":"nas; reboot","export":"/v"}`, `{"host":"nas","export":"v"}`, `{"host":"smb://nas/Media","export":"/v"}`,
		`{"host":"nas","export":"/v","options":"rw,suid"}`, `{"host":"nas","export":"/v$(x)"}`,
	} {
		if rec := f.do("POST", path, bad, admin()); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	if len(mem.Defs["home"]) != 2 {
		t.Fatalf("defs %+v", mem.Defs["home"])
	}

	// forgetting: never one a library is in, never another folder's definition
	st.Access = []cluster.RootAccess{{Path: "/Users/x/maktaba-network/My.Media/Talks"}}
	problemOf(t, f.do("DELETE", path+"?local=/Users/x/maktaba-network/My.Media", "", admin()), http.StatusConflict, "conflict")
	mem.Defs["home"] = append(mem.Defs["home"], cluster.MountDef{Local: "/Users/x/nas-nfs/", Host: "nas", Export: "/v", Protocol: "nfs"})
	for _, no := range []string{"/Users/x/nas-nfs", "/Users/x/maktaba-network", "/Users/x/maktaba-network/none", ""} {
		problemOf(t, f.do("DELETE", path+"?local="+no, "", admin()), http.StatusNotFound, "not_found")
	}
	if rec := f.do("DELETE", path+"?local=/Users/x/maktaba-network/My.Media-2", "", admin()); rec.Code != http.StatusNoContent {
		t.Fatalf("forget: %d %s", rec.Code, rec.Body.String())
	}
	if len(mem.Defs["home"]) != 2 {
		t.Fatalf("defs %+v", mem.Defs["home"])
	}
}

// Linux without root keeps the folder and says what to run (the picker's command); a
// container, Windows and a worker that has not reported take none.
func TestNetworkFolderWhereTheHomeCannotMount(t *testing.T) {
	const path, body = "/api/cluster/storage/network-folders", `{"host":"nas","export":"/volume1/Media"}`
	f, mem, _ := networkFixture(t, `{"mounting":{"supported":false,"code":"needs_root","root":"/mnt/maktaba/"}}`)
	var got map[string]any
	decode(t, f.do("POST", path, body, admin()), http.StatusAccepted, &got)
	if got["local"] != "/mnt/maktaba/Media/" || got["remount"] != nil || got["code"] != "needs_root" || len(mem.Request) != 0 {
		t.Fatalf("got %+v", got)
	}
	for report, reason := range map[string]string{
		`{"mounting":{"supported":false,"code":"container","root":null}}`: "container",
		`{"read":"ok"}`: "not_ready",
		``:              "not_ready",
	} {
		f, mem, _ := networkFixture(t, report)
		if m := problemOf(t, f.do("POST", path, body, admin()), http.StatusConflict, "conflict"); m["reason"] != reason {
			t.Errorf("%s: %v", report, m)
		}
		if len(mem.Defs) != 0 {
			t.Errorf("%s: stored %+v", report, mem.Defs)
		}
	}
}

func TestAutoRemountSwitch(t *testing.T) {
	f, mem, _ := networkFixture(t, macMounting)
	if rec := f.do("PUT", "/api/cluster/storage/auto-remount", `{"on":false}`, admin()); rec.Code != http.StatusOK || !mem.AutoOff {
		t.Fatalf("off: %d %v", rec.Code, mem.AutoOff)
	}
	if rec := f.do("PUT", "/api/cluster/storage/auto-remount", `{}`, admin()); rec.Code != http.StatusBadRequest || !mem.AutoOff {
		t.Fatalf("empty: %d", rec.Code)
	}
}
