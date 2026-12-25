package uploads_test

import (
	"os"
	"testing"

	"github.com/shishobooks/shisho/pkg/plugins"
)

// TestMain lets this test binary act as the plugins' internal helper, which
// reads archives for the converters the upload tests load.
func TestMain(m *testing.M) {
	plugins.RunInternalHelper()
	os.Exit(m.Run())
}
