package main

// `maktaba-api videos …` and `maktaba-server videos …`, which passes through to it (Epic 7
// story 7.23): the videos and their timed subtitles from the command line, read only. As the
// components CLI does, it reads the server's own database settings, so there is no token.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"text/tabwriter"
	"unicode"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/libraryread"
)

const videosUsage = `Usage:
  maktaba-server videos list [filters] [--limit N | --all] [--json]
  maktaba-server videos libraries [--json]
  maktaba-server videos show <id> [--json]                 its information, subtitle files and chapters
  maktaba-server videos subtitles <id> [--format text|srt|vtt|json] [--from SEC] [--to SEC] [--words]
  maktaba-server videos search <words> [--limit N] [--json]   where the transcripts say it
  maktaba-server videos export [filters] [--format jsonl|srt|vtt] [--limit N] [--words] [--out PATH] [--force]
                                       jsonl: one line per video, its information and its timed
                                       subtitles, to PATH or the screen; srt and vtt: one file per
                                       video that has a transcript, in the folder PATH

Filters: --query WORDS (title or description), --library NAME-OR-ID, --language ar

Everything here only reads. It runs on the server's own machine, as the user who runs
Maktaba, and needs no token. --dsn overrides $DATABASE_URL. For an AI app: 'maktaba-server mcp'.`

// Exit codes of `videos` and `mcp`: the components CLI's.
const (
	exitVideosFailed     = exitComponentsFailed
	exitVideosNotRunning = exitComponentsNotRunning
)

// errVideosUsage is a command line that says nothing this command knows.
type errVideosUsage struct{ msg string }

func (e errVideosUsage) Error() string { return e.msg }

type videosFlags struct {
	dsn, query, library, language, format, out string
	from, to                                   float64
	limit                                      int
	all, json, words, force, help              bool
}

// parseVideosArgs separates the flags (anywhere on the line) from the words.
func parseVideosArgs(argv []string) (videosFlags, []string, error) {
	var f videosFlags
	fs := flag.NewFlagSet("videos", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&f.dsn, "dsn", "", "")
	fs.StringVar(&f.query, "query", "", "")
	fs.StringVar(&f.library, "library", "", "")
	fs.StringVar(&f.language, "language", "", "")
	fs.StringVar(&f.format, "format", "", "")
	fs.StringVar(&f.out, "out", "", "")
	fs.Float64Var(&f.from, "from", 0, "")
	fs.Float64Var(&f.to, "to", 0, "")
	fs.IntVar(&f.limit, "limit", 0, "")
	fs.BoolVar(&f.all, "all", false, "")
	fs.BoolVar(&f.json, "json", false, "")
	fs.BoolVar(&f.words, "words", false, "")
	fs.BoolVar(&f.force, "force", false, "")
	var words []string
	for {
		if err := fs.Parse(argv); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				f.help = true
				return f, words, nil
			}
			return f, nil, errVideosUsage{err.Error()}
		}
		if fs.NArg() == 0 {
			break
		}
		words = append(words, fs.Arg(0))
		argv = fs.Args()[1:]
	}
	if f.limit < 0 || f.from < 0 || f.to < 0 {
		return f, nil, errVideosUsage{"--limit, --from and --to take no negative number"}
	}
	return f, words, nil
}

// openLibrary opens the server's database, read only.
func openLibrary(dsn string) (*libraryread.Reader, error) {
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		return nil, errors.New("no database: pass --dsn or set DATABASE_URL")
	}
	return libraryread.Open(dsn)
}

func runVideos(argv []string) int {
	f, args, err := parseVideosArgs(argv)
	if err == nil && f.help {
		fmt.Fprintln(os.Stdout, videosUsage)
		return 0
	}
	if err == nil && len(args) == 0 {
		err = errVideosUsage{"say what to do"}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "videos: %v\n\n%s\n", err, videosUsage)
		return exitVideosFailed
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	r, err := openLibrary(f.dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "videos: %v\n", err)
		return exitVideosFailed
	}
	defer r.Close()
	if err := r.Ping(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "videos: %v\n", err)
		if errors.Is(err, libraryread.ErrNotRunning) {
			return exitVideosNotRunning
		}
		return exitVideosFailed
	}
	c := videosCLI{r: r, out: os.Stdout, errOut: os.Stderr}
	if err := c.run(ctx, f, args); err != nil {
		fmt.Fprintf(os.Stderr, "videos: %v\n", err)
		var u errVideosUsage
		if errors.As(err, &u) {
			fmt.Fprintf(os.Stderr, "\n%s\n", videosUsage)
		}
		return exitVideosFailed
	}
	return 0
}

