package plugins

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// ErrLibraryNotFound marks a library-scoped plugin setting written for a
// library that doesn't exist.
var ErrLibraryNotFound = errors.New("library not found")

// ErrPluginNotFound marks a plugin order that names a plugin that isn't
// installed.
var ErrPluginNotFound = errors.New("plugin not found")

// Service provides database operations for plugin management.
type Service struct {
	db *bun.DB
}

// NewService creates a new plugin service.
func NewService(db *bun.DB) *Service {
	return &Service{db: db}
}

// InstallPlugin inserts a new plugin record.
func (s *Service) InstallPlugin(ctx context.Context, plugin *models.Plugin) error {
	_, err := s.db.NewInsert().Model(plugin).Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	return nil
}

// ListPlugins returns all installed plugins.
func (s *Service) ListPlugins(ctx context.Context) ([]*models.Plugin, error) {
	plugins := make([]*models.Plugin, 0)
	err := s.db.NewSelect().Model(&plugins).OrderExpr("scope ASC, id ASC").Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return plugins, nil
}

// RetrievePlugin returns a single plugin by scope and id.
func (s *Service) RetrievePlugin(ctx context.Context, scope, id string) (*models.Plugin, error) {
	plugin := new(models.Plugin)
	err := s.db.NewSelect().Model(plugin).
		Where("scope = ?", scope).
		Where("id = ?", id).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return plugin, nil
}

// UpdatePluginColumns writes only the named columns of a plugin row, so a
// writer never reverts a column another transition changed. There is no
// full-row update on purpose.
func (s *Service) UpdatePluginColumns(ctx context.Context, plugin *models.Plugin, columns ...string) error {
	_, err := s.db.NewUpdate().Model(plugin).Column(columns...).WherePK().Exec(ctx)
	return errors.WithStack(err)
}

// UninstallPlugin removes a plugin and its related data (configs, orders cascade via FK).
func (s *Service) UninstallPlugin(ctx context.Context, scope, id string) error {
	_, err := s.db.NewDelete().Model((*models.Plugin)(nil)).
		Where("scope = ?", scope).
		Where("id = ?", id).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	return nil
}

// GetConfig returns the configuration values for a plugin. If raw is false,
// secret values are masked with ConfigSecretMask, and values for keys the
// schema doesn't declare (saved for a field an earlier version had) are left
// out, since nothing says whether they are secrets. The schema is used to
// determine which fields are secrets. An empty secret is returned as is, so
// the mask always means a value is saved.
func (s *Service) GetConfig(ctx context.Context, scope, pluginID string, schema ConfigSchema, raw bool) (map[string]interface{}, error) {
	var configs []*models.PluginConfig
	err := s.db.NewSelect().Model(&configs).
		Where("scope = ?", scope).
		Where("plugin_id = ?", pluginID).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	result := make(map[string]interface{})
	for _, cfg := range configs {
		field, declared := schema[cfg.Key]
		if !raw && !declared {
			continue
		}
		if cfg.Value == nil {
			result[cfg.Key] = nil
			continue
		}
		if !raw && field.Secret && *cfg.Value != "" {
			result[cfg.Key] = ConfigSecretMask
			continue
		}
		result[cfg.Key] = *cfg.Value
	}
	return result, nil
}

// SetConfig upserts a single config key-value pair for a plugin.
func (s *Service) SetConfig(ctx context.Context, scope, pluginID, key, value string) error {
	return setConfig(ctx, s.db, scope, pluginID, key, value)
}

// setConfig is SetConfig on db, which may be a transaction.
func setConfig(ctx context.Context, db bun.IDB, scope, pluginID, key, value string) error {
	cfg := &models.PluginConfig{
		Scope:    scope,
		PluginID: pluginID,
		Key:      key,
		Value:    &value,
	}
	_, err := db.NewInsert().Model(cfg).
		On("CONFLICT (scope, plugin_id, key) DO UPDATE").
		Set("value = EXCLUDED.value").
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	return nil
}

