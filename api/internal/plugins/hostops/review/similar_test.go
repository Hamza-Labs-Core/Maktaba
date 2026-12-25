package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type foldFixture struct {
	FoldCases []struct {
		Input string `json:"input"`
		Key   string `json:"key"`
	} `json:"fold_cases"`
	SpanCases []struct {
		Text          string `json:"text"`
		Query         string `json:"query"`
		Mode          string `json:"mode"`
		Replacement   string `json:"replacement"`
		ExpectedSpans []struct {
			CharStart int    `json:"char_start"`
			CharLen   int    `json:"char_len"`
			Matched   string `json:"matched"`
		} `json:"expected_spans"`
		ExpectedAfter string `json:"expected_after"`
	} `json:"span_cases"`
}

func loadFoldFixture(t *testing.T) foldFixture {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "..", "shared", "testdata", "review_fold.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f foldFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestSharedFoldAndPunctuationFixture(t *testing.T) {
	f := loadFoldFixture(t)
	if len(f.FoldCases) == 0 || len(f.SpanCases) == 0 {
		t.Fatal("empty review_fold.json fixture")
	}
	for _, tc := range f.FoldCases {
		if got := FoldKey(tc.Input); got != tc.Key {
			t.Errorf("FoldKey(%q) = %q, want %q", tc.Input, got, tc.Key)
		}
	}
	// Vocabulary Key() preserves internal punctuation (e.g. English hyphens/apostrophes)
	// for backward compatibility with existing vocabulary/vocab_pairs rows, while FoldKey()
	// strips punctuation to match Python's maktaba_pipeline.text.arabic.fold.
	if got := Key("al-Bukhari"); got != "al-bukhari" {
		t.Errorf("Key(al-Bukhari) = %q, want al-bukhari", got)
	}
	if got := Key("don't"); got != "don't" {
		t.Errorf("Key(don't) = %q, want don't", got)
	}
	if got := FoldKey("al-Bukhari"); got != "albukhari" {
		t.Errorf("FoldKey(al-Bukhari) = %q, want albukhari", got)
	}
	for _, sc := range f.SpanCases {
		got := FindSpans(sc.Text, sc.Query, sc.Mode == "exact", sc.Mode == "folded", sc.Mode == "fuzzy")
		if len(got) != len(sc.ExpectedSpans) {
			t.Fatalf("FindSpans(%q, %q, %s) = %+v, want %+v", sc.Text, sc.Query, sc.Mode, got, sc.ExpectedSpans)
		}
		for i, want := range sc.ExpectedSpans {
			if got[i].CharStart != want.CharStart || got[i].CharLen != want.CharLen || got[i].Matched != want.Matched {
				t.Errorf("span[%d] of %q = %+v, want %+v", i, sc.Text, got[i], want)
			}
		}
		// Apply right-to-left and assert punctuation is preserved.
		rs := []rune(sc.Text)
		rep := []rune(sc.Replacement)
		for i := len(got) - 1; i >= 0; i-- {
			sp := got[i]
			next := make([]rune, 0, len(rs)-sp.CharLen+len(rep))
			next = append(next, rs[:sp.CharStart]...)
			next = append(next, rep...)
			next = append(next, rs[sp.CharStart+sp.CharLen:]...)
			rs = next
		}
		if string(rs) != sc.ExpectedAfter {
			t.Errorf("replaced %q = %q, want %q", sc.Text, string(rs), sc.ExpectedAfter)
		}
	}
}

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
	// Folded + auto_apply must be rejected to prevent Arabic homograph rewrites (علي vs على).
	badFolded := RuleBody{Scope: "global", Wrong: "على", RightText: "علي", MatchMode: "folded", Action: "auto_apply"}
	if f, _ := badFolded.validate(); f != "match_mode" {
		t.Fatalf("folded auto_apply rule got field %q, want match_mode", f)
	}
	// Exact + auto_apply is accepted.
	okExact := RuleBody{Scope: "global", Wrong: "البخارى", RightText: "البخاري", MatchMode: "exact", Action: "auto_apply"}
	if f, why := okExact.validate(); f != "" {
		t.Fatalf("exact auto_apply rejected: %s: %s", f, why)
	}
	// auto_apply with omitted match_mode defaults to exact.
	defAuto := RuleBody{Scope: "global", Wrong: "البخارى", RightText: "البخاري", Action: "auto_apply"}
	if f, why := defAuto.validate(); f != "" || defAuto.MatchMode != "exact" {
		t.Fatalf("default auto_apply = (%q, %q) mode=%q", f, why, defAuto.MatchMode)
	}
}

func TestBuildSimilarTSQueryMultiWordAndExactHarakat(t *testing.T) {
	// Punctuation-only query yields empty tsquery (rejected with 400 by SearchSimilar).
	if q := buildSimilarTSQuery([]string{"!!!", "،،،"}, nil, nil, true, true); q != "" {
		t.Fatalf("punctuation-only tsquery = %q, want empty", q)
	}
	// Exact-only preserves combining harakat so search_tsv matches raw tokens.
	if q := buildSimilarTSQuery([]string{"البُخاري"}, nil, nil, false, false); q != "البُخاري" {
		t.Fatalf("exact harakat tsquery = %q, want البُخاري", q)
	}
	// Multi-word folded expands EACH word with corpus spellings and final-letter variants.
	variants := map[string][]string{
		"الامام":  {"الإمام", "الامام"},
		"البخاري": {"البخاري", "البخارى"},
	}
	got := buildSimilarTSQuery([]string{"الإمام", "البخاري"}, variants, nil, true, true)
	want := "(الإمام | الامام) <-> (البخاري | البخارى)"
	if got != want {
		t.Fatalf("multi-word folded tsquery = %q, want %q", got, want)
	}
}
