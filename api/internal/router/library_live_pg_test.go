package router

import (
	"context"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/ws"
)

// A video written straight to the database (as the pipeline does) reaches the
// open pages of its library, and no other library's.
func TestLibraryChangeReachesItsPagePostgres(t *testing.T) {
	db, dsn := clustertest.ScratchDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	const (
		lib   = "00000000-0000-4000-8000-00000000a261"
		other = "00000000-0000-4000-8000-00000000b261"
	)
	if _, err := db.Exec(`INSERT INTO libraries (id, name, roots) VALUES ($1, 'Live', '{/m/live}'), ($2, 'Other', '{/m/other}')`,
		lib, other); err != nil {
		t.Fatal(err)
	}
	hub := ws.NewHub()
	page, elsewhere := hub.Subscribe("library:"+lib), hub.Subscribe("library:"+other)
	MountP6(chi.NewRouter(), P6Deps{DB: db, EventHub: hub, BusCtx: ctx, BusDSN: dsn})
	next := func(what string, s *ws.Subscriber, want string) {
		t.Helper()
		select {
		case e := <-s.C:
			if e.Type != ws.EventLibraryChanged || e.Payload["library_id"] != want {
				t.Fatalf("%s: %+v", what, e)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: no event", what)
		}
	}
	// connecting tells every page once: what it did not hear before is unknown
	next("connected", page, lib)
	next("connected", elsewhere, other)
	if _, err := db.Exec(`INSERT INTO videos (library_id, content_hash, path, filename, size_bytes, mtime, state, title)
		VALUES ($1, repeat('c', 64), '/m/live/n.mp4', 'n.mp4', 1, now(), 'ready', 'New')`, lib); err != nil {
		t.Fatal(err)
	}
	next("a new video", page, lib)
	if n := len(elsewhere.C); n != 0 {
		t.Errorf("the other library's page was told %d times", n)
	}
}
