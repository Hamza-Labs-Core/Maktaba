-- +goose Up
--
-- Slot 0240 (Epic 49, #1803's follow-up): one Arabic word, one stem, whatever clitic it carries.
--
-- maktaba_stem_prepare (slot 0231) stripped وال بال فال كال لل before the Snowball stemmer and
-- left a bare ال to it. Snowball marks a word it strips ال from as definite and then keeps the
-- word's last ه; a word without ال loses it as a possessive pronoun. maktaba_normalize folds ة
-- to ه first, so a word ending in ة stemmed two ways: الصلاة became صلاه, while للصلاة, صلاة
-- and صلاته became صلا, and the one never found the others (also الرحمة/رحمة, المدرسة/مدرسته,
-- الحياة/حياته, الزكاة/زكاته). On the home's 30,000 commonest words, a bare word and its ال
-- form stemmed alike in 67% of the pairs; with this function, 97%.
--
-- So every definite prefix is stripped here, before Snowball, the bare ال too, and with و or
-- ف before بال كال لل (وبال فبال وكال فكال ولل فلل): Snowball sees the word as it sees it bare,
-- and its suffix rules (ه ها هم هن كم نا ك, and the ت of a ة before them) apply the same way.
-- The name of God keeps its own stem: الله, والله, بالله, فالله, تالله and لله are all الله
-- (Snowball leaves الله as it is; slot 0231 made والله and بالله into له). The imperfect
-- tense's ي ت ن (slot 0231) is no longer stripped from a four-letter word ending in ه: such a
-- word is a noun with its ة (نعمة, توبة, نسخة, نقطة), not a verb, and lost its first letter
-- (نعمة stemmed to عم, نعمته to نعم).
--
-- Index and query keep one function: stem_text (slot 0234, a STORED column) and
-- maktaba_query_stem / maktaba_tsv_stem all call this one. A stored column keeps the value it
-- was written with: the rows are not rewritten here (rules 4 and 5). The keyword_index stage's
-- version 3 (pipeline engine/graph.py) rebuilds every document, one job each, behind all other
-- work, and each rebuilt row's stem_text, and its BM25 index entry, follow this function. Until
-- a document is rebuilt, its stem_text keeps the old stems: its ال words ending in ه are found
-- by their exact form, not by their other forms.
--
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION maktaba_stem_prepare(t text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT AS $f$
  SELECT regexp_replace(
           regexp_replace(
             regexp_replace(public.maktaba_normalize(t),
               '(^|\s)[وف]?(?:[بكت]?ال|ل)له(?=\s|$)', '\1الله', 'g'),
             '(^|\s)(?:وبال|فبال|وكال|فكال|ولل|فلل|وال|فال|بال|كال|لل|ال)(?=[ء-ي]{2})(?!له(?:\s|$))', '\1', 'g'),
           '(^|\s)[يتن](?=[ء-ي]{2}[ء-نو-ي](?:ون|ين|ان|وا)?(?:\s|$))', '\1', 'g')
$f$;
-- +goose StatementEnd

-- +goose StatementBegin
-- the keyword_index stage is at version 3 (KEYWORD_INDEX_VERSION: every document written again,
-- its stem_text with this function), as a freshly migrated database's seed must match the graph.
-- Slot 0235's seed again, at version 3 (a stage the graph sync already moved on keeps its own);
-- the Down puts version 2 back
INSERT INTO job_stages
    (stage, label, subject_kinds, pool, lane, lane_order, version, debounce_sec,
     debounce_max_sec, max_attempts, edges, may_request, entry_for, legacy, hidden,
     external_write, write_mode, placement, enabled, disabled_reason)
VALUES
    ('keyword_index', 'Keyword index', ARRAY['video', 'library']::text[], 'cpu', 'speech', 5, 3, 0, 0, 3, '[]'::jsonb, '{}'::text[], '{}'::text[], false, false, false, 'auto', 'any', true, NULL)
ON CONFLICT (stage) DO UPDATE SET version = 3 WHERE job_stages.version < 3;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
UPDATE job_stages SET version = 2 WHERE stage = 'keyword_index' AND version = 3;
-- +goose StatementEnd

-- +goose StatementBegin
-- slot 0231's function
CREATE OR REPLACE FUNCTION maktaba_stem_prepare(t text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT AS $f$
  SELECT regexp_replace(
           regexp_replace(public.maktaba_normalize(t), '(^|\s)(وال|بال|فال|كال|لل)(?=[ء-ي]{2})', '\1', 'g'),
           '(^|\s)[يتن](?=[ء-ي]{3}(ون|ين|ان|وا)?(\s|$))', '\1', 'g')
$f$;
-- +goose StatementEnd
