package quranmark

import (
	"bytes"
	"cmp"
	"html"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	// sureRun is the fewest words in a row that are the Quran for certain when they are not a
	// whole verse. Fewer are often a supplication or plain speech, with other vowels:
	// "رب السماوات السبع ورب العرش العظيم".
	sureRun = 8
	// sureVerse is the fewest words of a whole verse that is taken for one inside a sentence.
	sureVerse = 4
	// edge is the fewest words of a verse only begun, or only ended, that count at a run's ends:
	// speech may go on with the word that the next verse begins with.
	edge = 4
	// pauses is the punctuation that a reciter's pause may get; any other ends what was quoted, or
	// begins it.
	pauses = "،,؛;…-–—'’"

	notice = "NOTE Quran text: Tanzil Quran Text (Simple 1.1), Copyright (C) 2007-2026 Tanzil Project, " +
		"CC BY 3.0, https://tanzil.net"
)

// quoting is the words, folded, that a quoted verse comes after. After another word a short verse
// may be part of the sentence, and take its vowels from it.
var quoting = map[string]bool{
	"قال": true, "وقال": true, "فقال": true, "يقول": true, "ويقول": true, "فيقول": true, "قوله": true,
	"وقوله": true, "بقوله": true, "لقوله": true, "كقوله": true, "تعالي": true, "سبحانه": true, "وجل": true,
	"قرا": true, "يقرا": true, "وقرا": true, "الايه": true, "الرجيم": true, "الرحيم": true,
}

// Text returns the WebVTT file with the Quran's own words, vowel marks included, where a subtitle
// follows it word for word: eight words or more, or a whole verse. A verse of fewer counts only
// where a quotation may begin (the file's start, after punctuation or a word that quotes): after
// another word it may be part of the sentence, "هو | مالك يوم الدين". One of two or three words must
// be all its cue says too. It adds marks and settles spelling, and never puts another word: a word whose
// letters differ, or whose own marks or hamza say otherwise, is not the verse's. Where the same
// letters are vowelled differently in different verses, they stay as they were. All else in the
// file does too, but for the text's notice, added when a word was changed; a file with no header
// to put it after is left alone.
func Text(body []byte) []byte {
	if len(body) > maxBody {
		return body
	}
	var words []token
	apart := ""
	for i, c := range cueTexts(body) {
		var said []token
		said, apart = tokens(body, c, i, apart)
		words = append(words, said...)
	}
	var out bytes.Buffer
	at := 0
	for i, own := range verses(words) {
		if w := words[i]; own != "" && norm.NFC.String(own) != norm.NFC.String(w.said) {
			if at == 0 {
				if at = noted(&out, body[:w.from]); at == 0 {
					return body
				}
			}
			out.Write(body[at:w.from])
			out.WriteString(own)
			at = w.to
		}
	}
	if at == 0 {
		return body
	}
	out.Write(body[at:])
	return out.Bytes()
}

// noted writes the file's header and the text's notice after it, and is where the header ended (0
// when it has none).
func noted(out *bytes.Buffer, body []byte) int {
	if !bytes.HasPrefix(bytes.TrimPrefix(body, []byte("\ufeff")), []byte("WEBVTT")) {
		return 0
	}
	end := 0
	for end < len(body) {
		line, next := lineAt(body, end)
		if bytes.Contains(body[line.from:line.to], []byte("-->")) {
			return 0
		}
		end = next
		if line.from == line.to {
			break
		}
	}
	out.Write(body[:end])
	nl := "\n"
	if line, next := lineAt(body, 0); next > line.to {
		nl = string(body[line.to:next])
	}
	out.WriteString(notice + nl + nl)
	return end
}

// token is one word of a cue: where its letters and vowel marks are in the file, and its folded
// form ("" for what is not one Arabic word: it matches nothing). said is the word as it is
// written there, after says that punctuation parts it from the word before, and broken that it is more than
// a pause.
type token struct {
	span
	word, said string
	cue        int
	after      bool
	broken     bool
}

