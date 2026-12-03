package epub

import (
	"archive/zip"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/mediafile"
)

// CheckDRM returns mediafile.ErrDRMProtected for an EPUB that declares
// encrypted content, as Parse does, without reading the rest of it: a
// rights.xml, or an encryption.xml that encrypts anything other than fonts
// obfuscated the standard way (ADR 0031). Content encrypted with no record
// in the book is left to the word count, which turns it down on its own.
func CheckDRM(path string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return errors.WithStack(err)
	}
	defer zr.Close()
	return checkDeclaredDRM(&zr.Reader)
}

// checkDeclaredDRM is CheckDRM for an open EPUB.
func checkDeclaredDRM(zr *zip.Reader) error {
	protected, err := declaresDRM(zr)
	if err != nil {
		return err
	}
	if protected {
		return errors.WithStack(mediafile.ErrDRMProtected)
	}
	return nil
}
