package lists

import (
	"context"
	"fmt"
	"testing"

	"github.com/shishobooks/shisho/pkg/delivery"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

func createTestUser(t *testing.T, db *bun.DB, username string) *models.User {
	t.Helper()
	user := &models.User{
		Username:     username,
		PasswordHash: "test",
		RoleID:       1,
		IsActive:     true,
	}
	_, err := db.NewInsert().Model(user).Exec(context.Background())
	require.NoError(t, err)
	return user
}

func createTestLibrary(t *testing.T, db *bun.DB, name string) *models.Library {
	t.Helper()
	library := &models.Library{
		Name:             name,
		CoverAspectRatio: "book",
	}
	_, err := db.NewInsert().Model(library).Exec(context.Background())
	require.NoError(t, err)
	return library
}

func createTestBook(t *testing.T, db *bun.DB, libraryID int, title string) *models.Book {
	t.Helper()
	book := &models.Book{
		LibraryID:    libraryID,
		Title:        title,
		TitleSource:  models.DataSourceFilepath,
		SortTitle:    title,
		AuthorSource: models.DataSourceFilepath,
		Filepath:     "/test/" + title + ".epub",
	}
	_, err := db.NewInsert().Model(book).Exec(context.Background())
	require.NoError(t, err)
	return book
}

func TestService_CreateList(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	user := createTestUser(t, db, "testuser")

	t.Run("creates unordered list with default sort", func(t *testing.T) {
		list, err := svc.CreateList(ctx, CreateListOptions{
			UserID:    user.ID,
			Name:      "My List",
			IsOrdered: false,
		})
		require.NoError(t, err)
		assert.Equal(t, "My List", list.Name)
		assert.Equal(t, user.ID, list.UserID)
		assert.False(t, list.IsOrdered)
		assert.Equal(t, models.ListSortAddedAtDesc, list.DefaultSort)
	})

	t.Run("creates ordered list with manual sort", func(t *testing.T) {
		list, err := svc.CreateList(ctx, CreateListOptions{
			UserID:    user.ID,
			Name:      "Ordered List",
			IsOrdered: true,
		})
		require.NoError(t, err)
		assert.True(t, list.IsOrdered)
		assert.Equal(t, models.ListSortManual, list.DefaultSort)
	})

	t.Run("creates list with description", func(t *testing.T) {
		desc := "A description for the list"
		list, err := svc.CreateList(ctx, CreateListOptions{
			UserID:      user.ID,
			Name:        "List With Desc",
			Description: &desc,
		})
		require.NoError(t, err)
		assert.NotNil(t, list.Description)
		assert.Equal(t, desc, *list.Description)
	})

	t.Run("creates list with custom default sort", func(t *testing.T) {
		list, err := svc.CreateList(ctx, CreateListOptions{
			UserID:      user.ID,
			Name:        "Custom Sort List",
			DefaultSort: models.ListSortTitleAsc,
		})
		require.NoError(t, err)
		assert.Equal(t, models.ListSortTitleAsc, list.DefaultSort)
	})
}

func TestService_ListListsWithTotal(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	user1 := createTestUser(t, db, "user1")
	user2 := createTestUser(t, db, "user2")

	// User1 creates two lists
	_, err := svc.CreateList(ctx, CreateListOptions{UserID: user1.ID, Name: "User1 List1"})
	require.NoError(t, err)
	_, err = svc.CreateList(ctx, CreateListOptions{UserID: user1.ID, Name: "User1 List2"})
	require.NoError(t, err)

	// User2 creates one list
	_, err = svc.CreateList(ctx, CreateListOptions{UserID: user2.ID, Name: "User2 List"})
	require.NoError(t, err)

	t.Run("returns only user's owned lists", func(t *testing.T) {
		lists, total, err := svc.ListListsWithTotal(ctx, ListListsOptions{UserID: user1.ID})
		require.NoError(t, err)
		assert.Equal(t, 2, total)
		assert.Len(t, lists, 2)
	})

	t.Run("includes shared lists", func(t *testing.T) {
		// Create a list owned by user2 and share with user1
		sharedList, err := svc.CreateList(ctx, CreateListOptions{UserID: user2.ID, Name: "Shared with User1"})
		require.NoError(t, err)

		_, err = svc.CreateShare(ctx, CreateShareOptions{
			ListID:         sharedList.ID,
			UserID:         user1.ID,
			Permission:     models.ListPermissionViewer,
			SharedByUserID: user2.ID,
		})
		require.NoError(t, err)

		lists, total, err := svc.ListListsWithTotal(ctx, ListListsOptions{UserID: user1.ID})
		require.NoError(t, err)
		// user1 should now see their 2 owned lists + 1 shared list
		assert.Equal(t, 3, total)
		assert.Len(t, lists, 3)
	})
}

func TestService_Pagination(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	user := createTestUser(t, db, "user1")

	// Create three lists
	_, err := svc.CreateList(ctx, CreateListOptions{UserID: user.ID, Name: "List A"})
	require.NoError(t, err)
	_, err = svc.CreateList(ctx, CreateListOptions{UserID: user.ID, Name: "List B"})
	require.NoError(t, err)
	_, err = svc.CreateList(ctx, CreateListOptions{UserID: user.ID, Name: "List C"})
	require.NoError(t, err)

	// Test without limit returns all lists
	lists, total, err := svc.ListListsWithTotal(ctx, ListListsOptions{UserID: user.ID})
	require.NoError(t, err)
	assert.Equal(t, 3, total)
	assert.Len(t, lists, 3)

	// With a limit, total still reflects all matching rows while the returned
	// page respects the limit. ListListsWithTotal counts then scans (it no
	// longer uses bun's concurrent ScanAndCount).
	limit := 1
	lists, total, err = svc.ListListsWithTotal(ctx, ListListsOptions{
		UserID: user.ID,
		Limit:  &limit,
	})
	require.NoError(t, err)
	assert.Equal(t, 3, total, "total should count all lists, ignoring the limit")
	assert.Len(t, lists, 1, "should return only 1 list with limit=1")

	// Limit + offset pages correctly while total still counts all rows.
	limit = 2
	offset := 1
	lists, total, err = svc.ListListsWithTotal(ctx, ListListsOptions{
		UserID: user.ID,
		Limit:  &limit,
		Offset: &offset,
	})
	require.NoError(t, err)
	assert.Equal(t, 3, total, "total should count all lists, ignoring limit/offset")
	assert.Len(t, lists, 2, "should return 2 lists with limit=2 offset=1")
}

func TestService_Permissions(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	owner := createTestUser(t, db, "owner")
	viewer := createTestUser(t, db, "viewer")
	editor := createTestUser(t, db, "editor")
	manager := createTestUser(t, db, "manager")
	outsider := createTestUser(t, db, "outsider")

	list, err := svc.CreateList(ctx, CreateListOptions{UserID: owner.ID, Name: "Test List"})
	require.NoError(t, err)

	// Create shares
	_, err = svc.CreateShare(ctx, CreateShareOptions{ListID: list.ID, UserID: viewer.ID, Permission: models.ListPermissionViewer, SharedByUserID: owner.ID})
	require.NoError(t, err)
	_, err = svc.CreateShare(ctx, CreateShareOptions{ListID: list.ID, UserID: editor.ID, Permission: models.ListPermissionEditor, SharedByUserID: owner.ID})
	require.NoError(t, err)
	_, err = svc.CreateShare(ctx, CreateShareOptions{ListID: list.ID, UserID: manager.ID, Permission: models.ListPermissionManager, SharedByUserID: owner.ID})
	require.NoError(t, err)

	t.Run("owner has all permissions", func(t *testing.T) {
		isOwner, err := svc.IsOwner(ctx, list.ID, owner.ID)
		require.NoError(t, err)
		canView, err := svc.CanView(ctx, list.ID, owner.ID)
		require.NoError(t, err)
		canEdit, err := svc.CanEdit(ctx, list.ID, owner.ID)
		require.NoError(t, err)
		canManage, err := svc.CanManage(ctx, list.ID, owner.ID)
		require.NoError(t, err)

		assert.True(t, isOwner)
		assert.True(t, canView)
		assert.True(t, canEdit)
		assert.True(t, canManage)
	})

	t.Run("viewer can only view", func(t *testing.T) {
		isOwner, err := svc.IsOwner(ctx, list.ID, viewer.ID)
		require.NoError(t, err)
		canView, err := svc.CanView(ctx, list.ID, viewer.ID)
		require.NoError(t, err)
		canEdit, err := svc.CanEdit(ctx, list.ID, viewer.ID)
		require.NoError(t, err)
		canManage, err := svc.CanManage(ctx, list.ID, viewer.ID)
		require.NoError(t, err)

		assert.False(t, isOwner)
		assert.True(t, canView)
		assert.False(t, canEdit)
		assert.False(t, canManage)
	})

	t.Run("editor can view and edit", func(t *testing.T) {
		isOwner, err := svc.IsOwner(ctx, list.ID, editor.ID)
		require.NoError(t, err)
		canView, err := svc.CanView(ctx, list.ID, editor.ID)
		require.NoError(t, err)
		canEdit, err := svc.CanEdit(ctx, list.ID, editor.ID)
		require.NoError(t, err)
		canManage, err := svc.CanManage(ctx, list.ID, editor.ID)
		require.NoError(t, err)

		assert.False(t, isOwner)
		assert.True(t, canView)
		assert.True(t, canEdit)
		assert.False(t, canManage)
	})

	t.Run("manager can view, edit, and manage", func(t *testing.T) {
		isOwner, err := svc.IsOwner(ctx, list.ID, manager.ID)
		require.NoError(t, err)
		canView, err := svc.CanView(ctx, list.ID, manager.ID)
		require.NoError(t, err)
		canEdit, err := svc.CanEdit(ctx, list.ID, manager.ID)
		require.NoError(t, err)
		canManage, err := svc.CanManage(ctx, list.ID, manager.ID)
		require.NoError(t, err)

		assert.False(t, isOwner)
		assert.True(t, canView)
		assert.True(t, canEdit)
		assert.True(t, canManage)
	})

	t.Run("outsider has no permissions", func(t *testing.T) {
		isOwner, err := svc.IsOwner(ctx, list.ID, outsider.ID)
		require.NoError(t, err)
		canView, err := svc.CanView(ctx, list.ID, outsider.ID)
		require.NoError(t, err)
		canEdit, err := svc.CanEdit(ctx, list.ID, outsider.ID)
		require.NoError(t, err)
		canManage, err := svc.CanManage(ctx, list.ID, outsider.ID)
		require.NoError(t, err)

		assert.False(t, isOwner)
		assert.False(t, canView)
		assert.False(t, canEdit)
		assert.False(t, canManage)
	})

	t.Run("non-existent list returns false for all permissions", func(t *testing.T) {
		nonExistentListID := 99999

		isOwner, err := svc.IsOwner(ctx, nonExistentListID, owner.ID)
		require.NoError(t, err)
		canView, err := svc.CanView(ctx, nonExistentListID, owner.ID)
		require.NoError(t, err)
		canEdit, err := svc.CanEdit(ctx, nonExistentListID, owner.ID)
		require.NoError(t, err)
		canManage, err := svc.CanManage(ctx, nonExistentListID, owner.ID)
		require.NoError(t, err)

		assert.False(t, isOwner)
		assert.False(t, canView)
		assert.False(t, canEdit)
		assert.False(t, canManage)
	})
}

func TestService_RetrieveList(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	user := createTestUser(t, db, "testuser")

	t.Run("retrieves existing list", func(t *testing.T) {
		created, err := svc.CreateList(ctx, CreateListOptions{
			UserID: user.ID,
			Name:   "Test List",
		})
		require.NoError(t, err)

		retrieved, err := svc.RetrieveList(ctx, RetrieveListOptions{ID: &created.ID})
		require.NoError(t, err)
		assert.Equal(t, created.ID, retrieved.ID)
		assert.Equal(t, "Test List", retrieved.Name)
		assert.NotNil(t, retrieved.User)
		assert.Equal(t, user.ID, retrieved.User.ID)
	})

	t.Run("returns not found for non-existent list", func(t *testing.T) {
		nonExistentID := 99999
		_, err := svc.RetrieveList(ctx, RetrieveListOptions{ID: &nonExistentID})
		assert.Error(t, err)
	})
}

func TestService_UpdateList(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	user := createTestUser(t, db, "testuser")

	list, err := svc.CreateList(ctx, CreateListOptions{
		UserID: user.ID,
		Name:   "Original Name",
	})
	require.NoError(t, err)

	t.Run("updates name", func(t *testing.T) {
		list.Name = "Updated Name"
		err := svc.UpdateList(ctx, list, UpdateListOptions{Columns: []string{"name"}})
		require.NoError(t, err)

		retrieved, err := svc.RetrieveList(ctx, RetrieveListOptions{ID: &list.ID})
		require.NoError(t, err)
		assert.Equal(t, "Updated Name", retrieved.Name)
	})

	t.Run("does nothing with empty columns", func(t *testing.T) {
		err := svc.UpdateList(ctx, list, UpdateListOptions{Columns: []string{}})
		require.NoError(t, err)
	})
}

func TestService_DeleteList(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	user := createTestUser(t, db, "testuser")

	list, err := svc.CreateList(ctx, CreateListOptions{
		UserID: user.ID,
		Name:   "To Be Deleted",
	})
	require.NoError(t, err)

	t.Run("deletes list", func(t *testing.T) {
		err := svc.DeleteList(ctx, list.ID)
		require.NoError(t, err)

		_, err = svc.RetrieveList(ctx, RetrieveListOptions{ID: &list.ID})
		assert.Error(t, err)
	})
}

func TestService_Shares(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	owner := createTestUser(t, db, "owner")
	sharedUser := createTestUser(t, db, "shared")

	list, err := svc.CreateList(ctx, CreateListOptions{
		UserID: owner.ID,
		Name:   "Shared List",
	})
	require.NoError(t, err)

	t.Run("creates share", func(t *testing.T) {
		share, err := svc.CreateShare(ctx, CreateShareOptions{
			ListID:         list.ID,
			UserID:         sharedUser.ID,
			Permission:     models.ListPermissionEditor,
			SharedByUserID: owner.ID,
		})
		require.NoError(t, err)
		assert.Equal(t, list.ID, share.ListID)
		assert.Equal(t, sharedUser.ID, share.UserID)
		assert.Equal(t, models.ListPermissionEditor, share.Permission)
		assert.NotNil(t, share.SharedByUserID)
		assert.Equal(t, owner.ID, *share.SharedByUserID)
	})

	t.Run("lists shares", func(t *testing.T) {
		shares, err := svc.ListShares(ctx, list.ID)
		require.NoError(t, err)
		assert.Len(t, shares, 1)
		assert.Equal(t, sharedUser.ID, shares[0].UserID)
	})

	t.Run("updates share permission", func(t *testing.T) {
		shares, err := svc.ListShares(ctx, list.ID)
		require.NoError(t, err)
		require.Len(t, shares, 1)

		err = svc.UpdateShare(ctx, shares[0].ID, models.ListPermissionManager)
		require.NoError(t, err)

		updatedShares, err := svc.ListShares(ctx, list.ID)
		require.NoError(t, err)
		assert.Equal(t, models.ListPermissionManager, updatedShares[0].Permission)
	})

	t.Run("deletes share", func(t *testing.T) {
		shares, err := svc.ListShares(ctx, list.ID)
		require.NoError(t, err)
		require.Len(t, shares, 1)

		err = svc.DeleteShare(ctx, shares[0].ID)
		require.NoError(t, err)

		sharesAfterDelete, err := svc.ListShares(ctx, list.ID)
		require.NoError(t, err)
		assert.Empty(t, sharesAfterDelete)
	})
}

func TestService_SwitchListOrdering(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	user := createTestUser(t, db, "testuser")
	library := createTestLibrary(t, db, "testlib")
	book1 := createTestBook(t, db, library.ID, "Book A")
	book2 := createTestBook(t, db, library.ID, "Book B")
	book3 := createTestBook(t, db, library.ID, "Book C")

	t.Run("switching from unordered to ordered populates sort_order", func(t *testing.T) {
		// Create an unordered list
		list, err := svc.CreateList(ctx, CreateListOptions{
			UserID:    user.ID,
			Name:      "Unordered To Ordered",
			IsOrdered: false,
		})
		require.NoError(t, err)
		assert.False(t, list.IsOrdered)
		assert.Equal(t, models.ListSortAddedAtDesc, list.DefaultSort)

		// Add books to the unordered list (sort_order should be NULL)
		err = svc.AddBooks(ctx, AddBooksOptions{
			ListID:        list.ID,
			BookIDs:       []int{book1.ID, book2.ID, book3.ID},
			AddedByUserID: user.ID,
		})
		require.NoError(t, err)

		// Verify books have NULL sort_order
		listBooks, err := svc.ListBooks(ctx, ListBooksOptions{ListID: list.ID, Sort: models.ListSortAddedAtDesc})
		require.NoError(t, err)
		require.Len(t, listBooks, 3)
		for _, lb := range listBooks {
			assert.Nil(t, lb.SortOrder, "unordered list books should have nil sort_order")
		}

		// Switch list to ordered
		list.IsOrdered = true
		err = svc.UpdateList(ctx, list, UpdateListOptions{Columns: []string{"is_ordered"}})
		require.NoError(t, err)

		// Reload list
		list, err = svc.RetrieveList(ctx, RetrieveListOptions{ID: &list.ID})
		require.NoError(t, err)
		assert.True(t, list.IsOrdered)

		// Verify sort_order is now populated for all books
		listBooks, err = svc.ListBooks(ctx, ListBooksOptions{ListID: list.ID, Sort: models.ListSortManual})
		require.NoError(t, err)
		require.Len(t, listBooks, 3)

		// Collect sort_order values (nil becomes 0 for testing)
		allNonNil := true
		sortOrders := make([]int, 0, 3)
		for _, lb := range listBooks {
			if lb.SortOrder == nil {
				allNonNil = false
				sortOrders = append(sortOrders, 0)
			} else {
				sortOrders = append(sortOrders, *lb.SortOrder)
			}
		}
		assert.True(t, allNonNil, "ordered list books should have non-nil sort_order")
		assert.Equal(t, []int{1, 2, 3}, sortOrders, "sort_order should be sequential starting from 1")
	})

	t.Run("switching from ordered to unordered clears sort_order", func(t *testing.T) {
		// Create an ordered list
		list, err := svc.CreateList(ctx, CreateListOptions{
			UserID:    user.ID,
			Name:      "Ordered To Unordered",
			IsOrdered: true,
		})
		require.NoError(t, err)
		assert.True(t, list.IsOrdered)
		assert.Equal(t, models.ListSortManual, list.DefaultSort)

		// Add books to the ordered list (sort_order should be populated)
		err = svc.AddBooks(ctx, AddBooksOptions{
			ListID:        list.ID,
			BookIDs:       []int{book1.ID, book2.ID, book3.ID},
			AddedByUserID: user.ID,
		})
		require.NoError(t, err)

		// Verify books have non-NULL sort_order
		listBooks, err := svc.ListBooks(ctx, ListBooksOptions{ListID: list.ID, Sort: models.ListSortManual})
		require.NoError(t, err)
		require.Len(t, listBooks, 3)
		for _, lb := range listBooks {
			assert.NotNil(t, lb.SortOrder, "ordered list books should have non-nil sort_order")
		}

		// Switch list to unordered
		list.IsOrdered = false
		err = svc.UpdateList(ctx, list, UpdateListOptions{Columns: []string{"is_ordered"}})
		require.NoError(t, err)

		// Reload list
		list, err = svc.RetrieveList(ctx, RetrieveListOptions{ID: &list.ID})
		require.NoError(t, err)
		assert.False(t, list.IsOrdered)

		// Verify sort_order is now NULL for all books
		listBooks, err = svc.ListBooks(ctx, ListBooksOptions{ListID: list.ID, Sort: models.ListSortAddedAtDesc})
		require.NoError(t, err)
		require.Len(t, listBooks, 3)
		for _, lb := range listBooks {
			assert.Nil(t, lb.SortOrder, "unordered list books should have nil sort_order")
		}
	})

	t.Run("switching to ordered auto-sets default_sort to manual", func(t *testing.T) {
		// Create an unordered list with a specific sort
		list, err := svc.CreateList(ctx, CreateListOptions{
			UserID:      user.ID,
			Name:        "Auto DefaultSort Ordered",
			IsOrdered:   false,
			DefaultSort: models.ListSortTitleAsc,
		})
		require.NoError(t, err)
		assert.Equal(t, models.ListSortTitleAsc, list.DefaultSort)

		// Switch to ordered (only updating is_ordered)
		list.IsOrdered = true
		err = svc.UpdateList(ctx, list, UpdateListOptions{Columns: []string{"is_ordered"}})
		require.NoError(t, err)

		// Reload and verify default_sort was auto-set to manual
		list, err = svc.RetrieveList(ctx, RetrieveListOptions{ID: &list.ID})
		require.NoError(t, err)
		assert.True(t, list.IsOrdered)
		assert.Equal(t, models.ListSortManual, list.DefaultSort, "switching to ordered should auto-set default_sort to manual")
	})

	t.Run("switching to unordered auto-sets default_sort to added_at_desc", func(t *testing.T) {
		// Create an ordered list
		list, err := svc.CreateList(ctx, CreateListOptions{
			UserID:    user.ID,
			Name:      "Auto DefaultSort Unordered",
			IsOrdered: true,
		})
		require.NoError(t, err)
		assert.Equal(t, models.ListSortManual, list.DefaultSort)

		// Switch to unordered (only updating is_ordered)
		list.IsOrdered = false
		err = svc.UpdateList(ctx, list, UpdateListOptions{Columns: []string{"is_ordered"}})
		require.NoError(t, err)

		// Reload and verify default_sort was auto-set to added_at_desc
		list, err = svc.RetrieveList(ctx, RetrieveListOptions{ID: &list.ID})
		require.NoError(t, err)
		assert.False(t, list.IsOrdered)
		assert.Equal(t, models.ListSortAddedAtDesc, list.DefaultSort, "switching to unordered should auto-set default_sort to added_at_desc")
	})
}

func TestService_ListBooks_SortByAuthor(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	user := createTestUser(t, db, "testuser")
	library := createTestLibrary(t, db, "testlib")

	// Create two books
	book1 := createTestBook(t, db, library.ID, "Book by Zebra")
	book2 := createTestBook(t, db, library.ID, "Book by Alice")

	// Create persons (authors)
	person1 := &models.Person{
		LibraryID:      library.ID,
		Name:           "Zebra Author",
		SortName:       "Author, Zebra",
		SortNameSource: "file",
	}
	_, err := db.NewInsert().Model(person1).Exec(ctx)
	require.NoError(t, err)

	person2 := &models.Person{
		LibraryID:      library.ID,
		Name:           "Alice Author",
		SortName:       "Author, Alice",
		SortNameSource: "file",
	}
	_, err = db.NewInsert().Model(person2).Exec(ctx)
	require.NoError(t, err)

	// Create author associations
	_, err = db.NewInsert().
		Model(&models.Author{}).
		Value("book_id", "?", book1.ID).
		Value("person_id", "?", person1.ID).
		Value("sort_order", "?", 0).
		Exec(ctx)
	require.NoError(t, err)

	_, err = db.NewInsert().
		Model(&models.Author{}).
		Value("book_id", "?", book2.ID).
		Value("person_id", "?", person2.ID).
		Value("sort_order", "?", 0).
		Exec(ctx)
	require.NoError(t, err)

	// Create a list and add books
	list, err := svc.CreateList(ctx, CreateListOptions{
		UserID: user.ID,
		Name:   "Author Sort Test",
	})
	require.NoError(t, err)

	err = svc.AddBooks(ctx, AddBooksOptions{
		ListID:        list.ID,
		BookIDs:       []int{book1.ID, book2.ID},
		AddedByUserID: user.ID,
	})
	require.NoError(t, err)

	t.Run("sorts by author ascending", func(t *testing.T) {
		listBooks, err := svc.ListBooks(ctx, ListBooksOptions{
			ListID: list.ID,
			Sort:   models.ListSortAuthorAsc,
		})
		require.NoError(t, err)
		require.Len(t, listBooks, 2)
		// Alice should come before Zebra
		assert.Equal(t, book2.ID, listBooks[0].BookID, "Alice's book should be first")
		assert.Equal(t, book1.ID, listBooks[1].BookID, "Zebra's book should be second")
	})

	t.Run("sorts by author descending", func(t *testing.T) {
		listBooks, err := svc.ListBooks(ctx, ListBooksOptions{
			ListID: list.ID,
			Sort:   models.ListSortAuthorDesc,
		})
		require.NoError(t, err)
		require.Len(t, listBooks, 2)
		// Zebra should come before Alice
		assert.Equal(t, book1.ID, listBooks[0].BookID, "Zebra's book should be first")
		assert.Equal(t, book2.ID, listBooks[1].BookID, "Alice's book should be second")
	})
}

func TestService_ListBooks_FileTypeAndSearchFilters(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	user := createTestUser(t, db, "testuser")
	library := createTestLibrary(t, db, "testlib")
	list, err := svc.CreateList(ctx, CreateListOptions{UserID: user.ID, Name: "Filters", DefaultSort: models.ListSortTitleAsc})
	require.NoError(t, err)

	var bookIDs []int
	for _, b := range []struct{ title, fileType, role string }{
		{"Moon Garden", models.FileTypeEPUB, models.FileRoleMain},
		{"Moon Comic", models.FileTypeCBZ, models.FileRoleMain},
		{"Sun Garden", models.FileTypeEPUB, models.FileRoleMain},
		// An EPUB supplement does not make a CBZ book an EPUB book.
		{"Moon Extras", models.FileTypeCBZ, models.FileRoleMain},
	} {
		book := createTestBook(t, db, library.ID, b.title)
		_, err := db.NewInsert().Model(&models.File{
			LibraryID: library.ID, BookID: book.ID, FileType: b.fileType, FileRole: b.role,
			Filepath: "/test/" + b.title + "." + b.fileType, FilesizeBytes: 1,
		}).Exec(ctx)
		require.NoError(t, err)
		if b.title == "Moon Extras" {
			_, err = db.NewInsert().Model(&models.File{
				LibraryID: library.ID, BookID: book.ID, FileType: models.FileTypeEPUB, FileRole: models.FileRoleSupplement,
				Filepath: "/test/Moon Extras/extra.epub", FilesizeBytes: 1,
			}).Exec(ctx)
			require.NoError(t, err)
		}
		require.NoError(t, search.NewService(db).ReindexBookByID(ctx, book.ID))
		bookIDs = append(bookIDs, book.ID)
	}
	require.NoError(t, svc.AddBooks(ctx, AddBooksOptions{ListID: list.ID, BookIDs: bookIDs, AddedByUserID: user.ID}))

	titles := func(opts ListBooksOptions) []string {
		t.Helper()
		opts.ListID = list.ID
		opts.Sort = models.ListSortTitleAsc
		listBooks, total, err := svc.ListBooksWithTotal(ctx, opts)
		require.NoError(t, err)
		var result []string
		for _, lb := range listBooks {
			result = append(result, lb.Book.Title)
		}
		assert.Len(t, result, total)
		return result
	}

	assert.Equal(t, []string{"Moon Garden", "Sun Garden"}, titles(ListBooksOptions{MainFileRules: delivery.AsItself(models.FileTypeEPUB)}))
	assert.Equal(t, []string{"Moon Comic", "Moon Extras", "Moon Garden"}, titles(ListBooksOptions{Search: "moon"}))
	assert.Equal(t, []string{"Moon Garden"}, titles(ListBooksOptions{Search: "moon", MainFileRules: delivery.AsItself(models.FileTypeEPUB)}))
	assert.Len(t, titles(ListBooksOptions{}), 4)
}

// Books added in one call share an added_at, so the list's sorts break ties
// by list membership id to keep offset paging from repeating or skipping a
// book.
func TestService_ListBooks_PagesWithoutRepeatsOnTies(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	user := createTestUser(t, db, "testuser")
	library := createTestLibrary(t, db, "testlib")
	list, err := svc.CreateList(ctx, CreateListOptions{UserID: user.ID, Name: "Ties"})
	require.NoError(t, err)

	var bookIDs []int
	for i := range 7 {
		bookIDs = append(bookIDs, createTestBook(t, db, library.ID, fmt.Sprintf("Same Title %d", i)).ID)
	}
	require.NoError(t, svc.AddBooks(ctx, AddBooksOptions{ListID: list.ID, BookIDs: bookIDs, AddedByUserID: user.ID}))
	_, err = db.NewUpdate().Model((*models.Book)(nil)).Set("sort_title = ?", "Same").Where("library_id = ?", library.ID).Exec(ctx)
	require.NoError(t, err)

	for _, sort := range []string{models.ListSortAddedAtDesc, models.ListSortAddedAtAsc, models.ListSortTitleAsc, models.ListSortTitleDesc} {
		seen := map[int]bool{}
		for offset := 0; offset < len(bookIDs); offset += 2 {
			limit := 2
			page, err := svc.ListBooks(ctx, ListBooksOptions{ListID: list.ID, Sort: sort, Limit: &limit, Offset: &offset})
			require.NoError(t, err)
			for _, lb := range page {
				assert.False(t, seen[lb.BookID], "%s repeated book %d", sort, lb.BookID)
				seen[lb.BookID] = true
			}
		}
		assert.Len(t, seen, len(bookIDs), sort)
	}
}

// A List sorted by title reads the numbers in sort titles by value.
func TestService_ListBooks_SortByTitleReadsNumbersByValue(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	user := createTestUser(t, db, "reader")
	library := createTestLibrary(t, db, "testlib")
	v10 := createTestBook(t, db, library.ID, "Saga v10")
	v2 := createTestBook(t, db, library.ID, "Saga v2")
	v1 := createTestBook(t, db, library.ID, "Saga v1")
	list, err := svc.CreateList(ctx, CreateListOptions{UserID: user.ID, Name: "Saga"})
	require.NoError(t, err)
	require.NoError(t, svc.AddBooks(ctx, AddBooksOptions{ListID: list.ID, BookIDs: []int{v10.ID, v2.ID, v1.ID}, AddedByUserID: user.ID}))

	for sort, want := range map[string][]int{
		models.ListSortTitleAsc:  {v1.ID, v2.ID, v10.ID},
		models.ListSortTitleDesc: {v10.ID, v2.ID, v1.ID},
	} {
		listBooks, err := svc.ListBooks(ctx, ListBooksOptions{ListID: list.ID, Sort: sort})
		require.NoError(t, err)
		got := make([]int, len(listBooks))
		for i, lb := range listBooks {
			got[i] = lb.BookID
		}
		assert.Equal(t, want, got, sort)
	}
}
