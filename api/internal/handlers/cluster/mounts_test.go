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
