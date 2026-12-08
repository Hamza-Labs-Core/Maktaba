package cluster

import (
	"database/sql"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
)

// copyReviewed are the tables a machine's copy holds, each looked at for what it holds
// (specs/epics/37-node-replica): no secret, no other machine's state. A new table is
// copied unless cluster_copy_excluded() (slot 0147) leaves it out, so a migration that
// adds one must decide: add it here, or to the exclusion (a secret, a machine's own).
var copyReviewed = []string{
	"app_settings", "audio_cache", "audio_tracks", "books", "channel_art_overrides",
	"channel_audit_channels", "channel_audits", "channel_placements", "channel_plans",
	"channel_programs", "channel_runtime", "channel_schedule_state", "channels", "chapters",
	"clip_checks", "clip_group_items", "clip_groups", "cluster_replica_beat", "cluster_switchovers",
	"cluster_terms", "collection_items",
	// slot 0178 (Epic 51): what should run is no secret, and a promoted copy needs it;
	// the status rows are every machine's health, rewritten by each runner's next report
	"component_meta", "component_overrides", "component_status", "components",
	// slot 0185 (#636): restart requests, each machine's runners' to read; harmless copied
	"component_restarts",
	"collection_suggestions", "collections", "dependency_health", "display_title_llm",
	"enrich_jobs", "enrich_usage", "enrichment_decisions", "episode_tags", "events", "extensions",
	"external_links", "failure_ignores", "filler_items", "filler_pools",
	"graphql_persisted_queries", "hdhr_device", "hdhr_tuner_leases", "health_samples",
	"instance_identity", "integrity_checks", "item_checks", "item_requests", "job_events",
	"job_stages", "libraries", "library_acl", "library_group_pending", "library_roots",
	"library_scan_state", "library_stats_cache", "library_sweeps", "library_topics",
	"media_entities", "media_features", "media_field_provenance", "media_info",
	"media_metadata_enrichment", "media_parsed_titles", "notification_cursors",
	"notification_reads", "notifications", "personal_access_tokens", "playback_state",
	"plex_items",
	"plex_livetv_state", "processing_jobs", "promo_links", "purge_log",
	"queue_control", "recommendation_dismissals", "release_catalog", "relisten_attempts", "relisten_seen", "search_runs",
	"saved_searches",
	"search_history", "season_style", "season_tags", "segment_speakers", "series", "series_books",
	"series_episodes", "series_seasons", "speakers", "storage_canonicalize",
	"storage_path_backups", "storage_path_migrations", "storage_servers", "streaming_hosts",
	"streaming_sessions", "stt_usage", "subtitle_files", "tag_checks", "tags", "topic_collections",
	"topic_items", "transcribe_checkpoints", "transcript_segments", "transcript_units",
	"transcript_words", "transcripts", "tv_change_events", "tv_changes", "tv_channel_switch",
	"tv_release_channels", "tv_releases", "tv_remote_inputs", "tv_remote_pushes",
	"tv_remote_sessions", "tv_remote_usage_daily", "tv_routing", "tv_simulcast_attachments",
	"tv_simulcast_outputs", "tv_slot_events", "tv_slots", "tv_swap_ops", "update_run_steps",
	"update_runs", "update_targets", "update_watermark", "user_analytics_prefs", "user_recs",
	"users", "video_classification", "video_embeddings", "video_entities", "video_repairs",
	"video_signals", "video_tags", "video_topic_tags", "video_topics", "videos", "watch_sessions",
	"web_metadata_cache", "web_session_keys", "worker_pools", "workers", "youtube_channels",
	"youtube_imports", "youtube_playlist_items", "youtube_playlists", "youtube_search_cache",
	"youtube_videos",
	// Epic 47 (slot 0166): the file ledger, copies, duplicate groups and YouTube sources
	// and downloads hold paths, hashes and ids, no secret (a source's options name a
	// browser for cookies, never the cookies)
	"duplicate_groups", "duplicate_members", "file_actions", "video_copies",
	"youtube_downloads", "youtube_sources",
	// slot 0172: each stage's and pool's place in the fair share of claims (numbers only)
	"claim_shares",
	// slot 0182: the libraries a channel's linked videos are in, and what the derivation
	// decided for each library's sources (ids and counts, no secret)
	"youtube_channel_libraries", "youtube_source_decisions",
	// slot 0183: the subjects with a done job per library and stage, derived from the
	// copied processing_jobs (ids and times only); copied so a replica's library rows
	// read the same as the home's
	"processing_done_subjects",
	// slots 0186-0188 (Epic 52): suspect words, the packs' report, word fixes and the
	// vocabulary hold transcript words, ids and times, no secret; a promoted copy keeps
	// the review queue
	"language_packs", "transcript_edits", "vocab_pairs", "vocabulary", "word_flags",
	// slot 0218 (story 54.43): each machine's count of the jobs that ran in its worker
	// instead of a plugin runner (machine ids, stage names, counts and times, no secret);
	// a promoted copy keeps the reading
	"stage_fallbacks",
	// slot 0220 (story 57.01): the queue of the age tiers' recompute (a kind, an id and
	// a place in the work, no secret); a promoted copy finishes the jobs that waited
	"parental_recompute_jobs",
	// slot 0221 (Epic 57): who is restricted, their guardians, their allow and block
	// rules and each session's age signal (ids, tiers and times, no secret); a
	// promoted copy keeps every child's limit
	"parental_guardians", "parental_policies", "parental_rules", "session_age_signals",
	// slot 0223 (story 57.14): each restricted account's time rules, the seconds it
	// watched each day and the extra time a guardian gave (ids, days, minutes, no
	// secret); a promoted copy keeps the day's count, so a move gives no time back
	"parental_time_grants", "parental_time_rules", "parental_time_usage",
	// slot 0222 (stories 57.06, 57.08) adds none: parental_pins is a secret's hash, and
	// parental_pin_failures, parental_requests and parental_events are read and written
	// by the home's API alone (as the analytics tables are), so cluster_copy_excluded()
	// leaves all four out
	// slot 0224 (story 57.17): what the home's model detected for each video (a tier,
	// a confidence, categories and times, no secret); a promoted copy keeps the
	// detected tiers and what an admin already reviewed
	"video_content_signals",
	// slot 0228 (story 50.23): the source permissions an admin recorded (a kind, a
	// reference, a proof link, a credit and times, no secret); a promoted copy keeps what
	// its published channels may air
	"publishable_sources",
	// slot 0229 (story 50.24): the takedowns the home applied (notice ids, an item or a
	// source, times, no secret); a promoted copy keeps them standing, so it never airs an
	// item Maktaba took down
	"broadcast_takedowns",
	// slot 0230 (story 50.23): each channel's broadcast settings and state (a slug, access,
	// mode, rungs, countries, the edge's opaque channel id, the uplink's report, no
	// credential); copied so channel_publishable_only() limits a published channel on a
	// machine running on its copy as it does on the home
	"broadcast_channels",
	// slot 0241 (story 5.8): search queries' translations (words and a model id, no user,
	// no secret); a promoted copy translates a repeated query without the model
	"search_translations",
	// slot 0242 (Epic 61, story 61.01): learned correction rules, stratified eval sets/items,
	// locally registered custom models, and A/B eval runs (no secrets)
	"correction_rules", "custom_models", "eval_items", "eval_runs", "eval_sets",
	// slot 0245 (Epic 62, story 62.03): the review right per user (user ids, a right's name
	// and who granted it, no secret); a promoted copy keeps who may review, as it keeps
	// users and library_acl
	"user_rights",
	// slot 0246 (Epic 62, story 62.05): the record of each plugin data deletion (ids, counts,
	// a cursor key, times and a 10-minute confirm token's hash, no secret), and the audit
	// log's delete grants (always empty outside the one transaction that writes them); a
	// promoted copy keeps the record of what was deleted
	"plugin_data_deletions", "audit_log_delete_grants",
	// slot 0248 (Epic 62, story 62.09): Fix everywhere's runs (the words before and after, ids,
	// counts, a keyset cursor and times, no secret) and the videos each visits; a promoted copy
	// keeps the runs a person can undo
	"review_fix_runs", "review_fix_run_videos",
}