// GetAllConfigRaw returns all raw config key-value pairs for a plugin.
func (s *Service) GetAllConfigRaw(ctx context.Context, scope, pluginID string) (map[string]*string, error) {
	var configs []*models.PluginConfig
	err := s.db.NewSelect().Model(&configs).
		Where("scope = ?", scope).
		Where("plugin_id = ?", pluginID).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	result := make(map[string]*string, len(configs))
	for _, cfg := range configs {
		result[cfg.Key] = cfg.Value
	}
	return result, nil
}

// GetConfigRaw returns the raw value for a single config key.
func (s *Service) GetConfigRaw(ctx context.Context, scope, pluginID, key string) (*string, error) {
	cfg := new(models.PluginConfig)
	err := s.db.NewSelect().Model(cfg).
		Where("scope = ?", scope).
		Where("plugin_id = ?", pluginID).
		Where("key = ?", key).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.WithStack(err)
	}
	return cfg.Value, nil
}

// GetOrder returns the plugin hook config entries for a hook type, sorted by position.
func (s *Service) GetOrder(ctx context.Context, hookType string) ([]*models.PluginHookConfig, error) {
	// Initialize with make to avoid nil-slice JSON serialization (`null` instead
	// of `[]`), which crashes frontend consumers that call .filter/.map.
	orders := make([]*models.PluginHookConfig, 0)
	err := s.db.NewSelect().Model(&orders).
		Where("hook_type = ?", hookType).
		OrderExpr("position ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return orders, nil
}

// SetOrder replaces all hook config entries for a hook type in a transaction.
func (s *Service) SetOrder(ctx context.Context, hookType string, entries []models.PluginHookConfig) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, entry := range entries {
			if err := requirePlugin(ctx, tx, entry.Scope, entry.PluginID); err != nil {
				return err
			}
		}

		_, err := tx.NewDelete().Model((*models.PluginHookConfig)(nil)).
			Where("hook_type = ?", hookType).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		for i := range entries {
			entries[i].HookType = hookType
			entries[i].Position = i
			if entries[i].Mode == "" {
				entries[i].Mode = models.PluginModeEnabled
			}
		}

		if len(entries) > 0 {
			_, err = tx.NewInsert().Model(&entries).Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	})
}

// AppendToOrder appends a plugin to the end of the global order for a hook
// type. Lifecycle transitions reconcile the order through applyVersion; this
// is for seeding an order directly, as tests do.
func (s *Service) AppendToOrder(ctx context.Context, hookType, scope, pluginID string) error {
	var maxPos int
	err := s.db.NewSelect().Model((*models.PluginHookConfig)(nil)).
		ColumnExpr("COALESCE(MAX(position), -1)").
		Where("hook_type = ?", hookType).
		Scan(ctx, &maxPos)
	if err != nil {
		return errors.WithStack(err)
	}

	order := &models.PluginHookConfig{
		HookType: hookType,
		Scope:    scope,
		PluginID: pluginID,
		Position: maxPos + 1,
		Mode:     models.PluginModeEnabled,
	}
	_, err = s.db.NewInsert().Model(order).Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	return nil
}

