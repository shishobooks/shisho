package books

import (
	"bytes"
	"context"
	"crypto/tls"
	"image"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/safehttp"
	"github.com/shishobooks/shisho/pkg/version"
)

// maxCoverURLBytes caps a downloaded cover, matching the limit on plugin
// cover downloads.
const maxCoverURLBytes = 10 << 20

// maxCoverPixels caps the dimensions a user-supplied cover may declare. A
// small compressed file can declare an enormous image, so the header is
// checked before decoding. Decoding costs far more than the image's own
// bytes: a progressive JPEG also holds a block of coefficients per component
// (four bytes per pixel each), so a 50-megapixel one took about 700 MB.
// Twenty-five megapixels (5000 by 5000) is still above real cover art.
const maxCoverPixels = 25_000_000

// coverDecodeSlot lets one user-supplied cover decode at a time, so
// concurrent requests can't multiply the memory a decode takes.
var coverDecodeSlot = make(chan struct{}, 1)

// errUndecodableCoverMessage is the 422 for bytes that aren't a complete
// image, the same whether they were uploaded or downloaded from a URL (the
// web app sends an image it fetched from a URL as an upload).
const errUndecodableCoverMessage = "The image could not be decoded."

// errSupplementCoverMessage is the 422 for a cover sent to a supplement.
const errSupplementCoverMessage = "Supplements don't have covers."

// errBadCoverURLMessage is the 422 for a URL that isn't http or https.
const errBadCoverURLMessage = "Cover URLs must start with http:// or https://."

// errUndecodableCover is returned by installManualCover for bytes that are
// not a complete image in a supported format.
var errUndecodableCover = errors.New("cover image could not be decoded")

// errCoverTooLarge is returned by installManualCover for an image whose
// header declares more than maxCoverPixels.
var errCoverTooLarge = errors.New("cover image dimensions exceed the limit")

func coverTooLargeError() error {
	return errcodes.ValidationError("The image is too large. Covers can be at most " + strconv.Itoa(maxCoverPixels/1_000_000) + " megapixels.")
}

// manualCoverRefusal is the error for a file that can't take an uploaded or
// linked cover, or nil. Page-based formats (CBZ, PDF) derive their cover from
// a page, and a supplement has no cover: becoming one deletes it.
func manualCoverRefusal(file *models.File) error {
	if file.FileRole == models.FileRoleSupplement {
		return errcodes.InvalidState(errSupplementCoverMessage)
	}
	if models.IsPageBasedFileType(file.FileType) {
		return errcodes.InvalidState("Cover upload is not supported for this file type.")
	}
	return nil
}

// uploadFileCoverFromURL downloads an image from a URL the user gives and
// installs it as the file's cover, as uploadFileCover does for an uploaded
// one. The URL is attacker-controlled input to a request the server makes,
// so every check on the user and file runs before anything is downloaded,
// and the download goes through h.coverURLClient, which refuses private and
// local addresses.
func (h *handler) uploadFileCoverFromURL(c echo.Context) error {
	ctx := c.Request().Context()
	log := logger.FromContext(ctx)

	id, err := httputil.ParamID(c, "id", "File")
	if err != nil {
		return err
	}

	params := UpdateFileCoverFromURLPayload{}
	if err := c.Bind(&params); err != nil {
		return errors.WithStack(err)
	}
	coverURL, err := url.Parse(params.URL)
	if err != nil || (coverURL.Scheme != "http" && coverURL.Scheme != "https") || coverURL.Host == "" {
		return errcodes.ValidationError(errBadCoverURLMessage)
	}

	file, err := h.bookService.RetrieveFile(ctx, RetrieveFileOptions{ID: &id})
	if err != nil {
		return errors.WithStack(err)
	}
	if err := auth.RequireLibraryAccessFor(c, file.LibraryID); err != nil {
		return err
	}
	if err := manualCoverRefusal(file); err != nil {
		return err
	}

	data, contentType, err := h.downloadCover(ctx, coverURL)
	if err != nil {
		return err
	}

	updated, err := h.installManualCover(ctx, file, data, contentType)
	switch {
	case errors.Is(err, errUndecodableCover):
		log.Warn("cover from URL is not a decodable image", logger.Data{"file_id": file.ID, "host": coverURL.Host, "content_type": contentType})
		return errcodes.ValidationError(errUndecodableCoverMessage)
	case errors.Is(err, errCoverTooLarge):
		return coverTooLargeError()
	case err != nil:
		return err
	}
	log.Info("set file cover from URL", logger.Data{"file_id": file.ID, "host": coverURL.Host})
	return errors.WithStack(c.JSON(http.StatusOK, updated))
}

