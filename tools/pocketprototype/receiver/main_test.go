package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVisits(t *testing.T) {
	t.Parallel()
	r := newReceiver(true)
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/probe/ffffffff/37", http.StatusServiceUnavailable},
		{"/probe/ffffffff/37", http.StatusNoContent},
		{"/probe/ffffffff/37", http.StatusNoContent},
		{"/probe/00000002/37", http.StatusNoContent},
		{"/probe/123/37", http.StatusNotFound},
		{"/probe/ffffffff/38", http.StatusNotFound},
		{"/probe/secrets!/37", http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, tc.path, nil))
		require.Equal(t, tc.status, rec.Code)
	}
	require.Len(t, r.seen, 2)
}
