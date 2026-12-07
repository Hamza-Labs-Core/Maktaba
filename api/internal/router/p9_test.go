package router

import (
	"context"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/keys"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/auth"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/ws"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/runtimecfg"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/runtimecfg/runtimecfgtest"
)

// The home's name is the stored one, else the computer's (asked once).
func TestHomeName(t *testing.T) {
	db := runtimecfgtest.DB(t)
	asked := 0
	name := HomeName(runtimecfg.New(db), func() string { asked++; return "Sara's Mac mini" })
	ctx := context.Background()
	if got := name(ctx); got != "Sara's Mac mini" {
		t.Fatalf("default = %q", got)
	}
	_ = name(ctx)
	if asked != 1 {
		t.Fatalf("the computer's name was asked %d times", asked)
	}
	runtimecfgtest.Set(t, db, runtimecfg.HomeName, `"Living room"`)
	if got := HomeName(runtimecfg.New(db), nil)(ctx); got != "Living room" {
		t.Fatalf("stored = %q", got)
	}
}

// Story 62.03: a changed right is user.rights on /ws/home, with no payload; with neither a
// bus nor a hub nothing is wired.
func TestHomeEventUserRights(t *testing.T) {
	if HomeEvent(nil, nil, auth.EventUserRights) != nil {
		t.Fatal("an event with nowhere to go")
	}
	hub := ws.NewHub()
	sub := hub.Subscribe(ws.HomeChannel)
	defer hub.Unsubscribe(ws.HomeChannel, sub)
	HomeEvent(nil, hub, auth.EventUserRights)(context.Background())
	select {
	case e := <-sub.C:
		if e.Type != "user.rights" || len(e.Payload) != 0 {
			t.Fatalf("event %+v", e)
		}
	default:
		t.Fatal("no event on /ws/home")
	}
	h := MountP9(chi.NewRouter(), P9Deps{DB: runtimecfgtest.DB(t), Keys: keys.NewSet(time.Hour), Hub: hub})
	if h == nil || h.RightsChanged == nil {
		t.Fatal("MountP9 wires no user.rights event")
	}
}