// tokens is the words of the cue at c, outside its tags. A tag never closed runs to the end.
// apart is the punctuation that ended the cue before, and then what ends this one.
func tokens(body []byte, c span, cue int, apart string) ([]token, string) {
	var out []token
	for at := c.from; at < c.to; {
		if body[at] == '<' {
			n := bytes.IndexByte(body[at:c.to], '>')
			if n < 0 {
				break
			}
			at += n + 1
			continue
		}
		end := at + bytes.IndexFunc(body[at:c.to], func(r rune) bool { return r == '<' || unicode.IsSpace(r) })
		if end < at {
			end = c.to
		}
		if t, ok := oneWord(string(body[at:end])); ok {
			t.from, t.to, t.cue = t.from+at, t.to+at, cue
			apart += punctuation(string(body[at:t.from]))
			t.after, t.broken = apart != "", strings.Trim(apart, pauses) != ""
			apart = punctuation(string(body[t.to:end]))
			if t.word == "" {
				// "God:"
				_, n := utf8.DecodeLastRune(body[at:end])
				apart = punctuation(string(body[end-n : end]))
			}
			out = append(out, t)
		} else {
			apart += punctuation(string(body[at:end]))
		}
		if at = end; at < c.to && body[at] != '<' {
			_, n := utf8.DecodeRune(body[at:c.to])
			at += n
		}
	}
	// a tag inside a word parts it here, and not on the screen
	for i := 1; i < len(out); i++ {
		if a, b := &out[i-1], &out[i]; a.to < b.from && !parted(string(body[a.to:b.from])) {
			a.word, b.word = "", ""
		}
	}
	return out, apart
}

// punctuation is what s, between two words, has of it, without spaces or marks that are not seen.
func punctuation(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPunct(r) || unicode.IsSymbol(r) {
			return r
		}
		return -1
	}, html.UnescapeString(plain(s)))
}

// parted says whether s, between two words, parts them on the screen.
func parted(s string) bool {
	return punctuation(s) != "" || strings.ContainsFunc(html.UnescapeString(plain(s)), unicode.IsSpace)
}

// oneWord finds the word in s, without the punctuation round it. It is false when s has none. What
// has letters or marks that are not one Arabic word is a token with no folded form.
func oneWord(s string) (token, bool) {
	mark := func(r rune) bool {
		return r >= 0x064B && r <= 0x065F || r == 0x0670 || r >= 0x0610 && r <= 0x061A || r >= 0x06D6 && r <= 0x06ED && unicode.Is(unicode.Mn, r)
	}
	arabic := func(r rune) bool {
		return unicode.Is(unicode.Arabic, r) && unicode.IsLetter(r) || mark(r) || r == 0x0640
	}
	said := func(s string) bool {
		return strings.ContainsFunc(html.UnescapeString(s), func(r rune) bool {
			return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
		})
	}
	other := token{span: span{0, len(s)}}
	from := strings.IndexFunc(s, arabic)
	if from < 0 {
		return other, said(s)
	}
	to := from + strings.LastIndexFunc(s[from:], arabic)
	_, n := utf8.DecodeRuneInString(s[to:])
	to += n
	w := fold(s[from:to], false)
	// a mark that comes first is on what is before the word
	if first, _ := utf8.DecodeRuneInString(s[from:]); len(w) != 1 || mark(first) || said(s[:from]) || said(s[to:]) || strings.ContainsFunc(s[from:to], func(r rune) bool { return !arabic(r) }) {
		return other, true
	}
	return token{span: span{from, to}, word: w[0], said: s[from:to]}, true
}

// letters is the word without its vowel marks, each letter as it was.
func letters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) || r == 0x0640 {
			return -1
		}
		return r
	}, s)
}

// run is words that follow the Quran: the first one, where that is in the Quran, and how many.
type run struct{ word, start, n int }

