package main

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/directaccess"
	subh "github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/subscriptions"
)

// identityStore is a cluster.Store that answers Identity only.
type identityStore struct {
	cluster.Store
	id  cluster.Identity
	err error
}

func (s identityStore) Identity(context.Context) (cluster.Identity, error) { return s.id, s.err }

// Epic 42 story 42.2: the home's URLs are its web address, the same on its .local name,
// then the relay address of a claimed home; its id and name are the instance identity's.
func TestHomeDirectory(t *testing.T) {
	d := &homeDirectory{
		WebURL:    "http://192.168.1.5:8088/",
		LocalHost: "Studio.local",
		HostName:  "studio",
		Cloud:     func() subh.CloudLink { return subh.CloudLink{Claimed: true, Slug: "Kitchen"} },
	}
	info := d.Info(context.Background(), nil)
	want := []string{"http://192.168.1.5:8088", "http://Studio.local:8088", "https://kitchen.relay.maktaba.tv"}
	if !reflect.DeepEqual(info.URLs, want) {
		t.Fatalf("urls = %v, want %v", info.URLs, want)
	}
	if info.ID != "" || info.Name != "studio" {
		t.Fatalf("before the identity: %+v", info)
	}
	d.setStore(identityStore{id: cluster.Identity{InstanceID: "0A1B2C3D-0000-4000-8000-000000000000", Name: "Kitchen Mac"}})
	info = d.Info(context.Background(), nil)
	if info.ID != "0a1b2c3d-0000-4000-8000-000000000000" || info.Name != "Kitchen Mac" || info.Version == "" {
		t.Fatalf("info = %+v", info)
	}
	d.setStore(identityStore{err: errors.New("db down")})
	if info := d.Info(context.Background(), nil); info.Name != "studio" || info.ID != "" {
		t.Fatalf("identity unreadable: %+v", info)
	}
}

func TestHomeDirectoryURLs(t *testing.T) {
	cases := []struct {
		name string
		d    *homeDirectory
		want []string
	}{
		{"nothing known", &homeDirectory{}, nil},
		{"loopback web address: only the .local one",
			&homeDirectory{WebURL: "http://127.0.0.1:8088", LocalHost: "studio.local"}, []string{"http://studio.local:8088"}},
		{"a base path is kept", &homeDirectory{WebURL: "https://home.example/maktaba/"},
			[]string{"https://home.example/maktaba"}},
		{"another relay", &homeDirectory{RelayWS: "wss://relay.example.org/v1/relay/ws",
			Cloud: func() subh.CloudLink { return subh.CloudLink{Claimed: true, Slug: "den"} }},
			[]string{"https://den.relay.example.org"}},
		{"not claimed", &homeDirectory{Cloud: func() subh.CloudLink { return subh.CloudLink{Slug: "den"} }}, nil},
		{"a slug that is not a label", &homeDirectory{
			Cloud: func() subh.CloudLink { return subh.CloudLink{Claimed: true, Slug: "evil.com/x"} }}, nil},
	}
	for _, c := range cases {
		if got := c.d.urls(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: urls = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestWebBasePath(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "http://192.168.1.5:8088": "", "http://h:8088/": "", "https://h/maktaba/": "/maktaba",
	} {
		if got := webBasePath(in); got != want {
			t.Errorf("webBasePath(%q) = %q, want %q", in, got, want)
		}
	}
}

// Epic 59 story 59.08: the answer's stream_port is the port of the home's live TV address
// (MAKTABA_PUBLIC_BASE_URL), 0 when it names none.
func TestHomeDirectoryStreamPort(t *testing.T) {
	for in, want := range map[string]int{"http://192.168.1.5:18081": 18081, "http://nas.local:8081/": 8081,
		"": 0, "http://192.168.1.5": 0, "::bad": 0} {
		d := &homeDirectory{StreamURL: in, HostName: "nas"}
		if got := d.Info(context.Background(), nil).StreamPort; got != want {
			t.Errorf("%q: stream port %d, want %d", in, got, want)
		}
	}
}

// Epic 50 story 50.37 (T09): the public LAN names come after the LAN addresses and before
// the relay, only while the setting is on and the chain is good for another day.
func TestHomeDirectoryPublicNames(t *testing.T) {
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"direct_off"}`)
	}))
	defer cloud.Close()
	files := &directaccess.Files{Dir: t.TempDir()}
	id, err := files.KeyID()
	if err != nil {
		t.Fatal(err)
	}
	n := directaccess.Name{Domain: "direct.example", HomeID: id}
	key, _ := files.Key()
	life := 90 * 24 * time.Hour
	chain := func() []byte {
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), DNSNames: []string{n.Wildcard()},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(life)}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
		if err != nil {
			t.Fatal(err)
		}
		return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	}
	if err := files.SetPublicName(n); err != nil {
		t.Fatal(err)
	}
	if err := files.SetPublicChain(chain(), n); err != nil {
		t.Fatal(err)
	}
	on := true
	pub := &directaccess.Public{Files: files, Cloud: cloud.URL, WebPort: 8088,
		Enabled: func(context.Context) bool { return on },
		LAN:     func(int) []string { return []string{"192.168.1.20:8088"} }}
	pub.Once(context.Background())
	d := &homeDirectory{WebURL: "https://192.168.1.20:8088", RelayWS: "wss://relay.example.org/v1/relay/ws",
		Cloud: func() subh.CloudLink { return subh.CloudLink{Claimed: true, Slug: "den"} }}
	d.setPublic(pub)
	want := []string{"https://192.168.1.20:8088", "https://192-168-1-20." + id + ".direct.example:8088", "https://den.relay.example.org"}
	if got := d.urls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("urls = %v, want %v", got, want)
	}
	if got := d.Info(context.Background(), nil).NameID; got != id {
		t.Fatalf("name_id %q, want %q", got, id)
	}
	on = false
	pub.Once(context.Background())
	if got := d.urls(); len(got) != 2 || d.Info(context.Background(), nil).NameID != "" {
		t.Fatalf("off: %v", got)
	}
	// on, but the chain ends within a day
	on, life = true, 12*time.Hour
	_ = files.SetPublicChain(chain(), n)
	pub.Once(context.Background())
	if got := d.urls(); len(got) != 2 {
		t.Fatalf("a chain ending today listed: %v", got)
	}
}
