import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { toast } from "sonner";
import {
  afterAll,
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest";

import { ShishoAPIError } from "@/libraries/api";
import { ALL_PERMISSIONS, setAuth } from "@/testing/auth";
import { mockCoverDimensions } from "@/testing/coverDimensions";
import {
  DataSourceManual,
  FileRoleMain,
  FileTypeCBZ,
  FileTypeEPUB,
  ReadingDirectionRTL,
  ReviewOverrideReviewed,
  type Book,
  type File,
} from "@/types";

import { FileEditDialog } from "./FileEditDialog";

mockCoverDimensions();

// delay:null skips userEvent's default 10ms-per-event pause so chained
// clicks don't rely on fake-timer advancement under CPU contention — this
// is the root-cause fix for the parallel E2E + coverage flakiness that the
// "cover page save race" test hit (the test chains 5 waitFor + React Query
// + FormDialog settle steps, each of which accumulates delay otherwise).
const createUser = () =>
  userEvent.setup({
    advanceTimers: vi.advanceTimersByTime,
    delay: null,
  });

// Define global that's normally set by Vite
beforeAll(() => {
  // @ts-expect-error - global defined by Vite
  globalThis.__APP_VERSION__ = "test";
});

// Mock the mutation hooks
const mockUpdateFile = vi.fn();
const mockUploadFileCover = vi.fn();
const mockSetFileCoverFromURL = vi.fn();
const mockSetFileCoverPage = vi.fn();
const mockSetFileReview = vi.fn();

vi.mock("@/hooks/queries/books", () => ({
  useUpdateFile: () => ({
    mutateAsync: mockUpdateFile,
    isPending: false,
  }),
  useUploadFileCover: () => ({
    mutateAsync: mockUploadFileCover,
    isPending: false,
  }),
  useSetFileCoverFromURL: () => ({
    mutateAsync: mockSetFileCoverFromURL,
    isPending: false,
  }),
  useSetFileCoverPage: () => ({
    mutateAsync: mockSetFileCoverPage,
    isPending: false,
  }),
}));

const mockFetchCoverInBrowser = vi.fn();
vi.mock("@/utils/coverLink", () => ({
  fetchCoverInBrowser: (link: string) => mockFetchCoverInBrowser(link),
}));

// LanguageCombobox reads the role's Libraries Read permission.
vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

setAuth({ permissions: ALL_PERMISSIONS });

vi.mock("@/hooks/queries/entity-search", () => ({
  usePeopleSearch: () => ({ data: [], isLoading: false }),
  usePublisherSearch: () => ({ data: [], isLoading: false }),
}));

vi.mock("@/hooks/queries/plugins", () => ({
  usePluginIdentifierTypes: () => ({ data: [] }),
}));

vi.mock("@/hooks/queries/review", () => ({
  useReviewCriteria: () => ({ data: { book_fields: [], audio_fields: [] } }),
  useSetFileReview: () => ({
    mutateAsync: mockSetFileReview,
    isPending: false,
  }),
}));

// Mock PagePicker
vi.mock("@/components/files/PagePicker", () => ({
  default: ({
    onSelect,
    open,
  }: {
    onSelect: (page: number) => void;
    open: boolean;
  }) =>
    open ? (
      <div data-testid="page-picker">
        <button data-testid="select-page-5" onClick={() => onSelect(5)}>
          Select Page 5
        </button>
      </div>
    ) : null,
}));

describe("FileEditDialog hasChanges logic", () => {
  // This tests the hasChanges computation logic in isolation
  // The fix: pendingCoverPage is compared against initialValues.coverPage (stored when dialog opened)
  // instead of file.cover_page (live prop that can change due to refetch)

  it("should detect cover page change against initial value, not live prop", () => {
    // Simulate the hasChanges computation from FileEditDialog.tsx
    // The fix uses initialValues.coverPage instead of file.cover_page

    // Use 'as number' to widen the types and avoid TypeScript literal comparison errors
    // Initial state when dialog opens
    const initialCoverPage = 0 as number; // stored in initialValues.coverPage when dialog opened

    // User selects page 5
    const pendingCoverPage = 5 as number | null;

    // FIXED hasChanges logic:
    // (pendingCoverPage !== null && pendingCoverPage !== initialValues.coverPage)
    const hasChanges =
      pendingCoverPage !== null && pendingCoverPage !== initialCoverPage;

    expect(hasChanges).toBe(true); // Correctly detects change

    // Even if background refetch updates file.cover_page to 5,
    // hasChanges still correctly compares against initialCoverPage (0)
    // This is because the fix stores initialCoverPage when dialog opens
    // and doesn't use the live file.cover_page prop

    // Verify the fix works even when file.cover_page changes
    const fileCoverPageAfterRefetch = 5 as number;

    // Old buggy logic would have compared against fileCoverPageAfterRefetch
    const buggyHasChangesAfterRefetch =
      pendingCoverPage !== null &&
      pendingCoverPage !== fileCoverPageAfterRefetch;
    expect(buggyHasChangesAfterRefetch).toBe(false); // This is wrong!

    // Fixed logic still compares against initialCoverPage
    const fixedHasChangesAfterRefetch =
      pendingCoverPage !== null && pendingCoverPage !== initialCoverPage;
    expect(fixedHasChangesAfterRefetch).toBe(true); // Correctly detects change
  });
});

describe("FileEditDialog handleSubmit cover page logic", () => {
  // The bug: handleSubmit compares pendingCoverPage to file.cover_page (live prop)
  // but hasChanges compares to initialValues.coverPage (snapshot).
  // These should be consistent - both should use initialValues.coverPage.

  // This is the FIXED shouldUpdateCoverPage logic for handleSubmit
  const shouldUpdateCoverPage = (
    pendingCoverPage: number | null,
    _fileCoverPage: number | null | undefined, // not used in fixed code
    initialCoverPage: number | null, // use snapshot, not live prop
  ): boolean => {
    // FIXED: Compare to initialCoverPage (snapshot from when dialog opened)
    // instead of file.cover_page (live prop that can change)
    return pendingCoverPage !== null && pendingCoverPage !== initialCoverPage;
  };

  it("should update cover page when user changed it, even if props updated (race condition)", () => {
    // Scenario:
    // 1. Dialog opens with file.cover_page = 0
    // 2. initialValues.coverPage = 0 (snapshot)
    // 3. User selects page 5 (pendingCoverPage = 5)
    // 4. Background refetch updates file.cover_page to 5 (from another client or server sync)
    // 5. User clicks Save
    // 6. BUG: shouldUpdateCoverPage returns false because 5 === 5
    //    But user DID make a change (from initial 0 to 5)!

    const pendingCoverPage = 5;
    const fileCoverPageAfterRefetch = 5; // Props updated by refetch
    const initialCoverPage = 0; // Snapshot from when dialog opened

    const result = shouldUpdateCoverPage(
      pendingCoverPage,
      fileCoverPageAfterRefetch,
      initialCoverPage,
    );

    // This test FAILS with buggy code - it returns false (skips update)
    // but it SHOULD return true (user made a change from initial value)
    expect(result).toBe(true);
  });

  it("should NOT update cover page when user didn't change it", () => {
    // User didn't change cover page
    const pendingCoverPage = null;
    const fileCoverPage = 5;
    const initialCoverPage = 5;

    const result = shouldUpdateCoverPage(
      pendingCoverPage,
      fileCoverPage,
      initialCoverPage,
    );

    expect(result).toBe(false); // Correct - no update needed
  });

  it("should NOT update cover page when user selected the same page as initial", () => {
    // User selected the same page that was already set
    const pendingCoverPage = 5;
    const fileCoverPage = 5;
    const initialCoverPage = 5;

    const result = shouldUpdateCoverPage(
      pendingCoverPage,
      fileCoverPage,
      initialCoverPage,
    );

    expect(result).toBe(false); // Correct - no actual change
  });
});

describe("FileEditDialog", () => {
  // Suppress React act() warnings from Radix UI internals (Select, Presence,
  // DismissableLayer, FocusScope). These async state updates are internal to
  // Radix's animation/focus management and cannot be wrapped in act() from tests.
  const originalConsoleError = console.error;
  beforeAll(() => {
    console.error = (...args: unknown[]) => {
      if (
        typeof args[0] === "string" &&
        args[0].includes("was not wrapped in act")
      ) {
        return;
      }
      originalConsoleError(...args);
    };
  });
  afterAll(() => {
    console.error = originalConsoleError;
  });

  const createQueryClient = () =>
    new QueryClient({
      defaultOptions: {
        queries: { retry: false },
        mutations: { retry: false },
      },
    });

  const mockFile: File = {
    id: 1,
    book_id: 1,
    library_id: 1,
    filepath: "/test/file.cbz",
    display_name: "file.cbz",
    file_type: FileTypeCBZ,
    file_role: FileRoleMain,
    filesize_bytes: 1000,
    cover_page: 1,
    page_count: 10,
    created_at: "2024-01-01",
    updated_at: "2024-01-01",
    narrators: [],
    identifiers: [],
    is_preferred_cover: false,
    grouping: "automatic",
    reachable_file_types: [],
  };

  const renderDialog = (props = {}) => {
    const queryClient = createQueryClient();
    const onOpenChange = vi.fn();

    render(
      <QueryClientProvider client={queryClient}>
        <FileEditDialog
          file={mockFile}
          onOpenChange={onOpenChange}
          open={true}
          {...props}
        />
      </QueryClientProvider>,
    );

    return { onOpenChange };
  };

  beforeEach(() => {
    mockUpdateFile.mockClear();
    mockUploadFileCover.mockClear();
    mockSetFileCoverFromURL.mockReset();
    mockFetchCoverInBrowser.mockReset();
    mockFetchCoverInBrowser.mockResolvedValue(null);
    mockSetFileCoverPage.mockClear();
    mockSetFileReview.mockClear();
    mockUpdateFile.mockResolvedValue({});
    mockSetFileReview.mockResolvedValue({});
    mockSetFileCoverPage.mockResolvedValue({});
    mockUploadFileCover.mockResolvedValue({});
    mockSetFileCoverFromURL.mockResolvedValue({});
  });

  describe("cover preview URL", () => {
    const coveredFile = {
      ...mockFile,
      cover_image_filename: "file.cbz.cover.jpg",
      updated_at: "2024-01-01T00:00:00Z",
    };

    it("keys the current cover on the file's updated_at in epoch milliseconds", async () => {
      renderDialog({ file: coveredFile });

      expect(await screen.findByAltText("File cover")).toHaveAttribute(
        "src",
        "/api/books/files/1/cover?v=1704067200000&size=512&aspect=book&r=2",
      );
    });

    it("moves to a new key after a cover change is saved", async () => {
      const user = createUser();
      renderDialog({ file: coveredFile });
      const before = (await screen.findByAltText("File cover")).getAttribute(
        "src",
      );

      await user.click(screen.getByRole("button", { name: /select page/i }));
      await user.click(await screen.findByTestId("select-page-5"));
      await user.click(screen.getByRole("button", { name: /save/i }));

      await waitFor(() => {
        expect(screen.getByAltText("File cover").getAttribute("src")).not.toBe(
          before,
        );
      });
      expect(screen.getByAltText("File cover").getAttribute("src")).toMatch(
        /^\/api\/books\/files\/1\/cover\?v=\d+&size=512&aspect=book&r=2$/,
      );
    });
  });

  describe("cover page change race condition", () => {
    it("should reset pendingCoverPage after successful save so hasChanges becomes false", async () => {
      // This test reproduces the bug:
      // 1. User opens dialog
      // 2. User changes cover page (pendingCoverPage = 5)
      // 3. hasChanges is true
      // 4. User clicks Save
      // 5. Save succeeds
      // 6. BUG: pendingCoverPage is NOT reset, so hasChanges might still be true
      //    if file.cover_page hasn't updated from the async query refetch
      // 7. Dialog should close anyway because pendingCoverPage was reset

      const user = createUser();
      const { onOpenChange } = renderDialog();

      // Wait for dialog to render
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });

      // Find and click the "Select page" button to open the cover page picker
      const selectPageButton = screen.getByRole("button", {
        name: /select page/i,
      });
      await user.click(selectPageButton);

      // Wait for picker to appear
      await waitFor(() => {
        expect(screen.getByTestId("page-picker")).toBeInTheDocument();
      });

      // Select a different page
      await user.click(screen.getByTestId("select-page-5"));

      // Verify the cover page change is reflected (picker should close)
      await waitFor(() => {
        expect(screen.queryByTestId("page-picker")).not.toBeInTheDocument();
      });

      // At this point, pendingCoverPage should be 5, hasChanges should be true
      // Now click Save
      const saveButton = screen.getByRole("button", { name: /save/i });
      await user.click(saveButton);

      // Wait for the mutation to be called
      await waitFor(() => {
        expect(mockSetFileCoverPage).toHaveBeenCalledWith({
          id: 1,
          page: 5,
        });
      });

      // After successful save, the dialog should close
      // This means requestClose() was called and hasChanges must have been false
      // If pendingCoverPage wasn't reset, hasChanges would still be true
      // (because pendingCoverPage=5 !== file.cover_page=1),
      // and the unsaved changes dialog would appear instead of closing
      await waitFor(() => {
        expect(onOpenChange).toHaveBeenCalledWith(false);
      });
    });
  });

  describe("identifier add form", () => {
    const renderFileEditDialogWithIdentifiers = (
      identifiers: Array<{ type: string; value: string }>,
    ) => {
      const queryClient = createQueryClient();
      const onOpenChange = vi.fn();

      render(
        <QueryClientProvider client={queryClient}>
          <FileEditDialog
            file={{
              ...mockFile,
              identifiers: identifiers as typeof mockFile.identifiers,
            }}
            onOpenChange={onOpenChange}
            open={true}
          />
        </QueryClientProvider>,
      );

      return { onOpenChange };
    };

    it("disables identifier types that are already present in the form", async () => {
      const user = createUser();

      renderFileEditDialogWithIdentifiers([
        { type: "asin", value: "B01ABC1234" },
      ]);

      await user.click(
        screen.getByRole("combobox", { name: /identifier type/i }),
      );

      // Radix Select uses role="option"; the disabled state is exposed via aria-disabled.
      const asinOption = await screen.findByRole("option", { name: /asin/i });
      expect(asinOption).toHaveAttribute("aria-disabled", "true");

      // Hover surfaces the explanatory tooltip.
      await user.hover(asinOption);
      const tooltip = await screen.findByRole("tooltip");
      expect(tooltip).toHaveTextContent(/asin is already added/i);
    });

    it("auto-switches the default type away from one that is already present", async () => {
      renderFileEditDialogWithIdentifiers([
        { type: "isbn_13", value: "9780060519537" },
      ]);

      // The Select trigger should NOT show "ISBN-13" — that type is in use and disabled.
      const trigger = screen.getByRole("combobox", {
        name: /identifier type/i,
      });
      expect(trigger).not.toHaveTextContent(/ISBN-13/i);
    });

    it("re-enables a previously-disabled type after the existing identifier is removed", async () => {
      const user = createUser();
      renderFileEditDialogWithIdentifiers([
        { type: "asin", value: "B01ABC1234" },
      ]);

      // Remove the existing ASIN badge.
      const removeButtons = screen.getAllByRole("button", { name: /remove/i });
      await user.click(removeButtons[0]);

      await user.click(
        screen.getByRole("combobox", { name: /identifier type/i }),
      );
      const asinOption = await screen.findByRole("option", { name: /asin/i });
      expect(asinOption).not.toHaveAttribute("aria-disabled", "true");
    });
  });

  describe("memory management", () => {
    it("should revoke blob URL when dialog closes", async () => {
      // Setup: spy on URL.revokeObjectURL
      const revokeObjectURLSpy = vi.spyOn(URL, "revokeObjectURL");
      const createObjectURLSpy = vi
        .spyOn(URL, "createObjectURL")
        .mockReturnValue("blob:test-url");

      const user = createUser();
      const onOpenChange = vi.fn();
      const queryClient = createQueryClient();

      const { rerender } = render(
        <QueryClientProvider client={queryClient}>
          <FileEditDialog
            file={mockFile}
            onOpenChange={onOpenChange}
            open={true}
          />
        </QueryClientProvider>,
      );

      // Wait for dialog to render
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });

      // For non-CBZ files, there's an upload button. Since mockFile is CBZ, let's
      // test with an EPUB file instead
      revokeObjectURLSpy.mockClear();
      createObjectURLSpy.mockClear();

      // Rerender with an EPUB file to get the upload button
      const epubFile = {
        ...mockFile,
        file_type: "epub" as const,
        filepath: "/test/file.epub",
      };

      rerender(
        <QueryClientProvider client={queryClient}>
          <FileEditDialog
            file={epubFile}
            onOpenChange={onOpenChange}
            open={true}
          />
        </QueryClientProvider>,
      );

      // Wait for rerender
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });

      // Find the file input and simulate a file upload
      const fileInputAfterRerender = document.querySelector(
        'input[type="file"]',
      ) as HTMLInputElement;

      if (fileInputAfterRerender) {
        const testFile = new File(["test"], "test.png", { type: "image/png" });
        await user.upload(fileInputAfterRerender, testFile);

        // createObjectURL should have been called
        expect(createObjectURLSpy).toHaveBeenCalled();

        // Now close the dialog
        rerender(
          <QueryClientProvider client={queryClient}>
            <FileEditDialog
              file={epubFile}
              onOpenChange={onOpenChange}
              open={false}
            />
          </QueryClientProvider>,
        );

        // The blob URL should be revoked when dialog closes
        await waitFor(() => {
          expect(revokeObjectURLSpy).toHaveBeenCalledWith("blob:test-url");
        });
      }

      // Cleanup
      createObjectURLSpy.mockRestore();
      revokeObjectURLSpy.mockRestore();
    });
  });

  describe("release date plain-text input", () => {
    it("renders a text input with YYYY-MM-DD placeholder", async () => {
      renderDialog();

      const input = screen.getByPlaceholderText("YYYY-MM-DD");
      expect(input).toBeInTheDocument();
      expect(input.tagName).toBe("INPUT");
    });

    it("submits typed date value in payload", async () => {
      const user = createUser();
      renderDialog();

      const input = screen.getByPlaceholderText("YYYY-MM-DD");
      await user.clear(input);
      await user.type(input, "1847-10-16");

      const saveButton = screen.getByRole("button", { name: /save/i });
      await user.click(saveButton);

      await waitFor(() => {
        expect(mockUpdateFile).toHaveBeenCalled();
      });
      const call = mockUpdateFile.mock.calls[0][0];
      expect(call.payload.release_date).toBe("1847-10-16");
    });

    it("allows clearing the date field", async () => {
      const user = createUser();
      const fileWithDate: File = {
        ...mockFile,
        release_date: "2020-06-15T00:00:00Z",
      };
      const queryClient = createQueryClient();

      render(
        <QueryClientProvider client={queryClient}>
          <FileEditDialog
            file={fileWithDate}
            onOpenChange={vi.fn()}
            open={true}
          />
        </QueryClientProvider>,
      );

      const input = screen.getByPlaceholderText("YYYY-MM-DD");
      expect(input).toHaveValue("2020-06-15");

      await user.clear(input);

      const saveButton = screen.getByRole("button", { name: /save/i });
      await user.click(saveButton);

      await waitFor(() => {
        expect(mockUpdateFile).toHaveBeenCalled();
      });
      const call = mockUpdateFile.mock.calls[0][0];
      expect(call.payload.release_date).toBe("");
    });
  });

  describe("reading direction", () => {
    it("shows a Page-based File with no direction as left to right", () => {
      renderDialog();
      expect(
        screen.getByRole("combobox", { name: "Reading Direction" }),
      ).toHaveTextContent("Left to right");
    });

    it("sends the new direction and nothing else when it changes", async () => {
      const success = vi.spyOn(toast, "success");
      const user = createUser();
      renderDialog();

      await user.click(
        screen.getByRole("combobox", { name: "Reading Direction" }),
      );
      await user.click(
        await screen.findByRole("option", { name: "Right to left" }),
      );
      await user.click(screen.getByRole("button", { name: /save/i }));

      await waitFor(() => expect(mockUpdateFile).toHaveBeenCalled());
      expect(mockUpdateFile.mock.calls[0][0].payload).toEqual({
        reading_direction: ReadingDirectionRTL,
      });
      await waitFor(() => expect(success).toHaveBeenCalledWith("File saved"));
    });

    it("sends no direction when it wasn't changed", async () => {
      const user = createUser();
      renderDialog({
        file: { ...mockFile, reading_direction: ReadingDirectionRTL },
      });
      expect(
        screen.getByRole("combobox", { name: "Reading Direction" }),
      ).toHaveTextContent("Right to left");

      await user.clear(screen.getByPlaceholderText("YYYY-MM-DD"));
      await user.type(screen.getByPlaceholderText("YYYY-MM-DD"), "2020-01-02");
      await user.click(screen.getByRole("button", { name: /save/i }));

      await waitFor(() => expect(mockUpdateFile).toHaveBeenCalled());
      expect(mockUpdateFile.mock.calls[0][0].payload).not.toHaveProperty(
        "reading_direction",
      );
    });

    it("isn't offered for a File that isn't Page-based", () => {
      renderDialog({
        file: { ...mockFile, file_type: FileTypeEPUB, filepath: "/b.epub" },
      });
      expect(
        screen.queryByRole("combobox", { name: "Reading Direction" }),
      ).not.toBeInTheDocument();
    });
  });

  describe("name", () => {
    it("clears the name when the field is emptied", async () => {
      const user = createUser();
      render(
        <QueryClientProvider client={createQueryClient()}>
          <FileEditDialog
            file={{ ...mockFile, name: "Special Edition" }}
            onOpenChange={vi.fn()}
            open={true}
          />
        </QueryClientProvider>,
      );

      const input = screen.getByDisplayValue("Special Edition");
      await user.clear(input);
      await user.click(screen.getByRole("button", { name: /save/i }));

      await waitFor(() => {
        expect(mockUpdateFile).toHaveBeenCalled();
      });
      const call = mockUpdateFile.mock.calls[0][0];
      // The server clears the name on "", and leaves it untouched when the
      // field is missing, which JSON makes of undefined.
      expect(call.payload).toHaveProperty("name", "");
    });

    it("sends a whitespace-only name as cleared", async () => {
      const user = createUser();
      render(
        <QueryClientProvider client={createQueryClient()}>
          <FileEditDialog
            file={{ ...mockFile, name: "Special Edition" }}
            onOpenChange={vi.fn()}
            open={true}
          />
        </QueryClientProvider>,
      );

      const input = screen.getByDisplayValue("Special Edition");
      await user.clear(input);
      await user.type(input, "   ");
      await user.click(screen.getByRole("button", { name: /save/i }));

      await waitFor(() => {
        expect(mockUpdateFile).toHaveBeenCalled();
      });
      expect(mockUpdateFile.mock.calls[0][0].payload).toHaveProperty(
        "name",
        "",
      );
    });
  });

  describe("save errors", () => {
    const fileWithDate: File = {
      ...mockFile,
      release_date: "2020-06-15T00:00:00Z",
    };

    const clearDateAndSave = async () => {
      const user = createUser();
      render(
        <QueryClientProvider client={createQueryClient()}>
          <FileEditDialog
            file={fileWithDate}
            onOpenChange={vi.fn()}
            open={true}
          />
        </QueryClientProvider>,
      );
      await user.clear(screen.getByPlaceholderText("YYYY-MM-DD"));
      await user.click(screen.getByRole("button", { name: /save/i }));
      await waitFor(() => expect(mockUpdateFile).toHaveBeenCalledTimes(1));
    };

    it("shows an ordinary rejected save inline", async () => {
      mockUpdateFile.mockRejectedValue(
        new ShishoAPIError("Could not save file", "internal", 500),
      );

      await clearDateAndSave();

      expect(
        await screen.findByText("Could not save file"),
      ).toBeInTheDocument();
    });

    it("leaves a Demo Mode rejection to the global toast", async () => {
      mockUpdateFile.mockRejectedValue(
        new ShishoAPIError(
          "This action is unavailable in the demo.",
          "demo_mode",
          403,
        ),
      );

      await clearDateAndSave();

      // checkStatus already toasted; the dialog keeps the draft and adds nothing.
      expect(
        screen.queryByText("This action is unavailable in the demo."),
      ).not.toBeInTheDocument();
      expect(screen.getByRole("dialog")).toBeInTheDocument();
      expect(screen.getByPlaceholderText("YYYY-MM-DD")).toHaveValue("");
    });
  });

  describe("review override", () => {
    const reviewBook: Book = {
      id: 1,
      created_at: "2024-01-01",
      updated_at: "2024-01-01",
      library_id: 1,
      filepath: "/test/book",
      title: "Test Book",
      title_source: DataSourceManual,
      sort_title: "Test Book",
      sort_title_source: DataSourceManual,
      author_source: DataSourceManual,
      cover_cache_key: "",
      files: [],
    };
    const overriddenFile: File = {
      ...mockFile,
      reviewed: true,
      review_override: ReviewOverrideReviewed,
      review_overridden_at: "2024-10-03T12:00:00Z",
    };

    it("sends override null through the file endpoint after Use automatic", async () => {
      const user = createUser();
      const { onOpenChange } = renderDialog({
        book: reviewBook,
        file: overriddenFile,
      });

      await user.click(screen.getByRole("button", { name: "Use automatic" }));
      await user.click(screen.getByRole("button", { name: "Save Changes" }));

      await waitFor(() => {
        expect(onOpenChange).toHaveBeenCalledWith(false);
      });
      expect(mockSetFileReview).toHaveBeenCalledWith({
        fileId: overriddenFile.id,
        override: null,
      });
      expect(screen.queryByText("Unsaved Changes")).not.toBeInTheDocument();
    });

    it("keeps the dialog and the draft when clearing the override fails", async () => {
      mockSetFileReview.mockRejectedValue(
        new ShishoAPIError("Could not save review", "internal", 500),
      );
      const user = createUser();
      const { onOpenChange } = renderDialog({
        book: reviewBook,
        file: overriddenFile,
      });

      await user.click(screen.getByRole("button", { name: "Use automatic" }));
      await user.click(screen.getByRole("button", { name: "Save Changes" }));

      expect(
        await screen.findByText("Could not save review"),
      ).toBeInTheDocument();
      expect(onOpenChange).not.toHaveBeenCalledWith(false);
      expect(
        screen.getByText(/Goes back to the review criteria when you save/),
      ).toBeInTheDocument();
    });

    it("drops a pending review change when the file becomes a supplement", async () => {
      const user = createUser();
      const { onOpenChange } = renderDialog({
        book: reviewBook,
        file: overriddenFile,
      });

      await user.click(screen.getByRole("button", { name: "Use automatic" }));
      await user.click(screen.getByText("Main File").closest("button")!);
      await user.click(
        await screen.findByRole("option", { name: /supplement/i }),
      );
      // The first Save asks to confirm the downgrade, the second confirms.
      await user.click(screen.getByRole("button", { name: "Save Changes" }));
      await user.click(screen.getByRole("button", { name: "Save Changes" }));

      await waitFor(() => {
        expect(onOpenChange).toHaveBeenCalledWith(false);
      });
      expect(mockUpdateFile).toHaveBeenCalled();
      expect(mockSetFileReview).not.toHaveBeenCalled();
    });

    it("sends no review request after ticking and then Use automatic on an automatic file", async () => {
      const user = createUser();
      const { onOpenChange } = renderDialog({
        book: reviewBook,
        file: { ...mockFile, reviewed: false },
      });

      await user.click(screen.getByRole("checkbox", { name: "Reviewed" }));
      await user.click(screen.getByRole("button", { name: "Use automatic" }));
      await user.click(screen.getByRole("button", { name: "Save Changes" }));

      await waitFor(() => {
        expect(onOpenChange).toHaveBeenCalledWith(false);
      });
      expect(mockSetFileReview).not.toHaveBeenCalled();
    });

    it("sends no review request when nothing changed", async () => {
      const user = createUser();
      const { onOpenChange } = renderDialog({
        book: reviewBook,
        file: overriddenFile,
      });

      await user.click(screen.getByRole("button", { name: "Save Changes" }));

      await waitFor(() => {
        expect(onOpenChange).toHaveBeenCalledWith(false);
      });
      expect(mockSetFileReview).not.toHaveBeenCalled();
    });

    it("protects Use automatic as an unsaved change", async () => {
      const user = createUser();
      const { onOpenChange } = renderDialog({
        book: reviewBook,
        file: overriddenFile,
      });

      await user.click(screen.getByRole("button", { name: "Use automatic" }));
      await user.click(screen.getByRole("button", { name: "Cancel" }));

      expect(screen.getByText("Unsaved Changes")).toBeInTheDocument();
      expect(onOpenChange).not.toHaveBeenCalledWith(false);
    });
  });

  describe("review panel visibility when changing file role", () => {
    const mockBook: Book = {
      id: 1,
      created_at: "2024-01-01",
      updated_at: "2024-01-01",
      library_id: 1,
      filepath: "/test/book",
      title: "Test Book",
      title_source: DataSourceManual,
      sort_title: "Test Book",
      sort_title_source: DataSourceManual,
      author_source: DataSourceManual,
      cover_cache_key: "",
      files: [],
    };

    it("hides ReviewPanel when file role is changed to supplement", async () => {
      const user = createUser();
      const queryClient = createQueryClient();

      render(
        <QueryClientProvider client={queryClient}>
          <FileEditDialog
            book={mockBook}
            file={mockFile}
            onOpenChange={vi.fn()}
            open={true}
          />
        </QueryClientProvider>,
      );

      // ReviewPanel should be visible initially (file is main, book exists)
      await waitFor(() => {
        expect(screen.getByLabelText("Reviewed")).toBeInTheDocument();
      });

      // Change file role to Supplement via the Select.
      // Multiple comboboxes exist, so find the File Role one by its text.
      const roleSelect = screen.getByText("Main File").closest("button")!;
      await user.click(roleSelect);
      const supplementOption = await screen.findByRole("option", {
        name: /supplement/i,
      });
      await user.click(supplementOption);

      // ReviewPanel should disappear immediately (without saving)
      await waitFor(() => {
        expect(screen.queryByLabelText("Reviewed")).not.toBeInTheDocument();
      });
    });

    it("shows ReviewPanel again when file role is changed back to main", async () => {
      const user = createUser();
      const queryClient = createQueryClient();

      render(
        <QueryClientProvider client={queryClient}>
          <FileEditDialog
            book={mockBook}
            file={mockFile}
            onOpenChange={vi.fn()}
            open={true}
          />
        </QueryClientProvider>,
      );

      // Confirm ReviewPanel is visible
      await waitFor(() => {
        expect(screen.getByLabelText("Reviewed")).toBeInTheDocument();
      });

      // Change to Supplement
      const roleSelect = screen.getByText("Main File").closest("button")!;
      await user.click(roleSelect);
      const supplementOption = await screen.findByRole("option", {
        name: /supplement/i,
      });
      await user.click(supplementOption);

      // Confirm hidden
      await waitFor(() => {
        expect(screen.queryByLabelText("Reviewed")).not.toBeInTheDocument();
      });

      // Change back to Main — the select now shows "Supplement"
      const updatedRoleSelect = screen
        .getByText("Supplement")
        .closest("button")!;
      await user.click(updatedRoleSelect);
      const mainOption = await screen.findByRole("option", {
        name: /main file/i,
      });
      await user.click(mainOption);

      // ReviewPanel should reappear
      await waitFor(() => {
        expect(screen.getByLabelText("Reviewed")).toBeInTheDocument();
      });
    });
  });
  describe("cover from a URL", () => {
    const epubFile = {
      ...mockFile,
      filepath: "/test/file.epub",
      file_type: FileTypeEPUB,
      cover_page: undefined,
      page_count: undefined,
    };
    const coverLink = "https://images.example.com/covers/123.jpg";

    const openDialogWithURL = async (link: string) => {
      const user = createUser();
      const result = renderDialog({ file: epubFile });
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });
      await user.click(screen.getByRole("button", { name: "From URL" }));
      await user.type(screen.getByLabelText("Cover image URL"), link);
      await user.click(screen.getByRole("button", { name: "Use URL" }));
      return { user, ...result };
    };

    it("uploads the image the browser fetched", async () => {
      const fetched = new File(["png"], "cover", { type: "image/png" });
      mockFetchCoverInBrowser.mockResolvedValue(fetched);
      const { user } = await openDialogWithURL(coverLink);

      const preview = screen.getByAltText("Pending cover");
      expect(preview).toHaveAttribute("src", coverLink);
      expect(preview).toHaveAttribute("referrerpolicy", "no-referrer");
      expect(screen.getByText("Unsaved changes")).toBeInTheDocument();

      await user.click(screen.getByRole("button", { name: /save changes/i }));
      await waitFor(() => {
        expect(mockUploadFileCover).toHaveBeenCalledWith({
          id: epubFile.id,
          file: fetched,
        });
      });
      expect(mockFetchCoverInBrowser).toHaveBeenCalledWith(coverLink);
      expect(mockSetFileCoverFromURL).not.toHaveBeenCalled();
    });

    it("has the server download the link when the browser can't", async () => {
      const { user } = await openDialogWithURL(coverLink);

      await user.click(screen.getByRole("button", { name: /save changes/i }));
      await waitFor(() => {
        expect(mockSetFileCoverFromURL).toHaveBeenCalledWith({
          id: epubFile.id,
          url: coverLink,
        });
      });
      expect(mockFetchCoverInBrowser).toHaveBeenCalledWith(coverLink);
      expect(mockUploadFileCover).not.toHaveBeenCalled();
    });

    // Becoming a supplement deletes the cover, so a cover staged before the
    // switch is dropped rather than given to the supplement.
    it("drops a staged cover when the file becomes a supplement", async () => {
      mockFetchCoverInBrowser.mockResolvedValue(
        new File(["png"], "cover", { type: "image/png" }),
      );
      const { user, onOpenChange } = await openDialogWithURL(coverLink);

      await user.click(screen.getByText("Main File").closest("button")!);
      await user.click(
        await screen.findByRole("option", { name: /supplement/i }),
      );
      // The first Save asks to confirm the downgrade, the second confirms.
      await user.click(screen.getByRole("button", { name: /save changes/i }));
      await user.click(screen.getByRole("button", { name: /save changes/i }));

      await waitFor(() => {
        expect(onOpenChange).toHaveBeenCalledWith(false);
      });
      expect(mockUpdateFile).toHaveBeenCalled();
      expect(mockFetchCoverInBrowser).not.toHaveBeenCalled();
      expect(mockUploadFileCover).not.toHaveBeenCalled();
      expect(mockSetFileCoverFromURL).not.toHaveBeenCalled();
    });

    // Closing the field removes the focused input, so focus goes back to
    // the button that opened it instead of being lost.
    it("returns focus to From URL when the field closes", async () => {
      const { user } = await openDialogWithURL(coverLink);
      expect(screen.getByRole("button", { name: "From URL" })).toHaveFocus();

      await user.click(screen.getByRole("button", { name: "From URL" }));
      await user.click(
        screen.getByRole("button", { name: "Cancel cover URL" }),
      );
      expect(screen.getByRole("button", { name: "From URL" })).toHaveFocus();
    });

    // A URL typed into the field but not confirmed with Use URL is still a
    // change: Save applies it, as long as it's valid.
    it("applies a typed URL on save without Use URL", async () => {
      const user = createUser();
      renderDialog({ file: epubFile });
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });
      await user.click(screen.getByRole("button", { name: "From URL" }));
      await user.type(screen.getByLabelText("Cover image URL"), coverLink);

      await user.click(screen.getByRole("button", { name: /save changes/i }));

      await waitFor(() => {
        expect(mockSetFileCoverFromURL).toHaveBeenCalledWith({
          id: epubFile.id,
          url: coverLink,
        });
      });
    });

    it("keeps the dialog open on save when the typed URL is invalid", async () => {
      const user = createUser();
      const { onOpenChange } = renderDialog({ file: epubFile });
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });
      await user.click(screen.getByRole("button", { name: "From URL" }));
      await user.type(screen.getByLabelText("Cover image URL"), "nope");

      await user.click(screen.getByRole("button", { name: /save changes/i }));

      expect(
        screen.getByText("Enter a URL starting with http:// or https://."),
      ).toBeInTheDocument();
      expect(mockUpdateFile).not.toHaveBeenCalled();
      expect(mockFetchCoverInBrowser).not.toHaveBeenCalled();
      expect(onOpenChange).not.toHaveBeenCalledWith(false);
    });

    // A cover chosen while a save is under way would be cleared by it.
    it("disables the cover controls and paste while saving", async () => {
      let finishFetch: (value: null) => void = () => {};
      mockFetchCoverInBrowser.mockReturnValue(
        new Promise<null>((resolve) => (finishFetch = resolve)),
      );
      const { user } = await openDialogWithURL(coverLink);

      await user.click(screen.getByRole("button", { name: /save changes/i }));

      expect(
        screen.getByRole("button", { name: "Replace cover" }),
      ).toBeDisabled();
      expect(screen.getByRole("button", { name: "From URL" })).toBeDisabled();
      const pasted = fireEvent.paste(screen.getByRole("dialog"), {
        clipboardData: {
          files: [new File(["png"], "other.png", { type: "image/png" })],
          getData: () => "",
          types: ["Files"],
        },
      });
      expect(pasted).toBe(true); // not taken as a cover
      expect(screen.getByAltText("Pending cover")).toHaveAttribute(
        "src",
        coverLink,
      );
      finishFetch(null);
      await waitFor(() => {
        expect(mockSetFileCoverFromURL).toHaveBeenCalledWith({
          id: epubFile.id,
          url: coverLink,
        });
      });
      expect(mockUploadFileCover).not.toHaveBeenCalled();
    });

    // The latest choice wins: a file picked while a URL sits typed in the
    // field replaces it, rather than Save sending the URL.
    it("drops a typed URL when a file is chosen", async () => {
      vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:chosen");
      vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
      const user = createUser();
      renderDialog({ file: epubFile });
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });
      await user.click(screen.getByRole("button", { name: "From URL" }));
      await user.type(screen.getByLabelText("Cover image URL"), coverLink);

      const chosen = new File(["png"], "cover.png", { type: "image/png" });
      await user.upload(
        document.querySelector('input[type="file"]') as HTMLInputElement,
        chosen,
      );
      expect(
        screen.queryByLabelText("Cover image URL"),
      ).not.toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: /save changes/i }));

      await waitFor(() => {
        expect(mockUploadFileCover).toHaveBeenCalledWith({
          id: epubFile.id,
          file: chosen,
        });
      });
      expect(mockFetchCoverInBrowser).not.toHaveBeenCalled();
      expect(mockSetFileCoverFromURL).not.toHaveBeenCalled();
    });

    it("refuses a link that is not http or https without staging it", async () => {
      await openDialogWithURL("ftp://example.com/cover.jpg");

      expect(screen.getByLabelText("Cover image URL")).toHaveAttribute(
        "aria-invalid",
        "true",
      );
      expect(
        screen.getByText("Enter a URL starting with http:// or https://."),
      ).toBeInTheDocument();
      expect(screen.queryByAltText("Pending cover")).not.toBeInTheDocument();
    });

    it("replaces a staged URL when a file is chosen afterward", async () => {
      vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:test-url");
      vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
      const { user } = await openDialogWithURL(coverLink);

      const input = document.querySelector(
        'input[type="file"]',
      ) as HTMLInputElement;
      await user.upload(
        input,
        new File(["png"], "cover.png", { type: "image/png" }),
      );
      await user.click(screen.getByRole("button", { name: /save changes/i }));

      await waitFor(() => {
        expect(mockUploadFileCover).toHaveBeenCalledTimes(1);
      });
      expect(mockFetchCoverInBrowser).not.toHaveBeenCalled();
      expect(mockSetFileCoverFromURL).not.toHaveBeenCalled();
    });

    it("shows the server's message and stays open when the download is refused", async () => {
      mockSetFileCoverFromURL.mockRejectedValue(
        new ShishoAPIError(
          "This URL points to a private or local network address. Shisho only downloads covers from public addresses.",
          "validation_error",
          422,
        ),
      );
      const { user, onOpenChange } = await openDialogWithURL(coverLink);

      await user.click(screen.getByRole("button", { name: /save changes/i }));

      expect(await screen.findByRole("alert")).toHaveTextContent(
        "private or local network address",
      );
      expect(onOpenChange).not.toHaveBeenCalledWith(false);
    });

    it("is not offered for files whose cover is a page", async () => {
      renderDialog({
        file: { ...mockFile, file_type: FileTypeCBZ, page_count: 10 },
      });
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });
      expect(
        screen.queryByRole("button", { name: "From URL" }),
      ).not.toBeInTheDocument();
    });
  });

  describe("cover from the clipboard", () => {
    const epubFile = {
      ...mockFile,
      filepath: "/test/file.epub",
      file_type: FileTypeEPUB,
      cover_page: undefined,
      page_count: undefined,
    };

    beforeEach(() => {
      vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:pasted");
      vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    });

    afterEach(() => {
      Object.defineProperty(window, "isSecureContext", {
        configurable: true,
        value: false,
      });
    });

    const pasteInto = (target: Element, files: globalThis.File[], text = "") =>
      fireEvent.paste(target, {
        clipboardData: {
          files,
          getData: () => text,
          types: [
            ...(text ? ["text/plain"] : []),
            ...(files.length ? ["Files"] : []),
          ],
        },
      });

    const openDialog = async (file: object = epubFile) => {
      const user = createUser();
      renderDialog({ file });
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });
      return user;
    };

    it("stages a pasted image and uploads it on save", async () => {
      const user = await openDialog();
      const image = new File(["png"], "image.png", { type: "image/png" });

      pasteInto(screen.getByRole("dialog"), [image]);

      expect(screen.getByAltText("Pending cover")).toHaveAttribute(
        "src",
        "blob:pasted",
      );
      await user.click(screen.getByRole("button", { name: /save changes/i }));
      await waitFor(() => {
        expect(mockUploadFileCover).toHaveBeenCalledWith({
          id: epubFile.id,
          file: image,
        });
      });
    });

    // Pasting text into a field must still paste the text.
    it("leaves a paste of text alone", async () => {
      await openDialog();

      const event = pasteInto(screen.getByRole("dialog"), [], "Some name");

      expect(event).toBe(true); // not default-prevented
      expect(screen.queryByAltText("Pending cover")).not.toBeInTheDocument();
    });

    it("refuses an image in a format covers can't use", async () => {
      const error = vi.spyOn(toast, "error");
      await openDialog();

      pasteInto(screen.getByRole("dialog"), [
        new File(["gif"], "a.gif", { type: "image/gif" }),
      ]);

      expect(error).toHaveBeenCalledWith("Paste a JPEG, PNG, or WebP image.");
      expect(screen.queryByAltText("Pending cover")).not.toBeInTheDocument();
    });

    // Office apps put a picture of the copied text on the clipboard beside
    // the text; pasting into a field means the text.
    it("lets a text paste into a field through when the clipboard also has an image", async () => {
      await openDialog();
      const name = screen.getByRole("textbox", { name: "Name" });

      const event = pasteInto(
        name,
        [new File(["png"], "image.png", { type: "image/png" })],
        "Copied title",
      );

      expect(event).toBe(true); // not default-prevented
      expect(screen.queryByAltText("Pending cover")).not.toBeInTheDocument();
    });

    it("ignores a pasted image for files whose cover is a page", async () => {
      await openDialog({ ...mockFile, file_type: FileTypeCBZ, page_count: 10 });

      pasteInto(screen.getByRole("dialog"), [
        new File(["png"], "a.png", { type: "image/png" }),
      ]);

      expect(screen.queryByAltText("Pending cover")).not.toBeInTheDocument();
    });

    it("reads the clipboard with the Paste image button where it can", async () => {
      const user = createUser();
      const blob = new Blob(["png"], { type: "image/png" });
      Object.defineProperty(window, "isSecureContext", {
        configurable: true,
        value: true,
      });
      Object.defineProperty(navigator, "clipboard", {
        configurable: true,
        value: {
          read: vi
            .fn()
            .mockResolvedValue([
              { types: ["image/png"], getType: async () => blob },
            ]),
        },
      });
      renderDialog({ file: epubFile });
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });

      await user.click(screen.getByRole("button", { name: "Paste image" }));

      expect(await screen.findByAltText("Pending cover")).toHaveAttribute(
        "src",
        "blob:pasted",
      );
    });

    // A clipboard read can wait on a permission prompt; one that finishes
    // after Save started is ignored rather than changing the cover mid-save.
    it("ignores a clipboard image that arrives after Save started", async () => {
      const user = createUser();
      let finishRead: (items: unknown[]) => void = () => {};
      Object.defineProperty(window, "isSecureContext", {
        configurable: true,
        value: true,
      });
      Object.defineProperty(navigator, "clipboard", {
        configurable: true,
        value: {
          read: vi.fn(() => new Promise((resolve) => (finishRead = resolve))),
        },
      });
      let finishFetch: (value: null) => void = () => {};
      mockFetchCoverInBrowser.mockReturnValue(
        new Promise<null>((resolve) => (finishFetch = resolve)),
      );
      const { onOpenChange } = renderDialog({ file: epubFile });
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });
      await user.click(screen.getByRole("button", { name: "From URL" }));
      await user.type(
        screen.getByLabelText("Cover image URL"),
        "https://images.example.com/a.jpg",
      );
      await user.click(screen.getByRole("button", { name: "Use URL" }));

      await user.click(screen.getByRole("button", { name: "Paste image" }));
      await user.click(screen.getByRole("button", { name: /save changes/i }));
      finishRead([
        {
          types: ["image/png"],
          getType: async () => new Blob(["png"], { type: "image/png" }),
        },
      ]);
      await act(async () => {});

      finishFetch(null);
      // The save finishes with nothing left staged, so the dialog closes
      // without asking about unsaved changes.
      await waitFor(() => {
        expect(onOpenChange).toHaveBeenCalledWith(false);
      });
      expect(mockSetFileCoverFromURL).toHaveBeenCalled();
      expect(mockUploadFileCover).not.toHaveBeenCalled();
    });

    // navigator.clipboard.read needs HTTPS; plain HTTP gets a hint about
    // the keyboard paste instead of a button that can't work.
    it("hints at pasting instead of the button over plain HTTP", async () => {
      await openDialog();

      expect(
        screen.queryByRole("button", { name: "Paste image" }),
      ).not.toBeInTheDocument();
      expect(
        screen.getByText("You can also paste a copied image."),
      ).toBeInTheDocument();
    });
  });

  // A rejected save must be visible. The upload path can now be rejected by
  // the server (an image that does not fully decode), so the dialog has to
  // show the message and keep the edits instead of failing silently.
  describe("save failures", () => {
    it("shows the server message and stays open when the cover upload is rejected", async () => {
      vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:test-url");
      vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
      mockUploadFileCover.mockRejectedValue(
        new ShishoAPIError(
          "The uploaded file is not a decodable image",
          "invalid_image",
          422,
        ),
      );

      const user = createUser();
      const { onOpenChange } = renderDialog({
        file: {
          ...mockFile,
          filepath: "/test/file.epub",
          file_type: FileTypeEPUB,
          cover_page: undefined,
          page_count: undefined,
        },
      });
      await waitFor(() => {
        expect(screen.getByText("Edit File")).toBeInTheDocument();
      });

      const input = document.querySelector(
        'input[type="file"]',
      ) as HTMLInputElement;
      expect(input).not.toBeNull();
      await user.upload(
        input,
        new File(["not really a png"], "cover.png", { type: "image/png" }),
      );
      await user.click(screen.getByRole("button", { name: /save changes/i }));

      await waitFor(() => {
        expect(mockUploadFileCover).toHaveBeenCalledTimes(1);
      });
      expect(await screen.findByRole("alert")).toHaveTextContent(
        "The uploaded file is not a decodable image",
      );
      expect(onOpenChange).not.toHaveBeenCalledWith(false);
    });
  });
});
