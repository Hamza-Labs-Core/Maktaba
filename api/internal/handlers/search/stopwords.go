package search

// A query's content words: the words of a keyword search that say what it is about, without
// the function words around them ("how", "to"; في, من, كيف).
//
// The exact index (maktaba_search, the text as typed) has no stop words, and BM25 weighs a
// word by how few documents hold it. A library mostly in Arabic holds "how" and "to" in few
// documents, so they weighed as much as "pray" or more: "how to pray" ranked videos that
// say "how" and "to" in an English title above those that say "pray" (13 of the first 20 on
// the home). The stemmed index drops English stop words (english_stem) but no Arabic ones,
// and an Arabic question word (كيف, ماذا) is a common word, not a rare one, but still weighs.
//
// So a query's stop words are dropped when it has a content word (contentWords): the BM25
// legs score the content words only, a video is ranked by how many of them it holds first
// (bm25ByTerm), and the page counts its lines by the same words (contentQuery). A query of
// stop words only ("how to", من هو) keeps every word: it is all there is to find.

import (
	"strings"
	"unicode"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/searchterms"
)

// queryStopwords are the function words of a query, folded as stopKey folds: PostgreSQL's
// english.stop (the stemmed index's list), and Arabic's particles, pronouns, demonstratives,
// relatives and question words. Arabic words are written as stopKey leaves them: hamza on an
// alef folded, ى and ة kept (على is a particle, علي a name).
var queryStopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`
		i me my myself we our ours ourselves you your yours yourself yourselves he him his himself
		she her hers herself it its itself they them their theirs themselves what which who whom
		this that these those am is are was were be been being have has had having do does did
		doing a an the and but if or because as until while of at by for with about against
		between into through during before after above below to from up down in out on off over
		under again further then once here there when where why how all any both each few more
		most other some such no nor not only own same so than too very s t can will just don
		should now`) {
		queryStopwords[w] = true
	}
	for _, w := range strings.Fields(`
		في من على الى إلى عن مع منذ حتى عند لدى لدي بين نحو حول دون ضد خلال
		ثم او أو ام أم بل لكن غير سوى
		ان أن إن انه أنه إنه انها أنها إنها لان لأن لانه لأنه كأن كان كانت يكون تكون قد لقد
		ما ماذا لماذا متى اين أين كيف كم هل اي أي ايه إيه ايش ليش
		لا لم لن ليس ليست الا ألا إلا اذا إذا اذ إذ لو لولا كلما
		هو هي هم هما هن انت أنت انتم أنتم انتي انا أنا نحن اياه إياه
		هذا هذه هذي ذلك تلك هؤلاء اولئك أولئك هنا هناك هنالك
		الذي التي الذين اللذين اللتين اللاتي اللواتي
		كل بعض ايضا أيضا كذلك هكذا كما يا ها نعم بلى شيء`) {
		queryStopwords[w] = true
	}
}

// stopKey is a word as queryStopwords spells it: lower case, harakat and tatweel removed,
// أ إ آ ٱ as ا.
func stopKey(w string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case (r >= 0x064B && r <= 0x0652) || r == 0x0670 || r == 0x0640:
			return -1
		case r == 'أ' || r == 'إ' || r == 'آ' || r == 'ٱ':
			return 'ا'
		}
		return unicode.ToLower(r)
	}, w)
}

// isStopword reports whether the query's word is a function word: one of queryStopwords, or
// one of them after the conjunction و or ف (وفي, فمن, وهو).
func isStopword(w string) bool {
	k := stopKey(w)
	if queryStopwords[k] {
		return true
	}
	for _, c := range []string{"و", "ف"} {
		if rest := strings.TrimPrefix(k, c); rest != k && len([]rune(rest)) >= 2 && queryStopwords[rest] {
			return true
		}
	}
	return false
}

// contentWords are q's words that are no stop word, as typed and in order, once each (by
// their key), or every word when all of them are stop words. A word is a run between spaces,
// as typed (Qur'an and well-known stay one word: so the text search parser reads them); its
// punctuation around it does not count (how? is how). A query with websearch's operators (a
// quoted phrase, -word, OR) is not a list of words: nil, and the query stays as typed.
func contentWords(q string) []string {
	if queryHasOperators(q) {
		return nil
	}
	var content, all []string
	seen, seenAll := map[string]bool{}, map[string]bool{}
	for _, w := range strings.Fields(q) {
		bare := strings.TrimFunc(w, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.Is(unicode.Mn, r)
		})
		if bare == "" {
			continue
		}
		k := searchterms.Key(bare)
		if !seenAll[k] {
			seenAll[k] = true
			all = append(all, w)
		}
		if isStopword(bare) || seen[k] {
			continue
		}
		seen[k] = true
		content = append(content, w)
	}
	if len(content) == 0 {
		return all
	}
	return content
}

// stopOnly reports whether q's words are all stop words (or it has none, or operators): the
// page then matches a line saying every word of it, not any.
func stopOnly(q string) bool {
	ws := contentWords(q)
	if len(ws) == 0 {
		return true
	}
	for _, w := range ws {
		if !isStopword(strings.TrimFunc(w, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.Is(unicode.Mn, r)
		})) {
			return false
		}
	}
	return true
}

// contentQuery is q as the keyword index and the line counts match it: its content words
// (contentWords), or q itself when it has operators or no word.
func contentQuery(q string) string {
	ws := contentWords(q)
	if len(ws) == 0 {
		return q
	}
	return strings.Join(ws, " ")
}
