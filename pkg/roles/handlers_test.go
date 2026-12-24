package roles

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newRolesEcho(t *testing.T) *echo.Echo {
	t.Helper()

	e := echo.New()
	b, err := binder.New()
	require.NoError(t, err)
	e.Binder = b
	e.HTTPErrorHandler = errcodes.NewHandler().Handle
	return e
}

func TestHandlerList_ResponseUsesItemsKey(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	h := &handler{roleService: NewService(db)}

	e := newRolesEcho(t)
	req := httptest.NewRequest(http.MethodGet, "/roles", nil)
	rr := httptest.NewRecorder()
	c := e.NewContext(req, rr)

	require.NoError(t, h.list(c))
	assert.Equal(t, http.StatusOK, rr.Code)

	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &raw))

	_, hasItems := raw["items"]
	_, hasTotal := raw["total"]
	_, hasRoles := raw["roles"]
	assert.True(t, hasItems, "list response must use 'items' key")
	assert.True(t, hasTotal, "list response must have 'total' key")
	assert.False(t, hasRoles, "list response must NOT use 'roles' key")
	assert.Len(t, raw, 2, "list response must have exactly 'items' and 'total' keys")
}

func TestHandlerDelete_Returns204NoContent(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	h := &handler{roleService: NewService(db)}
	ctx := context.Background()

	role, err := h.roleService.Create(ctx, CreateOptions{Name: "deletable"})
	require.NoError(t, err)

	e := newRolesEcho(t)
	req := httptest.NewRequest(http.MethodDelete, "/roles/"+strconv.Itoa(role.ID), nil)
	rr := httptest.NewRecorder()
	c := e.NewContext(req, rr)
	c.SetPath("/roles/:id")
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(role.ID))

	require.NoError(t, h.delete(c))
	assert.Equal(t, http.StatusNoContent, rr.Code)
	assert.Empty(t, rr.Body.String(), "204 response must have an empty body")

	_, err = h.roleService.Retrieve(ctx, role.ID)
	require.Error(t, err, "role should be deleted")
}

// postRole sends body to the create handler, or to update when id is set.
func postRole(t *testing.T, h *handler, id int, body string) (*httptest.ResponseRecorder, error) {
	t.Helper()

	e := newRolesEcho(t)
	path := "/roles"
	if id != 0 {
		path += "/" + strconv.Itoa(id)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	c := e.NewContext(req, rr)
	if id == 0 {
		return rr, h.create(c)
	}
	c.SetPath("/roles/:id")
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(id))
	return rr, h.update(c)
}

// Surrounding spaces are trimmed, so a description of only spaces is none,
// and one past the limit is refused before it's stored. One at the limit is
// kept, so the validate tags and the constant the dialog reads agree.
func TestHandler_DescriptionIsTrimmedAndLimited(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	h := &handler{roleService: NewService(db)}

	rr, err := postRole(t, h, 0, `{"name":"Archivist","description":"  Tidies the shelves.  "}`)
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, rr.Code)
	var role models.Role
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &role))
	require.NotNil(t, role.Description)
	assert.Equal(t, "Tidies the shelves.", *role.Description)

	rr, err = postRole(t, h, role.ID, `{"description":"   "}`)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rr.Code)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &raw))
	assert.JSONEq(t, "null", string(raw["description"]), "a cleared description is sent as null")

	rr, err = postRole(t, h, role.ID, `{"description":"`+strings.Repeat("é", MaxRoleDescriptionLength)+`"}`)
	require.NoError(t, err, "the limit counts characters, not bytes")
	require.Equal(t, http.StatusOK, rr.Code)

	long := strings.Repeat("a", MaxRoleDescriptionLength+1)
	_, err = postRole(t, h, role.ID, `{"description":"`+long+`"}`)
	var codeErr *errcodes.Error
	require.ErrorAs(t, err, &codeErr)
	assert.Equal(t, http.StatusUnprocessableEntity, codeErr.HTTPCode)

	_, err = postRole(t, h, 0, `{"name":"Long","description":"`+long+`"}`)
	require.ErrorAs(t, err, &codeErr)
	assert.Equal(t, http.StatusUnprocessableEntity, codeErr.HTTPCode)
}

// An update that leaves permissions out keeps them, and one that sends none
// takes them all away.
func TestHandlerUpdate_PermissionsOmittedOrEmpty(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	h := &handler{roleService: NewService(db)}
	ctx := context.Background()

	role, err := h.roleService.Create(ctx, CreateOptions{Name: "Archivist", Permissions: []PermissionInput{
		{Resource: models.ResourceBooks, Operation: models.OperationRead},
	}})
	require.NoError(t, err)

	_, err = postRole(t, h, role.ID, `{"description":"Tidies the shelves."}`)
	require.NoError(t, err)
	kept, err := h.roleService.Retrieve(ctx, role.ID)
	require.NoError(t, err)
	assert.Len(t, kept.Permissions, 1)

	_, err = postRole(t, h, role.ID, `{"permissions":[]}`)
	require.NoError(t, err)
	cleared, err := h.roleService.Retrieve(ctx, role.ID)
	require.NoError(t, err)
	assert.Empty(t, cleared.Permissions)
	require.NotNil(t, cleared.Description)
	assert.Equal(t, "Tidies the shelves.", *cleared.Description, "leaving the description out keeps it")
}
