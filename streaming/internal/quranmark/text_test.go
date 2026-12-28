package quranmark

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"
)

// every is how far apart the passages are that the scans of the whole text try. All of them take
// minutes with the race detector: QURANMARK_SCAN=all, for a change to what counts as a verse.
var every = func() int {
	if os.Getenv("QURANMARK_SCAN") == "all" {
		return 1
	}
	return scanEvery
}()

// verseEvery is the same for the verses, a twelfth as many as the words.
var verseEvery = max(1, every/12)

// TestMain reads the text first, so that no test's time has it.
func TestMain(m *testing.M) {
	quran()
	os.Exit(m.Run())
}

func TestText(t *testing.T) {
	const speech = "ثم ننتقل إلى الدرس التالي في هذا الباب"
	stays := func(s ...string) struct{ in, want []string } { return struct{ in, want []string }{s, s} }
	for name, c := range map[string]struct{ in, want []string }{
		"speech": stays(speech),
		"a verse quoted in a sentence": {
			[]string{"قال تعالى: «الحمد لله رب العالمين»، وهذا يدل", "قال تعالى قل هو الله احد وهذا يدل"},
			[]string{"قال تعالى: «الْحَمْدُ لِلَّهِ رَبِّ الْعَالَمِينَ»، وهذا يدل", "قال تعالى قُلْ هُوَ اللَّهُ أَحَدٌ وهذا يدل"},
		},
		"a verse's words that a sentence governs": stays("إن الحمد لله رب العالمين دائما"),
		"one split over cues, its lines kept": {
			[]string{speech + "\nقل هو", "الله أحد الله", "الصمد\nلم يلد ولم يولد"},
			[]string{speech + "\nقُلْ هُوَ", "اللَّهُ أَحَدٌ اللَّهُ", "الصَّمَدُ\nلَمْ يَلِدْ وَلَمْ يُولَدْ"},
		},
		"a few words of a verse may be speech": stays("وهو على كل شيء قدير في علمه"),
		"a supplication with a verse's words":  stays("اللهم رب السماوات السبع ورب العرش العظيم، ربنا ورب كل شيء"),
		"a short verse alone": {
			[]string{speech, "«الله الصمد»", speech + ".", "الله الصمد", speech},
			[]string{speech, "«اللَّهُ الصَّمَدُ»", speech + ".", "اللَّهُ الصَّمَدُ", speech},
		},
		"a short verse in a sentence": stays("ثم قال الله الصمد أي السيد", "يا مالك يوم الدين إياك أسأل"),
		"eight words of a verse": {
			[]string{"كما في إن الله يأمركم أن تؤدوا الأمانات إلى أهلها فتأمل"},
			[]string{"كما في إِنَّ اللَّهَ يَأْمُرُكُمْ أَن تُؤَدُّوا الْأَمَانَاتِ إِلَىٰ أَهْلِهَا فتأمل"},
		},
		"another word is never put right": stays("إن الله يأمركم أن تؤدوا الأمانة إلى أهلها"),
		"nor made another verse's": {
			[]string{"عليه آباءنا أولو كان آباؤهم لا يعقلون شيئا ولا يهتدون. يا إخوة"},
			[]string{"عَلَيْهِ آبَاءَنَا أَوَلَوْ كَانَ آبَاؤُهُمْ لَا يَعْقِلُونَ شَيْئًا وَلَا يَهْتَدُونَ. يا إخوة"},
		},
		"the verse, not one that begins with the word before": {
			[]string{"قال: «رب السماوات والأرض وما بينهما الرحمن لا يملكون منه خطابا»"},
			[]string{"قال: «رَّبِّ السَّمَاوَاتِ وَالْأَرْضِ وَمَا بَيْنَهُمَا الرَّحْمَٰنِ لَا يَمْلِكُونَ مِنْهُ خِطَابًا»"},
		},
		"marks that say otherwise":    stays("الحمدَ لله رب العالمين", "لَقَدْ كَفَرَ الَّذِينَ قَالُوا إِنَّ اللَّهَ هُوَ الْمَسِيحُ ابْنُ مَرْيَمَ"),
		"a hamza that says otherwise": stays("أنا أعطيناك الكوثر"),
		"some of a verse's marks": {
			[]string{"الحمدُ لله رب العالمين"}, []string{"الْحَمْدُ لِلَّهِ رَبِّ الْعَالَمِينَ"},
		},
		"a word that verses with the same letters vowel in two ways": {
			[]string{"لقد كفر الذين قالوا ان الله هو المسيح ابن مريم"},
			[]string{"لقد كَفَرَ الَّذِينَ قَالُوا إِنَّ اللَّهَ هُوَ الْمَسِيحُ ابْنُ مَرْيَمَ"},
		},
		"a verse's words that go on as another verse": stays("خلق الإنسان", "من عجل", speech, "وبدأ", "خلق الإنسان", "من طين",
			speech, "لا إله إلا هو", "الرحمن الرحيم"),
		"a sentence that ends in the next cue": stays("الله هو", "مالك يوم الدين", "هو", "رب موسى وهارون", speech, "الله الصمد"),
		"a quotation in a longer passage's words": {
			[]string{"قال: «رب السماوات والأرض وما بينهما إن كنتم موقنين»", speech, "قال رب السماوات والأرض وما بينهما إن كنتم موقنين"},
			[]string{"قال: «رب السَّمَاوَاتِ وَالْأَرْضِ وَمَا بَيْنَهُمَا إِن كُنتُم مُّوقِنِينَ»", speech, "قال رب السَّمَاوَاتِ وَالْأَرْضِ وَمَا بَيْنَهُمَا إِن كُنتُم مُّوقِنِينَ"},
		},
		"another reading that a cue's end parts": {
			[]string{"قال: «رب السماوات والأرض", "وما بينهما إن كنتم موقنين»", speech + ".", "الله يبسط الرزق", "لمن يشاء من عباده ويقدر"},
			[]string{"قال: «رب السَّمَاوَاتِ وَالْأَرْضِ", "وَمَا بَيْنَهُمَا إِن كُنتُم مُّوقِنِينَ»", speech + ".", "الله يَبْسُطُ الرِّزْقَ", "لِمَن يَشَاءُ مِنْ عِبَادِهِ وَيَقْدِرُ"},
		},
		"the words that begin a quotation": {
			[]string{"قال الله: «يولج الليل في النهار ويولج النهار في الليل وهو عليم بذات الصدور»", speech,
				"يقول الله", "ذلك هدى الله يهدي به من يشاء من عباده", speech, "يقول الله ذلك هدى الله يهدي به من يشاء من عباده"},
			[]string{"قال الله: «يُولِجُ اللَّيْلَ فِي النَّهَارِ وَيُولِجُ النَّهَارَ فِي اللَّيْلِ وَهُوَ عَلِيمٌ بِذَاتِ الصُّدُورِ»", speech,
				"يقول الله", "ذَٰلِكَ هُدَى اللَّهِ يَهْدِي بِهِ مَن يَشَاءُ مِنْ عِبَادِهِ", speech, "يقول الله ذَٰلِكَ هُدَى اللَّهِ يَهْدِي بِهِ مَن يَشَاءُ مِنْ عِبَادِهِ"},
		},
		"the words after one": {
			[]string{"قل يا قوم اعملوا على مكانتكم إني عامل فسوف تعلمون.", "من هنا نفهم", "قل يا قوم اعملوا على مكانتكم إني عامل فسوف تعلمون من هنا نفهم"},
			[]string{"قُلْ يَا قَوْمِ اعْمَلُوا عَلَىٰ مَكَانَتِكُمْ إِنِّي عَامِلٌ فَسَوْفَ تَعْلَمُونَ.", "من هنا نفهم",
				"قُلْ يَا قَوْمِ اعْمَلُوا عَلَىٰ مَكَانَتِكُمْ إِنِّي عَامِلٌ فَسَوْفَ تَعْلَمُونَ من هنا نفهم"},
		},
		"a pause in a verse": {
			[]string{"إياك نعبد، وإياك نستعين، اهدنا الصراط المستقيم"},
			[]string{"إِيَّاكَ نَعْبُدُ، وَإِيَّاكَ نَسْتَعِينُ، اهْدِنَا الصِّرَاطَ الْمُسْتَقِيمَ"},
		},
		"a small alif that the verse has not":       stays("مَٰلِكِ الناس"),
		"a sentence that goes on into the next cue": stays("إن", "الحمد لله رب العالمين", speech, "الحمد لله رب العالمين دائما"),
		"a verse after the end of a sentence": {
			[]string{"انتهى الدرس.", "الحمد لله رب العالمين دائما"},
			[]string{"انتهى الدرس.", "الْحَمْدُ لِلَّهِ رَبِّ الْعَالَمِينَ دائما"},
		},
		"a doubling or a hamza the verse has not": stays("لم يلد ولم يولّد", "أهدنا الصراط المستقيم",
			"لّقد خلقنا الإنسان في أحسن تقويم"),
		"the same verse without them": {
			[]string{"لقد خلقنا الإنسان في أحسن تقويم"}, []string{"لَقَدْ خَلَقْنَا الْإِنسَانَ فِي أَحْسَنِ تَقْوِيمٍ"},
		},
		"a verse whose letters are other words elsewhere": stays("خلق الإنسان", speech, "الرحمن الرحيم"),
		"a tag inside a word":                             stays("قال تعالى قل هو الله أحد<i>نا</i>", "قال تعالى قل هو الله أحد<i>\u200fنا</i>"),
		"a mark apart from its letter":                    stays("قل هو الله أحد<i>\u064e</i>", "قل هو الله أحد&#1614;"),
		"unseen characters are no punctuation":            stays("إن", "&nbsp;الحمد لله رب العالمين دائما", "إن", "\u200fالحمد لله رب العالمين دائما"),
		"a voice, tags and references": {
			[]string{"<v الحمد لله><i>&#34;الحمد لله</i> رب<b> العالمين</b>&#34;&nbsp;قال"},
			[]string{"<v الحمد لله><i>&#34;الْحَمْدُ لِلَّهِ</i> رَبِّ<b> الْعَالَمِينَ</b>&#34;&nbsp;قال"},
		},
		"nothing after a tag never closed": stays("قال <b الحمد لله رب العالمين"),
		"a number between": {
			[]string{"الله الصمد (2) لم يلد ولم يولد"}, []string{"الله الصمد (2) لَمْ يَلِدْ وَلَمْ يُولَدْ"},
		},
		"other scripts": {
			[]string{"Praise be to God: الحمد لله رب العالمين amen"},
			[]string{"Praise be to God: الْحَمْدُ لِلَّهِ رَبِّ الْعَالَمِينَ amen"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			want := vtt(c.want...)
			if !slices.Equal(c.in, c.want) {
				want = withNotice(want)
			}
			// a letter's marks may be typed in either order
			if got := string(Text([]byte(vtt(c.in...)))); norm.NFC.String(got) != norm.NFC.String(want) {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// withNotice is the file with the text's notice after its header.
func withNotice(vtt string) string {
	return strings.Replace(vtt, "WEBVTT\n\n", "WEBVTT\n\n"+notice+"\n\n", 1)
}

func TestTextNotice(t *testing.T) {
	const said, cue = "الحمد لله رب العالمين", "00:01.000 --> 00:02.000"
	verse := strings.Join(quran().real[4:8], " ")
	in := "WEBVTT\r\nX-TIMESTAMP-MAP=MPEGTS:0,LOCAL:00:00:00.000\r\n\r\n" + cue + "\r\n" + said
	want := "WEBVTT\r\nX-TIMESTAMP-MAP=MPEGTS:0,LOCAL:00:00:00.000\r\n\r\n" + notice + "\r\n\r\n" + cue + "\r\n" + verse
	if got := string(Text([]byte(in))); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// A file with no header has nowhere for the notice, so it is left alone.
func TestTextWithNoHeader(t *testing.T) {
	for _, in := range []string{"WEBVTT\n00:01.000 --> 00:02.000\nالله الصمد", "00:01.000 --> 00:02.000\nالله الصمد",
		"\n00:01.000 --> 00:02.000\nالله الصمد"} {
		if got := string(Text([]byte(in))); got != in {
			t.Errorf("%q became %q", in, got)
		}
	}
}

// What is shown as the Quran's is always marked too, whatever is said round it.
func TestWhatIsShownIsMarked(t *testing.T) {
	for _, s := range []string{"الله الصمد", "مالك يوم الدين", "قال تعالى قل هو الله أحد"} {
		out := string(VTT(Text([]byte(vtt("شكرا.", s, "شكرا")))))
		if !strings.Contains(out, notice) || strings.Count(out, Open) != 1 {
			t.Errorf("%q became %q", s, out)
		}
	}
}

// Common words said over and over are looked through quickly.
func TestTextIsQuick(t *testing.T) {
	for _, s := range []string{"ان الله ", "إن الله ", "إِنَّ اللَّهَ "} {
		body := []byte(vtt(slices.Repeat([]string{strings.Repeat(s, 50)}, 12)...))
		began := time.Now()
		Text(body)
		if took := time.Since(began); took > 20*time.Second {
			t.Errorf("%s: took %v", s, took)
		} else {
			t.Log(took)
		}
	}
}

// Every surah said without a vowel mark, eight words to a cue, is shown in the text's own words,
// quickly enough for a player that waits for it.
func TestEverySurahIsShownInItsOwnWords(t *testing.T) {
	ix := quran()
	var said, own []string
	from := 0
	if verseEvery > 1 {
		from = int(ix.firsts[len(ix.firsts)-900]) // the unit tier's: the last surahs, whose verses are short
	}
	for i := from; i < len(ix.real); i += 8 {
		w := ix.real[i:min(i+8, len(ix.real))]
		own = append(own, strings.Join(w, " "))
		said = append(said, letters(strings.Join(w, " ")))
	}
	began := time.Now()
	got := string(Text([]byte(vtt(said...))))
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("took %v", took)
	}
	if got != withNotice(vtt(own...)) {
		t.Error("not the text's own words")
	}
}

// Each word of a verse said alone is shown as that verse has it, or left as it was said: never as
// another verse has it.
func TestAVerseAloneIsItselfOrLeft(t *testing.T) {
	ix := quran()
	left := 0
	for i := 0; i < len(ix.firsts); i += verseEvery {
		from, to := ix.firsts[i], int32(len(ix.words))
		if i+1 < len(ix.firsts) {
			to = ix.firsts[i+1]
		}
		own := ix.real[from:to]
		body := Text([]byte(vtt(letters(strings.Join(own, " ")))))
		c := cueTexts(body)[0]
		got := strings.Fields(string(body[c.from:c.to]))
		if len(got) != len(own) {
			t.Fatalf("%q became %q", own, got)
		}
		for k, w := range got {
			switch {
			case w == own[k]:
			case w == letters(own[k]):
				left++
			default:
				t.Errorf("%q in %q became %q", own[k], own, w)
			}
		}
	}
	t.Logf("%d words left as they were said", left)
	// those of one-word verses, and those that verses with the same letters vowel in two ways
	if left > 60 {
		t.Errorf("%d words left as they were said", left)
	}
}

// Passages of two to twelve words, said alone without its marks, are each shown as their own place has
// them, or left: the same letters elsewhere never give it their vowels.
func TestAShortPassageIsItsOwnOrLeft(t *testing.T) {
	ix := quran()
	for n := 2; n <= 12; n++ {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			t.Parallel()
			var cues []string
			for i := 0; i+n <= len(ix.real); i += every {
				// a word of no verse between, so that each stands alone
				cues = append(cues, letters(strings.Join(ix.real[i:i+n], " ")), "شكرا.")
			}
			body := Text([]byte(vtt(cues...)))
			for i, c := range cueTexts(body) {
				if i%2 == 1 {
					continue
				}
				got, own := strings.Fields(string(body[c.from:c.to])), ix.real[i/2*every:i/2*every+n]
				for k, w := range got {
					if w != own[k] && w != letters(own[k]) {
						t.Errorf("%q became %q", own, got)
						break
					}
				}
			}
		})
	}
}

// Every verse in a lecturer's words: his own stay as he said them, and the verse is shown as that
// verse has it, or left.
func TestEveryVerseInSpeech(t *testing.T) {
	ix := quran()
	for name, c := range map[string]struct{ before, after string }{
		"a colon":            {"وقال الله تعالى: ", ". من هنا نفهم"},
		"the next cue":       {"يقول الله|", "|من هذا نفهم"},
		"nothing between":    {"قال الله ", " وهذا يدل على"},
		"a word that quotes": {"قال تعالى ", " يا إخوة"},
		"a stop, then a cue": {"انتهى الدرس.|", ".|ثم إن الله"},
		"quotation marks":    {"وفي قوله «", "» أن الله"},
		"a pause":            {"نعم، ", "، والله أعلم"},
		"the Quran's words":  {"الذين ", " إن الله"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var file strings.Builder
			file.WriteString("WEBVTT\n\n")
			for i := 0; i < len(ix.firsts); i += verseEvery {
				said := c.before + letters(strings.Join(ix.verseWords(i), " ")) + c.after
				for _, cue := range strings.Split(said, "|") {
					file.WriteString("00:01.000 --> 00:02.000\n" + cue + "\n\n")
				}
				file.WriteString("00:01.000 --> 00:02.000\nشكرا.\n\n")
			}
			in := []byte(file.String())
			body := Text(in)
			var got, said []string
			for _, c := range cueTexts(body) {
				got = append(got, strings.Fields(string(body[c.from:c.to]))...)
			}
			for _, c := range cueTexts(in) {
				said = append(said, strings.Fields(string(in[c.from:c.to]))...)
			}
			if len(got) != len(said) {
				t.Fatalf("%d words became %d", len(said), len(got))
			}
			before, after := len(strings.Fields(strings.ReplaceAll(c.before, "|", " "))), len(strings.Fields(strings.ReplaceAll(c.after, "|", " ")))
			if strings.HasSuffix(c.before, "«") {
				before--
			}
			if !strings.HasPrefix(c.after, " ") && !strings.HasPrefix(c.after, "|") {
				after--
			}
			at, bad, shown := 0, 0, 0
			for i := 0; i < len(ix.firsts); i += verseEvery {
				own := ix.verseWords(i)
				n := before + len(own) + after
				for k := range n {
					w, plain := got[at+k], said[at+k]
					if w == plain {
						continue
					}
					shown++
					// said after "الله", 25:59 is word for word how 32:4 begins
					if k == before-1 && slices.ContainsFunc(ix.firsts, func(f int32) bool {
						return int(f)+sureRun < len(ix.real) && slices.Equal(ix.real[f:f+sureRun], got[at+k:min(at+k+sureRun, len(got))])
					}) {
						continue
					}
					if k < before || k >= before+len(own) || !strings.Contains(w, own[k-before]) {
						if bad++; bad <= 12 {
							t.Errorf("%s became %s", strings.Join(said[at:at+n], " "), strings.Join(got[at:at+n], " "))
						}
						break
					}
				}
				at += n + 1
			}
			t.Logf("%d words shown, %d verses wrong", shown, bad)
		})
	}
}

// Passages of eight to eleven words, cut by a cue's end near either of their own, are each shown as
// their own place has them, or left.
func TestAPassageCutByACue(t *testing.T) {
	ix := quran()
	for n := 8; n <= 11; n++ {
		for _, cut := range []int{1, 2, 3, n - 3, n - 2, n - 1} {
			t.Run(strconv.Itoa(n)+" at "+strconv.Itoa(cut), func(t *testing.T) {
				t.Parallel()
				var cues []string
				for i := 0; i+n <= len(ix.real); i += every {
					w := ix.real[i : i+n]
					cues = append(cues, letters(strings.Join(w[:cut], " ")), letters(strings.Join(w[cut:], " ")), "شكرا.")
				}
				body := Text([]byte(vtt(cues...)))
				var got []string
				for i, c := range cueTexts(body) {
					if got = append(got, strings.Fields(string(body[c.from:c.to]))...); i%3 < 2 {
						continue
					}
					own := ix.real[i/3*every : i/3*every+n]
					for k, w := range own {
						if got[k] != w && got[k] != letters(w) {
							t.Errorf("%q became %q", own, got)
							break
						}
					}
					got = got[:0]
				}
			})
		}
	}
}

// verseWords is the words of a verse, as the text has them.
func (ix *index) verseWords(i int) []string {
	if i+1 < len(ix.firsts) {
		return ix.real[ix.firsts[i]:ix.firsts[i+1]]
	}
	return ix.real[ix.firsts[i]:]
}

// Whatever a cue holds, only its words change: the same words, folded, in the same cues.
func FuzzText(f *testing.F) {
	for _, s := range []string{"قال", "<i>قال</i>\n", "</c>", "<v a>قال</v>\n<b>", "<br>\r\n<", "&lt;c&gt;\n\r", "\r\n \r", "ـ", "َ", "\xff", "\u00a0الله\u200b"} {
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, before, after string) {
		in := []byte(vtt("one", before+"الحمد لله رب العالمين"+after, "two"))
		out := Text(in)
		a, b := cueTexts(in), cueTexts(out)
		if len(a) != len(b) {
			t.Fatalf("%d cues became %d", len(a), len(b))
		}
		for i := range a {
			x, y := string(in[a[i].from:a[i].to]), string(out[b[i].from:b[i].to])
			if !slices.Equal(fold(x, false), fold(y, false)) || (x != y && !strings.Contains(string(out), notice)) {
				t.Fatalf("%q became %q", x, y)
			}
		}
		if again := Text(out); string(again) != string(out) {
			t.Fatalf("%q became %q the second time", out, again)
		}
	})
}
