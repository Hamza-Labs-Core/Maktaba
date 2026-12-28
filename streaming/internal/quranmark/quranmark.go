// Package quranmark finds the Quran in a video's subtitles, so a player can draw those lines
// apart. A player with a font that adds the vowel marks by itself must not use it on them: the
// font guesses the marks, and a guessed mark on the Quran is not acceptable.
//
// Finding too much only leaves a line without added marks; finding too little puts guessed
// ones on a verse. So a whole cue is marked when a part of it is Quran, and a cue between two
// marked ones is marked too (a misheard word breaks a run). Fewer words than a run count when
// they are a whole verse, or when a cue says nothing else ("الله الصمد").
//
// It also puts the Quran's own words, with their vowel marks, where a subtitle follows a verse
// (Text, text.go).
//
// The text is Tanzil's "Simple", verbatim with its notice (LICENSE-TANZIL.txt): word for word
// the pipeline's data/quran, with the vowel marks.
package quranmark

import (
	"bytes"
	_ "embed"
	"html"
	"slices"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

//go:embed quran-simple.txt
var text string

const (
	// Open and Close go around a marked cue's text: a WebVTT class span.
	Open  = "<c.quran>"
	Close = "</c>"

	// minRun is the fewest words in a row that count as the Quran (the pipeline's
	// MIN_RUN_WORDS, classify/quran.py).
	minRun = 4
	// maxGap is the most cues in a row that are marked for standing between two marked ones.
	maxGap = 1
)

type index struct {
	words []string
	byTwo map[[2]string][]int32
	// real is each word as the text has it, firsts where the verses start, and begun how many
	// start before each word.
	real   []string
	firsts []int32
	begun  []int32
	// verse is the length of each verse shorter than minRun, by where it starts; alone has the
	// verses of one word.
	verse map[int32]int
	alone map[string]bool
}

var quran = sync.OnceValue(func() *index {
	ix := &index{byTwo: map[[2]string][]int32{}, verse: map[int32]int{}, alone: map[string]bool{}}
	basmala := fold("بسم الله الرحمن الرحيم", false)
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		p := strings.SplitN(line, "|", 3)
		if len(p) != 3 {
			continue
		}
		w, own := fold(p[2], false), strings.Fields(p[2])
		// the text puts the basmala before each surah's first verse
		if p[1] == "1" && p[0] != "1" && len(w) > 4 && strings.Join(w[:4], " ") == strings.Join(basmala, " ") {
			w, own = w[4:], own[4:]
		}
		if len(w) < minRun {
			ix.verse[int32(len(ix.words))] = len(w)
		}
		if len(w) == 1 {
			ix.alone[w[0]] = true
		}
		for k := range w {
			n := int32(len(ix.firsts))
			if k > 0 {
				n++
			}
			ix.begun = append(ix.begun, n)
		}
		ix.firsts = append(ix.firsts, int32(len(ix.words)))
		ix.words, ix.real = append(ix.words, w...), append(ix.real, own...)
	}
	ix.begun = append(ix.begun, int32(len(ix.firsts)))
	for i := 0; i+1 < len(ix.words); i++ {
		k := [2]string{ix.words[i], ix.words[i+1]}
		ix.byTwo[k] = append(ix.byTwo[k], int32(i))
	}
	return ix
})