// downloadCover fetches the image at u and returns its bytes and their
// sniffed type. The response's Content-Type is ignored: servers label images
// application/octet-stream, and an SVG or HTML page labeled image/* must not
// pass. Errors are rendered responses with fixed messages; the URL is only
// logged by host, since signed URLs carry credentials in the query, and so
// is never an error that names it (see downloadFailure).
func (h *handler) downloadCover(ctx context.Context, u *url.URL) ([]byte, string, error) {
	log := logger.FromContext(ctx)
	client := h.coverURLClient
	if client == nil {
		return nil, "", errors.New("cover URL client is not configured")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", errors.WithStack(err)
	}
	req.Header.Set("User-Agent", "Shisho/"+version.Version)
	// Name the image's own site as the referrer, as a page there showing
	// the image would, so hotlink protection lets the download through.
	// Only the origin: the path and query can carry tokens.
	req.Header.Set("Referer", u.Scheme+"://"+u.Host+"/")
	req.Header.Set("Accept", "image/jpeg, image/png, image/webp, image/*;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return nil, "", errors.WithStack(ctx.Err())
		case errors.Is(err, safehttp.ErrBlockedAddress):
			return nil, "", errcodes.ValidationError("This URL points to a private or local network address. Shisho only downloads covers from public addresses.")
		case errors.Is(err, safehttp.ErrUnsupportedScheme):
			return nil, "", errcodes.ValidationError("This URL redirects to an address that is not http or https.")
		}
		log.Warn("failed to download cover from URL", logger.Data{"host": u.Host, "failure": downloadFailure(err)})
		return nil, "", errcodes.UpstreamError("Could not download an image from this URL.")
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", errcodes.UpstreamError("The server at this URL answered with status " + strconv.Itoa(resp.StatusCode) + ".")
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCoverURLBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", errors.WithStack(ctx.Err())
		}
		log.Warn("failed to read cover from URL", logger.Data{"host": u.Host, "failure": downloadFailure(err)})
		return nil, "", errcodes.UpstreamError("Could not download an image from this URL.")
	}
	if len(data) > maxCoverURLBytes {
		return nil, "", errcodes.ValidationError("The image at this URL is larger than " + strconv.Itoa(maxCoverURLBytes>>20) + " MB.")
	}

	contentType := http.DetectContentType(data)
	if !isValidImageType(contentType) {
		return nil, "", errcodes.ValidationError("This URL does not point to a JPEG, PNG, or WebP image.")
	}
	return data, contentType, nil
}

// downloadFailure names the kind of a failed download for the log, never
// the error's text: a *url.Error names the full URL, query included, and a
// redirect whose Location can't be parsed puts that Location in the inner
// error, so a signed URL's credentials would reach the log either way.
func downloadFailure(err error) string {
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var recordErr tls.RecordHeaderError
	var netErr net.Error
	var opErr *net.OpError
	switch {
	case errors.As(err, &dnsErr):
		return "DNS lookup failed"
	case errors.As(err, &certErr):
		return "TLS certificate not trusted"
	case errors.As(err, &recordErr):
		return "TLS handshake failed"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timed out"
	case errors.As(err, &opErr):
		return "connection failed during " + opErr.Op
	default:
		return "request failed"
	}
}

