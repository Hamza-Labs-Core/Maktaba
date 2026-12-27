package quranmark

import (
	"os"
	"strings"
	"testing"
)

func vtt(cues ...string) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		b.WriteString("00:00:01.000 --> 00:00:02.000\n" + c + "\n\n")
	}
	return b.String()
}

func q(s string) string { return Open + s + Close }

func TestVTT(t *testing.T) {
	const speech = "ثم ننتقل إلى الدرس التالي في هذا الباب"
	for name, c := range map[string]struct{ in, want []string }{
		"speech stays": {[]string{speech}, []string{speech}},
		"a verse, and not the speech round it": {
			[]string{speech, "الحمد لله رب العالمين", speech},
			[]string{speech, q("الحمد لله رب العالمين"), speech},
		},
		"one split over cues": {
			[]string{"قل هو", "الله أحد الله", "الصمد لم يلد"},
			[]string{q("قل هو"), q("الله أحد الله"), q("الصمد لم يلد")},
		},
		"with vowel marks and other spellings": {
			[]string{"الحَمْدُ لِلَّهِ رَبِّ العالمين، الرحمـن الرحيم"},
			[]string{q("الحَمْدُ لِلَّهِ رَبِّ العالمين، الرحمـن الرحيم")},
		},
		"a verse in a sentence marks the whole cue": {
			[]string{"قال تعالى إن الله على كل شيء قدير وهذا يدل"},
			[]string{q("قال تعالى إن الله على كل شيء قدير وهذا يدل")},
		},
		"three words are not enough": {
			[]string{"الحمد لله رب البيت"}, []string{"الحمد لله رب البيت"},
		},
		"a misheard cue between two verses": {
			[]string{"مالك يوم الدين إياك نعبد", "وإياك نستهين", "اهدنا الصراط المستقيم صراط الذين"},
			[]string{q("مالك يوم الدين إياك نعبد"), q("وإياك نستهين"), q("اهدنا الصراط المستقيم صراط الذين")},
		},
		"two cues between stay": {
			[]string{"مالك يوم الدين إياك نعبد", speech, speech, "اهدنا الصراط المستقيم صراط الذين"},
			[]string{q("مالك يوم الدين إياك نعبد"), speech, speech, q("اهدنا الصراط المستقيم صراط الذين")},
		},
		"a voice, tags and two lines": {
			[]string{"<v الشيخ><i>الحمد لله</i>\nرب العالمين"},
			[]string{"<v الشيخ>" + q("الحمد لله\nرب العالمين")},
		},
		"a voice closed part way": {
			[]string{"<v الشيخ>الحمد لله</v> رب العالمين"}, []string{"<v الشيخ>" + q("الحمد لله رب العالمين")},
		},
		"a stray end tag cannot end the span": {
			[]string{"</c>الحمد لله رب العالمين"}, []string{q("الحمد لله رب العالمين")},
		},
		"a tag that is never closed": {
			[]string{"الحمد لله رب العالمين <b"}, []string{q("الحمد لله رب العالمين ")},
		},
		"character references": {
			[]string{"الحمد&nbsp;لله رب&rlm; العالمين &amp;"}, []string{q("الحمد&nbsp;لله رب&rlm; العالمين &amp;")},
		},
		"a line of spaces is text": {
			[]string{"قال\n \nالحمد لله رب العالمين"}, []string{q("قال\n \nالحمد لله رب العالمين")},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := string(VTT([]byte(vtt(c.in...)))); got != vtt(c.want...) {
				t.Errorf("got\n%s\nwant\n%s", got, vtt(c.want...))
			}
		})
	}
}

func TestVTTKeepsTheRest(t *testing.T) {
	in := "WEBVTT\r\nX-TIMESTAMP-MAP=MPEGTS:0,LOCAL:00:00:00.000\r\n\r\nNOTE الحمد لله رب العالمين\r\n\r\n" +
		"7\r\n00:01.000 --> 00:02.000 line:0\r\nالحمد لله رب العالمين"
	want := strings.TrimSuffix(in, "الحمد لله رب العالمين") + q("الحمد لله رب العالمين")
	if got := string(VTT([]byte(in))); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	for _, s := range []string{"", "WEBVTT\n", "00:01.000 --> 00:02.000", "00:01.000 --> 00:02.000\n<v"} {
		if got := string(VTT([]byte(s))); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
}

func TestLineEndings(t *testing.T) {
	in, want := vtt("الحمد لله رب العالمين", "شكرا"), vtt(q("الحمد لله رب العالمين"), "شكرا")
	for _, nl := range []string{"\r", "\n", "\r\n"} {
		if got := string(VTT([]byte(strings.ReplaceAll(in, "\n", nl)))); got != strings.ReplaceAll(want, "\n", nl) {
			t.Errorf("with %q: %q", nl, got)
		}
	}
}

// A file too large to look through has every cue marked, never none.
func TestATooLargeFileIsAllMarked(t *testing.T) {
	if got := string(mark([]byte(vtt("شكرا", "نعم")), 10)); got != vtt(q("شكرا"), q("نعم")) {
		t.Error(got)
	}
}

// Every surah read out, eight words to a cue as subtitles are cut, is marked whole.
func TestEverySurahIsMarked(t *testing.T) {
	words := quran().words
	if len(words) < 77000 {
		t.Fatalf("only %d words of the text", len(words))
	}
	var cues []string
	for i := 0; i < len(words); i += 8 {
		cues = append(cues, strings.Join(words[i:min(i+8, len(words))], " "))
	}
	got := string(VTT([]byte(vtt(cues...))))
	if n := strings.Count(got, Open); n != len(cues) {
		t.Errorf("%d of %d cues marked", n, len(cues))
	}
}

// The text is the pipeline's, byte for byte (Tanzil's terms: verbatim copies only).
func TestTheTextIsThePipelines(t *testing.T) {
	for _, f := range []string{"quran-simple-clean.txt", "LICENSE-TANZIL.txt"} {
		theirs, err := os.ReadFile("../../../pipeline/src/maktaba_pipeline/data/quran/" + f)
		if err != nil {
			t.Fatal(err)
		}
		ours, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if string(ours) != string(theirs) {
			t.Errorf("%s is not the pipeline's copy", f)
		}
	}
}
