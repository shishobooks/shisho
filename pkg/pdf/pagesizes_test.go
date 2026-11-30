package pdf_test

import (
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/pdf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPageSizes(t *testing.T) {
	t.Parallel()
	path := testgen.GeneratePDF(t, t.TempDir(), "book.pdf", testgen.PDFOptions{PageCount: 3, WidePages: []int{1}})

	sizes, err := pdf.PageSizes(path)
	require.NoError(t, err)
	assert.Equal(t, []pdf.PageSize{{Width: 612, Height: 792}, {Width: 1224, Height: 792}, {Width: 612, Height: 792}}, sizes)
}
