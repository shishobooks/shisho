package plugins

import (
	"context"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// Identify runs Identify's search and apply outside a request, as an
// Upload does for the Books it adds: the user goes through the matches
// before the Books exist, and what they chose is applied once they do.
type Identify struct{ h *handler }

// NewIdentify makes an Identify with the dependencies RegisterIdentifyRoutes
// is given.
func NewIdentify(service *Service, manager *Manager, db *bun.DB, ed *EnrichDeps) *Identify {
	return &Identify{h: &handler{service: service, manager: manager, db: db, enrich: newEnrichDeps(ed)}}
}

// Search searches a Library's metadata plugins as Identify does, with
// file's hints when it isn't nil. The file need not be in the Library yet.
func (i *Identify) Search(ctx context.Context, libraryID int, params IdentifySearch, file *models.File) (*PluginSearchResponse, error) {
	return i.h.search(ctx, libraryID, params, file)
}

// Validate checks a payload as the apply endpoint does before applying it,
// so one kept for later is known to apply.
func (i *Identify) Validate(payload *PluginApplyPayload) error {
	if err := validateSourceIntents(payload); err != nil {
		return err
	}
	return validateIdentifierTypes(payload.Fields)
}

// Apply applies payload to its Book as the apply endpoint does, and
// returns the warnings the user would have seen.
func (i *Identify) Apply(ctx context.Context, payload PluginApplyPayload) ([]string, error) {
	if err := i.Validate(&payload); err != nil {
		return nil, err
	}
	book, err := i.h.enrich.bookStore.RetrieveBook(ctx, payload.BookID)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	_, warnings, err := i.h.apply(ctx, book, payload)
	return warnings, err
}
