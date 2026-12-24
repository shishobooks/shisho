package plugins

import (
	"context"
	"testing"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func thresholdResults(ids ...string) []EnrichSearchResult {
	out := make([]EnrichSearchResult, len(ids))
	for i, id := range ids {
		out[i].PluginScope = "shisho"
		out[i].PluginID = id
	}
	return out
}

// A plugin uninstalled after the order was read, and one whose row can't be
// read, leave their results without a threshold; the rest keep theirs.
func TestApplyScanThresholds_SkipsPluginsItCantLoad(t *testing.T) {
	t.Parallel()
	own := 0.9
	getPlugin := func(_ context.Context, _, id string) (*models.Plugin, error) {
		switch id {
		case "gone":
			return nil, nil
		case "broken":
			return nil, errors.New("database is locked")
		case "own":
			return &models.Plugin{ConfidenceThreshold: &own}, nil
		default:
			return &models.Plugin{}, nil
		}
	}
	runtimes := []*fakeEnricherRuntime{
		newFakeEnricher("gone", nil),
		newFakeEnricher("broken", nil),
		newFakeEnricher("own", nil),
		newFakeEnricher("default", nil),
	}
	results := thresholdResults("gone", "broken", "own", "default", "manual")

	applyScanThresholds(context.Background(), runtimes, getPlugin, 0.7, results, testLogger())

	assert.Nil(t, results[0].ConfidenceThreshold, "uninstalled")
	assert.Nil(t, results[1].ConfidenceThreshold, "failed lookup")
	require.NotNil(t, results[2].ConfidenceThreshold)
	assert.InDelta(t, 0.9, *results[2].ConfidenceThreshold, 0.001)
	require.NotNil(t, results[3].ConfidenceThreshold)
	assert.InDelta(t, 0.7, *results[3].ConfidenceThreshold, 0.001)
	assert.Nil(t, results[4].ConfidenceThreshold, "scans don't run it")
}

// A search the client replaced stops looking thresholds up.
func TestApplyScanThresholds_StopsWhenTheSearchIsCanceled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	var looked []string
	getPlugin := func(_ context.Context, _, id string) (*models.Plugin, error) {
		looked = append(looked, id)
		cancel()
		return nil, context.Canceled
	}
	runtimes := []*fakeEnricherRuntime{newFakeEnricher("first", nil), newFakeEnricher("second", nil)}

	applyScanThresholds(ctx, runtimes, getPlugin, 0.85, thresholdResults("first", "second"), testLogger())

	assert.Equal(t, []string{"first"}, looked)
}
