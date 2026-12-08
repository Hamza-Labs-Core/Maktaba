package review

import (
	"context"
	"database/sql"
	"strings"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
)

// read is an op that only reads: its answer, no undo.
func read[In any](fn func(s *Service, ctx context.Context, c *hostops.Caller, in *In) (any, error)) func(context.Context, *hostops.Caller, any) (any, any, error) {
	return typed(func(s *Service, ctx context.Context, c *hostops.Caller, in *In) (any, any, error) {
		out, err := fn(s, ctx, c, in)
		return out, nil, err
	})
}

// file is an op that answers a file the person downloads once.
func file[In any](fn func(s *Service, ctx context.Context, c *hostops.Caller, in *In) (File, error)) func(context.Context, *hostops.Caller, any) (any, any, error) {
	return read(func(s *Service, ctx context.Context, c *hostops.Caller, in *In) (any, error) {
		f, err := fn(s, ctx, c, in)
		if err != nil {
			return nil, err
		}
		return download(c, f)
	})
}

// video is the Libraries of an op on one video.
func video[In any](of func(in *In) string) func(context.Context, *sql.DB, any) ([]uuid.UUID, error) {
	return libs(func(ctx context.Context, db *sql.DB, in *In) ([]uuid.UUID, error) {
		return videoLibrary(ctx, db, of(in))
	})
}

// FixWordIn is transcript.fix_word's input: the video and the old route's body, or (Line,
// from a screen's sentence) the sentence as the person left it, whose change is the fix.
type FixWordIn struct {
	Video string `json:"video"`
	FixBody
	Line *string `json:"line"`
}

// fixWord is transcript.fix_word: a sentence left as it was changes nothing.
func (s *Service) fixWord(ctx context.Context, c *hostops.Caller, in *FixWordIn) (any, any, error) {
	body := in.FixBody
	if in.Line != nil {
		var text string
		err := c.Tx.QueryRowContext(ctx, `SELECT s.text FROM transcripts t JOIN transcript_segments s
			ON s.transcript_id = t.id WHERE t.video_id::text = $1 AND t.is_active AND s.seq = $2`,
			in.Video, body.SegmentSeq).Scan(&text)
		if err != nil {
			return nil, nil, httperror.NotFound("sentence")
		}
		start, n, before, after, changed := lineChange(text, *in.Line, -1, 0)
		if !changed {
			return map[string]any{"segment_seq": body.SegmentSeq, "text": text, "flag_id": nil, "edit_id": nil}, nil, nil
		}
		if strings.TrimSpace(after) == "" {
			return nil, nil, httperror.BadRequest("a correction needs its text").With("code", "text_required")
		}
		if n == 0 {
			// an insertion: the word before it is the span, kept and followed by what was added
			rs := []rune(text)
			if start > 0 {
				start, n = start-1, 1
				before, after = string(rs[start]), string(rs[start])+after
			} else if len(rs) > 0 {
				n, before, after = 1, string(rs[0]), after+string(rs[0])
			}
		}
		body.CharStart, body.CharLen, body.Before, body.Text, body.Action = start, n, before, after, "correct"
	}
	out, err := s.FixWord(ctx, c.Tx, c.UserID, in.Video, body)
	if err != nil {
		return nil, nil, err
	}
	var undo any
	if id, ok := out["edit_id"].(string); ok && id != "" {
		undo = map[string]any{"edit_id": id}
		c.Note([]string{id}, map[string]int{"edits": 1})
	}
	return out, undo, nil
}

// UndoIn is transcript.undo's input: one edit, or a batch of them.
type UndoIn struct {
	EditID  string `json:"edit_id"`
	BatchID string `json:"batch_id"`
}

// undoLibraries are the libraries of an edit's, or a batch's, transcripts.
func undoLibraries(ctx context.Context, db *sql.DB, in *UndoIn) ([]uuid.UUID, error) {
	col, id := "e.id", in.EditID
	if in.BatchID != "" {
		col, id = "e.batch_id", in.BatchID
	}
	if _, err := uuid.Parse(id); err != nil {
		return []uuid.UUID{}, nil
	}
	return librariesOf(ctx, db, `SELECT DISTINCT v.library_id::text FROM transcript_edits e
		JOIN transcripts t ON t.id = e.transcript_id JOIN videos v ON v.id = t.video_id WHERE `+col+` = $1`, id)
}

