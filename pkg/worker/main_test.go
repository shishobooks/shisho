package worker

import (
	"os"
	"testing"

	"github.com/shishobooks/shisho/pkg/plugins"
)

// TestMain lets this test binary act as the plugins' internal helper, which
// reads archives for the converters the scan tests load.
func TestMain(m *testing.M) {
	plugins.RunInternalHelper()
	os.Exit(m.Run())
}
