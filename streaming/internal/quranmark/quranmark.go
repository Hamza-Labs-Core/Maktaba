// Package quranmark finds the Quran in a video's subtitles, so a player can draw those lines
// apart. A player with a font that adds the vowel marks by itself must not use it on them: the
// font guesses the marks, and a guessed mark on the Quran is not acceptable.
//
// Finding too much only leaves a line without added marks; finding too little puts guessed
// ones on a verse. So a whole cue is marked when a part of it is Quran, and a cue between two
// marked ones is marked too (a misheard word breaks a run).
//
// The text is Tanzil's "Simple Clean", verbatim with its notice (LICENSE-TANZIL.txt), the
// same file as the pipeline's data/quran. It is only compared with here, never shown.
package quranmark

import (
	"bytes"
	_ "embed"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

//go:embed quran-simple-clean.txt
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
}

var quran = sync.OnceValue(func() *index {
	ix := &index{byTwo: map[[2]string][]int32{}}
	basmala := fold("بسم الله الرحمن الرحيم")
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		p := strings.SplitN(line, "|", 3)
		if len(p) != 3 {
			continue
		}
		w := fold(p[2])
		// the text puts the basmala before each surah's first verse
		if p[1] == "1" && p[0] != "1" && len(w) > 4 && strings.Join(w[:4], " ") == strings.Join(basmala, " ") {
			w = w[4:]
		}
		ix.words = append(ix.words, w...)
	}
	for i := 0; i+1 < len(ix.words); i++ {
		k := [2]string{ix.words[i], ix.words[i+1]}
		ix.byTwo[k] = append(ix.byTwo[k], int32(i))
	}
	return ix
})

// fold is the pipeline's text/arabic.py fold: the words of s with no vowel marks, one form for
// each letter's variants.
func fold(s string) []string {
	var b strings.Builder
	for _, r := range norm.NFKC.String(s) {
		switch {
		case r >= 0x064B && r <= 0x065F, r == 0x0670, r >= 0x06D6 && r <= 0x06ED, r == 0x0640,
			r >= 0x200B && r <= 0x200F, r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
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
// word for word (verse_runs, classify/quran.py).
func runs(words []string) []bool {
	ix := quran()
	out := make([]bool, len(words))
	for i := 0; i+1 < len(words); {
		best := 0
		for _, at := range ix.byTwo[[2]string{words[i], words[i+1]}] {
			n, start := 2, int(at)
			for i+n < len(words) && start+n < len(ix.words) && ix.words[start+n] == words[i+n] {
				n++
			}
			best = max(best, n)
		}
		if best < minRun {
			i++
			continue
		}
		for k := i; k < i+best; k++ {
			out[k] = true
		}
		i += best
	}
	return out
}

// VTT returns the WebVTT file with the text of each Quran cue inside Open and Close, and
// everything else as it was. A file with none comes back unchanged.
func VTT(body []byte) []byte {
	lines := bytes.SplitAfter(body, []byte("\n"))
	type cue struct{ first, last int } // its text's lines
	var cues []cue
	var words []string
	var from []int // the cue each word is in
	for i := 0; i < len(lines); i++ {
		if !bytes.Contains(lines[i], []byte("-->")) {
			continue
		}
		c := cue{first: i + 1, last: i}
		for i+1 < len(lines) && len(bytes.TrimSpace(lines[i+1])) > 0 {
			i++
			c.last = i
			for _, w := range fold(plain(string(lines[i]))) {
				words, from = append(words, w), append(from, len(cues))
			}
		}
		if c.last >= c.first {
			cues = append(cues, c)
		}
	}
	marked := make([]bool, len(cues))
	found := false
	for i, in := range runs(words) {
		if in {
			marked[from[i]], found = true, true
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
	for i, c := range cues {
		if !marked[i] {
			continue
		}
		at := voice(lines[c.first])
		lines[c.first] = concat(lines[c.first][:at], []byte(Open), lines[c.first][at:])
		end := len(bytes.TrimRight(lines[c.last], "\r\n"))
		lines[c.last] = concat(lines[c.last][:end], []byte(Close), lines[c.last][end:])
	}
	return bytes.Join(lines, nil)
}

// voice is where the text begins after a leading <v name>, whose span runs to the cue's end.
func voice(line []byte) int {
	if bytes.HasPrefix(line, []byte("<v")) {
		return bytes.IndexByte(line, '>') + 1
	}
	return 0
}

// plain is a cue line without its <...> tags.
func plain(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>' && in:
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func concat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