// undo is transcript.undo and transcript.undo_batch.
func undo(ctx context.Context, c *hostops.Caller, in *UndoIn) (any, any, error) {
	var out any
	var err error
	if in.BatchID != "" {
		out, err = UndoBatch(ctx, c.Tx, in.BatchID)
		c.Note([]string{in.BatchID}, nil)
	} else {
		out, err = UndoEdit(ctx, c.Tx, in.EditID)
		c.Note([]string{in.EditID}, nil)
	}
	if err != nil {
		return nil, nil, EditError(err)
	}
	return out, nil, nil
}

// RuleCreateIn is review.rule_create's input: the old route's body, or the screen's form.
type RuleCreateIn struct {
	RuleBody
	Form *RuleBody `json:"form"`
}

func (in *RuleCreateIn) norm() *RuleBody {
	if in.Form != nil {
		in.RuleBody, in.Form = *in.Form, nil
	}
	return &in.RuleBody
}

// VocabAddIn is review.vocabulary_add's input: the old route's body, or the screen's form
// (whose scope picker says global for the whole home's).
type VocabAddIn struct {
	VocabBody
	Form *VocabBody `json:"form"`
}

func (in *VocabAddIn) norm() *VocabBody {
	if in.Form != nil {
		in.VocabBody, in.Form = *in.Form, nil
		if in.Scope == "global" {
			in.Scope = "home"
		}
	}
	return &in.VocabBody
}

// HistoryIn is transcript.history's input.
type HistoryIn struct {
	Video string `json:"video"`
	// BlankOK: no video answers no edits (a screen before its video is named), not 400.
	BlankOK bool `json:"blank_ok"`
}

