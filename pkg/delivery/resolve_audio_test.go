package delivery

import (
	"testing"

	"github.com/shishobooks/shisho/pkg/ffmpeg/ffmpegtest"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// "MP3 as M4B" converts every Track of an MP3 File into one M4B, so a File
// of several Tracks goes too: it isn't a zip.
func TestResolve_MP3AsM4B(t *testing.T) {
	ffmpegtest.Use(t, true)
	rules := []Rule{{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeM4B}}

	for _, tracks := range []int{1, 3} {
		result := Resolve(rules, withTracks(buildBook([]testFile{{fileType: models.FileTypeMP3}}), tracks))
		assert.Equal(t, []delivered{{0, models.FileTypeM4B}}, deliveredOf(t, result.Audiobook), "%d Tracks", tracks)
		require.Len(t, result.Audiobook, 1)
		assert.Equal(t, []models.ConversionStep{{From: models.FileTypeMP3, To: models.FileTypeM4B}}, result.Audiobook[0].Chain)
	}
	assert.Equal(t, rules, DeliveringRules(rules))
}

// Without ffmpeg "MP3 as M4B" can't be reached, so it matches nothing and the
// next rule gets its chance, as any rule whose Conversion can't be reached.
func TestResolve_MP3AsM4BWithoutFFmpeg(t *testing.T) {
	ffmpegtest.Use(t, false)
	rules := []Rule{
		{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeM4B},
		{SourceFileType: models.FileTypeM4B, DeliveredFileType: models.FileTypeM4B},
	}

	both := buildBook([]testFile{{fileType: models.FileTypeMP3}, {fileType: models.FileTypeM4B}})
	assert.Equal(t, []delivered{{1, models.FileTypeM4B}}, deliveredOf(t, Resolve(rules, both).Audiobook))
	assert.Empty(t, Resolve(rules, buildBook([]testFile{{fileType: models.FileTypeMP3}})).All())
	assert.Equal(t, rules[1:], DeliveringRules(rules))
}

// "M4B as MP3" converts every Track of an M4B File into one MP3, so a
// Device is sent it like any other Conversion.
func TestResolve_M4BAsMP3(t *testing.T) {
	ffmpegtest.Use(t, true)
	rules := []Rule{{SourceFileType: models.FileTypeM4B, DeliveredFileType: models.FileTypeMP3}}

	for _, tracks := range []int{1, 3} {
		result := Resolve(rules, withTracks(buildBook([]testFile{{fileType: models.FileTypeM4B}}), tracks))
		assert.Equal(t, []delivered{{0, models.FileTypeMP3}}, deliveredOf(t, result.Audiobook), "%d Tracks", tracks)
	}
	assert.Equal(t, rules, DeliveringRules(rules))
}

// A rule naming an audio Conversion can be saved only where ffmpeg is
// installed, and its refusal says why.
func TestValidate_AudioConversionsNeedFFmpeg(t *testing.T) {
	audio := [][]Rule{
		{{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeM4B}},
		{{SourceFileType: models.FileTypeM4B, DeliveredFileType: models.FileTypeMP3}},
	}

	t.Run("with ffmpeg", func(t *testing.T) {
		ffmpegtest.Use(t, true)
		for _, rules := range audio {
			assert.NoError(t, Validate(rules))
		}
	})
	t.Run("without ffmpeg", func(t *testing.T) {
		ffmpegtest.Use(t, false)
		for _, rules := range audio {
			var rulesErr *RulesError
			require.ErrorAs(t, Validate(rules), &rulesErr)
			assert.Contains(t, rulesErr.Reason, "ffmpeg")
		}
	})
}

// Without ffmpeg the rules editor still learns which File Types a
// Conversion would reach with it, so it can say why a saved rule naming
// one delivers nothing.
func TestRuleOptions_NameConversionsNeedingFFmpeg(t *testing.T) {
	ffmpegtest.Use(t, false)
	options := buildDefaultRulesResponse(&UserRules{Rules: BuiltInRules()}).Options
	assert.Contains(t, options, RuleOption{
		SourceFileType:       models.FileTypeM4B,
		DeliveredFileTypes:   []string{models.FileTypeM4B},
		NeedsFFmpegFileTypes: []string{models.FileTypeMP3},
	})
}
