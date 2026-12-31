package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"golang.org/x/text/unicode/norm"
)

// This index is deliberately for the generated chapter only. FreeInk drops
// inter-paragraph whitespace and collapses spaces. Shisho counts raw runes.
func chapterIndex(path string) ([]rune, []int, []int) {
	f, err := os.Open(path)
	check(err)
	defer f.Close()
	d := xml.NewDecoder(f)
	var raw []rune
	var visible, normalized []int
	var body, para, space bool
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		check(err)
		switch v := token.(type) {
		case xml.StartElement:
			if v.Name.Local == "body" {
				body = true
			}
			if v.Name.Local == "p" {
				para = true
				space = false
			}
		case xml.EndElement:
			if v.Name.Local == "p" {
				para = false
			}
			if v.Name.Local == "body" {
				body = false
			}
		case xml.CharData:
			if !body {
				continue
			}
			for _, r := range string(v) {
				normalized = append(normalized, len(visible))
				if para && (!space || r != ' ') {
					visible = append(visible, len(raw))
				}
				space = r == ' '
				raw = append(raw, r)
			}
		}
	}
	return raw, visible, normalized
}

func number(s string) int { v, err := strconv.Atoi(s); check(err); return v }

func analyze(dir string) {
	path := func(name string) string { return filepath.Join(dir, name) }
	raw, visible, normalized := chapterIndex(path("chapter.xhtml"))
	book, err := reflowable.Open(context.Background(), path("fixture.epub"), models.FileTypeEPUB, models.FileTypeEPUB)
	check(err)
	data, err := os.ReadFile(path("ko.json"))
	check(err)
	var ko struct {
		Words []struct{ XPointer, Text string }
	}
	check(json.Unmarshal(data, &ko))
	cfis, err := os.Create(path("places.tsv"))
	check(err)
	defer cfis.Close()
	var inputs bytes.Buffer
	var offsets []int
	for _, w := range ko.Words {
		if strings.TrimSpace(w.Text) == "" {
			continue
		}
		p, e := book.FromXPointer(w.XPointer)
		check(e)
		if !p.Exact || !strings.HasPrefix(string(raw[p.Offset:min(p.Offset+40, len(raw))]), strings.Fields(w.Text)[0]) {
			panic(w)
		}
		cfi := book.CFI(p)
		back, e := book.FromCFI(cfi)
		check(e)
		if !back.Exact || back.Offset != p.Offset {
			panic(cfi)
		}
		fmt.Fprintf(cfis, "%d\t%s\t%s\n", p.Offset, cfi, w.XPointer)
		offsets = append(offsets, p.Offset)
		fmt.Fprintln(&inputs, w.XPointer)
		fmt.Fprintln(&inputs, strings.Replace(w.XPointer, "/DocFragment/", "/DocFragment[1]/", 1))
		fmt.Fprintln(&inputs, p.Offset)
	}
	fmt.Printf("Shisho to CFI and back: %d KOReader word starts. Raw %d, FreeInk %d code points.\n", len(offsets), len(raw), len(visible))
	cmd := exec.CommandContext(context.Background(), "./crosspoint", "chapter.xhtml")
	cmd.Dir = dir
	cmd.Stdin = &inputs
	output, err := cmd.Output()
	check(err)
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) != len(offsets)*3 {
		panic("missing CrossPoint answers")
	}
	for i, variant := range []string{"native KOReader", "explicit spine index", "Shisho raw offset"} {
		exact, earlier, later, missing, backExact := 0, 0, 0, 0, 0
		for j, offset := range offsets {
			fields := strings.Split(lines[3*j+i], "\t")
			got := number(fields[2])
			switch {
			case got < 0:
				missing++
				continue
			case got == offset:
				exact++
			case got < offset:
				earlier++
			default:
				later++
			}
			back, e := book.FromXPointer(fields[3])
			if e == nil && back.Exact && back.Offset == offset {
				backExact++
			}
		}
		fmt.Printf("CrossPoint (%s): target exact=%d earlier=%d later=%d missing=%d. Returned XPointer exact in Shisho=%d.\n", variant, exact, earlier, later, missing, backExact)
	}
	layoutText := make([]rune, len(visible))
	for i, v := range visible {
		layoutText[i] = raw[v]
	}
	for _, px := range []string{"24", "32"} {
		f, e := os.Open(path("freeink-" + px + ".csv"))
		check(e)
		reader := csv.NewReader(f)
		reader.LazyQuotes = true
		rows, e := reader.ReadAll()
		check(e)
		check(f.Close())
		pages := rows[1:]
		if number(pages[len(pages)-1][2]) != len(visible) {
			panic("text length mismatch")
		}
		exact, naive := 0, 0
		for _, row := range pages {
			start := number(row[1])
			if !strings.HasPrefix(string(layoutText[start:number(row[2])]), norm.NFKC.String(row[3])) {
				panic(fmt.Sprintf("first rendered run at %d does not match %q", start, row[3]))
			}
			p := reflowable.Place{Exact: true, Offset: visible[start]}
			xp := book.XPointer(p)
			back, e := book.FromXPointer(xp)
			check(e)
			if !back.Exact || normalized[back.Offset] != start {
				panic(xp)
			}
			fmt.Fprintf(cfis, "%d\t%s\t%s\n", p.Offset, book.CFI(p), xp)
			for _, offset := range offsets {
				target := normalized[offset]
				if start <= target && target < number(row[2]) {
					if visible[target] != offset {
						panic("word start lost in whitespace")
					}
					exact++
					if offset >= number(row[2]) {
						naive++
					}
				}
			}
		}
		fmt.Printf("FreeInk %spx: %d page starts round-trip, %d word starts assigned. Using raw offsets directly overshoots %d page ranges.\n", px, len(pages), exact, naive)
	}
}
