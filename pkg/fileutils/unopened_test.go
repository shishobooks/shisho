package fileutils

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnopenedExtension(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"Saga 01.cbr":            "cbr",
		"Saga 02.CBR":            "cbr",
		"/books/Comic.cb7":       "cb7",
		"notes.txt":              "txt",
		"Dune.fb2":               "fb2",
		"README":                 "",
		".DS_Store":              "",
		"._Saga 01.cbr":          "",
		"Book.metadata.json":     "",
		"Book.epub.cover.jpg":    "",
		"weird.c-b-r":            "",
		"long.abcdefghijklmnopq": "",
		"trailing.":              "",
		"Saga.part.001":          "",
		"scan.log.1":             "",
		"Saga.r00":               "r00",
		// A split archive counts once, as its first part.
		"Saga.part1.cbr":  "cbr",
		"Saga.part01.cbr": "cbr",
		"Saga.part2.cbr":  "",
		"Saga.PART03.cbr": "",
		"Saga.part10.cbr": "",
		"Departure.cbr":   "cbr",
		"Saga part2.cbr":  "cbr",
	} {
		got, ok := UnopenedExtension(name)
		assert.Equal(t, want, got, name)
		assert.Equal(t, want != "", ok, name)
	}
}
