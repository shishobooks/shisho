package worker

import (
	"context"
	"os"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
)

// deleteConvertedOriginals deletes the sources that
// plugins.Manager.DeletableOriginals says may go, once their outputs are
// imported (ADR 0038): every such source in the Library when sources is nil,
// as a Scan does, or only those among sources, as the monitor does for a
// batch. Each deleted source's supplement entry goes with it. The conversion
// record stays, so the output is never offered back to its converter.
//
// A source that can't be deleted is a warning and stays, with its copy, so
// the next Scan tries again.
//
// ignore, when set, is called with each source before it's deleted, so the
// monitor doesn't take the deletion for a change.
func (w *Worker) deleteConvertedOriginals(ctx context.Context, library *models.Library, sources []string, log conversionLog, ignore func(path string)) {
	if w.pluginManager == nil || w.pluginService == nil || (sources != nil && len(sources) == 0) {
		return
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
		Sources:   sources,
	})
	if err != nil {
		log.warn("failed to find converted originals to delete", logger.Data{"error": err.Error()})
		return
	}
	for _, record := range records {
		if ctx.Err() != nil {
			return
		}
		data := plugins.LogData(record.Scope, record.PluginID, logger.Data{
			"path":   record.SourcePath,
			"output": *record.OutputPath,
		})
		if ignore != nil {
			ignore(record.SourcePath)
		}
		if err := os.Remove(record.SourcePath); err != nil {
			data["error"] = err.Error()
			log.warn("couldn't delete converted original; it stays, with its copy, and the next scan tries again", data)
			continue
		}
		log.info("deleted converted original", data)

		file, err := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{Filepath: &record.SourcePath, LibraryID: &library.ID})
		if errors.Is(err, errcodes.NotFound("File")) {
			continue
		}
		if err != nil {
			log.warn("failed to look up the deleted original's supplement entry", logger.Data{"path": record.SourcePath, "error": err.Error()})
			continue
		}
		if file.FileRole != models.FileRoleSupplement {
			continue
		}
		if err := w.bookService.DeleteFile(ctx, file.ID); err != nil {
			log.warn("failed to remove the deleted original's supplement entry", logger.Data{"path": record.SourcePath, "error": err.Error()})
		}
	}
}