// installManualCover writes image bytes a user supplied (an upload or a
// URL download) as the file's cover, records it as a manual cover, and
// returns the reloaded file. It returns errCoverTooLarge or
// errUndecodableCover, unwrapped, for bytes it refuses, before anything on
// disk changes, and the supplement 422 for a file that became a supplement
// while its cover was downloaded or decoded.
func (h *handler) installManualCover(ctx context.Context, file *models.File, data []byte, contentType string) (*models.File, error) {
	log := logger.FromContext(ctx)

	normalizedData, normalizedMime, err := normalizeManualCover(ctx, data, contentType)
	if err != nil {
		return nil, err
	}

	finalExt := getExtensionFromMimeType(normalizedMime)
	if finalExt == "" {
		finalExt = getExtensionFromMimeType(contentType)
	}

	// The cover always lives next to the file: book.Filepath is synthetic
	// for root-level books and doesn't exist on disk.
	coverDir := filepath.Dir(file.Filepath)
	coverBaseName := filepath.Base(file.Filepath) + ".cover"

	// Install the replacement atomically. Previous covers at other
	// extensions are removed only after the database names the replacement,
	// so neither a failed write nor a failed update destroys a working cover.
	coverFilePath := filepath.Join(coverDir, coverBaseName+finalExt)
	if err := fileutils.WriteFileAtomic(coverFilePath, normalizedData, 0644); err != nil {
		return nil, errors.WithStack(err)
	}
	staleCovers := fileutils.OtherCoverExtensions(coverDir, coverBaseName, finalExt)

	log.Info("installed manual file cover", logger.Data{
		"file_id":       file.ID,
		"cover_path":    coverFilePath,
		"normalized_to": normalizedMime,
	})

	// Write the complete cover state in one column set, so a failed update
	// can never leave the row naming the old file with the new provenance.
	coverFilename := coverBaseName + finalExt
	file.CoverImageFilename = &coverFilename
	file.CoverMimeType = &normalizedMime
	file.CoverSource = strPtr(models.DataSourceManual)
	// The download and decode can take a while, and a file that became a
	// supplement meanwhile had its cover deleted: the write skips it, and
	// the image just written is removed again.
	updated, err := h.bookService.UpdateManualFileCover(ctx, file)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if !updated {
		if err := os.Remove(coverFilePath); err != nil && !os.IsNotExist(err) {
			log.Warn("failed to remove a cover written for a file that became a supplement", logger.Data{"file_id": file.ID, "error": err.Error()})
		}
		return nil, errcodes.InvalidState(errSupplementCoverMessage)
	}
	RemoveStaleCovers(staleCovers, log)

	reloaded, err := h.bookService.RetrieveFileWithRelations(ctx, file.ID)
	return reloaded, errors.WithStack(err)
}

// normalizeManualCover checks the image's declared size against
// maxCoverPixels, then decodes and re-encodes it (fileutils.NormalizeImage),
// one decode at a time (coverDecodeSlot). The full decode is also the
// validation: a truncated image keeps a valid header, so it is the only
// check that catches one.
func normalizeManualCover(ctx context.Context, data []byte, contentType string) ([]byte, string, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", errUndecodableCover
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxCoverPixels {
		return nil, "", errCoverTooLarge
	}

	select {
	case coverDecodeSlot <- struct{}{}:
	case <-ctx.Done():
		return nil, "", errors.WithStack(ctx.Err())
	}
	defer func() { <-coverDecodeSlot }()
	// select picks at random when both are ready, so a canceled request
	// can win the slot.
	if err := ctx.Err(); err != nil {
		return nil, "", errors.WithStack(err)
	}

	normalizedData, normalizedMime, err := fileutils.NormalizeImage(data, contentType)
	if err != nil {
		return nil, "", errUndecodableCover
	}
	return normalizedData, normalizedMime, nil
}