// fold is the pipeline's text/arabic.py fold: the words of s with no vowel marks, one form for
// each letter's variants. Four invisible characters may stand between
// words or inside one: they part words when parts is true, and are dropped otherwise.
func fold(s string, parts bool) []string {
	var b strings.Builder
	for _, r := range norm.NFKC.String(s) {
		switch {
		case r == 0x200B, r == 0x00AD, r == 0x061C, r == 0xFEFF:
			if !parts {
				continue
			}
			r = ' '
		case r >= 0x064B && r <= 0x065F, r == 0x0670, r >= 0x06D6 && r <= 0x06ED, r == 0x0640,
			r >= 0x200C && r <= 0x200F, r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
			continue
		case r == 'أ', r == 'إ', r == 'آ', r == 'ٱ':
			r = 'ا'
		case r == 'ة':
			r = 'ه'
		case r == 'ى', r == 'ئ', r == 0x06CC:
			r = 'ي'
		case r == 'ؤ':
			r = 'و'
		case r == 0x06A9:
			r = 'ك'
		case !unicode.IsLetter(r) && !unicode.IsNumber(r):
			r = ' '
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.Fields(b.String())
}

// runs says which of the folded words are in a run of at least minRun that follows the Quran
// word for word (verse_runs, classify/quran.py), or in a whole verse of two or three words. Each
// word is tried as a start, also inside a match: another verse may begin with its last words.
func runs(words []string) []bool {
	ix := quran()
	out := make([]bool, len(words))
	for i := 0; i+1 < len(words); i++ {
		best := 0
		for _, at := range ix.byTwo[[2]string{words[i], words[i+1]}] {
			n, start := 2, int(at)
			for n < minRun && i+n < len(words) && start+n < len(ix.words) && ix.words[start+n] == words[i+n] {
				n++
			}
			if n == minRun {
				best = n
				break // a longer run is found from its next words
			}
			if v := ix.verse[at]; v > 1 && v <= n {
				best = max(best, v)
			}
		}
		for k := i; k < i+best; k++ {
			out[k] = true
		}
	}
	return out
}

// onlyQuran says whether the few words that are all of a cue follow the Quran word for word: two
// or three from anywhere in it, or a verse of one word. Longer ones are runs' to find.
func onlyQuran(words []string) bool {
	ix := quran()
	switch len(words) {
	case 0:
		return false
	case 1:
		return ix.alone[words[0]]
	}
	for _, at := range ix.byTwo[[2]string{words[0], words[1]}] {
		end := int(at) + len(words)
		if end <= len(ix.words) && slices.Equal(ix.words[at:end], words) {
			return true
		}
	}
	return false
}

// VTT returns the WebVTT file with the text of each Quran cue inside Open and Close, and
// everything else as it was. A marked cue loses its other tags but a voice (<v name>): one of
// them, or a stray one, could end the span early. A file with no Quran comes back unchanged.
func VTT(body []byte) []byte { return mark(body, maxBody) }

// maxBody is the largest file looked through; every cue of a larger one is marked.
const maxBody = 16 << 20

type span struct{ from, to int }

func mark(body []byte, limit int) []byte {
	cues := cueTexts(body)
	marked := make([]bool, len(cues))
	found := false
	if len(body) > limit {
		for i := range marked {
			marked[i], found = true, true
		}
	} else {
		for _, parts := range []bool{false, true} {
			var words []string
			var in []int // the cue each word is in
			for i, c := range cues {
				said := fold(html.UnescapeString(plain(string(body[c.from:c.to]))), parts)
				if onlyQuran(said) {
					marked[i], found = true, true
				}
				for _, w := range said {
					words, in = append(words, w), append(in, i)
				}
			}
			for i, q := range runs(words) {
				if q {
					marked[in[i]], found = true, true
				}
			}
		}
	}
	if !found {
		return body
	}
	for i, last := 0, -1; i < len(marked); i++ {
		if !marked[i] {
			continue
		}
		if last >= 0 && i-last-1 <= maxGap {
			for k := last + 1; k < i; k++ {
				marked[k] = true
			}
		}
		last = i
	}
	var out bytes.Buffer
	out.Grow(len(body) + len(body)/4)
	at := 0
	for i, c := range cues {
		if !marked[i] {
			continue
		}
		text := string(body[c.from:c.to])
		v := voice(text)
		out.Write(body[at:c.from])
		out.WriteString(text[:v] + Open + fullLines(plain(text[v:])) + Close)
		at = c.to
	}
	out.Write(body[at:])
	return out.Bytes()
}

// cueTexts is where each cue's text is: from the line after its times to the next empty line,
// without its last line's end. A line of spaces is text. A line ends with CR, LF or CRLF, and
// with LF CR too: hls.js reads that as one end, where a browser's own parser reads an empty line.
func cueTexts(body []byte) []span {
	var cues []span
	for at := 0; at < len(body); {
		line, next := lineAt(body, at)
		at = next
		if !bytes.Contains(body[line.from:line.to], []byte("-->")) {
			continue
		}
		c := span{next, next}
		for at < len(body) {
			line, next = lineAt(body, at)
			if line.from == line.to || bytes.Contains(body[line.from:line.to], []byte("-->")) {
				break
			}
			c.to, at = line.to, next
		}
		if c.to > c.from {
			cues = append(cues, c)
		}
	}
	return cues
}

// lineAt is the line that starts at from, and where the next one does.
func lineAt(body []byte, from int) (line span, next int) {
	n := bytes.IndexAny(body[from:], "\r\n")
	if n < 0 {
		return span{from, len(body)}, len(body)
	}
	to := from + n
	next = to + 1
	if body[to] == '\r' && next < len(body) && body[next] == '\n' {
		next++
	} else if body[to] == '\n' && next < len(body) && body[next] == '\r' &&
		(next+1 == len(body) || body[next+1] != '\n') {
		next++
	}
	return span{from, to}, next
}

// voice is where the text begins after a leading <v name>, whose span runs to the cue's end.
func voice(text string) int {
	if strings.HasPrefix(text, "<v ") || strings.HasPrefix(text, "<v.") {
		return strings.IndexByte(text, '>') + 1
	}
	return 0
}

// plain is a cue's text without its <...> tags (one never closed runs to the end, as players
// read it). A <br> is the end of a line, as hls.js draws it.
func plain(s string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		n := strings.IndexByte(s[i:], '>')
		if n < 0 {
			return b.String()
		}
		if name := strings.ToLower(strings.Trim(s[i+1:i+n], " /\t\r\n")); name == "br" {
			b.WriteByte('\n')
		}
		s = s[i+n+1:]
	}
}

// fullLines is the text without its empty lines, which would end the cue: a line may have held
// nothing but a tag. Its > is written &gt;: a tag taken from inside "--<b>>" would leave "-->",
// which starts another cue.
func fullLines(s string) string {
	nl := "\n"
	if i := strings.IndexByte(s, '\r'); i >= 0 && (i == 0 || s[i-1] != '\n') {
		if nl = "\r"; i+1 < len(s) && s[i+1] == '\n' {
			nl = "\r\n"
		}
	}
	s = strings.ReplaceAll(s, ">", "&gt;")
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '\r' || r == '\n' }), nl)
}
