package review

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	tt "github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript/transcripttest"
)

// The Find Similar tests of the op's own SQL (story 62.08 moved them with the op); its
// HTTP tests are api/internal/handlers/review's, through the aliases.

type pgf struct {
	db *sql.DB
	w  tt.World
}

func newPG(t *testing.T, sentences ...tt.Sentence) *pgf {
	db, _ := clustertest.ScratchDB(t)
	return &pgf{db: db, w: tt.Seed(t, db, sentences...)}
}

// collectSegmentScans walks an EXPLAIN (FORMAT JSON) plan tree and records every scan node
// touching transcript_segments as "<Node Type>:<Index Name>".
func collectSegmentScans(plan any, out *[]string) {
	switch v := plan.(type) {
	case []any:
		for _, item := range v {
			collectSegmentScans(item, out)
		}
	case map[string]any:
		if rel, _ := v["Relation Name"].(string); rel == "transcript_segments" {
			nt, _ := v["Node Type"].(string)
			idx, _ := v["Index Name"].(string)
			*out = append(*out, nt+":"+idx)
		}
		if sub, ok := v["Plan"]; ok {
			collectSegmentScans(sub, out)
		}
		if subs, ok := v["Plans"]; ok {
			collectSegmentScans(subs, out)
		}
	}
}