// verses is, for each word, the Quran's own where it is said for certain, else "".
func verses(words []token) []string {
	ix := quran()
	// rivals is the long runs as they were, before the words at their ends were dropped: another
	// reading of those words still makes them unsure
	var found, rivals []run
	// what a word says of its hamzas and vowels, for those that say any
	marked := make([][]letter, len(words))
	for i, w := range words {
		if s := spelled(w.said); slices.ContainsFunc(s, func(l letter) bool { return l.vowel != 0 || l.doubled || l.long || hamza(l.r) }) {
			marked[i] = s
		}
	}
	type pair struct{ said, own string }
	may := map[pair]bool{}
	is := func(i, at int) bool {
		if i < 0 || at < 0 || i >= len(words) || at >= len(ix.words) || words[i].word != ix.words[at] {
			return false
		}
		if len(marked[i]) == 0 {
			return true
		}
		p := pair{words[i].said, ix.real[at]}
		ok, known := may[p]
		if !known {
			ok = maySay(marked[i], spelled(p.own))
			may[p] = ok
		}
		return ok
	}
	// disputed says whether a run as long reads its words otherwise: "خلق الإنسان" is a verse, and
	// other words with other vowels in two more.
	disputed := func(r run) bool {
		for i := max(r.word-1, 0); i < r.word+r.n && i+1 < len(words); i++ {
			for _, p := range ix.byTwo[[2]string{words[i].word, words[i+1].word}] {
				from, to, off := i, i, int(p)-i
				for from > r.word-r.n && is(from-1, from-1+off) {
					from--
				}
				for to < r.word+2*r.n && is(to, to+off) {
					to++
				}
				if to-from < r.n {
					continue
				}
				for k := max(from, r.word); k < min(to, r.word+r.n); k++ {
					if ix.real[k+off] != ix.real[r.start+k-r.word] {
						return true
					}
				}
			}
		}
		return false
	}
	// goesOn says whether a passage may go on with the word i at a place: the end of a sentence or a
	// quotation in the middle of a verse is the end of the passage.
	goesOn := func(i, at int) bool { return !words[i].broken || ix.starts(at) }
	for i := 0; i+1 < len(words); i++ {
		if words[i].word == "" || words[i+1].word == "" {
			continue
		}
		for _, p := range ix.byTwo[[2]string{words[i].word, words[i+1].word}] {
			at := int(p)
			if goesOn(i, at) && is(i-1, at-1) {
				continue // it began before
			}
			r := run{word: i, start: at}
			for is(i+r.n, at+r.n) && (r.n == 0 || goesOn(i+r.n, at+r.n)) {
				r.n++
			}
			if r.n < 2 || r.n < sureRun && ix.begun[at] == ix.begun[at+r.n] {
				continue // its marks or a hamza say otherwise, or it is a few words of one verse
			}
			if r.n >= sureRun {
				rivals = append(rivals, r)
			}
			if r = quoted(trimmed(whole(r, words)), words, is); sure(r, words) && (r.n >= sureRun || !disputed(r)) {
				found = append(found, r)
			}
		}
	}
	slices.SortStableFunc(found, func(a, b run) int { return cmp.Compare(b.n, a.n) })
	out := make([]string, len(words))
	owner := make([]run, len(words))
	unsure := make([]bool, len(words))
	for _, r := range found {
		for k := range r.n {
			i, own := r.word+k, ix.real[r.start+k]
			switch o := owner[i]; {
			case o.n == 0:
				owner[i], out[i] = r, own
			case o.n > r.n && o.word <= r.word && r.word+r.n <= o.word+o.n:
				// part of a longer passage, which says which verse it is
			case out[i] != own:
				unsure[i] = true
			}
		}
	}
	for _, r := range rivals {
		for k := range r.n {
			i := r.word + k
			o := owner[i]
			if o.n > 0 && out[i] != ix.real[r.start+k] && (o.n <= r.n || o.word > r.word || o.word+o.n < r.word+r.n) {
				unsure[i] = true
			}
		}
	}
	for i, u := range unsure {
		if u {
			out[i] = ""
		}
	}
	return out
}

// whole is the run without the few words that a cue's end or a pause parts from the rest, unless
// they begin or end a verse: "يقول الله | ذلك هدى الله" is not one passage.
func whole(r run, words []token) run {
	ix := quran()
	part := func(k int) bool {
		w := words[r.word+k]
		return (w.after || w.cue != words[r.word+k-1].cue) && !ix.starts(r.start+k)
	}
	if !ix.starts(r.start) {
		for k := min(edge, r.n) - 1; k > 0; k-- {
			if part(k) {
				r = run{r.word + k, r.start + k, r.n - k}
				break
			}
		}
	}
	if !ix.starts(r.start + r.n) {
		for k := min(edge, r.n) - 1; k > 0; k-- {
			if part(r.n - k) {
				r.n -= k
				break
			}
		}
	}
	return r
}

