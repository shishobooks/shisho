package filegen

import (
	"context"
	"fmt"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
)

// Generator defines the interface for file generation.
type Generator interface {
	// Generate creates a modified file at destPath from the source file.
	Generate(ctx context.Context, srcPath, destPath string, book *models.Book, file *models.File) error

	// SupportedType returns the file type this generator handles.
	SupportedType() string
}

// GenerationError represents an error that occurred during file generation.
// Error prints only Message, so a message that should reach the logs and a
// remembered failure carries its cause's text.
type GenerationError struct {
	// FileType is the File Type being delivered.
	FileType string
	Err      error
	Message  string
}

func (e *GenerationError) Error() string {
	return fmt.Sprintf("failed to generate %s file: %s", e.FileType, e.Message)
}

func (e *GenerationError) Unwrap() error {
	return e.Err
}

// NewGenerationError creates a new GenerationError.
func NewGenerationError(fileType string, err error, message string) *GenerationError {
	return &GenerationError{
		FileType: fileType,
		Err:      err,
		Message:  message,
	}
}

// relabelError relabels a GenerationError from code a Conversion step shares
// with its source File Type's generator, so it names the File Type
// delivered.
func relabelError(err error, fileType string) error {
	var genErr *GenerationError
	if errors.As(err, &genErr) {
		return NewGenerationError(fileType, genErr.Err, genErr.Message)
	}
	return err
}

// ErrNotImplemented is returned for a file type with no generator, such as a
// format only a plugin parses. The device and share download routes serve
// the original file for it; any other generation failure is a server fault.
var ErrNotImplemented = errors.New("no generator for this file type")

// ErrUnsupportedContent is wrapped by the GenerationError for a source a
// Conversion declines because it holds something the Conversion can't
// convert, such as a Kindle book with embedded fonts. The GenerationError's
// Message says what, in a sentence the web UI routes show the user.
var ErrUnsupportedContent = errors.New("file holds content this Conversion can't convert")

// ErrCannotDecrypt is wrapped by the GenerationError for a source whose
// encryption Shisho cannot open, such as a PDF that needs a password. The
// web UI routes answer it with a message instead of a server error.
var ErrCannotDecrypt = errors.New("file is encrypted in a way Shisho cannot open")

// GeneratorForFile returns the generator that delivers file as type
// deliveredType. An audiobook File of several Tracks has its own: an MP3
// File is a zip of its retagged Tracks (GeneratesTrackZip), and an M4B File
// one M4B joined from them (M4BJoinGenerator). It has no Conversion, since
// GeneratorFor's read only the first Track. Any other File gets
// GeneratorFor's.
func GeneratorForFile(file *models.File, deliveredType string) (Generator, error) {
	if file.IsMultiTrack() {
		switch {
		case deliveredType != file.FileType:
			return nil, ErrNotImplemented
		case GeneratesTrackZip(file, deliveredType):
			return &MP3TracksGenerator{}, nil
		case file.FileType == models.FileTypeM4B:
			return &M4BJoinGenerator{}, nil
		}
	}
	return GeneratorFor(file.FileType, deliveredType)
}

// GeneratesTrackZip reports whether the Generated File of file delivered as
// deliveredType is a zip of its Tracks: an MP3 File of several Tracks
// delivered as MP3. delivery.DeliversTrackZip also counts the Original zip
// an M4B goes as when it can't be joined.
func GeneratesTrackZip(file *models.File, deliveredType string) bool {
	return file.IsMultiTrack() && file.FileType == models.FileTypeMP3 && deliveredType == models.FileTypeMP3
}

// GetGenerator returns the appropriate generator for a file type.
func GetGenerator(fileType string) (Generator, error) {
	switch fileType {
	case models.FileTypeEPUB:
		return &EPUBGenerator{}, nil
	case models.FileTypeKePub:
		return &EPUBGenerator{fileType: models.FileTypeKePub}, nil
	case models.FileTypeM4B:
		return &M4BGenerator{}, nil
	case models.FileTypeMP3:
		return &MP3Generator{}, nil
	case models.FileTypeCBZ:
		return &CBZGenerator{}, nil
	case models.FileTypePDF:
		return &PDFGenerator{}, nil
	case models.FileTypeMOBI, models.FileTypeAZW3:
		return &MOBIGenerator{fileType: fileType}, nil
	default:
		return nil, errors.Wrapf(ErrNotImplemented, "unsupported file type: %s", fileType)
	}
}