func TestSearchSimilarExplainPlansNeverSeqOrIDWalk(t *testing.T) {
	// Seed 40 videos (20 with video_search_docs, 20 without) with 10 segments each (400+ rows)
	// so the planner has realistic stats across both BM25-indexed and unindexed (hasMissingDocs)
	// videos. Run EXPLAIN (FORMAT JSON) on the EXACT SQL produced by buildSimilarSegmentsSQL
	// for all three production shapes: BM25-only, BM25 + hasMissingDocs (UNION ALL), and pure
	// GIN fallback. Neither branch may Seq Scan transcript_segments or walk transcript_segments_pkey.
	f := newPG(t, tt.Sentence{Start: 1.0, Text: "قال الإمام البخارى الحديث الأول"})
	ctx := context.Background()
	var indexedVideoIDs []string
	indexedVideoIDs = append(indexedVideoIDs, f.w.VideoID)
	if _, err := f.db.ExecContext(ctx, `INSERT INTO video_search_docs (video_id, library_id, language, title, body, transcript_id, doc_version)
		VALUES ($1, $2, 'ar', 'v0', 'قال الإمام البخارى الحديث الأول', $3, 1)`,
		f.w.VideoID, f.w.LibraryID, f.w.TranscriptID); err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		vid := uuid.NewString()
		tid := uuid.NewString()
		path := fmt.Sprintf("/plan/v%d.mp4", i)
		if _, err := f.db.ExecContext(ctx, `INSERT INTO videos (id, library_id, path, filename, size_bytes, mtime, content_hash)
			VALUES ($1, $2, $3, $3, 1, now(), md5($3) || md5($3))`, vid, f.w.LibraryID, path); err != nil {
			t.Fatal(err)
		}
		var trackID int64
		if err := f.db.QueryRowContext(ctx, `INSERT INTO audio_tracks (video_id, track_index, is_default)
			VALUES ($1, 0, true) RETURNING id`, vid).Scan(&trackID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.ExecContext(ctx, `INSERT INTO transcripts (id, video_id, audio_track_id, language, backend, model, is_active)
			VALUES ($1, $2, $3, 'ar', 'test', 'm', true)`, tid, vid, trackID); err != nil {
			t.Fatal(err)
		}
		for seq := range 10 {
			txt := fmt.Sprintf("هذا كلام عادي رقم %d في الدرس %d عن الفقه والأصول", seq, i)
			if i == 5 && seq == 3 || i == 30 && seq == 7 {
				txt = "روى الامام البخارى حديثا في الصحيح"
			}
			if _, err := f.db.ExecContext(ctx, `INSERT INTO transcript_segments (transcript_id, seq, start_sec, end_sec, text)
				VALUES ($1, $2, $3, $4, $5)`, tid, seq, float64(seq*5), float64(seq*5+4), txt); err != nil {
				t.Fatal(err)
			}
		}
		if i < 20 {
			if _, err := f.db.ExecContext(ctx, `INSERT INTO video_search_docs (video_id, library_id, language, title, body, transcript_id, doc_version)
				VALUES ($1, $2, 'ar', 'درس', 'محتوى عادي', $3, 1)`, vid, f.w.LibraryID, tid); err != nil {
				t.Fatal(err)
			}
			if i == 5 {
				indexedVideoIDs = append(indexedVideoIDs, vid)
			}
		}
	}
	if _, err := f.db.ExecContext(ctx, `ANALYZE transcript_segments; ANALYZE transcripts; ANALYZE videos; ANALYZE video_search_docs`); err != nil {
		t.Fatal(err)
	}

	tsq := buildSimilarTSQuery([]string{"البخاري"}, nil, nil, true, true)
	cases := []struct {
		name           string
		opts           similarSegQueryOpts
		wantGIN        bool
		wantAppend     bool
		wantTranscript bool
	}{
		{
			name: "bm25_only",
			opts: similarSegQueryOpts{
				Language: "ar", BM25Ready: true, HasMissingDocs: false,
				VideoIDs: indexedVideoIDs, Limit: maxVideoSegmentScan + 1,
			},
			wantTranscript: true,
		},
		{
			name: "bm25_plus_missing_docs_union_all",
			opts: similarSegQueryOpts{
				Language: "ar", BM25Ready: true, HasMissingDocs: true,
				VideoIDs: indexedVideoIDs, FallbackTSQ: tsq, Limit: maxVideoSegmentScan + 1,
			},
			wantGIN:        true,
			wantAppend:     true,
			wantTranscript: true,
		},
		{
			name: "gin_fallback_only",
			opts: similarSegQueryOpts{
				Language: "ar", BM25Ready: false, HasMissingDocs: false,
				FallbackTSQ: tsq, Limit: 201,
			},
			wantGIN: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, args := buildSimilarSegmentsSQL(tc.opts)
			if q == "" {
				t.Fatalf("empty SQL for %s", tc.name)
			}
			exTx, err := f.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = exTx.Rollback() }()
			if _, err := exTx.ExecContext(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
				t.Fatal(err)
			}
			var planJSON string
			if err := exTx.QueryRowContext(ctx, `EXPLAIN (FORMAT JSON) `+q, args...).Scan(&planJSON); err != nil {
				t.Fatalf("EXPLAIN %s: %v\nSQL: %s", tc.name, err, q)
			}
			var parsed any
			if err := json.Unmarshal([]byte(planJSON), &parsed); err != nil {
				t.Fatalf("unmarshal EXPLAIN JSON: %v", err)
			}
			var scans []string
			collectSegmentScans(parsed, &scans)
			if len(scans) == 0 {
				t.Fatalf("no transcript_segments scans found in plan:\n%s", planJSON)
			}
			for _, sc := range scans {
				if strings.HasPrefix(sc, "Seq Scan:") {
					t.Fatalf("%s used Seq Scan on transcript_segments (%v):\n%s", tc.name, scans, planJSON)
				}
				if strings.Contains(sc, "transcript_segments_pkey") {
					t.Fatalf("%s walked transcript_segments_pkey in id order (%v):\n%s", tc.name, scans, planJSON)
				}
			}
			if tc.wantGIN && !strings.Contains(planJSON, "transcript_segments_search_tsv_idx") {
				t.Fatalf("%s missing GIN index transcript_segments_search_tsv_idx (scans=%v):\n%s", tc.name, scans, planJSON)
			}
			if tc.wantTranscript && !strings.Contains(planJSON, "transcript_segments_time_idx") && !strings.Contains(planJSON, "transcript_segments_transcript_id") {
				t.Fatalf("%s missing transcript_id index on transcript_segments (scans=%v):\n%s", tc.name, scans, planJSON)
			}
			if tc.wantAppend && !strings.Contains(planJSON, `"Node Type": "Append"`) {
				t.Fatalf("%s expected UNION ALL Append plan:\n%s", tc.name, planJSON)
			}
		})
	}
}

// A timed-out widening lookup is rolled back to its savepoint: the transaction stays usable
// and the search's next query runs, instead of failing with 25P02 (a 500).
func TestOptionalLookupTimeoutKeepsTheTransactionUsable(t *testing.T) {
	f := newPG(t, tt.Sentence{Start: 1.0, Text: "روى البخاري الحديث"})
	ctx := context.Background()
	tx, err := f.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "SET LOCAL statement_timeout = '50ms'"); err != nil {
		t.Fatal(err)
	}
	err = optionalLookup(ctx, tx, "similar_fuzzy", func() error {
		_, lerr := tx.ExecContext(ctx, "SELECT pg_sleep(1)")
		return lerr
	})
	if err != nil {
		t.Fatalf("a timed-out lookup is skipped, got %v", err)
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM transcript_segments").Scan(&n); err != nil {
		t.Fatalf("the transaction is still usable after the timeout: %v", err)
	}
	if n == 0 {
		t.Fatal("no segments seen")
	}
	if err := optionalLookup(ctx, tx, "similar_folded", func() error {
		_, lerr := tx.ExecContext(ctx, "SELECT 1/0")
		return lerr
	}); err == nil {
		t.Fatal("an error other than a timeout is returned")
	}
}
