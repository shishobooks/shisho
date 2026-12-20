package plugins

import (
	"cmp"
	"context"
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/version"
)

// skippingConverter is an input converter, and the attempt it makes on a
// file now.
type skippingConverter struct {
	name    string
	attempt ConversionAttempt
}

// libraryConverters returns the input converters enabled for library, the
// ones its scans run, by plugin key. There are none without a manager, as in
// Demo Mode.
func (m *Manager) libraryConverters(ctx context.Context, library *models.Library) (map[string]skippingConverter, error) {
	if m == nil {
		return nil, nil
	}
	runtimes, err := m.GetOrderedRuntimes(ctx, models.PluginHookInputConverter, library.ID)
	if err != nil {
		return nil, err
	}
	converters := map[string]skippingConverter{}
	for _, rt := range runtimes {
		if rt.Manifest().Capabilities.InputConverter == nil {
			continue
		}
		attempt, err := m.service.CurrentConversionAttempt(ctx, rt)
		if err != nil {
			return nil, err
		}
		converters[pluginKey(rt.Scope(), rt.PluginID())] = skippingConverter{name: rt.Manifest().Name, attempt: attempt}
	}
	return converters, nil
}

// pluginConverter returns one installed input converter by plugin key,
// whether or not it's enabled anywhere, as its own page lists and retries
// what it skips: enabling it again skips the same files. The attempt comes
// from its loaded runtime or, for one that isn't loaded, such as a disabled
// plugin, from its files on disk, as it would load. There is none for a
// plugin that isn't an input converter, whose files are gone or don't parse,
// or that needs a newer Shisho, nor without a manager, as in Demo Mode.
func (m *Manager) pluginConverter(ctx context.Context, scope, pluginID string) (map[string]skippingConverter, error) {
	if m == nil {
		return nil, nil
	}
	found := func(name string, attempt ConversionAttempt) map[string]skippingConverter {
		return map[string]skippingConverter{pluginKey(scope, pluginID): {name: name, attempt: attempt}}
	}
	if rt := m.GetRuntime(scope, pluginID); rt != nil {
		if rt.Manifest().Capabilities.InputConverter == nil {
			return nil, nil
		}
		attempt, err := m.service.CurrentConversionAttempt(ctx, rt)
		if err != nil {
			return nil, err
		}
		return found(rt.Manifest().Name, attempt), nil
	}
	dir := m.liveDir(scope, pluginID)
	manifestData, err := readPluginFile(filepath.Join(dir, "manifest.json"))
	if err != nil || manifestData == nil {
		return nil, err
	}
	manifest, err := ParseManifest(manifestData)
	if err != nil {
		return nil, nil //nolint:nilerr // a manifest that does not parse declares nothing
	}
	if manifest.Capabilities.InputConverter == nil ||
		(manifest.MinShishoVersion != "" && !version.IsCompatible(manifest.MinShishoVersion)) {
		return nil, nil
	}
	mainJS, err := readPluginFile(filepath.Join(dir, "main.js"))
	if err != nil || mainJS == nil {
		return nil, err
	}
	settingsHash, err := m.service.SettingsHash(ctx, scope, pluginID)
	if err != nil {
		return nil, err
	}
	return found(manifest.Name, ConversionAttempt{
		Version:      manifest.Version,
		CodeHash:     codeHash(manifestData, mainJS),
		SettingsHash: settingsHash,
	}), nil
}

// readPluginFile reads one of an installed plugin's files, nil with no
// error when it's gone. Any other read failure is the server's.
func readPluginFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return data, nil
}

// skippedFiles returns the files under library's paths that converters skip
// as they are now (ConversionAttempt.Skips): the ones its scans run
// (libraryConverters), or one plugin (pluginConverter). A record whose
// plugin's code or settings have changed since isn't listed, as the next
// scan offers the file again. Nor is one whose source is gone or has changed
// since (sourceSkipped).
func skippedFiles(ctx context.Context, svc *Service, library *models.Library, converters map[string]skippingConverter, scope, pluginID string) ([]SkippedFile, error) {
	if len(library.LibraryPaths) == 0 || len(converters) == 0 {
		return nil, nil
	}

	roots := make([]string, 0, len(library.LibraryPaths))
	for _, lp := range library.LibraryPaths {
		roots = append(roots, lp.Filepath)
	}
	records, err := svc.listSkipsUnder(ctx, roots, scope, pluginID)
	if err != nil {
		return nil, err
	}
	var items []SkippedFile
	for _, record := range records {
		c, ok := converters[pluginKey(record.Scope, record.PluginID)]
		if !ok || !c.attempt.Skips(record) {
			continue
		}
		path, ok := pathInLibrary(library, record.SourcePath)
		if !ok {
			continue
		}
		skipped, err := sourceSkipped(record)
		if err != nil {
			return nil, err
		}
		if !skipped {
			continue
		}
		items = append(items, SkippedFile{
			ID:          record.ID,
			LibraryID:   library.ID,
			LibraryName: library.Name,
			Path:        path,
			Scope:       record.Scope,
			PluginID:    record.PluginID,
			PluginName:  c.name,
			Outcome:     record.Outcome,
			Reason:      record.Reason,
			AttemptedAt: record.UpdatedAt,
		})
	}
	return items, nil
}

