package components

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// The store tags a plugin with the kind the home would give it (story 54.54): both read
// these cases (store/checks/work.test.ts).
func TestPluginWorkIsTheStores(t *testing.T) {
	raw, err := os.ReadFile("../plugins/testdata/work.json")
	if err != nil {
		t.Fatal(err)
	}
	type rule struct {
		Name, Response                    string
		Required, Optional, Starts, Gives []string
	}
	var cases struct{ Plugins, Rule []rule }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Plugins) == 0 || len(cases.Rule) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range cases.Plugins {
		starts, gives := PluginWork(c.Required, c.Optional)
		if !slices.Equal(starts, c.Starts) || !slices.Equal(gives, c.Gives) || ResponseOf(starts, gives) != c.Response {
			t.Errorf("%s: %v %v %s", c.Name, starts, gives, ResponseOf(starts, gives))
		}
	}
	for _, c := range cases.Rule {
		if got := ResponseOf(c.Starts, c.Gives); got != c.Response {
			t.Errorf("%v %v: %s, want %s", c.Starts, c.Gives, got, c.Response)
		}
	}
}
