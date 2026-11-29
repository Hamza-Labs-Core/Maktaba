package plugins

import (
	"net/http/httptest"
	"testing"
)

// The home's youtube_sync failed 64 times "plugin_scope: " with nothing more: the API kept a
// refusal's detail to itself. A refusal of the plugin's own call says which statement and
// which row; a failure of the API's own (5xx) keeps its detail in the API's log.
func TestARefusalSaysWhy(t *testing.T) {
	cases := []struct {
		ref        *Refusal
		wantDetail string
	}{
		{refuse(403, CodeScope, "youtube_sync.store_listing: youtube_video Hof02UT_JXg is not of this job's scope"),
			"youtube_sync.store_listing: youtube_video Hof02UT_JXg is not of this job's scope"},
		{refuse(403, CodeCapability, "no statement x"), "no statement x"},
		{refuse(400, CodeInvalid, "bad json"), "bad json"},
		{refuse(503, "plugin_database", "23505 duplicate key"), "23505 duplicate key"},
		{refuse(503, CodeComputeUnavailable, "dial tcp 10.0.0.5:11434: refused"), ""},
		{refuse(403, CodeScope, ""), ""},
	}
	for _, c := range cases {
		got := refusalBody(c.ref)
		if got["code"] != c.ref.Code {
			t.Errorf("%+v: code %q", c.ref, got["code"])
		}
		d, has := got["detail"]
		if d != c.wantDetail || has != (c.wantDetail != "") {
			t.Errorf("%+v: detail %q (present %v), want %q", c.ref, d, has, c.wantDetail)
		}
	}
	rec := httptest.NewRecorder()
	writeRefusal(rec, cases[0].ref)
	if rec.Code != 403 || rec.Body.String() != `{"code":"plugin_scope","detail":"youtube_sync.store_listing: youtube_video Hof02UT_JXg is not of this job's scope"}`+"\n" {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
}