// Every table of a migrated database is either reviewed as copied or left out.
func TestEveryTableIsDecidedForTheCopy(t *testing.T) {
	if os.Getenv("MAKTABA_TEST_PG_URL") == "" {
		t.Skip("MAKTABA_TEST_PG_URL unset")
	}
	db, _ := clustertest.ScratchDB(t)
	got := tablesOf(t, db, `SELECT c::text FROM cluster_copy_tables() c`)
	want := append([]string(nil), copyReviewed...)
	sort.Strings(want)
	if missing, extra := diff(want, got); len(missing)+len(extra) > 0 {
		t.Fatalf("the copy's tables changed: copied and not reviewed %v (review them: copyReviewed, or "+
			"cluster_copy_excluded() for a secret or a machine's own); reviewed and not copied %v", extra, missing)
	}
}

// The publishable rule (slots 0228, 0229) reads only tables a machine's copy holds: a machine
// running on its copy while the home is away limits a published channel to publishable items
// exactly as the home does. Slot 0227 left broadcast_channels out, and channel_publishable_only
// then answered false on every copy (slot 0230 copies it).
func TestThePublishableRuleTravelsToTheCopy(t *testing.T) {
	if os.Getenv("MAKTABA_TEST_PG_URL") == "" {
		t.Skip("MAKTABA_TEST_PG_URL unset")
	}
	db, _ := clustertest.ScratchDB(t)
	excluded := tablesOf(t, db, `SELECT unnest(cluster_copy_excluded())`)
	rule := []string{"channel_publishable_only", "video_publishable_reason", "video_permission_source",
		"video_youtube_id", "video_attribution", "video_taken_down"}
	rows, err := db.Query(`SELECT proname, prosrc FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
	                        WHERE n.nspname = 'public' AND proname = ANY($1::text[])`, "{"+strings.Join(rule, ",")+"}")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var name, src string
		if err := rows.Scan(&name, &src); err != nil {
			t.Fatal(err)
		}
		seen[name] = true
		for _, table := range excluded {
			if regexp.MustCompile(`\b` + table + `\b`).MatchString(src) {
				t.Errorf("%s reads %s, which a machine's copy leaves out: on a copy it answers otherwise", name, table)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, name := range rule {
		if !seen[name] {
			t.Errorf("the rule's function %s is gone: update this test", name)
		}
	}
	// the channel's state, the input that was missing, is in the copy
	var copied bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM cluster_copy_tables() c WHERE c::text = 'broadcast_channels')`).Scan(&copied); err != nil || !copied {
		t.Fatalf("broadcast_channels in cluster_copy_tables() = %v (%v)", copied, err)
	}
	// the ingest tokens, a credential, still are not
	if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM cluster_copy_tables() c WHERE c::text = 'broadcast_ingest_tokens')`).Scan(&copied); err != nil || copied {
		t.Fatalf("broadcast_ingest_tokens in cluster_copy_tables() = %v (%v)", copied, err)
	}
}

