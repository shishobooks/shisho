package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// conversionPathsPerQuery keeps ListConversionsForPaths' queries well under
// SQLite's limit on bound parameters.
const conversionPathsPerQuery = 400

// ListConversionsForPaths returns the conversion records with one of paths
// as their source or their output.
func (s *Service) ListConversionsForPaths(ctx context.Context, paths []string) ([]*models.PluginConversion, error) {
	var records []*models.PluginConversion
	for chunk := range slices.Chunk(paths, conversionPathsPerQuery) {
		var batch []*models.PluginConversion
		err := s.db.NewSelect().Model(&batch).
			Where("pcv.source_path IN (?) OR pcv.output_path IN (?)", bun.List(chunk), bun.List(chunk)).
			Scan(ctx)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		records = append(records, batch...)
	}
	return records, nil
}

// ListConversionsUnder returns the conversion records whose source path is
// inside one of the given folders.
func (s *Service) ListConversionsUnder(ctx context.Context, folders []string) ([]*models.PluginConversion, error) {
	var records []*models.PluginConversion
	if len(folders) == 0 {
		return records, nil
	}
	q := s.db.NewSelect().Model(&records)
	q = q.WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
		for _, folder := range folders {
			folder = strings.TrimSuffix(folder, string(os.PathSeparator))
			// Paths inside folder sort from folder + separator up to folder
			// + the byte after the separator, a range the index can use.
			q = q.WhereOr("pcv.source_path >= ? AND pcv.source_path < ?",
				folder+string(os.PathSeparator), folder+string(os.PathSeparator+1))
		}
		return q
	})
	if err := q.Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	return records, nil
}

// SaveConversion stores the record for its plugin and source path, replacing
// the one already there.
func (s *Service) SaveConversion(ctx context.Context, record *models.PluginConversion) error {
	now := time.Now()
	record.CreatedAt = now
	record.UpdatedAt = now
	_, err := s.db.NewInsert().Model(record).
		On("CONFLICT (scope, plugin_id, source_path) DO UPDATE").
		Set("source_size = EXCLUDED.source_size").
		Set("source_modified_at = EXCLUDED.source_modified_at").
		Set("plugin_version = EXCLUDED.plugin_version").
		Set("settings_hash = EXCLUDED.settings_hash").
		Set("code_hash = EXCLUDED.code_hash").
		Set("outcome = EXCLUDED.outcome").
		Set("output_path = EXCLUDED.output_path").
		Set("reason = EXCLUDED.reason").
		Set("duplicate_type = EXCLUDED.duplicate_type").
		Set("timeouts = EXCLUDED.timeouts").
		Set("updated_at = EXCLUDED.updated_at").
		Returning("id").
		Exec(ctx)
	return errors.WithStack(err)
}

// DeleteConversions deletes the conversion records with the given ids.
func (s *Service) DeleteConversions(ctx context.Context, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := s.db.NewDelete().Model((*models.PluginConversion)(nil)).
		Where("id IN (?)", bun.List(ids)).
		Exec(ctx)
	return errors.WithStack(err)
}

// SettingsHash returns a hash of a plugin's stored settings, so a
// conversion record can tell whether they changed since it was made.
func (s *Service) SettingsHash(ctx context.Context, scope, pluginID string) (string, error) {
	values, err := s.GetAllConfigRaw(ctx, scope, pluginID)
	if err != nil {
		return "", err
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		if v := values[k]; v != nil {
			h.Write([]byte{0})
			h.Write([]byte(*v))
		} else {
			h.Write([]byte{1})
		}
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