// ListRepositories returns all plugin repositories, ordered by official first then by scope.
func (s *Service) ListRepositories(ctx context.Context) ([]*models.PluginRepository, error) {
	// Initialize with make to avoid nil-slice JSON serialization (`null` instead
	// of `[]`), which crashes frontend consumers that call .filter/.map.
	repos := make([]*models.PluginRepository, 0)
	err := s.db.NewSelect().Model(&repos).
		OrderExpr("is_official DESC, scope ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return repos, nil
}

// GetRepository returns a single plugin repository by scope.
func (s *Service) GetRepository(ctx context.Context, scope string) (*models.PluginRepository, error) {
	repo := new(models.PluginRepository)
	err := s.db.NewSelect().Model(repo).
		Where("scope = ?", scope).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return repo, nil
}

// AddRepository inserts a new plugin repository.
func (s *Service) AddRepository(ctx context.Context, repo *models.PluginRepository) error {
	_, err := s.db.NewInsert().Model(repo).Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	return nil
}

// RemoveRepository removes a non-official plugin repository by scope.
func (s *Service) RemoveRepository(ctx context.Context, scope string) error {
	_, err := s.db.NewDelete().Model((*models.PluginRepository)(nil)).
		Where("scope = ?", scope).
		Where("is_official = ?", false).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	return nil
}

// UpdateRepository updates an existing plugin repository.
func (s *Service) UpdateRepository(ctx context.Context, repo *models.PluginRepository) error {
	_, err := s.db.NewUpdate().Model(repo).
		WherePK().
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	return nil
}

// ListIdentifierTypes returns plugin-registered identifier types, deduplicated by ID.
// Multiple plugins can register the same type (e.g., local and published versions);
// only the first by scope/plugin ordering is returned.
func (s *Service) ListIdentifierTypes(ctx context.Context) ([]*models.PluginIdentifierType, error) {
	// Initialize with make to avoid nil-slice JSON serialization (`null` instead
	// of `[]`), which crashes frontend consumers that call .filter/.map.
	types := make([]*models.PluginIdentifierType, 0)
	err := s.db.NewSelect().Model(&types).OrderExpr("scope ASC, plugin_id ASC, id ASC").Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	seen := make(map[string]bool, len(types))
	deduped := make([]*models.PluginIdentifierType, 0, len(types))
	for _, t := range types {
		if !seen[t.ID] {
			seen[t.ID] = true
			deduped = append(deduped, t)
		}
	}
	return deduped, nil
}

// UpdateConfidenceThreshold sets the per-plugin confidence threshold.
func (s *Service) UpdateConfidenceThreshold(ctx context.Context, scope, pluginID string, threshold *float64) error {
	_, err := s.db.NewUpdate().Model((*models.Plugin)(nil)).
		Set("confidence_threshold = ?", threshold).
		Where("scope = ?", scope).
		Where("id = ?", pluginID).
		Exec(ctx)
	return errors.WithStack(err)
}

// GetPlugin returns a single plugin by scope and ID, or nil if not found.
func (s *Service) GetPlugin(ctx context.Context, scope, id string) (*models.Plugin, error) {
	plugin := new(models.Plugin)
	err := s.db.NewSelect().Model(plugin).
		Where("scope = ? AND id = ?", scope, id).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.WithStack(err)
	}
	return plugin, nil
}

// IsLibraryCustomized checks if a library has customized plugin order for a hook type.
func (s *Service) IsLibraryCustomized(ctx context.Context, libraryID int, hookType string) (bool, error) {
	exists, err := s.db.NewSelect().Model((*models.LibraryPluginCustomization)(nil)).
		Where("library_id = ? AND hook_type = ?", libraryID, hookType).
		Exists(ctx)
	if err != nil {
		return false, errors.WithStack(err)
	}
	return exists, nil
}

// GetLibraryOrder returns the per-library plugin hook config for a hook type, sorted by position.
func (s *Service) GetLibraryOrder(ctx context.Context, libraryID int, hookType string) ([]*models.LibraryPluginHookConfig, error) {
	// Initialize with make to avoid nil-slice JSON serialization (`null` instead
	// of `[]`), which crashes frontend consumers that call .filter/.map.
	entries := make([]*models.LibraryPluginHookConfig, 0)
	err := s.db.NewSelect().Model(&entries).
		Where("library_id = ? AND hook_type = ?", libraryID, hookType).
		OrderExpr("position ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return entries, nil
}

// SetLibraryOrder replaces all per-library plugin hook config entries for a hook type.
// Also creates the customization record if it doesn't exist.
func (s *Service) SetLibraryOrder(ctx context.Context, libraryID int, hookType string, entries []models.LibraryPluginHookConfig) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := requireLibrary(ctx, tx, libraryID); err != nil {
			return err
		}
		for _, entry := range entries {
			if err := requirePlugin(ctx, tx, entry.Scope, entry.PluginID); err != nil {
				return err
			}
		}

		// Upsert customization record
		customization := &models.LibraryPluginCustomization{
			LibraryID: libraryID,
			HookType:  hookType,
		}
		_, err := tx.NewInsert().Model(customization).
			On("CONFLICT (library_id, hook_type) DO NOTHING").
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Delete existing entries
		_, err = tx.NewDelete().Model((*models.LibraryPluginHookConfig)(nil)).
			Where("library_id = ? AND hook_type = ?", libraryID, hookType).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Insert new entries with positions
		for i := range entries {
			entries[i].LibraryID = libraryID
			entries[i].HookType = hookType
			entries[i].Position = i
			if entries[i].Mode == "" {
				entries[i].Mode = models.PluginModeEnabled
			}
		}
		if len(entries) > 0 {
			_, err = tx.NewInsert().Model(&entries).Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	})
}