// sourceSkipped reports whether record's source is still on disk unchanged,
// as the scan sees it, so the scan skips it. A scan keeps the record of a
// source that is gone while the source's earlier output is still there, and
// offers a changed source again.
func sourceSkipped(record *models.PluginConversion) (bool, error) {
	info, err := os.Stat(record.SourcePath)
	// A folder on the way that became a file is gone too.
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return false, nil
	}
	if err != nil {
		return false, errors.WithStack(err)
	}
	return record.SourceUnchanged(info), nil
}

// pathInLibrary returns path relative to the library folder it's in, the
// innermost when folders nest, and whether it's in one. It matches what
// Service.ListConversionsUnder counts as inside a folder.
func pathInLibrary(library *models.Library, path string) (string, bool) {
	root, found := "", false
	for _, lp := range library.LibraryPaths {
		folder := strings.TrimSuffix(lp.Filepath, string(os.PathSeparator))
		if strings.HasPrefix(path, folder+string(os.PathSeparator)) && (!found || len(folder) > len(root)) {
			root, found = folder, true
		}
	}
	if !found {
		return "", false
	}
	return path[len(root)+1:], true
}

// pageSkippedFiles sorts items newest attempt first and returns the page
// query asks for.
func pageSkippedFiles(items []SkippedFile, query ListSkippedFilesQuery) ListSkippedFilesResponse {
	slices.SortFunc(items, func(a, b SkippedFile) int {
		return cmp.Or(
			b.AttemptedAt.Compare(a.AttemptedAt),
			cmp.Compare(a.LibraryName, b.LibraryName),
			cmp.Compare(a.Path, b.Path),
			cmp.Compare(a.ID, b.ID),
		)
	})
	start := min(query.Offset, len(items))
	end := min(start+query.Limit, len(items))
	return ListSkippedFilesResponse{Items: append([]SkippedFile{}, items[start:end]...), Total: len(items)}
}

// listLibrarySkippedFiles lists the files the library's input converters
// skip. The route checks access to the library.
func (h *handler) listLibrarySkippedFiles(c echo.Context) error {
	ctx := c.Request().Context()
	libraryID, err := httputil.ParamID(c, "id", "Library")
	if err != nil {
		return err
	}
	var query ListSkippedFilesQuery
	if err := c.Bind(&query); err != nil {
		return errors.WithStack(err)
	}
	library, err := libraries.NewService(h.service.db).RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{ID: &libraryID})
	if err != nil {
		return err
	}
	converters, err := h.manager.libraryConverters(ctx, library)
	if err != nil {
		return err
	}
	items, err := skippedFiles(ctx, h.service, library, converters, "", "")
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, pageSkippedFiles(items, query)))
}

// listPluginSkippedFiles lists the files one input converter skips, in the
// libraries the user can access, whether or not it's enabled
// (pluginConverter).
func (h *handler) listPluginSkippedFiles(c echo.Context) error {
	ctx := c.Request().Context()
	scope := c.Param("scope")
	id := c.Param("id")
	if err := validatePluginRef(scope, id); err != nil {
		return err
	}
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	var query ListSkippedFilesQuery
	if err := c.Bind(&query); err != nil {
		return errors.WithStack(err)
	}
	accessible, err := libraries.NewService(h.service.db).ListLibraries(ctx, libraries.ListLibrariesOptions{LibraryIDs: user.GetAccessibleLibraryIDs()})
	if err != nil {
		return err
	}
	converters, err := h.manager.pluginConverter(ctx, scope, id)
	if err != nil {
		return err
	}
	var items []SkippedFile
	for _, library := range accessible {
		found, err := skippedFiles(ctx, h.service, library, converters, scope, id)
		if err != nil {
			return err
		}
		items = append(items, found...)
	}
	return errors.WithStack(c.JSON(http.StatusOK, pageSkippedFiles(items, query)))
}

// retrySkippedFile has the next scan offer a skipped file to its plugin
// again. It changes nothing on disk and starts no scan. The route checks
// access to the library and libraries:write.
func (h *handler) retrySkippedFile(c echo.Context) error {
	ctx := c.Request().Context()
	libraryID, err := httputil.ParamID(c, "id", "Library")
	if err != nil {
		return err
	}
	recordID, err := httputil.ParamID(c, "skippedFileId", "Skipped file")
	if err != nil {
		return err
	}
	library, err := libraries.NewService(h.service.db).RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{ID: &libraryID})
	if err != nil {
		return err
	}
	record, err := h.service.RetrieveConversion(ctx, recordID)
	if errors.Is(err, sql.ErrNoRows) {
		return errcodes.NotFound("Skipped file")
	}
	if err != nil {
		return err
	}
	// Only a file listed as skipped, in this library, on its plugin's page.
	// Forgetting any other record could offer a plugin a file it already
	// converted.
	if _, ok := pathInLibrary(library, record.SourcePath); !ok {
		return errcodes.NotFound("Skipped file")
	}
	converters, err := h.manager.pluginConverter(ctx, record.Scope, record.PluginID)
	if err != nil {
		return err
	}
	converter, ok := converters[pluginKey(record.Scope, record.PluginID)]
	if !ok || !converter.attempt.Skips(record) {
		return errcodes.NotFound("Skipped file")
	}
	skipped, err := sourceSkipped(record)
	if err != nil {
		return err
	}
	if !skipped {
		return errcodes.NotFound("Skipped file")
	}
	forgotten, err := h.service.ForgetSkip(ctx, record.ID, converter.attempt)
	if err != nil {
		return err
	}
	if !forgotten {
		// A scan made another attempt on the file since it was read.
		return errcodes.NotFound("Skipped file")
	}
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}