type videosCLI struct {
	r      *libraryread.Reader
	out    io.Writer
	errOut io.Writer
}

func (c videosCLI) run(ctx context.Context, f videosFlags, args []string) error {
	verb, rest := args[0], args[1:]
	want := func(n int, what string) error {
		if len(rest) != n {
			return errVideosUsage{verb + " " + what}
		}
		return nil
	}
	switch verb {
	case "list":
		if err := want(0, "takes no words: filter with --query"); err != nil {
			return err
		}
		return c.list(ctx, f)
	case "libraries":
		if err := want(0, "takes no words"); err != nil {
			return err
		}
		libs, err := c.r.Libraries(ctx)
		if err != nil {
			return err
		}
		if f.json {
			return c.json(libs)
		}
		return c.table("ID\tNAME", func(w io.Writer) {
			for _, l := range libs {
				fmt.Fprintf(w, "%s\t%s\n", l.ID, l.Name)
			}
		})
	case "show":
		if err := want(1, "<id>"); err != nil {
			return err
		}
		return c.show(ctx, rest[0], f.json)
	case "subtitles":
		if err := want(1, "<id>"); err != nil {
			return err
		}
		return c.subtitles(ctx, rest[0], f)
	case "search":
		if len(rest) == 0 {
			return errVideosUsage{"search <words>"}
		}
		return c.search(ctx, strings.Join(rest, " "), f)
	case "export":
		if err := want(0, "takes no words: filter with --query"); err != nil {
			return err
		}
		return c.export(ctx, f)
	}
	return errVideosUsage{"unknown command " + verb}
}

// each calls fn with the videos f picks, at most limit of them (0: all).
func (c videosCLI) each(ctx context.Context, f videosFlags, limit int, fn func(libraryread.Video) error) error {
	q := libraryread.Filter{Query: f.query, Library: f.library, Language: f.language, Sort: "created_at",
		Limit: libraryread.MaxVideos}
	for n := 0; ; {
		page, next, err := c.r.Videos(ctx, q)
		if err != nil {
			return err
		}
		for _, v := range page {
			if err := fn(v); err != nil {
				return err
			}
			if n++; n == limit {
				return nil
			}
		}
		if next == "" {
			return nil
		}
		q.Cursor = next
	}
}

// exportReaders is how many videos an export reads at once: a transcript's lines are many
// small disk reads, and the server keeps working beside it.
const exportReaders = 4

