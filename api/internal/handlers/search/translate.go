package search

// Cross-language keyword search (story 5.8): a search translates its query once, into
// the library's other language, and the keyword legs search the query OR its
// translation. Meaning search already crosses languages (multilingual e5); keyword search
// matched only words in the query's own language, so an English query never found a
// passage spoken in Arabic.
//
// The model is local (the pipeline's Translate RPC, opus-mt through CTranslate2): a query
// never leaves the home. A translation is cached twice: in this process (an LRU, the
// repeat of a search costs nothing) and in search_translations (slot 0241, a restart or
// another API process asks the model once per query). Both keys carry the model id, so a
// new model never serves an old model's translation.
//
// Translation fails open: no translator, the model missing or loading, the pipeline down
// or late (DefaultTranslateBudget): the search runs on the query alone, and the response
// says why (translation_skipped).

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// DefaultTranslateBudget is the most a search waits for its translation, the cache
// lookup included. The original query's keyword leg runs meanwhile, so a late
// translation costs at most this.
const DefaultTranslateBudget = 1500 * time.Millisecond

// translateOffBackoff is how long translation stays off after the pipeline answered that
// it has no translation model (its `search` extra is not installed): those searches skip
// it at once, without a call each.
const translateOffBackoff = time.Minute

// maxTranslateRunes: a longer query is not translated (a search box query is a few words;
// a pasted paragraph is not worth the model's time).
const maxTranslateRunes = 200

// translateStoreTimeout bounds the write of a new translation to search_translations.
const translateStoreTimeout = 500 * time.Millisecond

// The reasons a search reports for searching without its translation.
const (
	TranslationUnavailable = "unavailable" // no translation model on the pipeline
	TranslationLoading     = "loading"     // the model is still loading (its first use)
	TranslationTimeout     = "timeout"     // no answer within the budget
	TranslationError       = "error"       // the pipeline failed
)

// translateModels names the model of each direction (source, target). The pipeline serves
// exactly these (maktaba_pipeline.search.translate.MODELS); a new model is a new id, and
// so a new cache key.
var translateModels = map[[2]string]string{
	{"ar", "en"}: "Helsinki-NLP/opus-mt-ar-en@ct2-int8",
	{"en", "ar"}: "Helsinki-NLP/opus-mt-en-ar@ct2-int8",
}

// Translation is a query's translation a search also searched.
type Translation struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Text   string `json:"text"`
}

// QueryTranslator translates a search query on the home (the pipeline's Translate RPC;
// grpcpipeline.Translator).
type QueryTranslator interface {
	Translate(ctx context.Context, q, source, target, model string) (string, error)
}

// queryLanguage is the language of q by its letters: "ar" when most are Arabic, "en" when
// most are Latin, "" when it has neither (digits, symbols) or as many of each.
func queryLanguage(q string) string {
	arabic, latin := 0, 0
	for _, r := range q {
		switch {
		case unicode.Is(unicode.Arabic, r) && unicode.IsLetter(r):
			arabic++
		case unicode.Is(unicode.Latin, r) && unicode.IsLetter(r):
			latin++
		}
	}
	switch {
	case arabic > latin:
		return "ar"
	case latin > arabic:
		return "en"
	}
	return ""
}

// translationTarget is the library language a query in source is translated into.
func translationTarget(source string) string {
	switch source {
	case "ar":
		return "en"
	case "en":
		return "ar"
	}
	return ""
}

// normaliseTranslateQuery is the query as it is translated and cached: lower case, its
// spaces collapsed.
func normaliseTranslateQuery(q string) string {
	return strings.ToLower(strings.Join(strings.Fields(q), " "))
}

func translateKey(norm, source, target, model string) string {
	return norm + "\x00" + source + "\x00" + target + "\x00" + model
}

func (h *Handler) translateBudget() time.Duration {
	if h.TranslateBudget > 0 {
		return h.TranslateBudget
	}
	return DefaultTranslateBudget
}

