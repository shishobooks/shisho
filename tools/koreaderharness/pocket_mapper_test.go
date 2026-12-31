//go:build koreaderharness && pocket

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/stretchr/testify/require"
)

// The CrossPoint host shim has a single chapter. Change only the fragment
// index on the way in and out so the two engines see the same source text.
func TestPocketMapper(t *testing.T) {
	t.Parallel()
	mapper := os.Getenv("SHISHO_POCKET_MAPPER")
	if mapper == "" {
		t.Skip("requires the CrossPoint host mapper and a completed card replay")
	}
	epub := os.Getenv("SHISHO_A4_EPUB")
	data, err := os.ReadFile(os.Getenv("SHISHO_A4_LOG"))
	require.NoError(t, err)
	log, err := readCardLog(bytes.NewReader(data), false)
	require.NoError(t, err)
	book, err := reflowable.Open(t.Context(), epub, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "chapter.xhtml")
	var exact, earlier, later, missing, images int
	for spine, source := range cardMembers(t, epub) {
		var input strings.Builder
		var starts []cardAnchor
		fragment := fmt.Sprintf("/DocFragment[%d]/", spine+1)
		const single = "/DocFragment[1]/"
		for _, p := range log.pages {
			if p.spine != spine {
				continue
			}
			if p.element != 0 {
				images++
				continue
			}
			xp := book.XPointer(p.place())
			require.Contains(t, xp, fragment)
			input.WriteString(strings.Replace(xp, fragment, single, 1) + "\n")
			starts = append(starts, p.cardAnchor)
		}
		if len(starts) == 0 {
			continue
		}
		require.NoError(t, os.WriteFile(file, source, 0600))
		cmd := exec.CommandContext(t.Context(), mapper, file)
		cmd.Stdin = strings.NewReader(input.String())
		out, err := cmd.Output()
		require.NoError(t, err)
		rows := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
		require.Len(t, rows, len(starts))
		for i, row := range rows {
			fields := strings.Split(row, "\t")
			require.Len(t, fields, 5)
			if fields[2] == "-1" || fields[3] == "" {
				missing++
				continue
			}
			xp := strings.Replace(fields[3], single, fragment, 1)
			xp = strings.Replace(xp, "/DocFragment/", fragment, 1)
			got, err := book.FromXPointer(xp)
			switch {
			case err != nil || !got.Exact || got.Spine != spine:
				missing++
			case got.Offset < starts[i].offset:
				earlier++
			case got.Offset > starts[i].offset:
				later++
			default:
				exact++
			}
		}
	}
	require.Equal(t, len(log.pages), exact+earlier+later+missing+images)
	require.Positive(t, exact)
	t.Logf("CrossPoint text round trip on A4 page starts: %d exact, %d earlier, %d later, %d unresolved, %d images excluded", exact, earlier, later, missing, images)
}
