// Command pocketcompat writes the marked EPUB (testgen.GenerateMarkedEPUB)
// to the path it's given, for checking by eye that CrossPoint, CrossInk, and
// other readers land on the same passage. tools/koreaderharness/AGENTS.md
// covers the firmware clients in client/.
//
// With crossink, it instead replays CrossInk 2.1.0's reading stats sync
// against a Shisho server (crossink.go), as `mise crossink:replay`.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shishobooks/shisho/internal/testgen"
)

// fatal is the part of a test the generator needs, failing the command.
type fatal struct{}

func (fatal) Helper()                  {}
func (fatal) Context() context.Context { return context.Background() }
func (fatal) Fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "crossink" {
		if err := runCrossInk(os.Args[2:]); err != nil {
			fatal{}.Fatalf("%v", err)
		}
		return
	}
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: mise pocket:epub PATH")
		os.Exit(2)
	}
	path, err := filepath.Abs(os.Args[1])
	if err != nil {
		fatal{}.Fatalf("%v", err)
	}
	fmt.Println(testgen.GenerateMarkedEPUB(fatal{}, filepath.Dir(path), filepath.Base(path)))
}
