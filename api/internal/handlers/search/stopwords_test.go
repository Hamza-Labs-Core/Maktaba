package search

import (
	"reflect"
	"testing"
)

func TestContentWords(t *testing.T) {
	for _, c := range []struct {
		q    string
		want []string
	}{
		{"how to pray", []string{"pray"}},
		{"How To Pray?", []string{"Pray?"}},
		{"the prayer of the night", []string{"prayer", "night"}},
		{"كيف الصلاة في المسجد", []string{"الصلاة", "المسجد"}},
		{"كَيْفَ أصلي", []string{"أصلي"}},
		{"وفي الصبر من الأجر", []string{"الصبر", "الأجر"}},
		// على is a particle, علي a name (ى is not folded to ي here)
		{"على علي", []string{"علي"}},
		// a query of stop words only keeps them all
		{"how to", []string{"how", "to"}},
		{"من هو", []string{"من", "هو"}},
		// Qur'an stays one word, as the parser reads it
		{"reading the Qur'an", []string{"reading", "Qur'an"}},
		// once each
		{"pray pray Pray", []string{"pray"}},
		// operators: the query as typed
		{`"how to pray"`, nil},
		{"pray -fast", nil},
	} {
		if got := contentWords(c.q); !reflect.DeepEqual(got, c.want) {
			t.Errorf("contentWords(%q) = %q, want %q", c.q, got, c.want)
		}
	}
	if got := contentQuery("how to pray"); got != "pray" {
		t.Errorf("contentQuery = %q", got)
	}
	if got := contentQuery(`"how to"`); got != `"how to"` {
		t.Errorf("contentQuery with a phrase = %q", got)
	}
}
