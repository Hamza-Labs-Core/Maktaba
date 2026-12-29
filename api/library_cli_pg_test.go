package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/libraryread"
)

const (
	libLessons = "00000000-0000-4000-8000-00000000a001"
	vidLong    = "00000000-0000-4000-8000-00000000b001" // 1 203 lines: more than a page
	vidShort   = "00000000-0000-4000-8000-00000000b002"
	vidSilent  = "00000000-0000-4000-8000-00000000b003" // no transcript
)

// libraryFixture is a home with three videos and the read-only reader the commands use.
func libraryFixture(t *testing.T) (*libraryread.Reader, *sql.DB, string) {
	t.Helper()
	db, dsn := clustertest.ScratchDB(t)
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO libraries (id, name, roots) VALUES ($1, 'Lessons', '{/m}')`, libLessons)
	for i, v := range []string{vidLong, vidShort, vidSilent} {
		must(`INSERT INTO videos (id, library_id, path, filename, content_hash, size_bytes, mtime, title, duration_sec, detected_language, created_at)
			VALUES ($1, $2, '/not/there/' || $3 || '.mp4', $3 || '.mp4', repeat($4, 64), 1, now(), $3, 9000, 'ar', now() - $5 * interval '1 hour')`,
			v, libLessons, []string{"Long: a/b", "Short", "Silent"}[i], string(rune('a'+i)), i)
	}
	line := func(video, id, sql string) {
		must(`INSERT INTO audio_tracks (video_id, track_index, codec, channels, language, is_default) VALUES ($1, 0, 'aac', 2, 'ara', true)`, video)
		must(`INSERT INTO transcripts (id, video_id, audio_track_id, language, backend, model, is_active)
			SELECT $1, $2, id, 'ar', 'test', 'm', true FROM audio_tracks WHERE video_id = $2`, id, video)
		must(sql, id)
	}
	line(vidLong, "00000000-0000-4000-8000-00000000c001", `INSERT INTO transcript_segments (transcript_id, seq, start_sec, end_sec, text)
		SELECT $1, g, g * 5, g * 5 + 4.5, 'line ' || g FROM generate_series(0, 1202) g`)
	line(vidShort, "00000000-0000-4000-8000-00000000c002", `INSERT INTO transcript_segments (transcript_id, seq, start_sec, end_sec, text)
		VALUES ($1, 0, 61.5, 63.25, 'patience <is> light'), ($1, 1, 3661, 3662, 'the end')`)
	r, err := libraryread.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r, db, dsn
}

func TestVideosCommandOnPostgres(t *testing.T) {
	r, db, dsn := libraryFixture(t)
	run := func(argv ...string) (string, string, error) {
		t.Helper()
		f, args, err := parseVideosArgs(argv)
		if err != nil {
			return "", "", err
		}
		var out, errOut bytes.Buffer
		err = videosCLI{r: r, out: &out, errOut: &errOut}.run(context.Background(), f, args)
		return out.String(), errOut.String(), err
	}
	ok := func(argv ...string) string {
		t.Helper()
		out, _, err := run(argv...)
		if err != nil {
			t.Fatalf("%v: %v", argv, err)
		}
		return out
	}

	t.Run("list", func(t *testing.T) {
		if out := ok("list", "--library", "lessons", "--limit", "2"); !strings.Contains(out, vidLong) ||
			!strings.Contains(out, vidShort) || strings.Contains(out, vidSilent) || !strings.Contains(out, "02:30:00") {
			t.Fatalf("the two newest:\n%s", out)
		}
		if _, _, err := run("list", "--library", "none"); err == nil || !strings.Contains(err.Error(), "Lessons") {
			t.Fatalf("an unknown library names those there are: %v", err)
		}
	})
	t.Run("show, with the file out of reach", func(t *testing.T) {
		var d libraryread.Detail
		if err := json.Unmarshal([]byte(ok("show", vidShort, "--json")), &d); err != nil || !d.HasTranscript || d.Title != "Short" {
			t.Fatalf("%+v %v", d, err)
		}
	})
	t.Run("subtitles", func(t *testing.T) {
		if got, want := ok("subtitles", vidShort, "--format", "srt"),
			"1\n00:01:01,500 --> 00:01:03,250\npatience <is> light\n\n2\n01:01:01,000 --> 01:01:02,000\nthe end\n\n"; got != want {
			t.Errorf("srt:\n%s", got)
		}
		if got := ok("subtitles", vidShort, "--format=vtt", "--to", "100"); got !=
			"WEBVTT\n\n00:01:01.500 --> 00:01:03.250\npatience &lt;is&gt; light\n\n" {
			t.Errorf("vtt:\n%s", got)
		}
		if got := strings.Count(ok("subtitles", vidLong), "\n"); got != 1203 {
			t.Errorf("%d lines of a long transcript, want 1203", got)
		}
		if out, said, err := run("subtitles", vidSilent, "--json"); err != nil || strings.TrimSpace(out) != "[]" || said == "" {
			t.Errorf("no transcript: %q %q %v", out, said, err)
		}
	})
	t.Run("search", func(t *testing.T) {
		var hits []libraryread.Hit
		if err := json.Unmarshal([]byte(ok("search", "patience", "--json")), &hits); err != nil {
			t.Fatal(err)
		}
		if len(hits) != 1 || hits[0].VideoID != vidShort || len(hits[0].Passages) != 1 || hits[0].Passages[0].Start != 61.5 ||
			strings.Contains(hits[0].Passages[0].Text, "mark>") {
			t.Fatalf("%+v", hits)
		}
	})
	t.Run("export", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "all.jsonl")
		ok("export", "--out", file)
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var e exported
			if err := json.Unmarshal([]byte(l), &e); err != nil {
				t.Fatal(err)
			}
			got = append(got, fmt.Sprint(e.ID, " ", len(e.Subtitles)))
		}
		if want := []string{vidLong + " 1203", vidShort + " 2", vidSilent + " 0"}; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("exported %v, want %v", got, want)
		}
		if _, _, err := run("export", "--out", file); err == nil {
			t.Error("an export wrote over a file with no --force")
		}
		if _, _, err := run("export", "--out", file, "--force", "--library", "none"); err == nil {
			t.Error("a library that is not there was exported")
		}
		if now, _ := os.ReadFile(file); !bytes.Equal(now, b) {
			t.Error("an export that failed took the one before it")
		}
		if left, _ := os.ReadDir(dir); len(left) != 1 {
			t.Errorf("left behind: %v", left)
		}
		srt := filepath.Join(dir, "srt")
		ok("export", "--format", "srt", "--out", srt)
		ok("export", "--format", "srt", "--out", srt, "--force")
		files, _ := os.ReadDir(srt)
		if len(files) != 2 || files[0].Name() != "Long a b ["+vidLong+"].srt" {
			t.Fatalf("files %v", files)
		}
	})
	t.Run("a bad command line", func(t *testing.T) {
		for _, argv := range [][]string{{"list", "--nope"}, {"show"}, {"nope"}, {"export", "--format", "srt"},
			{"subtitles", vidShort, "--format", "doc"}, {"list", "--limit", "-1"}} {
			if _, _, err := run(argv...); err == nil {
				t.Errorf("%v was taken", argv)
			}
		}
	})
	t.Run("exit codes", func(t *testing.T) {
		if code := runVideos([]string{"list", "--dsn", dsn}); code != 0 {
			t.Errorf("list exit %d", code)
		}
		if code := runVideos([]string{"list", "--dsn", "postgres://x@127.0.0.1:1/x?sslmode=disable"}); code != exitVideosNotRunning {
			t.Errorf("no server: exit %d", code)
		}
		if code := runVideos([]string{"list", "--dsn", dsn + "&default_transaction_isolation=nope"}); code != exitVideosFailed {
			t.Errorf("a server that refuses: exit %d", code)
		}
	})
	t.Run("a library that shows collections in place of videos", func(t *testing.T) {
		if _, err := db.Exec(`UPDATE libraries SET collection_mode = 'hide_items'`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`WITH c AS (INSERT INTO collections (name, library_id) VALUES ('Set', $1) RETURNING id)
			INSERT INTO collection_items (collection_id, video_id, position) SELECT id, $2, 0 FROM c`, libLessons, vidShort); err != nil {
			t.Fatal(err)
		}
		if out := ok("list", "--library", "Lessons"); !strings.Contains(out, vidShort) {
			t.Fatalf("a collection's video is left out:\n%s", out)
		}
	})
}

// A file that is there is never written over unasked, and one that is keeps who may read it.
func TestExportCreateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a")
	one, err := createFile(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := createFile(path, false); err == nil {
		t.Fatal("two exports write one file")
	}
	if err := one.finish(nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	two, err := createFile(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := two.finish(nil); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v, want 0600 kept", st.Mode(), err)
	}
}

// An export that fails drops its own file, never the one that took its place.
func TestExportFailedLeavesAnother(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a")
	failed := errors.New("stopped")
	alone, err := createFile(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := alone.finish(failed); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a failed export left its file: %v", err)
	}
	if runtime.GOOS == "windows" {
		return // an open file cannot be replaced there
	}
	slow, err := createFile(path, false)
	if err != nil {
		t.Fatal(err)
	}
	other, err := createFile(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.WriteString("whole"); err != nil {
		t.Fatal(err)
	}
	if err := other.finish(nil); err != nil {
		t.Fatal(err)
	}
	_ = slow.finish(failed)
	if b, err := os.ReadFile(path); err != nil || string(b) != "whole" {
		t.Fatalf("%q %v, want the other export's file", b, err)
	}
}

func TestExportFileName(t *testing.T) {
	for title, want := range map[string]string{"CON.lesson": "_CON.lesson [x]", "Console": "Console [x]", "..a:b": "a b [x]", "": "[x]"} {
		if got := fileName(libraryread.Video{ID: "x", Title: title}); got != want {
			t.Errorf("%q is named %q, want %q", title, got, want)
		}
	}
}

func TestMCPOnPostgres(t *testing.T) {
	r, _, _ := libraryFixture(t)
	ctx := context.Background()
	here, there := mcp.NewInMemoryTransports()
	server, err := newMCPServer(r).Connect(ctx, there, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, here, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	tools, err := client.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 5 {
		t.Fatalf("tools %v %v", tools, err)
	}
	for _, tool := range tools.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s does not say it only reads", tool.Name)
		}
	}
	call := func(name string, args map[string]any, out any) bool {
		t.Helper()
		res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			return false
		}
		if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), out); err != nil {
			t.Fatal(err)
		}
		return true
	}
	var list struct {
		Videos []libraryread.Video
		Next   string
	}
	if !call("list_videos", map[string]any{"limit": 2}, &list) || len(list.Videos) != 2 || list.Next == "" {
		t.Fatalf("%+v", list)
	}
	n, cursor := 0, ""
	for {
		var subs struct {
			Subtitles []libraryread.Cue
			Next      string
		}
		if !call("get_subtitles", map[string]any{"id": vidLong, "limit": 500, "cursor": cursor}, &subs) {
			t.Fatal("get_subtitles failed")
		}
		n += len(subs.Subtitles)
		if cursor = subs.Next; cursor == "" {
			break
		}
	}
	if n != 1203 {
		t.Fatalf("paged %d subtitles, want 1203", n)
	}
	var hits struct{ Videos []libraryread.Hit }
	if !call("search_transcripts", map[string]any{"query": "patience"}, &hits) || len(hits.Videos) != 1 {
		t.Fatalf("%+v", hits)
	}
	if call("get_video", map[string]any{"id": "nope"}, nil) {
		t.Error("a bad id is no error")
	}
}
