package quranmark

import (
	"os"
	"slices"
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
		"three words among others are not enough": {
			[]string{"الحمد لله رب البيت"}, []string{"الحمد لله رب البيت"},
		},
		"a short verse alone": {
			[]string{speech, "الله الصمد", speech}, []string{speech, q("الله الصمد"), speech},
		},
		"a short whole verse in a sentence": {
			[]string{"ثم قال الله الصمد أي السيد"}, []string{q("ثم قال الله الصمد أي السيد")},
		},
		"a few words of a verse alone": {
			[]string{speech, "إنا لله", speech}, []string{speech, q("إنا لله"), speech},
		},
		"a verse that begins with the last word of a short one": {
			[]string{speech, "مالك يوم الدين", "عند الله الإسلام وهذا مثال", speech},
			[]string{speech, q("مالك يوم الدين"), q("عند الله الإسلام وهذا مثال"), speech},
		},
		"a verse of one word alone": {
			[]string{speech, "مدهامتان", speech}, []string{speech, q("مدهامتان"), speech},
		},
		"a verse of one word in speech stays": {
			[]string{"نبدأ بعد العصر الدرس"}, []string{"نبدأ بعد العصر الدرس"},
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
		"a line break as a tag": {
			[]string{"الحمد لله<br>رب<BR />العالمين"}, []string{q("الحمد لله\nرب\nالعالمين")},
		},
		"a line of nothing but tags leaves no empty line": {
			[]string{"قال\n<i></i>\nالحمد لله رب العالمين\n<b></b>"}, []string{q("قال\nالحمد لله رب العالمين")},
		},
		"a tag inside an arrow leaves no arrow": {
			[]string{"--<b>> الحمد لله رب العالمين"}, []string{q("--&gt; الحمد لله رب العالمين")},
		},
		"line feed then carriage return is one line end": {
			[]string{"قال\n\rالحمد لله رب العالمين"}, []string{q("قال\nالحمد لله رب العالمين")},
		},
		"zero-width characters between words and inside them": {
			[]string{"الحمد\u200bلله رب العالمين", "ملك\ufeff الناس إل\u200bه الناس"},
			[]string{q("الحمد\u200bلله رب العالمين"), q("ملك\ufeff الناس إل\u200bه الناس")},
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

// Every verse alone in a cue, whatever its length, is marked.
func TestEveryVerseAloneIsMarked(t *testing.T) {
	n := 0
	for line := range strings.Lines(text) {
		p := strings.SplitN(strings.TrimSpace(line), "|", 3)
		if len(p) != 3 || strings.HasPrefix(line, "#") {
			continue
		}
		if n++; n%verseEvery != 0 {
			continue
		}
		if got := string(VTT([]byte(vtt("شكرا", p[2], "شكرا")))); got != vtt("شكرا", q(p[2]), "شكرا") {
			t.Errorf("%s:%s is not marked", p[0], p[1])
		}
	}
	if n != 6236 {
		t.Errorf("%d verses of 6236", n)
	}
}

// The text is word for word the pipeline's, which has no vowel marks, and has a word for each
// of its own.
func TestTheTextIsThePipelines(t *testing.T) {
	clean, err := os.ReadFile("../../../pipeline/src/maktaba_pipeline/data/quran/quran-simple-clean.txt")
	if err != nil {
		t.Fatal(err)
	}
	signs := strings.NewReplacer("\u06de", "", "\u06e9", "")
	verses := func(text string) (out []string) {
		for line := range strings.Lines(text) {
			if p := strings.SplitN(strings.TrimSpace(line), "|", 3); len(p) == 3 && line[0] != '#' {
				// the clean one has the pause marks, as words of their own
				out = append(out, p[0]+"|"+p[1]+"|"+strings.Join(strings.Fields(signs.Replace(letters(p[2]))), " "))
			}
		}
		return out
	}
	ours, theirs := verses(text), verses(string(clean))
	if len(ours) != 6236 || !slices.Equal(ours, theirs) {
		t.Errorf("%d verses, not the pipeline's %d", len(ours), len(theirs))
	}
	ix := quran()
	if len(ix.words) != len(ix.real) {
		t.Fatalf("%d words, %d in the text", len(ix.words), len(ix.real))
	}
	for i, real := range ix.real {
		if w := fold(real, false); len(w) != 1 || w[0] != ix.words[i] {
			t.Fatalf("word %d is %q, folded %q", i, real, ix.words[i])
		}
	}
	if !strings.Contains(text, "PLEASE DO NOT REMOVE OR CHANGE THIS COPYRIGHT BLOCK") {
		t.Error("the text lost its notice")
	}
}

// Whatever a cue holds, marking keeps every cue, and a verse in it is inside one whole span.
func FuzzVTT(f *testing.F) {
	for _, s := range []string{"قال", "<i>قال</i>\n", "</c>", "<v a>قال</v>\n<b>", "<br>\r\n<", "&lt;c&gt;\n\r", "\r\n \r"} {
		f.Add(s, s)
	}
	const verse = "الحمد لله رب العالمين"
	f.Fuzz(func(t *testing.T, before, after string) {
		// a line with the arrow is a cue of its own, and an open tag swallows what follows it
		if strings.Contains(before+after, "-->") || strings.LastIndex(before, "<") > strings.LastIndex(before, ">") {
			t.Skip()
		}
		in := []byte(vtt("one", before+"\n"+verse+" "+after, "two"))
		if n := len(cueTexts(in)); n != 3 {
			t.Skip() // an empty line in the cue ended it
		}
		c := cueTexts(in)[1]
		if !strings.Contains(string(in[c.from:c.to]), verse) {
			t.Skip()
		}
		out := VTT(in)
		cues := cueTexts(out)
		if len(cues) != 3 {
			t.Fatalf("%d cues of 3 in %q", len(cues), out)
		}
		text := string(out[cues[1].from:cues[1].to])
		body, opened := strings.CutPrefix(text[voice(text):], Open)
		body, closed := strings.CutSuffix(body, Close)
		if !opened || !closed || strings.ContainsRune(body, '<') || !strings.Contains(body, verse) {
			t.Fatalf("%q became %q", in[c.from:c.to], text)
		}
	})
}