// A copied table's replica identity never holds a generated column (slot 0237): PostgreSQL 18
// refuses every UPDATE and DELETE on a published table whose identity holds one the
// publication does not send, and a machine's publication sends none. A copied table with a
// generated column has a primary key (its identity; cluster_copy_publication makes a table
// without one FULL, every column) and is not FULL.
func TestNoCopiedTableHasAGeneratedColumnInItsIdentity(t *testing.T) {
	if os.Getenv("MAKTABA_TEST_PG_URL") == "" {
		t.Skip("MAKTABA_TEST_PG_URL unset")
	}
	db, _ := clustertest.ScratchDB(t)
	bad := tablesOf(t, db, `SELECT c::text FROM cluster_copy_tables() c JOIN pg_class k ON k.oid = c
	    WHERE EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c AND a.attnum > 0
	                     AND NOT a.attisdropped AND a.attgenerated <> '')
	      AND (k.relreplident = 'f'
	           OR NOT EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c AND i.indisprimary))`)
	if len(bad) > 0 {
		t.Fatalf("copied tables with a generated column and no primary key as their identity: %v "+
			"(PostgreSQL 18 would refuse their updates once a machine's copy is published)", bad)
	}
	// and slot 0237 gives one at FULL its primary key back
	var tab string
	if err := db.QueryRow(`SELECT c::text FROM cluster_copy_tables() c
	    WHERE EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c AND a.attnum > 0
	                     AND NOT a.attisdropped AND a.attgenerated <> '') LIMIT 1`).Scan(&tab); err != nil {
		t.Fatalf("a copied table with a generated column (transcript_segments): %v", err)
	}
	if _, err := db.Exec(`ALTER TABLE ` + tab + ` REPLICA IDENTITY FULL`); err != nil {
		t.Fatal(err)
	}
	up, err := os.ReadFile("../../../shared/db/migrations/0237_replica_identity_generated.sql")
	if err != nil {
		t.Fatal(err)
	}
	section, _, _ := strings.Cut(string(up), "-- +goose Down")
	if _, err := db.Exec(section); err != nil {
		t.Fatalf("slot 0237's Up: %v", err)
	}
	var ident string
	if err := db.QueryRow(`SELECT relreplident::text FROM pg_class WHERE oid = $1::regclass`, tab).Scan(&ident); err != nil || ident != "d" {
		t.Fatalf("%s's replica identity after slot 0237 = %q (%v), want d", tab, ident, err)
	}
}

