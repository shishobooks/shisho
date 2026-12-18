package plugins

import (
	"context"
	"os"
	"path/filepath"
	"slices"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// DeletableOriginalsQuery says which conversion records of a Library
// DeletableOriginals considers.
type DeletableOriginalsQuery struct {
	LibraryID int
	// Roots are the Library's folders. Only sources and outputs inside one
	// of them, once links are followed, can qualify.
	Roots []string
	// Batch limits the query to the sources in Sources, as the monitor does
	// for the files of one batch. Without it, every record whose source is
	// under Roots is considered, as a Scan does.
	Batch   bool
	Sources []string
	// Scope and PluginID, when set, limit the query to that plugin and count
	// its setting as on, for the count an admin confirms before turning the
	// setting on.
	Scope    string
	PluginID string
}

// DeletableOriginals returns the conversion records whose source Shisho may
// delete now, one per source (ADR 0038). This is the one rule: the Scan, the
// monitor, and the count an admin confirms all use it. A source may go only
// when all of these hold:
//
//   - the plugin's "Delete originals after converting" setting is on
//   - the plugin is enabled for the Library and its manifest still says its
//     output can replace the source
//   - Shisho moved the output into place itself (MadeOutput), so a file
//     that was already there under that name never counts as the copy
//   - the source and the output are on disk (OriginalStillDeletable)
//   - the output is a main File in the Library whose last scan parsed it
//   - the source itself isn't a main File or a Track in any Library, whose
//     Book would lose it
func (m *Manager) DeletableOriginals(ctx context.Context, q DeletableOriginalsQuery) ([]*models.PluginConversion, error) {
	runtimes, err := m.GetOrderedRuntimes(ctx, models.PluginHookInputConverter, q.LibraryID)
	if err != nil {
		return nil, err
	}
	keys := map[string]struct{}{}
	for _, rt := range runtimes {
		c := rt.Manifest().Capabilities.InputConverter
		if c == nil || !c.ReplacesSource {
			continue
		}
		if q.Scope != "" {
			if rt.Scope() == q.Scope && rt.PluginID() == q.PluginID {
				keys[pluginKey(rt.Scope(), rt.PluginID())] = struct{}{}
			}
			continue
		}
		plugin, err := m.service.RetrievePlugin(ctx, rt.Scope(), rt.PluginID())
		if err != nil {
			return nil, err
		}
		if plugin.DeleteOriginals {
			keys[pluginKey(rt.Scope(), rt.PluginID())] = struct{}{}
		}
	}
	if len(keys) == 0 || (q.Batch && len(q.Sources) == 0) {
		return nil, nil
	}

	var records []*models.PluginConversion
	if q.Batch {
		records, err = m.service.ListConversionsForPaths(ctx, q.Sources)
	} else {
		records, err = m.service.listConversionsUnder(ctx, q.Roots, func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Where("pcv.outcome = ? AND pcv.output_placed", models.PluginConversionConverted)
		})
	}
	if err != nil {
		return nil, err
	}

	inBatch := make(map[string]struct{}, len(q.Sources))
	for _, source := range q.Sources {
		inBatch[source] = struct{}{}
	}
	var candidates []*models.PluginConversion
	for _, record := range records {
		if _, ok := keys[pluginKey(record.Scope, record.PluginID)]; !ok {
			continue
		}
		if record.Outcome != models.PluginConversionConverted || !record.MadeOutput() {
			continue
		}
		if _, ok := inBatch[record.SourcePath]; q.Batch && !ok {
			continue
		}
		if OriginalStillDeletable(record, q.Roots) {
			candidates = append(candidates, record)
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	sources := make([]string, 0, len(candidates))
	outputs := make([]string, 0, len(candidates))
	for _, record := range candidates {
		sources = append(sources, record.SourcePath)
		outputs = append(outputs, *record.OutputPath)
	}
	imported, err := m.service.importedFilePaths(ctx, q.LibraryID, outputs)
	if err != nil {
		return nil, err
	}
	inBooks, err := m.service.pathsInBooks(ctx, sources)
	if err != nil {
		return nil, err
	}
	var deletable []*models.PluginConversion
	seen := map[string]struct{}{}
	for _, record := range candidates {
		_, outputImported := imported[*record.OutputPath]
		_, sourceInBook := inBooks[record.SourcePath]
		_, dup := seen[record.SourcePath]
		if !outputImported || sourceInBook || dup {
			continue
		}
		seen[record.SourcePath] = struct{}{}
		deletable = append(deletable, record)
	}
	return deletable, nil
}

// OriginalStillDeletable checks what DeletableOriginals checks on disk,
// again right before a source is deleted: the source is a regular file,
// unchanged since it was converted, and the output is a regular file, not a
// link. Both must still be inside one of roots once links are followed, so
// a folder replaced by a link never sends a deletion outside the Library.
func OriginalStillDeletable(record *models.PluginConversion, roots []string) bool {
	if record.OutputPath == nil {
		return false
	}
	source, err := os.Lstat(record.SourcePath)
	if err != nil || !source.Mode().IsRegular() || !record.SourceUnchanged(source) {
		return false
	}
	output, err := os.Lstat(*record.OutputPath)
	if err != nil || !output.Mode().IsRegular() {
		return false
	}
	return insideRoots(record.SourcePath, roots) && insideRoots(*record.OutputPath, roots)
}

// insideRoots reports whether path, with every link on the way followed, is
// inside one of roots, with theirs followed.
func insideRoots(path string, roots []string) bool {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	for _, root := range roots {
		realRoot, err := filepath.EvalSymlinks(root)
		if err == nil && fileutils.IsWithin(resolved, realRoot) {
			return true
		}
	}
	return false
}

// CountDeletableOriginals returns how many sources the next Scans would
// delete across every Library if the plugin's "Delete originals after
// converting" setting were on, by the rule in DeletableOriginals. A source
// in two Libraries counts once.
func (m *Manager) CountDeletableOriginals(ctx context.Context, scope, pluginID string) (int, error) {
	libs, err := libraries.NewService(m.service.db).ListLibraries(ctx, libraries.ListLibrariesOptions{})
	if err != nil {
		return 0, err
	}
	sources := map[string]struct{}{}
	for _, library := range libs {
		roots := make([]string, 0, len(library.LibraryPaths))
		for _, lp := range library.LibraryPaths {
			roots = append(roots, lp.Filepath)
		}
		records, err := m.DeletableOriginals(ctx, DeletableOriginalsQuery{
			LibraryID: library.ID,
			Roots:     roots,
			Scope:     scope,
			PluginID:  pluginID,
		})
		if err != nil {
			return 0, err
		}
		for _, record := range records {
			sources[record.SourcePath] = struct{}{}
		}
	}
	return len(sources), nil
}

// importedFilePaths returns which of paths are main Files in the Library
// whose last scan parsed them.
func (s *Service) importedFilePaths(ctx context.Context, libraryID int, paths []string) (map[string]struct{}, error) {
	result := map[string]struct{}{}
	for chunk := range slices.Chunk(paths, conversionPathsPerQuery) {
		var found []string
		err := s.db.NewSelect().Model((*models.File)(nil)).
			Column("f.filepath").
			Where("f.library_id = ? AND f.file_role = ? AND f.scan_error IS NULL AND f.filepath IN (?)", libraryID, models.FileRoleMain, bun.List(chunk)).
			Scan(ctx, &found)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		for _, p := range found {
			result[p] = struct{}{}
		}
	}
	return result, nil
}

// pathsInBooks returns which of paths are a main File or a Track in any
// Library.
func (s *Service) pathsInBooks(ctx context.Context, paths []string) (map[string]struct{}, error) {
	result := map[string]struct{}{}
	for chunk := range slices.Chunk(paths, conversionPathsPerQuery) {
		var found []string
		err := s.db.NewRaw(
			`SELECT filepath FROM files WHERE file_role = ? AND filepath IN (?)
			UNION SELECT filepath FROM file_tracks WHERE filepath IN (?)`,
			models.FileRoleMain, bun.List(chunk), bun.List(chunk),
		).Scan(ctx, &found)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		for _, p := range found {
			result[p] = struct{}{}
		}
	}
	return result, nil
}
