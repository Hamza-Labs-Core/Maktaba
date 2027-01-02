package main

import (
	"path/filepath"
	"testing"
)

func TestCloudWebFromAPI(t *testing.T) {
	for _, tc := range []struct{ api, want string }{
		{"https://api.maktaba.tv", "https://app.maktaba.tv"},
		{"http://api.example:8080/v1/", "http://app.example:8080"},
		{"https://api.example/path?query=1#fragment", "https://app.example"},
		{"https://example", ""},
		{"https://other.api.example", ""},
		{"", ""},
		{"//api.example", ""},
		{"https://api.example:invalid", ""},
		{"https://api.example/%zz", ""},
	} {
		if got := cloudWebFromAPI(tc.api); got != tc.want {
			t.Errorf("cloudWebFromAPI(%q) = %q, want %q", tc.api, got, tc.want)
		}
	}
}

func TestLicenseRefresherManageURL(t *testing.T) {
	t.Setenv("MAKTABA_CLOUD_IDENTITY", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("MAKTABA_LICENSE_SERVER", "")
	for _, tc := range []struct{ override, want string }{
		{"", "https://app.maktaba.tv/billing"},
		{"https://portal.example/cloud/", "https://portal.example/cloud/billing"},
	} {
		t.Setenv("MAKTABA_CLOUD_WEB_URL", tc.override)
		_, _, got := licenseRefresher(nil, nil, nil, nil)
		if got != tc.want {
			t.Errorf("manage URL with override %q = %q, want %q", tc.override, got, tc.want)
		}
	}
}
