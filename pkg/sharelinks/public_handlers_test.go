package sharelinks

import (
	"encoding/json"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBlankForRecipient_MainFileLabel(t *testing.T) {
	t.Parallel()

	str := func(s string) *string { return &s }
	tests := []struct {
		name string
		file *models.File
		want string
	}{
		{
			name: "a named main file keeps its name",
			file: &models.File{FileRole: models.FileRoleMain, Name: str("Special Edition"), Filepath: "/lib/Book/book.epub"},
			want: "Special Edition",
		},
		{
			name: "an unnamed main file gets no label, not its filename",
			file: &models.File{FileRole: models.FileRoleMain, Filepath: "/lib/Book/book.epub"},
			want: "",
		},
		{
			name: "a whitespace-only name counts as no name",
			file: &models.File{FileRole: models.FileRoleMain, Name: str("  "), Filepath: "/lib/Book/book.epub"},
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			book := &models.Book{Files: []*models.File{tt.file}}
			blankForRecipient(book)
			assert.Equal(t, tt.want, book.Files[0].DisplayName)
			assert.Empty(t, book.Files[0].Filepath)
		})
	}
}

// A recipient sees how many Tracks a File has, but not their names on disk.
func TestBlankForRecipient_TrackNames(t *testing.T) {
	t.Parallel()
	title := "Chapter One"
	book := &models.Book{Files: []*models.File{{
		FileRole: models.FileRoleMain,
		FileType: models.FileTypeMP3,
		Filepath: "/lib/Book/01 Secret Name.mp3",
		Tracks: []*models.FileTrack{
			{ID: 1, SortOrder: 1, Filepath: "/lib/Book/01 Secret Name.mp3", DurationSeconds: 10, Title: &title},
			{ID: 2, SortOrder: 2, Filepath: "/lib/Book/CD 2/02 Other Name.mp3", DurationSeconds: 20},
		},
	}}}

	blankForRecipient(book)

	body, err := json.Marshal(book)
	require.NoError(t, err)
	assert.NotContains(t, string(body), "Secret Name")
	assert.NotContains(t, string(body), "Other Name")
	assert.NotContains(t, string(body), "/lib/")
	var got struct {
		Files []struct {
			Tracks []struct {
				RelativePath    string  `json:"relative_path"`
				DurationSeconds float64 `json:"duration_seconds"`
			} `json:"tracks"`
		} `json:"files"`
	}
	require.NoError(t, json.Unmarshal(body, &got))
	require.Len(t, got.Files[0].Tracks, 2, "the File row still counts its Tracks")
	for _, track := range got.Files[0].Tracks {
		assert.Empty(t, track.RelativePath)
	}
	assert.InDelta(t, 20, got.Files[0].Tracks[1].DurationSeconds, 0)
}
