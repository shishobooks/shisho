package plugins

import (
	"context"
	"os"
	"slices"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// DeletableOriginalsQuery says which conversion records of a Library
// DeletableOriginals considers.
type DeletableOriginalsQuery struct {
	LibraryID int
	// Roots are the Library's folders. Without Sources, every record whose
	// source is under one of them is considered.
	Roots []string
	// Sources, when set, limits the query to these source paths, as the
	// monitor does for the files of one batch.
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
//   - the source hasn't changed since it was converted
//   - the output is on disk and is a main File in the Library
//   - the source itself isn't a main File, whose Book would lose it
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
	if len(keys) == 0 {
		return nil, nil
	}

	var records []*models.PluginConversion
	if q.Sources != nil {
		records, err = m.service.ListConversionsForPaths(ctx, q.Sources)
	} else {
		records, err = m.service.listConversionsUnder(ctx, q.Roots, func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Where("pcv.outcome = ? AND pcv.output_placed", models.PluginConversionConverted)
		})
	}
	if err != nil {
		return nil, err
	}

	candidates := make([]*models.PluginConversion, 0, len(records))
	seen := map[string]struct{}{}
	for _, record := range records {
		if _, ok := keys[pluginKey(record.Scope, record.PluginID)]; !ok {
			continue
		}
		if record.Outcome != models.PluginConversionConverted || !record.MadeOutput() {
			continue
		}
		if q.Sources != nil && !slices.Contains(q.Sources, record.SourcePath) {
			continue
		}
		if _, ok := seen[record.SourcePath]; ok {
			continue
		}
		source, err := os.Stat(record.SourcePath)
		if err != nil || !source.Mode().IsRegular() || !record.SourceUnchanged(source) {
			continue
		}
		output, err := os.Stat(*record.OutputPath)
		if err != nil || !output.Mode().IsRegular() {
			continue
		}
		seen[record.SourcePath] = struct{}{}
		candidates = append(candidates, record)
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	paths := make([]string, 0, 2*len(candidates))
	for _, record := range candidates {
		paths = append(paths, record.SourcePath, *record.OutputPath)
	}
	mainFiles, err := m.service.mainFilePaths(ctx, q.LibraryID, paths)
	if err != nil {
		return nil, err
	}
	deletable := candidates[:0]
	for _, record := range candidates {
		_, outputImported := mainFiles[*record.OutputPath]
		_, sourceIsMain := mainFiles[record.SourcePath]
		if outputImported && !sourceIsMain {
			deletable = append(deletable, record)
		}
	}
	return deletable, nil
}

// CountDeletableOriginals returns how many sources the next Scans would
// delete across every Library if the plugin's "Delete originals after
// converting" setting were on, by the rule in DeletableOriginals.
func (m *Manager) CountDeletableOriginals(ctx context.Context, scope, pluginID string) (int, error) {
	var libraries []*models.Library
	err := m.service.db.NewSelect().Model(&libraries).Relation("LibraryPaths").Scan(ctx)
	if err != nil {
		return 0, errors.WithStack(err)
	}
	count := 0
	for _, library := range libraries {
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
		count += len(records)
	}
	return count, nil
}

// mainFilePaths returns which of paths are main Files in the Library.
func (s *Service) mainFilePaths(ctx context.Context, libraryID int, paths []string) (map[string]struct{}, error) {
	result := map[string]struct{}{}
	for chunk := range slices.Chunk(paths, conversionPathsPerQuery) {
		var found []string
		err := s.db.NewSelect().Model((*models.File)(nil)).
			Column("f.filepath").
			Where("f.library_id = ? AND f.file_role = ? AND f.filepath IN (?)", libraryID, models.FileRoleMain, bun.List(chunk)).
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