// ResetLibraryOrder removes per-library customization for a specific hook type.
func (s *Service) ResetLibraryOrder(ctx context.Context, libraryID int, hookType string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewDelete().Model((*models.LibraryPluginHookConfig)(nil)).
			Where("library_id = ? AND hook_type = ?", libraryID, hookType).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = tx.NewDelete().Model((*models.LibraryPluginCustomization)(nil)).
			Where("library_id = ? AND hook_type = ?", libraryID, hookType).
			Exec(ctx)
		return errors.WithStack(err)
	})
}

// ResetAllLibraryOrders removes all per-library plugin customizations for a library.
func (s *Service) ResetAllLibraryOrders(ctx context.Context, libraryID int) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewDelete().Model((*models.LibraryPluginHookConfig)(nil)).
			Where("library_id = ?", libraryID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = tx.NewDelete().Model((*models.LibraryPluginCustomization)(nil)).
			Where("library_id = ?", libraryID).
			Exec(ctx)
		return errors.WithStack(err)
	})
}

// GetFieldSettings returns global field settings for a plugin.
// Returns a map of field name -> enabled status for fields that are explicitly disabled.
// Absence from the map means the field is enabled (default).
func (s *Service) GetFieldSettings(ctx context.Context, scope, pluginID string) (map[string]bool, error) {
	var settings []*models.PluginFieldSetting
	err := s.db.NewSelect().Model(&settings).
		Where("scope = ?", scope).
		Where("plugin_id = ?", pluginID).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	result := make(map[string]bool, len(settings))
	for _, setting := range settings {
		result[setting.Field] = setting.Enabled
	}
	return result, nil
}

// SetFieldSetting writes a single global field setting (SetFieldSettings).
func (s *Service) SetFieldSetting(ctx context.Context, scope, pluginID, field string, enabled bool) error {
	return s.SetFieldSettings(ctx, scope, pluginID, map[string]bool{field: enabled})
}

// SetFieldSettings writes global field settings in one transaction, so a
// switch that covers several fields never saves some of them. An enabled
// field's row is deleted (enabled is the default) and a disabled one is
// upserted.
func (s *Service) SetFieldSettings(ctx context.Context, scope, pluginID string, fields map[string]bool) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for field, enabled := range fields {
			if enabled {
				_, err := tx.NewDelete().Model((*models.PluginFieldSetting)(nil)).
					Where("scope = ?", scope).
					Where("plugin_id = ?", pluginID).
					Where("field = ?", field).
					Exec(ctx)
				if err != nil {
					return errors.WithStack(err)
				}
				continue
			}
			setting := &models.PluginFieldSetting{
				Scope:    scope,
				PluginID: pluginID,
				Field:    field,
				Enabled:  false,
			}
			_, err := tx.NewInsert().Model(setting).
				On("CONFLICT (scope, plugin_id, field) DO UPDATE").
				Set("enabled = EXCLUDED.enabled").
				Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	})
}

// GetLibraryFieldSettings returns per-library field overrides for a plugin.
// Returns a map of field name -> enabled status for fields with explicit overrides.
// Unlike global settings, both enabled and disabled overrides are stored.
func (s *Service) GetLibraryFieldSettings(ctx context.Context, libraryID int, scope, pluginID string) (map[string]bool, error) {
	var settings []*models.LibraryPluginFieldSetting
	err := s.db.NewSelect().Model(&settings).
		Where("library_id = ?", libraryID).
		Where("scope = ?", scope).
		Where("plugin_id = ?", pluginID).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	result := make(map[string]bool, len(settings))
	for _, setting := range settings {
		result[setting.Field] = setting.Enabled
	}
	return result, nil
}

