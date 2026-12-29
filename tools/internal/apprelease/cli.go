package apprelease

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pkg/errors"
)

// NoArguments fails on what flag parsing stopped at, such as a second --
// from `mise ios:release -- -build 82 -- -screenshots DIR`, which would
// otherwise drop the flags after it.
func (p Platform) NoArguments(flags *flag.FlagSet) error {
	if flags.NArg() > 0 {
		return errors.Errorf("unexpected %q; pass every flag after a single --, as in `%s -- -build 82 -check`",
			strings.Join(flags.Args(), " "), p.ReleaseTask)
	}
	return nil
}

// Confirm asks the maintainer a yes or no question.
func Confirm(ctx context.Context, question string) bool {
	return ConfirmFrom(ctx, os.Stdin, question)
}

// ConfirmFrom asks a yes or no question, taking Ctrl-C, which the commands
// turn into ctx's end, as no.
func ConfirmFrom(ctx context.Context, in io.Reader, question string) bool {
	fmt.Print(question, " [y/N] ")
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(in).ReadString('\n')
		answer <- line
	}()
	select {
	case line := <-answer:
		return ctx.Err() == nil && strings.EqualFold(strings.TrimSpace(line), "y")
	case <-ctx.Done():
		fmt.Println()
		return false
	}
}

// OrNone is s, or "none" when it's empty.
func OrNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}
