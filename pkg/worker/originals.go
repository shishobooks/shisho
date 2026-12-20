package worker

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/sidecar"
)

// deleteConvertedOriginals deletes the sources that
// plugins.Manager.DeletableOriginals says may go, once their outputs are
// imported (ADR 0038): every such source in the Library when batch is nil, as
// a Scan does, or only those among batch, as the monitor does. Each deleted
// source's sidecar and supplement entries go with it. The conversion record
// stays, so the output is never offered back to its converter.
//
// A source that can't be deleted is a warning and stays, with its copy, so
// the next Scan tries again.
//
// ignore, when set, is called with each source before it's deleted, so the
// monitor doesn't take the deletion for a change.
//
// In a Library that organizes, it returns the Books whose copies lost their
// original, for the Scan to organize: a copy organized while its original
// held its name took a numbered one, and the deletion frees the name. The
// monitor ignores them: the originals it deletes are new files whose copies
// it imported in the same batch, and organizes after.
func (w *Worker) deleteConvertedOriginals(ctx context.Context, library *models.Library, batch []string, log conversionLog, ignore func(path string)) map[int]struct{} {
	if w.pluginManager == nil || w.pluginService == nil {
		return nil
	}
	roots := make([]string, 0, len(library.LibraryPaths))
	for _, lp := range library.LibraryPaths {
		roots = append(roots, lp.Filepath)
	}

	// A conversion pass reads the sources this deletes.
	w.conversionMu.Lock()
	defer w.conversionMu.Unlock()

	records, err := w.pluginManager.DeletableOriginals(ctx, plugins.DeletableOriginalsQuery{
		LibraryID: library.ID,
		Roots:     roots,
		Batch:     batch != nil,
		Sources:   batch,
	})
	if err != nil {
		log.warn("failed to find converted originals to delete", logger.Data{"error": err.Error()})
		return nil
	}
	copyBooks := map[int]struct{}{}
	for _, record := range records {
		if ctx.Err() != nil {
			return copyBooks
		}
		// The files, the setting, or the plugin may have changed while
		// earlier ones were deleted.
		if !plugins.OriginalStillDeletable(record, roots) {
			continue
		}
		data := plugins.LogData(record.Scope, record.PluginID, logger.Data{
			"path":   record.SourcePath,
			"output": *record.OutputPath,
		})
		if on, err := w.pluginManager.DeletesOriginals(ctx, record.Scope, record.PluginID); err != nil || !on {
			if err != nil {
				data["error"] = err.Error()
				log.warn("failed to check the plugin's setting; the original stays", data)
			}
			continue
		}
		// Found before the file goes, since finding them follows it.
		aliases, err := w.pluginManager.SourceAliases(ctx, record.SourcePath)
		if err != nil {
			data["error"] = err.Error()
			log.warn("failed to find the original's other paths; it stays", data)
			continue
		}
		if ignore != nil {
			ignore(record.SourcePath)
		}
		if err := os.Remove(record.SourcePath); err != nil {
			data["error"] = err.Error()
			log.warn("couldn't delete converted original; it stays, with its copy, and the next scan tries again", data)
			continue
		}
		log.info("deleted converted original", data)
		w.removeOriginalsSidecar(ctx, aliases, log)
		for _, path := range aliases {
			w.removeSupplementEntries(ctx, path, log)
		}
		if !library.OrganizeFileStructure {
			continue
		}
		copyFile, err := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{Filepath: record.OutputPath, LibraryID: &library.ID})
		if err != nil {
			data["error"] = err.Error()
			log.warn("failed to find the deleted original's copy to organize it", data)
			continue
		}
		copyBooks[copyFile.BookID] = struct{}{}
	}
	return copyBooks
}

// removeOriginalsSidecar deletes the deleted original's file sidecar,
// unless a Book's sidecar may have that path under any of aliases, the
// original's paths: a Book in a folder named like the original
// (Comic.cbr/Comic.cbr) or keyed by a file named after it (Comic.cbr.cbz)
// keeps its sidecar there. Names compare without case, as a case-insensitive
// file system matches them. One that can't be told apart stays.
func (w *Worker) removeOriginalsSidecar(ctx context.Context, aliases []string, log conversionLog) {
	for _, alias := range aliases {
		path := sidecar.FileSidecarPath(alias)
		if mayBeBookSidecar(alias) {
			return
		}
		named, err := w.bookService.OtherBookNamesSidecar(ctx, path, 0)
		if err != nil {
			log.warn("failed to check whether a Book uses the deleted original's sidecar; it stays", logger.Data{"path": path, "error": err.Error()})
			return
		}
		if named {
			return
		}
	}
	removeFileSidecar(aliases[0], log.warn)
}

// mayBeBookSidecar reports whether the sidecar beside the file at path could
// be a Book's: its folder is named like the file, or another entry beside it
// is named after the file plus an extension. One whose folder can't be read
// counts.
func mayBeBookSidecar(path string) bool {
	dir, name := filepath.Dir(path), filepath.Base(path)
	if strings.EqualFold(filepath.Base(dir), name) {
		return true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	for _, entry := range entries {
		other := entry.Name()
		if strings.EqualFold(other, name) {
			continue
		}
		if strings.EqualFold(strings.TrimSuffix(other, filepath.Ext(other)), name) {
			return true
		}
	}
	return false
}

// removeSupplementEntries deletes the supplement Files at path, in every
// Library that has one, and reindexes their Books, whose search rows list
// the path, unless the Scan rebuilds every index when it ends.
func (w *Worker) removeSupplementEntries(ctx context.Context, path string, log conversionLog) {
	files, err := w.bookService.ListFiles(ctx, books.ListFilesOptions{FilepathPrefix: &path})
	if err != nil {
		log.warn("failed to look up the deleted original's supplement entry", logger.Data{"path": path, "error": err.Error()})
		return
	}
	for _, file := range files {
		if file.Filepath != path || file.FileRole != models.FileRoleSupplement {
			continue
		}
		var affected *search.Affected
		if !searchRebuildPending(ctx) {
			affected = w.searchService.CollectAffected(ctx, search.Affected{BookIDs: []int{file.BookID}})
		}
		if err := w.bookService.DeleteFile(ctx, file.ID); err != nil {
			log.warn("failed to remove the deleted original's supplement entry", logger.Data{"path": path, "error": err.Error()})
			continue
		}
		w.searchService.ReindexAffected(ctx, affected)
	}
}