func init() {
	w := func(input func() any, l func(context.Context, *sql.DB, any) ([]uuid.UUID, error), run func(context.Context, *hostops.Caller, any) (any, any, error)) hostops.Op {
		return hostops.Op{Input: input, Writes: true, Libraries: l, Run: run}
	}
	r := func(input func() any, l func(context.Context, *sql.DB, any) ([]uuid.UUID, error), run func(context.Context, *hostops.Caller, any) (any, any, error)) hostops.Op {
		return hostops.Op{Input: input, Libraries: l, Run: run}
	}
	flagLibs := libs(flagLibrary)

	// the word review queue
	hostops.Register("review.flags", r(input[FlagsIn](), none, read((*Service).Flags)))
	hostops.Register("review.flag", r(input[IDIn](), flagLibs, read((*Service).Flag)))
	hostops.Register("review.flag_clip", r(input[IDIn](), flagLibs, read((*Service).FlagClip)))
	hostops.Register("review.summary", r(input[SummaryIn](), none, read((*Service).Summary)))
	hostops.Register("review.resolve_flag", w(input[ResolveIn](),
		libs(func(ctx context.Context, db *sql.DB, in *ResolveIn) ([]uuid.UUID, error) {
			return flagLibrary(ctx, db, &IDIn{ID: in.ID})
		}), typed((*Service).Resolve)))
	hostops.Register("review.skip_flag", w(input[SkipIn](),
		libs(func(ctx context.Context, db *sql.DB, in *SkipIn) ([]uuid.UUID, error) {
			return flagLibrary(ctx, db, &IDIn{ID: in.ID})
		}), typed((*Service).Skip)))

	// Find Similar
	hostops.Register("review.similar_search", r(input[SimilarSearchBody](), none, read((*Service).SearchSimilar)))
	hostops.Register("review.similar_apply", w(input[SimilarApplyIn](), libs(similarApplyLibraries),
		typed((*Service).ApplySimilar)))

	// Fix everywhere and its runs (story 62.09): Postgres only (README §8.5)
	pg := func(op hostops.Op) hostops.Op {
		op.Postgres = true
		return op
	}
	runLibs := libs(fixRunLibraries)
	hostops.Register("review.fix_preview", pg(r(input[FixPreviewIn](), libs(fixPreviewLibraries), read((*Service).FixPreview))))
	hostops.Register("review.fix_start", pg(w(input[FixStartIn](), libs(fixStartLibraries), typed((*Service).FixStart))))
	hostops.Register("review.fix_undo", pg(w(input[FixRunIn](), runLibs, typed((*Service).FixUndo))))
	hostops.Register("review.fix_cancel", pg(w(input[FixRunIn](), runLibs, typed((*Service).FixCancel))))
	hostops.Register("review.fix_runs", pg(r(input[FixRunsIn](),
		libs(func(_ context.Context, _ *sql.DB, in *FixRunsIn) ([]uuid.UUID, error) {
			return optional(in.Library), nil
		}), read((*Service).FixRuns))))
	hostops.Register("review.fix_run", pg(r(input[FixRunGetIn](),
		libs(func(ctx context.Context, db *sql.DB, in *FixRunGetIn) ([]uuid.UUID, error) {
			return fixRunLibraries(ctx, db, &FixRunIn{RunID: in.ID})
		}), read((*Service).FixRunGet))))
	// the stage review_fix's pages, through trusted/hostop: no person calls them (no
	// Libraries: the door would refuse anyone but an admin), and each checks the run is of
	// its job's library
	runner := func(input func() any, run func(context.Context, *hostops.Caller, any) (any, any, error)) hostops.Op {
		return hostops.Op{Input: input, Writes: true, Runner: true, Postgres: true, Run: run}
	}
	hostops.Register("review.fix_page", runner(input[FixPageIn](), typed((*Service).FixPage)))
	hostops.Register("review.undo_page", runner(input[FixPageIn](), typed((*Service).UndoPage)))
	hostops.Register("review.fix_fail", runner(input[FixFailIn](), typed((*Service).FixFail)))
	// story 62.10: the rules while review was off (catch-up runs) and "Apply to existing
	// transcripts" of the rules screen
	hostops.Register("review.rules_catchup_offer", pg(r(input[CatchupOfferIn](), none, read((*Service).RulesCatchupOffer))))
	hostops.Register("review.rules_catchup", pg(w(input[CatchupIn](),
		libs(func(_ context.Context, _ *sql.DB, in *CatchupIn) ([]uuid.UUID, error) {
			return optional(in.Library), nil
		}), typed((*Service).RulesCatchup))))
	hostops.Register("review.rule_apply", pg(w(input[RuleApplyIn](),
		libs(func(ctx context.Context, db *sql.DB, in *RuleApplyIn) ([]uuid.UUID, error) {
			return ruleIDLibrary(ctx, db, in.ID)
		}), typed((*Service).RuleApply))))

	// the Studio's eval sets
	hostops.Register("review.eval_sets", r(input[EvalSetsIn](), none, read((*Service).EvalSets)))
	hostops.Register("review.eval_set_create", w(input[CreateEvalSetBody](), adminOnly, typed((*Service).EvalSetCreate)))
	hostops.Register("review.eval_items", r(input[EvalItemsIn](), none, read((*Service).EvalItems)))
	hostops.Register("review.eval_verify", w(input[EvalVerifyIn](),
		libs(func(ctx context.Context, db *sql.DB, in *EvalVerifyIn) ([]uuid.UUID, error) {
			return evalItemLibrary(ctx, db, in.Item)
		}), typed((*Service).EvalVerify)))
	hostops.Register("review.eval_undo", w(input[EvalItemIn](),
		libs(func(ctx context.Context, db *sql.DB, in *EvalItemIn) ([]uuid.UUID, error) {
			return evalItemLibrary(ctx, db, in.Item)
		}), typed((*Service).EvalUndo)))

	// correction rules
	hostops.Register("review.rules_list", r(input[RulesIn](), none, read((*Service).Rules)))
	hostops.Register("review.rule_create", w(input[RuleCreateIn](),
		libs(func(_ context.Context, _ *sql.DB, in *RuleCreateIn) ([]uuid.UUID, error) {
			b := in.norm()
			return ruleLibrary(b.Scope, b.ScopeID), nil
		}), typed(func(s *Service, ctx context.Context, c *hostops.Caller, in *RuleCreateIn) (any, any, error) {
			return s.RuleCreate(ctx, c, in.norm())
		})))
	hostops.Register("review.rule_update", w(input[RuleUpdateIn](),
		libs(func(ctx context.Context, db *sql.DB, in *RuleUpdateIn) ([]uuid.UUID, error) {
			return ruleIDLibrary(ctx, db, in.ID)
		}), typed((*Service).RuleUpdate)))
	hostops.Register("review.rule_delete", w(input[IDIn](),
		libs(func(ctx context.Context, db *sql.DB, in *IDIn) ([]uuid.UUID, error) {
			return ruleIDLibrary(ctx, db, in.ID)
		}), typed((*Service).RuleDelete)))

	// a library's settings
	hostops.Register("review.library_settings_get", r(input[SettingsGetIn](),
		libs(func(_ context.Context, _ *sql.DB, in *SettingsGetIn) ([]uuid.UUID, error) {
			return optional(in.Library), nil
		}), read((*Service).SettingsGet)))
	hostops.Register("review.library_settings_put", w(input[SettingsPutIn](), adminOnly, typed((*Service).SettingsPut)))

	// vocabulary
	hostops.Register("review.vocabulary_list", r(input[VocabListIn](), none, read((*Service).VocabList)))
	hostops.Register("review.vocabulary_add", w(input[VocabAddIn](),
		libs(func(_ context.Context, _ *sql.DB, in *VocabAddIn) ([]uuid.UUID, error) {
			b := in.norm()
			return vocabLibrary(b.Scope, b.LibraryID), nil
		}), typed(func(s *Service, ctx context.Context, c *hostops.Caller, in *VocabAddIn) (any, any, error) {
			return s.VocabAdd(ctx, c, in.norm())
		})))
	hostops.Register("review.vocabulary_edit", w(input[VocabEditIn](),
		libs(func(ctx context.Context, db *sql.DB, in *VocabEditIn) ([]uuid.UUID, error) {
			out, err := vocabIDLibrary(ctx, db, in.ID)
			if err != nil || in.Scope == "" {
				return out, err
			}
			return append(out, vocabLibrary(in.Scope, in.LibraryID)...), nil
		}), typed((*Service).VocabEdit)))
	hostops.Register("review.vocabulary_delete", w(input[IDIn](),
		libs(func(ctx context.Context, db *sql.DB, in *IDIn) ([]uuid.UUID, error) {
			return vocabIDLibrary(ctx, db, in.ID)
		}), typed((*Service).VocabDelete)))
	hostops.Register("review.vocabulary_import", w(input[VocabImportIn](),
		libs(func(_ context.Context, _ *sql.DB, in *VocabImportIn) ([]uuid.UUID, error) {
			in.norm()
			return vocabLibrary(in.Scope, in.Library), nil
		}), typed((*Service).VocabImport)))
	hostops.Register("review.vocabulary_export", r(input[Empty](), none,
		file(func(_ *Service, ctx context.Context, c *hostops.Caller, _ *Empty) (File, error) {
			return VocabCSV(ctx, c)
		})))
	hostops.Register("review.corrections_export", r(input[CorrectionsIn](),
		libs(func(_ context.Context, _ *sql.DB, in *CorrectionsIn) ([]uuid.UUID, error) {
			return optional(in.Library), nil
		}), file((*Service).CorrectionsCSV)))

	// the core's own routes, audited when a screen calls them
	undoOp := w(input[UndoIn](), libs(undoLibraries), typed(func(_ *Service, ctx context.Context, c *hostops.Caller, in *UndoIn) (any, any, error) {
		return undo(ctx, c, in)
	}))
	hostops.Register("transcript.undo", undoOp)
	hostops.Register("transcript.undo_batch", undoOp)
	hostops.Register("transcript.history", r(input[HistoryIn](), video(func(in *HistoryIn) string { return in.Video }),
		read(func(_ *Service, ctx context.Context, c *hostops.Caller, in *HistoryIn) (any, error) {
			if in.Video == "" && in.BlankOK {
				return map[string]any{"items": []EditRow{}}, nil
			}
			return History(ctx, c.DB, in.Video)
		})))
	hostops.Register("transcript.fix_word", w(input[FixWordIn](), video(func(in *FixWordIn) string { return in.Video }),
		typed((*Service).fixWord)))
	hostops.Register("transcript.segments", r(input[VideoIn](), video(func(in *VideoIn) string { return in.Video }),
		read(func(_ *Service, ctx context.Context, c *hostops.Caller, in *VideoIn) (any, error) {
			return Segments(ctx, c.DB, in)
		})))
	hostops.Register("clip.segment", r(input[SegmentClipIn](), video(func(in *SegmentClipIn) string { return in.Video }),
		read(func(s *Service, ctx context.Context, c *hostops.Caller, in *SegmentClipIn) (any, error) {
			return s.SegmentClip(ctx, c.DB, c.UserID, in)
		})))
}
