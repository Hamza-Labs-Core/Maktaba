// Command fp-submit submits a release's first-party plugin packages to the plugin store (Epic
// 54, story 54.45 §2). Each request is signed with Maktaba's developer key, the key that signed
// the packages, so the release holds no store password (store/web/releases.ts).
//
//	fp-submit -dir <packages> -version <v> -key <file> [-store URL] [-repo DIR] [-rev COMMIT] [-wait 20m]
//
// -dir holds what tools/plugins/build.py wrote. Before the first request every package is
// checked here: a version the store refuses can never be submitted again, so a package that is
// unsigned, signed by another key, or signed by a key this release's servers do not trust stops
// the run with nothing sent. Then for each one it starts the submission, uploads the package
// and its source archive, and waits for the store's checks.
//
// It exits 0 when every package is approved or waits for a reviewer, and 1 when the store
// refused one, could not be reached, or has not finished one's checks after -wait: only a run
// that saw each outcome says the release is in the store. Running it again is safe: the store
// resumes a submission it already has.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"
)

// StoreURL is the plugin store; its host is part of what each request signs.
const StoreURL = "https://plugins.maktaba.tv"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// outcome is what happened to one package.
type outcome struct {
	name string
	st   state
	err  error
}

// failed reports a package this run does not know to be safe with the store: refused, taken
// back, never submitted, or not checked yet.
func (o outcome) failed() bool {
	switch o.st.Status {
	case "approved", "in_review", "asked":
		return o.err != nil
	}
	return true
}

func (o outcome) words() string {
	if o.err != nil {
		return "failed: " + o.err.Error()
	}
	why := ""
	switch o.st.Status {
	case "approved":
		return "approved"
	case "in_review", "asked":
		if len(o.st.ReviewReasons) > 0 {
			why = " (" + strings.Join(o.st.ReviewReasons, ", ") + ")"
		}
		return "waits for a reviewer" + why
	case "checking", "uploading":
		return "its checks have not finished; run this job again (\"Re-run failed jobs\") to go on with it"
	}
	if len(o.st.Reasons) > 0 {
		why = ": " + strings.Join(o.st.Reasons, ", ")
	}
	return o.st.Status + why
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("fp-submit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "", "the folder of built packages")
	version := fs.String("version", "", "the release version (a tag without its v)")
	keyFile := fs.String("key", "", "Maktaba's developer key: its seed in base64")
	store := fs.String("store", StoreURL, "the store")
	repo := fs.String("repo", "..", "the checkout the source archives are made from")
	rev := fs.String("rev", "HEAD", "the commit the packages were built from")
	wait := fs.Duration("wait", 20*time.Minute, "how long to wait for the store's checks")
	every := fs.Duration("poll", 10*time.Second, "how often to ask for a submission's state")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *dir == "" || *version == "" || *keyFile == "" {
		_, _ = fmt.Fprintln(stderr, "usage: fp-submit -dir <packages> -version <version> -key <file>")
		return 2
	}
	fail := func(err error) int {
		_, _ = fmt.Fprintln(stderr, "::error::fp-submit: "+err.Error())
		return 1
	}
	v := strings.TrimPrefix(*version, "v")
	if strings.Contains(v, "-") {
		_, _ = fmt.Fprintf(stdout, "::notice::%s is a pre-release: it has no first-party packages to submit\n", v)
		return 0
	}
	key, err := readKey(*keyFile)
	if err != nil {
		return fail(err)
	}
	c, err := newClient(*store, key)
	if err != nil {
		return fail(err)
	}
	pkgs, err := readPackages(*dir, v, key.id)
	if err != nil {
		return fail(err)
	}
	for i := range pkgs {
		if pkgs[i].source, err = sourceArchive(ctx, *repo, *rev, pkgs[i].folder); err != nil {
			return fail(err)
		}
	}

	// a few at a time: the store checks them one after another anyway
	out := make([]outcome, len(pkgs))
	slots := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, p := range pkgs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			st, err := c.submit(ctx, p, *wait, *every)
			out[i] = outcome{name: p.id, st: st, err: err}
		}()
	}
	wg.Wait()
	return report(out, v, stdout)
}

// report prints each outcome, with a workflow annotation for the ones someone must act on, and
// writes the same list to the job's summary page.
func report(out []outcome, version string, stdout io.Writer) int {
	code := 0
	var md strings.Builder
	fmt.Fprintf(&md, "### Maktaba's plugins in the store, %s\n\n| Plugin | State |\n|---|---|\n", version)
	for _, o := range out {
		mark := ""
		switch {
		case o.failed():
			mark, code = "::error::", 1
		case o.st.Status != "approved":
			mark = "::notice::"
		}
		_, _ = fmt.Fprintf(stdout, "%s%s %s: %s\n", mark, o.name, version, o.words())
		fmt.Fprintf(&md, "| `%s` | %s |\n", o.name, strings.ReplaceAll(o.words(), "|", "\\|"))
	}
	if p := os.Getenv("GITHUB_STEP_SUMMARY"); p != "" {
		if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil { //nolint:gosec // the runner's own file
			_, _ = f.WriteString(md.String())
			_ = f.Close()
		}
	}
	return code
}