// translateQuery is q's translation(s) for a search, and why there is none when it was
// skipped ("" when there was nothing to skip: no translator, nothing to translate). It
// never fails the search.
func (h *Handler) translateQuery(ctx context.Context, q string) ([]Translation, string) {
	if h.Translator == nil || utf8.RuneCountInString(q) > maxTranslateRunes {
		return nil, ""
	}
	source := queryLanguage(q)
	target := translationTarget(source)
	model := translateModels[[2]string{source, target}]
	norm := normaliseTranslateQuery(q)
	if model == "" || norm == "" {
		return nil, ""
	}
	key := translateKey(norm, source, target, model)
	result := func(text string) []Translation {
		if text == "" || normaliseTranslateQuery(text) == norm {
			return nil // the model gave the query back (a name, a number): nothing more to search
		}
		return []Translation{{Source: source, Target: target, Text: text}}
	}
	if h.TranslateCache != nil {
		if text, ok := h.TranslateCache.Get(key); ok {
			return result(text), ""
		}
	}
	cctx, cancel := context.WithTimeout(ctx, h.translateBudget())
	defer cancel()
	if text, ok := h.storedTranslation(cctx, norm, source, target, model); ok {
		if h.TranslateCache != nil {
			h.TranslateCache.Put(key, text)
		}
		return result(text), ""
	}
	h.trMu.Lock()
	off := h.now().Before(h.trOffUntil)
	h.trMu.Unlock()
	if off {
		return nil, TranslationUnavailable
	}
	text, err := h.Translator.Translate(cctx, norm, source, target, model)
	if err != nil {
		reason := translateFailure(cctx, err)
		if reason == TranslationUnavailable {
			h.trMu.Lock()
			h.trOffUntil = h.now().Add(translateOffBackoff)
			h.trMu.Unlock()
		} else if reason != TranslationLoading {
			h.log().WarnContext(ctx, "search: searched without the query's translation",
				"event", "search_translate_skipped", "reason", reason,
				"budget_ms", h.translateBudget().Milliseconds(), "err", err)
		}
		return nil, reason
	}
	text = strings.TrimSpace(text)
	if h.TranslateCache != nil {
		h.TranslateCache.Put(key, text)
	}
	h.storeTranslation(ctx, norm, source, target, model, text)
	return result(text), ""
}

// translateFailure is the reason a failed Translate call reports.
func translateFailure(ctx context.Context, err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "not configured") || strings.Contains(msg, "not installed"):
		return TranslationUnavailable
	case strings.Contains(msg, "loading"):
		return TranslationLoading
	case errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil ||
		strings.Contains(msg, "DeadlineExceeded"):
		return TranslationTimeout
	}
	return TranslationError
}

// storedTranslation reads a translation from search_translations (slot 0241). A missing
// table or a failed read is a miss: the model is asked.
func (h *Handler) storedTranslation(ctx context.Context, norm, source, target, model string) (string, bool) {
	if h.DB == nil {
		return "", false
	}
	var text string
	err := h.DB.QueryRowContext(ctx, `SELECT translation FROM search_translations
		WHERE query_norm = $1 AND source_lang = $2 AND target_lang = $3 AND model = $4`,
		norm, source, target, model).Scan(&text)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			h.log().DebugContext(ctx, "search: translation cache unread", "err", err)
		}
		return "", false
	}
	return text, true
}

// storeTranslation keeps a new translation in search_translations, on its own short
// deadline (the search's may be nearly spent). A failure only costs a model call later.
func (h *Handler) storeTranslation(ctx context.Context, norm, source, target, model, text string) {
	if h.DB == nil {
		return
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), translateStoreTimeout)
	defer cancel()
	if _, err := h.DB.ExecContext(sctx, `INSERT INTO search_translations
		(query_norm, source_lang, target_lang, model, translation, created_at_ms)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (query_norm, source_lang, target_lang, model) DO NOTHING`,
		norm, source, target, model, text, h.now().UnixMilli()); err != nil {
		h.log().DebugContext(ctx, "search: translation not kept", "err", err)
	}
}

// mergeTranslated is a keyword list with the matches of the query's translations after
// it: every match of the original query first, in its order, then each translation's
// matches the original did not find, in their order (several translations take turns).
// A translated match scores just below the original list's last, so a later sort by score
// keeps that order; without an original match the translations' scores stand. At most
// limit entries.
func mergeTranslated[T any](orig []T, extra [][]T, id func(T) string, score func(*T) *float64, limit int) []T {
	if len(extra) == 0 {
		return orig
	}
	seen := make(map[string]bool, len(orig))
	for _, v := range orig {
		seen[id(v)] = true
	}
	out := append(make([]T, 0, len(orig)), orig...)
	floor, step := 0.0, 0.0
	if len(orig) > 0 {
		floor = *score(&orig[0])
		for i := range orig {
			floor = min(floor, *score(&orig[i]))
		}
		step = 1e-6 * max(1, abs(floor))
	}
	added := 0
	for rank := 0; ; rank++ {
		more := false
		for _, list := range extra {
			if rank >= len(list) {
				continue
			}
			more = true
			v := list[rank]
			if seen[id(v)] {
				continue
			}
			seen[id(v)] = true
			added++
			if len(orig) > 0 {
				*score(&v) = floor - step*float64(added)
			}
			out = append(out, v)
		}
		if !more {
			break
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func titleID(t savedTitle) string       { return t.V }
func titleScore(t *savedTitle) *float64 { return &t.S }
func videoID(v savedVideo) string       { return v.V }
func videoScore(v *savedVideo) *float64 { return &v.S }