// quoted is the run without the few words at its ends that are the speaker's, though the place in
// the Quran has them too: a verse begins after them, or ends before them, elsewhere.
func quoted(r run, words []token, is func(i, at int) bool) run {
	ix := quran()
	for k := 1; k < min(edge, r.n-1); k++ {
		if ix.starts(r.start) && !quoting[words[r.word+k-1].word] {
			continue
		}
		if i := r.word + k; ix.elsewhere(words[i].word, words[i+1].word, func(at int) bool {
			n := 0
			for n < sureRun && is(i+n, at+n) {
				n++
			}
			return ix.starts(at) && (n >= sureRun || n >= sureVerse && ix.begun[at+n] > ix.begun[at+1])
		}) {
			r = run{r.word + k, r.start + k, r.n - k}
			break
		}
	}
	if ix.starts(r.start + r.n) {
		return r
	}
	for k := 1; k < min(edge, r.n-1); k++ {
		last := r.word + r.n - k - 1
		if ix.elsewhere(words[last-1].word, words[last].word, func(at int) bool {
			at++ // where the last word is
			n := 0
			for n < sureRun && is(last-n, at-n) {
				n++
			}
			return ix.starts(at+1) && (n >= sureRun || n >= sureVerse && ix.begun[at+1] > ix.begun[at+1-n])
		}) {
			r.n -= k
			break
		}
	}
	return r
}

// starts says whether a verse starts at a place, or the text ends there.
func (ix *index) starts(at int) bool {
	return at == len(ix.words) || at >= 0 && at < len(ix.words) && ix.begun[at+1] > ix.begun[at]
}

// elsewhere says whether one of the places with two words in a row is as asked.
func (ix *index) elsewhere(a, b string, is func(at int) bool) bool {
	return slices.ContainsFunc(ix.byTwo[[2]string{a, b}], func(p int32) bool { return is(int(p)) })
}

// trimmed is the run without the few words of a verse only ended at its start, or only begun at
// its end.
func trimmed(r run) run {
	f := quran().firsts
	k, _ := slices.BinarySearch(f, int32(r.start))
	if k < len(f) {
		if n := int(f[k]) - r.start; n > 0 && n < edge && n < r.n {
			r = run{r.word + n, r.start + n, r.n - n}
		}
	}
	if k, whole := slices.BinarySearch(f, int32(r.start+r.n)); !whole && k > 0 && r.start+r.n < len(quran().words) {
		if n := r.start + r.n - int(f[k-1]); n < edge && n < r.n {
			r.n -= n
		}
	}
	return r
}

// sure says whether a run is the Quran, and not speech that happens to use its words.
func sure(r run, words []token) bool {
	if r.n >= sureRun {
		return true
	}
	f := quran().firsts
	_, begins := slices.BinarySearch(f, int32(r.start))
	_, ends := slices.BinarySearch(f, int32(r.start+r.n))
	if !begins || !ends && r.start+r.n != len(quran().words) {
		return false
	}
	first, last := words[r.word], words[r.word+r.n-1]
	if r.word > 0 && !first.after && !quoting[words[r.word-1].word] {
		return false
	}
	if r.n >= sureVerse {
		return true
	}
	return first.cue == last.cue && (r.word == 0 || words[r.word-1].cue != first.cue) &&
		(r.word+r.n == len(words) || words[r.word+r.n].cue != last.cue)
}

// maySay says whether a word written as a may be the Quran's own, b, whose folded letters are the
// same: a hamza, a vowel, a small alif or a doubling written there must be the one the Quran has.
func maySay(a, b []letter) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if hamza(a[i].r) && a[i].r != b[i].r || a[i].doubled && !b[i].doubled || a[i].long && !b[i].long ||
			a[i].vowel != 0 && b[i].vowel != 0 && a[i].vowel != b[i].vowel {
			return false
		}
		// the doubled first letter that the word before gives: "مَّا", "مَا"
		if i == 0 && a[i].vowel != 0 && b[i].doubled && !a[i].doubled {
			return false
		}
	}
	return true
}

func hamza(r rune) bool { return strings.ContainsRune("أإآؤئ", r) }

// letter is one letter with its marks.
type letter struct {
	r, vowel rune
	doubled  bool
	long     bool // a small alif over it: "مَٰلِكِ" is not "مَلِكِ"
}

func spelled(s string) []letter {
	var out []letter
	for _, r := range norm.NFC.String(s) {
		switch {
		case r == 0x0651 && len(out) > 0:
			out[len(out)-1].doubled = true
		case r == 0x0670 && len(out) > 0:
			out[len(out)-1].long = true
		case r >= 0x064B && r <= 0x0652 && len(out) > 0:
			out[len(out)-1].vowel = r
		case unicode.IsLetter(r) && r != 0x0640:
			out = append(out, letter{r: r})
		}
	}
	return out
}
