package textnorm

import (
	"strings"
	"testing"
)

// #1803's follow-up: one core for a word whatever clitic it carries, for SQLite's line search.
func TestCore(t *testing.T) {
	for _, w := range []string{"الصلاة", "للصلاة", "والصلاة", "بالصلاة", "فالصلاة", "كالصلاة", "وللصلاة",
		"صلاة", "صلاه", "صلاته", "صلاتهم", "صلاتها", "صلاتهن", "صلاتكم", "صلاتنا", "صلاتي", "صلاتك"} {
		if got := Core(w); got != "صلا" {
			t.Errorf("Core(%q) = %q, want صلا", w, got)
		}
	}
	for w, want := range map[string]string{
		"المدرسة": "مدرس", "مدرسته": "مدرس", "بالمسجد": "مسجد", "مسجدنا": "مسجد",
		// a step that would leave fewer than three letters is not taken
		"علي": "علي", "على": "على", "بيته": "بيت", "الوجه": "وجه", "حكم": "حكم", "البر": "البر",
		// the name of God
		"الله": "الله", "والله": "والله", "بالله": "بالله", "لله": "لله",
		// not only Arabic letters: as written
		"الصَّلاة": "الصَّلاة", "prayer": "prayer", "صلاة2": "صلاة2", "": "",
	} {
		if got := Core(w); got != want {
			t.Errorf("Core(%q) = %q, want %q", w, got, want)
		}
	}
	// the core is part of the word as written: LIKE on it finds every line LIKE on the word did
	for _, w := range []string{"الصلاة", "صلاتهم", "مدرسته", "والكتاب", "قلبي", "نعمة"} {
		if !strings.Contains(w, Core(w)) {
			t.Errorf("Core(%q) = %q is not part of the word", w, Core(w))
		}
	}
}
