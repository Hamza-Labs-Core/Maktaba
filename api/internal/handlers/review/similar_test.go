package review

import "testing"

func TestFindSpansArabicExactFoldedFuzzy(t *testing.T) {
	text := "قال الامام البُخاري رحمه الله ثم قال البخارى في صحيحه"
	// Exact matches only literal spelling
	exact := FindSpans(text, "البُخاري", true, false, false)
	if len(exact) != 1 || exact[0].Kind != "exact" || exact[0].Matched != "البُخاري" {
		t.Fatalf("exact = %+v", exact)
	}
	// Folded matches both البُخاري (harakat) and البخارى (alef maqsura)
	folded := FindSpans(text, "البخاري", false, true, false)
	if len(folded) != 2 {
		t.Fatalf("folded = %+v, want 2 matches", folded)
	}
	// Multi-word Arabic folded phrase
	phrase := FindSpans(text, "الإمام البخاري", false, true, false)
	if len(phrase) != 1 || phrase[0].Matched != "الامام البُخاري" {
		t.Fatalf("phrase = %+v", phrase)
	}
	// Fuzzy Damerau-Levenshtein distance 1
	fuzzy := FindSpans("روى البخري الحديث", "البخاري", false, false, true)
	if len(fuzzy) != 1 || fuzzy[0].Kind != "fuzzy" || fuzzy[0].Matched != "البخري" {
		t.Fatalf("fuzzy = %+v", fuzzy)
	}
}

func TestRuleBodyValidate(t *testing.T) {
	b := RuleBody{Scope: "global", Wrong: "الصلوة", RightText: "الصلاة"}
	if f, why := b.validate(); f != "" {
		t.Fatalf("valid global rule rejected: %s: %s", f, why)
	}
	bad := RuleBody{Scope: "speaker", Wrong: "x", RightText: "y"}
	if f, _ := bad.validate(); f != "scope_id" {
		t.Fatalf("scoped rule without scope_id got field %q", f)
	}
}
