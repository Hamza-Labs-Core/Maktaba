// Command hostops-export writes shared/plugins/hostops.json from the API's host-op registry
// (Epic 62 story 62.02 §2), the list the four manifest validators read.
//
//	go run ./cmd/hostops-export          (from api/) writes the file
//	go run ./cmd/hostops-export -check   fails when the file is not the registry's
//
// Run `make plugins-sync` after writing it: the pipeline and the TypeScript SDK keep copies.
// The API's tests check the file (TestTheRepositorysHostOpsJSONIsCurrent).
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
	// the review plugin's ops (story 62.08)
	_ "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops/review"
)

func main() {
	check := flag.Bool("check", false, "fail when shared/plugins/hostops.json is not the registry's")
	root := flag.String("root", "..", "the repository root")
	flag.Parse()
	if err := run(*root, *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run writes (or checks) <root>/shared/plugins/hostops.json.
func run(root string, check bool) error {
	path := filepath.Join(root, "shared", "plugins", "hostops.json")
	want := hostops.Default().JSON()
	if check {
		have, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(have, want) {
			return errors.New(path + " is not the registry's: run go run ./cmd/hostops-export (from api/)")
		}
		return nil
	}
	return os.WriteFile(path, want, 0o644)
}
