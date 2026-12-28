package uploads

import (
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
)

// Only a number makeFolder gives a folder is taken off its name: a year
// is the folder's own.
func TestNumberedAs(t *testing.T) {
	t.Parallel()
	book := &models.Book{Title: "Dune"}
	assert.Equal(t, "Dune", numberedAs("/lib/Dune (2)", book))
	assert.Equal(t, "Dune", numberedAs("/lib/Dune (999)", book))
	assert.Empty(t, numberedAs("/lib/Dune (1)", book))
	assert.Empty(t, numberedAs("/lib/Dune (2020)", book))
	assert.Empty(t, numberedAs("/lib/Dune (02)", book))
	assert.Empty(t, numberedAs("/lib/Messiah (2)", book))
}
