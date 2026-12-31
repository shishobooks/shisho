// Command delivery stages trusted EPUB updates for one local Pocket Book.
// Every edition keeps its own journal. Only the current symlink changes.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

type library struct{ root, reader string }
type state struct {
	Chapter, Page, Anchor, Size, Seconds int
	Pending, Finished                    bool
}
type page struct {
	chapter, number, first, end, missing int
	href, text                           string
}

var (
	errEstimate = errors.New("position needs an estimate, current edition retained (use --accept-estimate to allow)")
	errDigest   = errors.New("download digest mismatch")
	errLayout   = errors.New("invalid page layout")
)

func main() {
	var d library
	flag.StringVar(&d.root, "root", "", "private directory for one Book")
	flag.StringVar(&d.reader, "reader", "tmp/pocket/reader", "desktop reader executable")
	hash := flag.String("sha256", "", "expected SHA-256 of the downloaded copy")
	accept := flag.Bool("accept-estimate", false, "allow an approximate position")
	flag.Parse()
	if d.root == "" || flag.NArg() != 1 || *hash == "" {
		flag.Usage()
		os.Exit(2)
	}
	f, err := os.Open(flag.Arg(0))
	if err != nil {
		log.Fatal(err)
	}
	err = d.install(context.Background(), f, *hash, *accept)
	if err = errors.Join(err, f.Close()); err != nil {
		log.Fatal(err)
	}
	fmt.Println(filepath.Join(d.root, "current", "book.epub"))
}

func (d library) run(ctx context.Context, version, commands string) (state, error) {
	return d.invoke(ctx, version, filepath.Join(version, "state"), commands)
}

func (d library) invoke(ctx context.Context, version, dir, commands string) (state, error) {
	var s state
	// The local operator chooses the executable. No download metadata is executed.
	cmd := exec.CommandContext(ctx, d.reader, "--headless", "--file", filepath.Join(version, "book.epub"), "--state", dir) //nolint:gosec
	cmd.Stdin = strings.NewReader(commands + "\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return s, fmt.Errorf("reading %s: %w (%s)", version, err, out)
	}
	lines := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
	err = json.Unmarshal(lines[len(lines)-1], &s)
	return s, err
}

func stage(path string, r io.Reader, expected string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(hash, f), r)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), expected) {
		return errDigest
	}
	return nil
}

func (d library) install(ctx context.Context, r io.Reader, expected string, accept bool) error {
	if err := os.MkdirAll(d.root, 0700); err != nil {
		return err
	}
	version, err := os.MkdirTemp(d.root, "edition-")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(version)
		}
	}()
	if err := stage(filepath.Join(version, "book.epub"), r, expected); err != nil {
		return err
	}
	current := filepath.Join(d.root, "current")
	old, err := os.Readlink(current)
	s := state{Size: 24}
	if err == nil {
		f, openErr := os.Open(filepath.Join(current, "book.epub"))
		if openErr != nil {
			return openErr
		}
		hash := sha256.New()
		_, readErr := io.Copy(hash, f)
		if readErr = errors.Join(readErr, f.Close()); readErr != nil {
			return readErr
		}
		if strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), expected) {
			return nil
		}
		s, err = d.run(ctx, current, "state")
		if err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	scratch, err := os.MkdirTemp(version, "layout-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	if old != "" {
		prefs, readErr := os.ReadFile(filepath.Join(current, "state", "layout.txt"))
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return readErr
		}
		if readErr == nil {
			for _, dir := range []string{scratch, filepath.Join(version, "state")} {
				if err = os.MkdirAll(dir, 0700); err != nil {
					return err
				}
				if err = os.WriteFile(filepath.Join(dir, "layout.txt"), prefs, 0600); err != nil {
					return err
				}
			}
		}
	}
	layout := func(path string) ([]page, error) {
		name := filepath.Join(scratch, fmt.Sprintf("layout-%d.tsv", s.Size))
		defer os.Remove(name)
		if _, err := d.invoke(ctx, path, scratch, fmt.Sprintf("export %d", s.Size)); err != nil {
			return nil, err
		}
		return readLayout(name)
	}
	next, err := layout(version)
	if err != nil {
		return err
	}
	if old != "" {
		prior, err := layout(current)
		if err != nil {
			return err
		}
		target, anchor, exact := translate(prior, next, s)
		if !exact && !accept {
			return errEstimate
		}
		command := fmt.Sprintf("adopt %d %d %d %d %t", target.chapter, target.number, anchor, s.Size, s.Finished)
		if _, err = d.run(ctx, version, command); err != nil {
			return err
		}
	}
	// Rename a link on the same filesystem. A failed transfer, parse or
	// translation leaves current and its per-copy history reachable.
	link := filepath.Join(version, "activate")
	if err = os.Symlink(filepath.Base(version), link); err != nil {
		return err
	}
	if err = os.Rename(link, current); err != nil {
		return err
	}
	keep = true
	return nil
}