// No copied table with a primary key is at REPLICA IDENTITY FULL (slot 0238), even once a
// machine's publication is made: its primary key is its identity. FULL writes the whole old
// row to the WAL with every change, and on PostgreSQL 18 stops every update of a published
// table that has a generated column (slot 0237). Only a table without a primary key is FULL,
// which cluster_copy_publication sets so the home can still update it.
func TestNoCopiedTableWithAPrimaryKeyIsFull(t *testing.T) {
	if os.Getenv("MAKTABA_TEST_PG_URL") == "" {
		t.Skip("MAKTABA_TEST_PG_URL unset")
	}
	db, _ := clustertest.ScratchDB(t)
	if _, err := db.Exec(`SELECT cluster_copy_publication('00000000-0000-0000-0000-000000000238'::uuid)`); err != nil {
		t.Fatalf("a machine's publication: %v", err)
	}
	const withKey = `SELECT c::text FROM cluster_copy_tables() c JOIN pg_class k ON k.oid = c
	    WHERE k.relreplident = 'f'
	      AND EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c AND i.indisprimary)`
	const withoutKey = `SELECT c::text FROM cluster_copy_tables() c JOIN pg_class k ON k.oid = c
	    WHERE k.relreplident = 'f'
	      AND NOT EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c AND i.indisprimary)`
	if full := tablesOf(t, db, withKey); len(full) > 0 {
		t.Fatalf("copied tables with a primary key at REPLICA IDENTITY FULL: %v (their primary key is their identity)", full)
	}
	keyless := tablesOf(t, db, withoutKey)

	// a home with them at FULL (as one had on 2026-11-20): slot 0238 gives them their key back,
	// and leaves the tables without one at FULL
	if _, err := db.Exec(`DO $$ DECLARE t regclass; BEGIN
	    FOR t IN SELECT c FROM cluster_copy_tables() c
	              WHERE EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c AND i.indisprimary) LOOP
	        EXECUTE format('ALTER TABLE %s REPLICA IDENTITY FULL', t);
	    END LOOP; END $$`); err != nil {
		t.Fatal(err)
	}
	if len(tablesOf(t, db, withKey)) == 0 {
		t.Fatal("no copied table with a primary key was made FULL")
	}
	up, err := os.ReadFile("../../../shared/db/migrations/0238_replica_identity_default.sql")
	if err != nil {
		t.Fatal(err)
	}
	section, _, _ := strings.Cut(string(up), "-- +goose Down")
	for range 2 { // run again whole, as after a crash part way: nothing left to do
		if _, err := db.Exec(section); err != nil {
			t.Fatalf("slot 0238's Up: %v", err)
		}
	}
	if full := tablesOf(t, db, withKey); len(full) > 0 {
		t.Fatalf("after slot 0238, copied tables with a primary key still FULL: %v", full)
	}
	if got := tablesOf(t, db, withoutKey); strings.Join(got, ",") != strings.Join(keyless, ",") {
		t.Fatalf("the copied tables without a primary key at FULL were %v, after slot 0238 %v", keyless, got)
	}
}

func tablesOf(t *testing.T, db *sql.DB, q string) []string {
	t.Helper()
	rows, err := db.Query(q)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
