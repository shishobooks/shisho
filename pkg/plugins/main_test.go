package plugins

import (
	"os"
	"testing"
)

// TestMain lets this test binary act as the PKCS#12 decode helper, which
// decodePKCS12 starts as a child process of the running binary.
func TestMain(m *testing.M) {
	RunInternalHelper()
	os.Exit(m.Run())
}