func readLayout(path string) ([]page, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rows []page
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		fields := strings.SplitN(scan.Text(), "\t", 7)
		if len(fields) != 7 {
			return nil, errLayout
		}
		var p page
		for i, v := range []*int{&p.chapter, &p.number, &p.first, &p.end, &p.missing} {
			*v, err = strconv.Atoi(fields[i])
			if err != nil {
				return nil, err
			}
		}
		p.href, p.text = fields[5], fields[6]
		rows = append(rows, p)
	}
	if err = scan.Err(); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errLayout
	}
	return rows, nil
}

func translate(old, next []page, s state) (page, int, bool) {
	index, chapterStart, count := 0, 0, 0
	for i, p := range old {
		if p.chapter == s.Chapter {
			if p.number == 1 {
				chapterStart = i
			}
			if p.number == s.Page {
				index = i
			}
			count++
		}
	}
	source := old[index]
	// Preserve even an interior anchor for a unique unchanged passage.
	// A duplicated or image-only page needs confirmation.
	match := -1
	var sameChapter []page
	for i, p := range next {
		if p.href == source.href {
			sameChapter = append(sameChapter, p)
		}
		if len(source.text) >= 24 && source.text == p.text {
			if match != -1 {
				match = -2
			} else {
				match = i
			}
		}
	}
	if match >= 0 {
		p := next[match]
		anchor := p.first + s.Anchor - source.first
		if anchor >= p.first && anchor < p.end && p.end-p.first == source.end-source.first {
			return p, anchor, true
		}
	}
	// An edit can move a quote across a page boundary. A match locates
	// the containing page, but cannot certify a normalized character offset.
	if p, ok := findPassage(source, next); ok {
		return p, p.first, false
	}
	// Prefer the same chapter for the fallback estimate.
	if len(sameChapter) > 0 {
		next = sameChapter
		index -= chapterStart
	} else {
		count = len(old)
	}
	p := next[min(len(next)-1, index*len(next)/max(1, count))]
	return p, p.first, false
}

func compact(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '\u00ad' {
			return -1
		}
		return r
	}, text)
}

func findPassage(source page, next []page) (page, bool) {
	text := []rune(compact(source.text))
	if len(text) < 32 {
		return page{}, false
	}
	key := string(text[:min(64, len(text))])
	var found page
	for len(next) > 0 {
		var chapter strings.Builder
		var ends []int
		for _, p := range next {
			if p.chapter != next[0].chapter {
				break
			}
			chapter.WriteString(compact(p.text))
			ends = append(ends, chapter.Len())
		}
		value := chapter.String()
		if at := strings.Index(value, key); at >= 0 {
			if found.chapter != 0 || at != strings.LastIndex(value, key) {
				return page{}, false
			}
			for i, end := range ends {
				if at < end {
					found = next[i]
					break
				}
			}
		}
		next = next[len(ends):]
	}
	return found, found.chapter != 0
}