// eachCues calls fn with the videos f picks and their timed subtitles, in the list's order.
func (c videosCLI) eachCues(ctx context.Context, f videosFlags, fn func(libraryread.Video, []libraryread.Cue) error) error {
	type read struct {
		cues []libraryread.Cue
		err  error
	}
	type pending struct {
		v    libraryread.Video
		done chan read
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // fn failed: the readers and the list stop
	queue := make(chan pending, exportReaders-1)
	var listErr error
	go func() {
		defer close(queue)
		listErr = c.each(ctx, f, f.limit, func(v libraryread.Video) error {
			p := pending{v: v, done: make(chan read, 1)}
			select {
			case queue <- p: // a place in the queue is a reader's
			case <-ctx.Done():
				return ctx.Err()
			}
			go func() {
				cues, err := c.r.AllCues(ctx, v.ID, libraryread.Window{Words: f.words})
				p.done <- read{cues, err}
			}()
			return nil
		})
	}()
	for p := range queue {
		r := <-p.done
		if r.err != nil {
			return fmt.Errorf("%s: %w", p.v.ID, r.err)
		}
		if err := fn(p.v, r.cues); err != nil {
			return err
		}
	}
	return listErr
}

func (c videosCLI) list(ctx context.Context, f videosFlags) error {
	limit := f.limit
	if limit == 0 && !f.all {
		limit = 50
	}
	vs := []libraryread.Video{}
	if err := c.each(ctx, f, limit, func(v libraryread.Video) error { vs = append(vs, v); return nil }); err != nil {
		return err
	}
	if f.json {
		return c.json(vs)
	}
	return c.table("ID\tLENGTH\tLANGUAGE\tTITLE", func(w io.Writer) {
		for _, v := range vs {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", v.ID, libraryread.Clock(v.DurationSec, ".")[:8], v.Language, oneLine(v.Title))
		}
	})
}

func (c videosCLI) show(ctx context.Context, id string, asJSON bool) error {
	d, err := c.r.Video(ctx, id)
	if err != nil {
		return err
	}
	if asJSON {
		return c.json(d)
	}
	transcript := "no"
	if d.HasTranscript {
		transcript = "yes"
	}
	if err := c.table("", func(w io.Writer) {
		for _, kv := range [][2]string{{"Title", d.Title}, {"Length", libraryread.Clock(d.DurationSec, ".")[:8]},
			{"Language", d.Language}, {"State", d.State}, {"File", d.Path}, {"Tags", strings.Join(d.Tags, ", ")},
			{"Timed subtitles", transcript}} {
			if kv[1] != "" {
				fmt.Fprintf(w, "%s\t%s\n", kv[0], oneLine(kv[1]))
			}
		}
		for _, s := range d.SubtitleFiles {
			fmt.Fprintf(w, "Subtitle file\t%s, %s, %s\n", s.Language, s.Format, s.Source)
		}
		for _, x := range d.Chapters {
			fmt.Fprintf(w, "Chapter\t%s %s\n", libraryread.Clock(x.Start, ".")[:8], oneLine(x.Title))
		}
	}); err != nil {
		return err
	}
	if d.Description != "" {
		_, err = fmt.Fprintf(c.out, "\n%s\n", d.Description)
	}
	return err
}

func (c videosCLI) subtitles(ctx context.Context, id string, f videosFlags) error {
	format := f.format
	if format == "" {
		format = "text"
		if f.json || f.words {
			format = "json"
		}
	}
	render := map[string]func([]libraryread.Cue) string{"text": libraryread.Text, "srt": libraryread.SRT,
		"vtt": libraryread.VTT, "json": nil}
	fn, ok := render[format]
	if !ok {
		return errVideosUsage{"--format is text, srt, vtt or json"}
	}
	if f.words && fn != nil {
		return errVideosUsage{"--words needs --format json"}
	}
	cues, err := c.r.AllCues(ctx, id, libraryread.Window{From: f.from, To: f.to, Words: f.words})
	if err != nil {
		return err
	}
	if len(cues) == 0 {
		fmt.Fprintln(c.errOut, "This video has no timed subtitles there: it has no transcript yet, or nothing is said.")
	}
	if fn == nil {
		return c.json(cues)
	}
	_, err = io.WriteString(c.out, fn(cues))
	return err
}

func (c videosCLI) search(ctx context.Context, q string, f videosFlags) error {
	hits, err := c.r.Search(ctx, q, f.limit)
	if err != nil {
		return err
	}
	if f.json {
		return c.json(hits)
	}
	for _, h := range hits {
		if _, err := fmt.Fprintf(c.out, "%s  %s (%d)\n", h.VideoID, oneLine(h.Title), h.Matches); err != nil {
			return err
		}
		for _, p := range h.Passages {
			if _, err := fmt.Fprintf(c.out, "    [%s] %s\n", libraryread.Clock(p.Start, ".")[:8], oneLine(p.Text)); err != nil {
				return err
			}
		}
	}
	if len(hits) == 0 {
		fmt.Fprintln(c.errOut, "No transcript says that.")
	}
	return nil
}

// exported is one line of a jsonl export.
type exported struct {
	libraryread.Video
	Subtitles []libraryread.Cue `json:"subtitles"`
}

func (c videosCLI) export(ctx context.Context, f videosFlags) error {
	switch f.format {
	case "", "jsonl":
		return c.exportJSONL(ctx, f)
	case "srt", "vtt":
		if f.out == "" {
			return errVideosUsage{"export --format " + f.format + " needs --out FOLDER"}
		}
		if f.words {
			return errVideosUsage{"--words needs --format jsonl"}
		}
		return c.exportFiles(ctx, f)
	}
	return errVideosUsage{"--format is jsonl, srt or vtt"}
}

func (c videosCLI) exportJSONL(ctx context.Context, f videosFlags) (err error) {
	out := c.out
	if f.out != "" {
		file, ferr := createFile(f.out, f.force)
		if ferr != nil {
			return ferr
		}
		defer func() { err = file.finish(err) }()
		out = file
	}
	w := bufio.NewWriter(out)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	n, timed := 0, 0
	if err := c.eachCues(ctx, f, func(v libraryread.Video, cues []libraryread.Cue) error {
		n++
		if len(cues) > 0 {
			timed++
		}
		return enc.Encode(exported{Video: v, Subtitles: cues})
	}); err != nil {
		return errors.Join(err, w.Flush())
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(c.errOut, "%d videos, %d with timed subtitles.\n", n, timed)
	return nil
}

func (c videosCLI) exportFiles(ctx context.Context, f videosFlags) error {
	if err := os.MkdirAll(f.out, 0o755); err != nil { //nolint:gosec // the user's own folder
		return err
	}
	render := libraryread.SRT
	if f.format == "vtt" {
		render = libraryread.VTT
	}
	written, without := 0, 0
	if err := c.eachCues(ctx, f, func(v libraryread.Video, cues []libraryread.Cue) error {
		if len(cues) == 0 {
			without++
			return nil
		}
		file, err := createFile(filepath.Join(f.out, fileName(v)+"."+f.format), f.force)
		if err != nil {
			return err
		}
		_, err = io.WriteString(file, render(cues))
		if err := file.finish(err); err != nil {
			return err
		}
		written++
		return nil
	}); err != nil {
		return err
	}
	fmt.Fprintf(c.errOut, "%d files written to %s; %d videos have no transcript.\n", written, f.out, without)
	return nil
}

// newFile is a file being written. A new name is taken from the start, so two exports never
// share it; one written over (force) keeps what it had until the new one is whole.
type newFile struct {
	*os.File
	path string // where it goes; its own name unless it replaces another
}

// createFile starts a file; one that is there stays as it is unless force.
func createFile(path string, force bool) (*newFile, error) {
	const fresh = os.O_WRONLY | os.O_CREATE | os.O_EXCL
	f, err := os.OpenFile(path, fresh, 0o644) //nolint:gosec // the path the user gave
	if !errors.Is(err, os.ErrExist) {
		return &newFile{f, path}, err
	}
	if !force {
		return nil, fmt.Errorf("%s is there already: choose another, or pass --force to write over it", path)
	}
	old, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !old.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is no file", path)
	}
	f, err = os.OpenFile(filepath.Join(filepath.Dir(path), ".maktaba-export-"+uuid.NewString()), fresh, old.Mode().Perm())
	return &newFile{f, path}, err
}

// finish gives the file its name, or drops it when err says its writing failed.
func (n *newFile) finish(err error) error {
	mine, serr := n.Stat()
	err = errors.Join(err, serr, n.Close())
	if err == nil && n.Name() != n.path {
		err = os.Rename(n.Name(), n.path)
	}
	if err != nil && mine != nil {
		// another export may have replaced it with --force: that one is not ours to drop
		if now, lerr := os.Lstat(n.Name()); lerr == nil && os.SameFile(mine, now) {
			_ = os.Remove(n.Name())
		}
	}
	return err
}

// reservedName is a name Windows keeps for a device, whatever follows its first dot.
var reservedName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9¹²³]|lpt[0-9¹²³]) *(\.|$)`)

// fileName is a video's title as a file name on every system, with its id, which keeps two
// videos of one title apart.
func fileName(v libraryread.Video) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return ' '
		}
		return r
	}, v.Title)
	name := ""
	for _, r := range strings.Join(strings.Fields(clean), " ") {
		if len(name)+len(string(r)) > 150 { // bytes: most file systems take 255
			break
		}
		name += string(r)
	}
	name = strings.TrimLeft(name, ". ")
	if reservedName.MatchString(name) {
		name = "_" + name
	}
	return strings.TrimSpace(name + " [" + v.ID + "]")
}

func (c videosCLI) json(v any) error {
	enc := json.NewEncoder(c.out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (c videosCLI) table(head string, rows func(io.Writer)) error {
	w := tabwriter.NewWriter(c.out, 0, 4, 2, ' ', 0)
	if head != "" {
		fmt.Fprintln(w, head)
	}
	rows(w)
	return w.Flush()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
