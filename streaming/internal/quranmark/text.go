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
// follows it word for word: a whole verse (one of two or three words only when the cue says
// nothing else, one of up to seven only where a quotation may begin), or eight words or more. It
// adds marks and settles spelling, and never puts another word: a word whose letters differ, or
// whose own marks or hamza say otherwise, is not the verse's. Where the same letters are vowelled
// differently in different verses, they stay as they were. All else in the file does too, but for
// the text's notice, added when a word was changed.
func Text(body []byte) []byte {
	if len(body) > maxBody {
		return body
	}
	var words []token
	for i, c := range cueTexts(body) {
		words = append(words, tokens(body, c, i)...)
	}
	var out bytes.Buffer
	at := 0
	for i, own := range verses(words) {
		if w := words[i]; own != "" && norm.NFC.String(own) != norm.NFC.String(w.said) {
			if at == 0 {
				at = noted(&out, body[:w.from])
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

// noted writes the file's header and the text's notice after it, and is where the header ended.
func noted(out *bytes.Buffer, body []byte) int {
	end := 0
	for end < len(body) {
		line, next := lineAt(body, end)
		if bytes.Contains(body[line.from:line.to], []byte("-->")) {
			return 0 // no header: not a file to add a note to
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
// written there, and after says that punctuation parts it from the word before.
type token struct {
	span
	word, said string
	cue        int
	after      bool
}

// tokens is the words of the cue at c, outside its tags. A tag never closed runs to the end.
func tokens(body []byte, c span, cue int) []token {
	var out []token
	apart := false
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
			t.after = apart || t.from > at
			apart = t.to < end
			out = append(out, t)
		} else if end > at {
			apart = true
		}
		if at = end; at < c.to && body[at] != '<' {
			_, n := utf8.DecodeRune(body[at:c.to])
			at += n
		}
	}
	return out
}

// oneWord finds the word in s, without the punctuation round it. It is false when s has none.
func oneWord(s string) (token, bool) {
	arabic := func(r rune) bool {
		return unicode.Is(unicode.Arabic, r) && unicode.IsLetter(r) || unicode.Is(unicode.Mn, r) || r == 0x0640
	}
	spoken := func(s string) bool {
		return strings.ContainsFunc(html.UnescapeString(s), func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) })
	}
	from := strings.IndexFunc(s, arabic)
	if from < 0 {
		return token{}, spoken(s)
	}
	to := from + strings.LastIndexFunc(s[from:], arabic)
	_, n := utf8.DecodeRuneInString(s[to:])
	to += n
	if spoken(s[:from]) || spoken(s[to:]) || strings.ContainsFunc(s[from:to], func(r rune) bool { return !arabic(r) }) {
		return token{}, true
	}
	w := fold(s[from:to], false)
	if len(w) != 1 {
		return token{}, len(w) > 1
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
	var found []run
	// what a word says of its hamzas and vowels, for those that say any
	marked := make([][]letter, len(words))
	for i, w := range words {
		if s := spelled(w.said); slices.ContainsFunc(s, func(l letter) bool { return l.vowel != 0 || hamza(l.r) }) {
			marked[i] = s
		}
	}
	is := func(i, at int) bool {
		return i >= 0 && at >= 0 && i < len(words) && at < len(ix.words) &&
			words[i].word == ix.words[at] && (len(marked[i]) == 0 || maySay(marked[i], spelled(ix.real[at])))
	}
	for i := 0; i+1 < len(words); i++ {
		if words[i].word == "" || words[i+1].word == "" {
			continue
		}
		for _, p := range ix.byTwo[[2]string{words[i].word, words[i+1].word}] {
			at := int(p)
			if is(i-1, at-1) {
				continue // it began before
			}
			r := run{word: i, start: at}
			for is(i+r.n, at+r.n) {
				r.n++
			}
			if r.n < 2 || r.n < sureRun && ix.begun[at] == ix.begun[at+r.n] {
				continue // its marks or a hamza say otherwise, or it is a few words of one verse
			}
			if r = trimmed(r); sure(r, words) {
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
	for i, u := range unsure {
		if u {
			out[i] = ""
		}
	}
	return out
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
	opens := r.word == 0 || words[r.word-1].cue != first.cue
	if r.n >= sureVerse {
		return opens || first.after || quoting[words[r.word-1].word]
	}
	closes := r.word+r.n == len(words) || words[r.word+r.n].cue != last.cue
	return opens && closes && first.cue == last.cue
}

// maySay says whether a word as it was written may be the Quran's own, whose folded letters are the
// same: a hamza or a vowel written there must be the one the Quran has.
func maySay(a, b []letter) bool {
	if len(a) != len(b) {
		return true
	}
	for i := range a {
		if hamza(a[i].r) && hamza(b[i].r) && a[i].r != b[i].r || a[i].vowel != 0 && b[i].vowel != 0 && a[i].vowel != b[i].vowel {
			return false
		}
		// the doubled first letter that the word before gives: "مَّا", "مَا"
		if i == 0 && a[i].vowel != 0 && a[i].doubled != b[i].doubled {
			return false
		}
	}
	return true
}

func hamza(r rune) bool { return r == 'أ' || r == 'إ' || r == 'آ' }

// letter is one letter with its marks.
type letter struct {
	r, vowel rune
	doubled  bool
}

func spelled(s string) []letter {
	var out []letter
	for _, r := range norm.NFC.String(s) {
		switch {
		case r == 0x0651 && len(out) > 0:
			out[len(out)-1].doubled = true
		case r >= 0x064B && r <= 0x0652 && len(out) > 0:
			out[len(out)-1].vowel = r
		case unicode.IsLetter(r) && r != 0x0640:
			out = append(out, letter{r: r})
		}
	}
	return out
}
