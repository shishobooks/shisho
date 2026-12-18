package models

import (
	"testing"

	"github.com/shishobooks/shisho/pkg/ffmpeg/ffmpegtest"
	"github.com/stretchr/testify/assert"
)

func TestReachableFileTypes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		from string
		want []string
	}{
		{FileTypeEPUB, []string{FileTypeEPUB, FileTypeKePub, FileTypeAZW3}},
		{FileTypeCBZ, []string{FileTypeCBZ, FileTypeKePub, FileTypeEPUB, FileTypeAZW3}},
		{FileTypeKePub, []string{FileTypeKePub, FileTypeEPUB, FileTypeAZW3}},
		{FileTypeAZW3, []string{FileTypeAZW3, FileTypeEPUB, FileTypeKePub}},
		{FileTypeMOBI, []string{FileTypeMOBI, FileTypeEPUB, FileTypeKePub, FileTypeAZW3}},
		{FileTypePDF, []string{FileTypePDF}},
	}
	for _, tt := range tests {
		t.Run(tt.from, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, ReachableFileTypes(tt.from))
		})
	}
}

func TestConversionChain(t *testing.T) {
	t.Parallel()

	t.Run("a File Type reaches itself with no steps", func(t *testing.T) {
		t.Parallel()
		chain, ok := ConversionChain(FileTypeEPUB, FileTypeEPUB)
		assert.True(t, ok)
		assert.Empty(t, chain)
	})

	t.Run("a direct step is one step", func(t *testing.T) {
		t.Parallel()
		chain, ok := ConversionChain(FileTypeCBZ, FileTypeEPUB)
		assert.True(t, ok)
		assert.Equal(t, []ConversionStep{{From: FileTypeCBZ, To: FileTypeEPUB}}, chain)
	})

	t.Run("no path", func(t *testing.T) {
		t.Parallel()
		_, ok := ConversionChain(FileTypeM4B, FileTypeEPUB)
		assert.False(t, ok)
	})
}

// The audio Conversions run ffmpeg (ADR 0036): with it, MP3 and M4B reach
// each other.
func TestConversionChain_AudioWithFFmpeg(t *testing.T) {
	ffmpegtest.Use(t, true)

	assert.Equal(t, []string{FileTypeMP3, FileTypeM4B}, ReachableFileTypes(FileTypeMP3))
	assert.Equal(t, []string{FileTypeM4B, FileTypeMP3}, ReachableFileTypes(FileTypeM4B))
	chain, ok := ConversionChain(FileTypeMP3, FileTypeM4B)
	assert.True(t, ok)
	assert.Equal(t, []ConversionStep{{From: FileTypeMP3, To: FileTypeM4B}}, chain)
	chain, ok = ConversionChain(FileTypeM4B, FileTypeMP3)
	assert.True(t, ok)
	assert.Equal(t, []ConversionStep{{From: FileTypeM4B, To: FileTypeMP3}}, chain)
	_, ok = ConversionChain(FileTypeMP3, FileTypeEPUB)
	assert.False(t, ok, "audio never becomes an ebook")
}

// Without ffmpeg the audio Conversions aren't in the graph: nothing offers
// them, and a rule naming one has no path.
func TestConversionChain_AudioWithoutFFmpeg(t *testing.T) {
	ffmpegtest.Use(t, false)

	assert.Equal(t, []string{FileTypeMP3}, ReachableFileTypes(FileTypeMP3))
	assert.Equal(t, []string{FileTypeM4B}, ReachableFileTypes(FileTypeM4B))
	_, ok := ConversionChain(FileTypeMP3, FileTypeM4B)
	assert.False(t, ok)
	_, ok = ConversionChain(FileTypeM4B, FileTypeMP3)
	assert.False(t, ok)
	_, ok = ConversionChain(FileTypeM4B, FileTypeM4B)
	assert.True(t, ok, "a File Type still reaches itself")
	assert.Equal(t, []string{FileTypeEPUB, FileTypeKePub, FileTypeAZW3}, ReachableFileTypes(FileTypeEPUB), "ebook Conversions don't need ffmpeg")

	assert.Equal(t, []string{FileTypeM4B}, FileTypesNeedingFFmpeg(FileTypeMP3))
	assert.Equal(t, []string{FileTypeMP3}, FileTypesNeedingFFmpeg(FileTypeM4B))
	assert.Empty(t, FileTypesNeedingFFmpeg(FileTypeEPUB))
	assert.True(t, NeedsMissingFFmpeg(FileTypeMP3, FileTypeM4B))
	assert.False(t, NeedsMissingFFmpeg(FileTypeMP3, FileTypeMP3), "a File Type reaches itself without ffmpeg")
	assert.False(t, NeedsMissingFFmpeg(FileTypeMP3, FileTypeEPUB), "nothing reaches it, ffmpeg or not")
}

// With ffmpeg installed, no Conversion waits on it.
func TestFileTypesNeedingFFmpeg_Installed(t *testing.T) {
	ffmpegtest.Use(t, true)
	assert.Empty(t, FileTypesNeedingFFmpeg(FileTypeMP3))
	assert.False(t, NeedsMissingFFmpeg(FileTypeMP3, FileTypeM4B))
}

func TestConversionGraph_ChainsStepsAutomatically(t *testing.T) {
	t.Parallel()

	g := conversionGraph{
		{From: "a", To: "b"},
		{From: "b", To: "c"},
		{From: "c", To: "d"},
		{From: "a", To: "c"},
	}

	chain, ok := g.chain("a", "d")
	assert.True(t, ok)
	assert.Equal(t, []ConversionStep{{From: "a", To: "c"}, {From: "c", To: "d"}}, chain, "takes the shortest chain")

	assert.Equal(t, []string{"a", "b", "c", "d"}, g.reachable("a"))
	assert.Equal(t, []string{"b", "c", "d"}, g.reachable("b"))
	assert.Equal(t, []string{"d"}, g.reachable("d"))
}

func TestFile_ReachableFileTypesResolved(t *testing.T) {
	t.Parallel()

	main := &File{FileType: FileTypeCBZ, FileRole: FileRoleMain}
	supplement := &File{FileType: FileTypeEPUB, FileRole: FileRoleSupplement}
	ResolveFileDisplayNames([]*File{main, supplement})

	assert.Equal(t, []string{FileTypeCBZ, FileTypeKePub, FileTypeEPUB, FileTypeAZW3}, main.ReachableFileTypes)
	assert.Equal(t, []string{FileTypeEPUB}, supplement.ReachableFileTypes, "a supplement downloads only as itself")
}
