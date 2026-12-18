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

// MaxConversionTimeouts is how many attempts in a row on one source may run
// out of time before the source is skipped like a declined one.
const MaxConversionTimeouts = 3

// ConversionAttempt is what an input converter's attempt on a source depends
// on besides the source itself: the plugin's version and code, and its
// settings. A record made by another attempt says nothing about what the
// converter would do now.
type ConversionAttempt struct {
	Version      string
	CodeHash     string
	SettingsHash string
}

// CurrentConversionAttempt returns the attempt rt would make now.
func (s *Service) CurrentConversionAttempt(ctx context.Context, rt *Runtime) (ConversionAttempt, error) {
	settingsHash, err := s.SettingsHash(ctx, rt.Scope(), rt.PluginID())
	if err != nil {
		return ConversionAttempt{}, err
	}
	return ConversionAttempt{
		Version:      rt.Manifest().Version,
		CodeHash:     rt.CodeHash(),
		SettingsHash: settingsHash,
	}, nil
}

// Made reports whether record was made by this attempt: the same code with
// the same settings. The version is checked too, since an update can change
// the version alone.
func (a ConversionAttempt) Made(record *models.PluginConversion) bool {
	return record.PluginVersion == a.Version && record.CodeHash == a.CodeHash && record.SettingsHash == a.SettingsHash
}

// Skips reports whether record says a converter making this attempt skips
// its source while the source is unchanged: it declined the source, or ran
// out of time on it MaxConversionTimeouts times in a row. Scans skip such a
// source, and it is listed as a skipped file.
func (a ConversionAttempt) Skips(record *models.PluginConversion) bool {
	if !a.Made(record) {
		return false
	}
	switch record.Outcome {
	case models.PluginConversionDeclined:
		return true
	case models.PluginConversionTimedOut:
		return record.Timeouts >= MaxConversionTimeouts
	default:
		return false
	}
}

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
	return s.listConversionsUnder(ctx, folders, nil)
}

// listSkipsUnder returns the records under folders that may say their
// source is skipped (ConversionAttempt.Skips), of one plugin when scope is
// set.
func (s *Service) listSkipsUnder(ctx context.Context, folders []string, scope, pluginID string) ([]*models.PluginConversion, error) {
	return s.listConversionsUnder(ctx, folders, func(q *bun.SelectQuery) *bun.SelectQuery {
		q = q.Where("pcv.outcome IN (?)", bun.List([]string{models.PluginConversionDeclined, models.PluginConversionTimedOut}))
		if scope != "" {
			q = q.Where("pcv.scope = ? AND pcv.plugin_id = ?", scope, pluginID)
		}
		return q
	})
}

func (s *Service) listConversionsUnder(ctx context.Context, folders []string, filter func(*bun.SelectQuery) *bun.SelectQuery) ([]*models.PluginConversion, error) {
	var records []*models.PluginConversion
	if len(folders) == 0 {
		return records, nil
	}
	q := s.db.NewSelect().Model(&records)
	if filter != nil {
		q = filter(q)
	}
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
		Set("output_placed = EXCLUDED.output_placed").
		Set("output_size = EXCLUDED.output_size").
		Set("output_modified_at = EXCLUDED.output_modified_at").
		Set("reason = EXCLUDED.reason").
		Set("duplicate_type = EXCLUDED.duplicate_type").
		Set("timeouts = EXCLUDED.timeouts").
		Set("updated_at = EXCLUDED.updated_at").
		Returning("id").
		Exec(ctx)
	return errors.WithStack(err)
}

// RetrieveConversion returns the conversion record with id, or an error
// matching sql.ErrNoRows.
func (s *Service) RetrieveConversion(ctx context.Context, id int) (*models.PluginConversion, error) {
	record := &models.PluginConversion{}
	err := s.db.NewSelect().Model(record).Where("pcv.id = ?", id).Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return record, nil
}

// ForgetSkip makes the record with id belong to no attempt, so the next scan
// offers its source to the plugin again and counts any timeouts from zero.
// It does so only while the record is still attempt's skip, and reports
// whether it did, so a scan's newer attempt on the source is never forgotten.
// The record itself stays, so an output it names is still known to come from
// the plugin.
func (s *Service) ForgetSkip(ctx context.Context, id int, attempt ConversionAttempt) (bool, error) {
	result, err := s.db.NewUpdate().Model((*models.PluginConversion)(nil)).
		Set("code_hash = ''").
		Set("updated_at = ?", time.Now()).
		Where("id = ?", id).
		Where("plugin_version = ? AND code_hash = ? AND settings_hash = ?", attempt.Version, attempt.CodeHash, attempt.SettingsHash).
		Where("outcome = ? OR (outcome = ? AND timeouts >= ?)", models.PluginConversionDeclined, models.PluginConversionTimedOut, MaxConversionTimeouts).
		Exec(ctx)
	if err != nil {
		return false, errors.WithStack(err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, errors.WithStack(err)
	}
	return rows > 0, nil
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
