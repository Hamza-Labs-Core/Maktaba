package updates

import (
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
)

// A release is the same version with its tag's v, with spaces around it or as packages write
// it, and the updates read it by the one rule the plugins and components use (story 54.45):
// were the two to differ, a tagged server would refuse its own packages.
func TestNormalizeVersionIsTheComponentsRule(t *testing.T) {
	for in, want := range map[string]string{
		"1.5.0":          "1.5.0",
		"v1.5.0":         "1.5.0",
		" v1.5.0\n":      "1.5.0",
		"v1.5.0-rc.1":    "1.5.0-rc.1",
		"dev":            "dev",
		"":               "",
		"vv1.5.0":        "v1.5.0", // one v only: this is no release's version
		"1.5.0-v2.build": "1.5.0-v2.build",
	} {
		got := NormalizeVersion(in)
		if got != want {
			t.Errorf("NormalizeVersion(%q) = %q, want %q", in, got, want)
		}
		if c := components.CleanVersion(in); c != got {
			t.Errorf("%q: updates read %q and the components %q", in, got, c)
		}
	}
}

func TestValidVersion(t *testing.T) {
	for in, want := range map[string]bool{
		"1.5.0": true, "v1.5.0": true, " v1.5.0 ": true, "v1.5.0-rc.1": true,
		"": false, "dev": false, "1.5": false, "vv1.5.0": false, "v 1.5.0": false, "1.5.0-": false, "1.5.0/../x": false,
	} {
		if got := ValidVersion(in); got != want {
			t.Errorf("ValidVersion(%q) = %v, want %v", in, got, want)
		}
	}
}