// SetLibraryFieldSetting writes a single per-library field override
// (SetLibraryFieldSettings).
func (s *Service) SetLibraryFieldSetting(ctx context.Context, libraryID int, scope, pluginID, field string, enabled bool) error {
	return s.SetLibraryFieldSettings(ctx, libraryID, scope, pluginID, map[string]bool{field: enabled})
}

// SetLibraryFieldSettings upserts per-library field overrides in one
// transaction, so a switch that covers several fields never saves some of
// them. Both enabled and disabled overrides are stored to allow
// library-specific overrides in either direction.
func (s *Service) SetLibraryFieldSettings(ctx context.Context, libraryID int, scope, pluginID string, fields map[string]bool) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := requireLibrary(ctx, tx, libraryID); err != nil {
			return err
		}
		for field, enabled := range fields {
			setting := &models.LibraryPluginFieldSetting{
				LibraryID: libraryID,
				Scope:     scope,
				PluginID:  pluginID,
				Field:     field,
				Enabled:   enabled,
			}
			_, err := tx.NewInsert().Model(setting).
				On("CONFLICT (library_id, scope, plugin_id, field) DO UPDATE").
				Set("enabled = EXCLUDED.enabled").
				Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	})
}

// requireLibrary returns ErrLibraryNotFound when the library doesn't exist
// (a page left open after it was deleted), so a library-scoped write is a
// 404 instead of a failed foreign key. It runs in the write's transaction,
// so a delete can't land between the check and the write.
func requireLibrary(ctx context.Context, tx bun.IDB, libraryID int) error {
	exists, err := tx.NewSelect().
		Model((*models.Library)(nil)).
		Where("id = ?", libraryID).
		Exists(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if !exists {
		return ErrLibraryNotFound
	}
	return nil
}

// requirePlugin returns ErrPluginNotFound when the plugin isn't installed (an
// order sent from a page left open after an uninstall), so the write is a 404
// instead of a failed foreign key. Like requireLibrary, it runs in the
// write's transaction.
func requirePlugin(ctx context.Context, tx bun.IDB, scope, pluginID string) error {
	exists, err := tx.NewSelect().
		Model((*models.Plugin)(nil)).
		Where("scope = ? AND id = ?", scope, pluginID).
		Exists(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if !exists {
		return ErrPluginNotFound
	}
	return nil
}

// ResetLibraryFieldSettings removes all per-library field overrides for a plugin.
func (s *Service) ResetLibraryFieldSettings(ctx context.Context, libraryID int, scope, pluginID string) error {
	_, err := s.db.NewDelete().Model((*models.LibraryPluginFieldSetting)(nil)).
		Where("library_id = ?", libraryID).
		Where("scope = ?", scope).
		Where("plugin_id = ?", pluginID).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	return nil
}

// GetEffectiveFieldSettings returns the effective field settings for a library,
// merging global settings with library-specific overrides.
// Returns a map of field name -> enabled status for the specified declared fields.
// Priority: library override > global setting > default (enabled). Members of
// a field group then share one state (FieldGroupEnabled).
func (s *Service) GetEffectiveFieldSettings(ctx context.Context, libraryID int, scope, pluginID string, declaredFields []string) (map[string]bool, error) {
	if len(declaredFields) == 0 {
		return make(map[string]bool), nil
	}

	// Get global settings
	globalSettings, err := s.GetFieldSettings(ctx, scope, pluginID)
	if err != nil {
		return nil, err
	}

	// Get library overrides
	libraryOverrides, err := s.GetLibraryFieldSettings(ctx, libraryID, scope, pluginID)
	if err != nil {
		return nil, err
	}

	// Compute effective settings for declared fields
	result := make(map[string]bool, len(declaredFields))
	for _, field := range declaredFields {
		// Check library override first
		if enabled, hasOverride := libraryOverrides[field]; hasOverride {
			result[field] = enabled
			continue
		}

		// Check global setting
		if enabled, hasGlobal := globalSettings[field]; hasGlobal {
			result[field] = enabled
			continue
		}

		// Default: enabled
		result[field] = true
	}
	applyFieldGroups(declaredFields, result)
	return result, nil
}
