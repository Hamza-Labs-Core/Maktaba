package textnorm

import "strings"

// Core is an Arabic word without its clitics, for SQLite's line search: it matches a line by
// a substring (LIKE) and has no stemmed index (maktaba_stem is Postgres only), so a query for
// الصلاة found no line saying للصلاة or صلاته. Their core, صلا, is in all of them, and in
// والصلاة, بالصلاة and صلاتهم.
//
// It takes off what Postgres's maktaba_stem_prepare (slot 0240) takes off first, one definite
// prefix (ال, لل, بال, كال, وال, فال, and وبال فبال وكال فكال ولل فلل), then one possessive
// suffix (هم هن ها كم نا ه ك ي) with the ت a ة becomes before it, or else a final ة or ه. A
// step that would leave fewer than three letters is not taken (علي stays علي; على has no
// clitic), and the name of God (الله, لله, والله, بالله) stays as it is.
//
// Core is a part of the word as written, so a line holding the word holds its core: LIKE on
// the core finds every line LIKE on the word found. A word with anything but Arabic letters in
// it (harakat, a digit, a Latin letter) comes back as it is.
func Core(w string) string {
	if w == "" {
		return w
	}
	for _, r := range w {
		if r < 'ء' || r > 'ي' || r == 'ـ' {
			return w
		}
	}
	if strings.HasSuffix(w, "لله") {
		return w
	}
	rs := []rune(w)
	for _, p := range corePrefixes {
		if hasRunePrefix(rs, p) && len(rs)-len(p) >= 3 {
			rs = rs[len(p):]
			break
		}
	}
	cut := false
	for _, s := range coreSuffixes {
		if hasRuneSuffix(rs, s) && len(rs)-len(s) >= 3 {
			rs, cut = rs[:len(rs)-len(s)], true
			break
		}
	}
	switch last := rs[len(rs)-1]; {
	case cut && last == 'ت' && len(rs) > 3:
		rs = rs[:len(rs)-1]
	case !cut && (last == 'ة' || last == 'ه') && len(rs) > 3:
		rs = rs[:len(rs)-1]
	}
	return string(rs)
}

// corePrefixes and coreSuffixes, longest first: the first that fits is taken.
var (
	corePrefixes = runesOf("وبال", "فبال", "وكال", "فكال", "ولل", "فلل", "وال", "فال", "بال", "كال", "لل", "ال")
	coreSuffixes = runesOf("هم", "هن", "ها", "كم", "نا", "ه", "ك", "ي")
)

func runesOf(ss ...string) [][]rune {
	out := make([][]rune, len(ss))
	for i, s := range ss {
		out[i] = []rune(s)
	}
	return out
}

func hasRunePrefix(rs, p []rune) bool {
	if len(p) > len(rs) {
		return false
	}
	for i := range p {
		if rs[i] != p[i] {
			return false
		}
	}
	return true
}

func hasRuneSuffix(rs, s []rune) bool {
	if len(s) > len(rs) {
		return false
	}
	return hasRunePrefix(rs[len(rs)-len(s):], s)
}
