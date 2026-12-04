import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ComponentProps } from "react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

import { FileTypeCBZ, FileTypeEPUB, FileTypeM4B, type Chapter } from "@/types";

import ChapterRow from "./ChapterRow";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const createUser = () =>
  userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

// Wrapper to provide router context for Link components
const renderWithRouter = (ui: React.ReactElement) => {
  return render(<MemoryRouter>{ui}</MemoryRouter>);
};

describe("ChapterRow - M4B Playback", () => {
  const baseM4bChapter: Chapter = {
    id: 1,
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
    file_id: 100,
    title: "Chapter 1",
    sort_order: 0,
    start_timestamp_ms: 60000, // 1 minute
    children: [],
  };

  describe("isPlaying determination", () => {
    it("shows play button when not playing", () => {
      renderWithRouter(
        <ChapterRow
          chapter={baseM4bChapter}
          chapterIndex={0}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={false}
          onPlay={vi.fn()}
          onStop={vi.fn()}
          playingChapterIndex={null}
        />,
      );

      expect(
        screen.getByRole("button", { name: "Play 10s preview" }),
      ).toBeInTheDocument();
    });

    it("shows stop state when this chapter is playing (matching index)", () => {
      renderWithRouter(
        <ChapterRow
          chapter={baseM4bChapter}
          chapterIndex={2}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={false}
          onPlay={vi.fn()}
          onStop={vi.fn()}
          playingChapterIndex={2}
        />,
      );

      expect(
        screen.getByRole("button", { name: "Stop preview" }),
      ).toBeInTheDocument();
    });

    it("shows play state when different chapter is playing", () => {
      renderWithRouter(
        <ChapterRow
          chapter={baseM4bChapter}
          chapterIndex={0}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={false}
          onPlay={vi.fn()}
          onStop={vi.fn()}
          playingChapterIndex={5} // Different index
        />,
      );

      expect(screen.getByRole("button")).toBeInTheDocument();
    });

    it("does not show as playing when chapterIndex is undefined", () => {
      // This tests the guard: chapterIndex != null && playingChapterIndex === chapterIndex
      renderWithRouter(
        <ChapterRow
          chapter={baseM4bChapter}
          chapterIndex={undefined}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={false}
          onPlay={vi.fn()}
          onStop={vi.fn()}
          playingChapterIndex={undefined}
        />,
      );

      // Should not crash and should show play button
      expect(screen.getByRole("button")).toBeInTheDocument();
    });
  });

  describe("onPlay callback", () => {
    it("calls onPlay with chapterIndex and timestamp when play button clicked in view mode", async () => {
      const user = createUser();
      const onPlay = vi.fn();

      renderWithRouter(
        <ChapterRow
          chapter={baseM4bChapter}
          chapterIndex={3}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={false}
          onPlay={onPlay}
          onStop={vi.fn()}
          playingChapterIndex={null}
        />,
      );

      await user.click(screen.getByRole("button"));

      expect(onPlay).toHaveBeenCalledWith(3, 60000);
    });

    it("calls onPlay with chapterIndex and current timestamp in edit mode", async () => {
      const user = createUser();
      const onPlay = vi.fn();

      const editChapter: Chapter = {
        ...baseM4bChapter,
        start_timestamp_ms: 120000, // 2 minutes
      };

      renderWithRouter(
        <ChapterRow
          chapter={editChapter}
          chapterIndex={5}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={true}
          maxDurationMs={3600000}
          onPlay={onPlay}
          onStartTimestampChange={vi.fn()}
          onStop={vi.fn()}
          onTitleChange={vi.fn()}
          playingChapterIndex={null}
        />,
      );

      // Find the play button (there are multiple buttons in edit mode)
      const buttons = screen.getAllByRole("button");
      const playButton = buttons.find((btn) =>
        btn.querySelector("svg")?.classList.contains("lucide-play"),
      );

      if (playButton) {
        await user.click(playButton);
        expect(onPlay).toHaveBeenCalledWith(5, 120000);
      }
    });

    it("does not call onPlay when chapterIndex is undefined", async () => {
      const user = createUser();
      const onPlay = vi.fn();

      renderWithRouter(
        <ChapterRow
          chapter={baseM4bChapter}
          chapterIndex={undefined}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={false}
          onPlay={onPlay}
          onStop={vi.fn()}
          playingChapterIndex={null}
        />,
      );

      await user.click(screen.getByRole("button"));

      expect(onPlay).not.toHaveBeenCalled();
    });

    it("calls onPlay with updated timestamp after clicking minus button in edit mode", async () => {
      const user = createUser();
      const onPlay = vi.fn();
      const onStartTimestampChange = vi.fn();

      const editChapter: Chapter = {
        ...baseM4bChapter,
        id: undefined as unknown as number, // Simulate edit mode where chapters don't have IDs
        start_timestamp_ms: 60000, // 1 minute
      };

      renderWithRouter(
        <ChapterRow
          chapter={editChapter}
          chapterIndex={0}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={true}
          maxDurationMs={3600000}
          onPlay={onPlay}
          onStartTimestampChange={onStartTimestampChange}
          onStop={vi.fn()}
          onTitleChange={vi.fn()}
          onValidationChange={vi.fn()}
          playingChapterIndex={null}
        />,
      );

      // Find and click the minus button (decrements timestamp by 1 second)
      const minusButton = screen.getByRole("button", {
        name: "Subtract 1 second",
      });
      await user.click(minusButton);

      // Verify timestamp was decremented
      expect(onStartTimestampChange).toHaveBeenCalledWith(59000);

      // Now find and click the play button
      const buttons = screen.getAllByRole("button");
      const playButton = buttons.find((btn) =>
        btn.querySelector("svg")?.classList.contains("lucide-play"),
      );

      expect(playButton).toBeDefined();
      await user.click(playButton!);

      // Play should be called with the UPDATED local timestamp (59000)
      // even before React re-renders with the new props
      expect(onPlay).toHaveBeenCalledWith(0, 59000);
    });
  });

  describe("onStop callback", () => {
    it("calls onStop when stop button clicked while playing", async () => {
      const user = createUser();
      const onStop = vi.fn();

      renderWithRouter(
        <ChapterRow
          chapter={baseM4bChapter}
          chapterIndex={0}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={false}
          onPlay={vi.fn()}
          onStop={onStop}
          playingChapterIndex={0} // This chapter is playing
        />,
      );

      await user.click(screen.getByRole("button"));

      expect(onStop).toHaveBeenCalled();
    });
  });

  describe("timestamp display", () => {
    it("displays formatted timestamp in view mode", () => {
      renderWithRouter(
        <ChapterRow
          chapter={baseM4bChapter}
          chapterIndex={0}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={false}
          playingChapterIndex={null}
        />,
      );

      expect(screen.getByText("00:01:00.000")).toBeInTheDocument();
    });
  });

  describe("edit mode timestamp buttons commit but do not reorder", () => {
    // Button clicks intentionally do NOT fire onBlur so rapid clicking can't
    // swap the chapter row under the user's cursor. onBlur reorder is
    // reserved for explicit commit actions (input blur, page picker).

    it("commits but does not reorder after clicking decrement timestamp button", async () => {
      const user = createUser();
      const onBlur = vi.fn();
      const onStartTimestampChange = vi.fn();

      const editChapter: Chapter = {
        ...baseM4bChapter,
        start_timestamp_ms: 60000, // 1 minute
      };

      renderWithRouter(
        <ChapterRow
          chapter={editChapter}
          chapterIndex={0}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={true}
          maxDurationMs={3600000}
          onBlur={onBlur}
          onDelete={vi.fn()}
          onPlay={vi.fn()}
          onStartTimestampChange={onStartTimestampChange}
          onStop={vi.fn()}
          onTitleChange={vi.fn()}
          onValidationChange={vi.fn()}
          playingChapterIndex={null}
        />,
      );

      const minusButton = screen.getByRole("button", {
        name: "Subtract 1 second",
      });
      await user.click(minusButton);

      expect(onStartTimestampChange).toHaveBeenCalledWith(59000);
      expect(onBlur).not.toHaveBeenCalled();
    });

    it("commits but does not reorder after clicking increment timestamp button", async () => {
      const user = createUser();
      const onBlur = vi.fn();
      const onStartTimestampChange = vi.fn();

      const editChapter: Chapter = {
        ...baseM4bChapter,
        start_timestamp_ms: 60000, // 1 minute
      };

      renderWithRouter(
        <ChapterRow
          chapter={editChapter}
          chapterIndex={0}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={true}
          maxDurationMs={3600000}
          onBlur={onBlur}
          onDelete={vi.fn()}
          onPlay={vi.fn()}
          onStartTimestampChange={onStartTimestampChange}
          onStop={vi.fn()}
          onTitleChange={vi.fn()}
          onValidationChange={vi.fn()}
          playingChapterIndex={null}
        />,
      );

      const plusButton = screen.getByRole("button", { name: "Add 1 second" });
      await user.click(plusButton);

      expect(onStartTimestampChange).toHaveBeenCalledWith(61000);
      expect(onBlur).not.toHaveBeenCalled();
    });
  });
});

describe("ChapterRow - CBZ", () => {
  const baseCbzChapter: Chapter = {
    id: 1,
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
    file_id: 100,
    title: "Chapter 1",
    sort_order: 0,
    start_page: 5,
    children: [],
  };

  it("displays page number in view mode (1-indexed)", () => {
    renderWithRouter(
      <ChapterRow
        chapter={baseCbzChapter}
        depth={0}
        file={{
          id: 100,
          updated_at: "2024-01-01T00:00:00Z",
          file_type: FileTypeCBZ,
        }}
        fileType={FileTypeCBZ}
        isEditing={false}
      />,
    );

    expect(screen.getByText("Page 6")).toBeInTheDocument();
  });

  it("renders chapter title as link when libraryId and bookId provided", () => {
    renderWithRouter(
      <ChapterRow
        bookId={2}
        chapter={baseCbzChapter}
        depth={0}
        file={{
          id: 100,
          updated_at: "2024-01-01T00:00:00Z",
          file_type: FileTypeCBZ,
        }}
        fileType={FileTypeCBZ}
        isEditing={false}
        libraryId={1}
      />,
    );

    const link = screen.getByRole("link", { name: "Chapter 1" });
    expect(link).toHaveAttribute(
      "href",
      "/libraries/1/books/2/files/100/read?page=5",
    );
  });

  it("renders chapter title as plain text when libraryId/bookId not provided", () => {
    renderWithRouter(
      <ChapterRow
        chapter={baseCbzChapter}
        depth={0}
        file={{
          id: 100,
          updated_at: "2024-01-01T00:00:00Z",
          file_type: FileTypeCBZ,
        }}
        fileType={FileTypeCBZ}
        isEditing={false}
      />,
    );

    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    expect(screen.getByText("Chapter 1")).toBeInTheDocument();
  });

  describe("edit mode page arrows commit but do not reorder", () => {
    // Button clicks intentionally do NOT fire onBlur so rapid clicking can't
    // swap the chapter row under the user's cursor. onBlur reorder is
    // reserved for explicit commit actions (input blur, page picker).

    it("commits but does not reorder after clicking decrement page button", async () => {
      const user = createUser();
      const onBlur = vi.fn();
      const onStartPageChange = vi.fn();

      const editChapter: Chapter = {
        ...baseCbzChapter,
        start_page: 5,
      };

      renderWithRouter(
        <ChapterRow
          chapter={editChapter}
          depth={0}
          file={{
            id: 100,
            updated_at: "2024-01-01T00:00:00Z",
            file_type: FileTypeCBZ,
          }}
          fileType={FileTypeCBZ}
          isEditing={true}
          onBlur={onBlur}
          onDelete={vi.fn()}
          onStartPageChange={onStartPageChange}
          onTitleChange={vi.fn()}
          pageCount={20}
        />,
      );

      const prevButton = screen.getByRole("button", { name: "Previous page" });
      await user.click(prevButton);

      expect(onStartPageChange).toHaveBeenCalledWith(4);
      expect(onBlur).not.toHaveBeenCalled();
    });

    it("commits but does not reorder after clicking increment page button", async () => {
      const user = createUser();
      const onBlur = vi.fn();
      const onStartPageChange = vi.fn();

      const editChapter: Chapter = {
        ...baseCbzChapter,
        start_page: 5,
      };

      renderWithRouter(
        <ChapterRow
          chapter={editChapter}
          depth={0}
          file={{
            id: 100,
            updated_at: "2024-01-01T00:00:00Z",
            file_type: FileTypeCBZ,
          }}
          fileType={FileTypeCBZ}
          isEditing={true}
          onBlur={onBlur}
          onDelete={vi.fn()}
          onStartPageChange={onStartPageChange}
          onTitleChange={vi.fn()}
          pageCount={20}
        />,
      );

      const nextButton = screen.getByRole("button", { name: "Next page" });
      await user.click(nextButton);

      expect(onStartPageChange).toHaveBeenCalledWith(6);
      expect(onBlur).not.toHaveBeenCalled();
    });
  });

  describe("edit mode controls", () => {
    const renderEditRow = () =>
      renderWithRouter(
        <ChapterRow
          chapter={{ ...baseCbzChapter, start_page: 5 }}
          depth={0}
          file={{
            id: 100,
            updated_at: "2024-01-01T00:00:00Z",
            file_type: FileTypeCBZ,
          }}
          fileType={FileTypeCBZ}
          isEditing={true}
          onDelete={vi.fn()}
          onStartPageChange={vi.fn()}
          onTitleChange={vi.fn()}
          pageCount={20}
        />,
      );

    it("names the title and start page inputs, not only by placeholder", () => {
      renderEditRow();

      expect(
        screen.getByRole("textbox", { name: "Chapter title" }),
      ).toHaveValue("Chapter 1");
      expect(
        screen.getByRole("spinbutton", { name: "Start page" }),
      ).toHaveValue(6);
    });

    it("names the icon buttons with an aria-label, not only a title", () => {
      renderEditRow();

      // jsdom falls back to title for the accessible name, which screen
      // readers and touch users cannot rely on, so check the label itself.
      for (const name of ["Previous page", "Next page", "Delete chapter"]) {
        expect(screen.getByRole("button", { name })).toHaveAttribute(
          "aria-label",
          name,
        );
      }
    });

    it("opens the page picker from the keyboard through the thumbnail", async () => {
      const user = createUser();
      renderEditRow();

      const thumbnail = screen.getByRole("button", {
        name: "Change start page: page 6",
      });
      await user.tab();
      expect(thumbnail).toHaveFocus();
      await user.keyboard("{Enter}");

      const dialog = await screen.findByRole("dialog", {
        name: /Page 6 of 20/,
      });
      expect(dialog).toBeInTheDocument();

      // Closing returns focus to the thumbnail, not to the page body.
      await user.keyboard("{Escape}");
      await waitFor(() => expect(dialog).not.toBeInTheDocument());
      expect(thumbnail).toHaveFocus();
    });
  });
});

describe("ChapterRow - EPUB nesting", () => {
  const child: Chapter = {
    id: 2,
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
    file_id: 100,
    title: "Section 1.1",
    sort_order: 0,
    children: [],
  };
  const parent: Chapter = {
    ...child,
    id: 1,
    title: "Part 1",
    children: [child],
  };

  it.each([false, true])(
    "names the subchapter toggle and reports its state (editing: %s)",
    async (isEditing) => {
      const user = createUser();
      renderWithRouter(
        <ChapterRow
          chapter={parent}
          depth={0}
          fileType={FileTypeEPUB}
          isEditing={isEditing}
        />,
      );

      const toggle = screen.getByRole("button", { name: "Hide subchapters" });
      expect(toggle).toHaveAttribute("aria-expanded", "true");

      await user.click(toggle);
      expect(
        screen.getByRole("button", { name: "Show subchapters" }),
      ).toHaveAttribute("aria-expanded", "false");
    },
  );
});

describe("ChapterRow - validation errors", () => {
  const chapter: Chapter = {
    id: 1,
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
    file_id: 100,
    title: "Chapter 1",
    sort_order: 0,
    start_page: 4,
    start_timestamp_ms: 60000,
    children: [],
  };

  it("ties an out-of-range page to a text message", async () => {
    const user = createUser();
    renderWithRouter(
      <ChapterRow
        chapter={chapter}
        depth={0}
        fileType={FileTypeCBZ}
        isEditing={true}
        onDelete={vi.fn()}
        onStartPageChange={vi.fn()}
        onTitleChange={vi.fn()}
        pageCount={20}
      />,
    );

    const input = screen.getByRole("spinbutton", { name: "Start page" });
    expect(input).not.toHaveAttribute("aria-invalid");
    await user.clear(input);
    await user.type(input, "99");

    expect(input).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByText("Enter a page from 1 to 20")).toBeVisible();
    expect(input).toHaveAccessibleDescription("Enter a page from 1 to 20");

    await user.clear(input);
    await user.type(input, "3");
    expect(input).not.toHaveAttribute("aria-invalid");
    expect(input).toHaveAccessibleDescription("");
  });

  const renderM4bRow = () =>
    renderWithRouter(
      <ChapterRow
        chapter={chapter}
        chapterIndex={0}
        depth={0}
        fileType={FileTypeM4B}
        isEditing={true}
        maxDurationMs={3600000}
        onDelete={vi.fn()}
        onPlay={vi.fn()}
        onStartTimestampChange={vi.fn()}
        onStop={vi.fn()}
        onTitleChange={vi.fn()}
        onValidationChange={vi.fn()}
        playingChapterIndex={null}
      />,
    );

  it("says an unparseable timestamp is malformed, not too long", async () => {
    const user = createUser();
    renderM4bRow();

    const input = screen.getByRole("textbox", { name: "Start time" });
    await user.clear(input);
    await user.type(input, "soon");
    await user.tab();

    expect(input).toHaveAttribute("aria-invalid", "true");
    expect(input).toHaveAccessibleDescription("Enter a time as HH:MM:SS.mmm");
  });

  it("says a timestamp past the end exceeds the duration", async () => {
    const user = createUser();
    renderM4bRow();

    const input = screen.getByRole("textbox", { name: "Start time" });
    await user.clear(input);
    await user.type(input, "02:00:00");
    await user.tab();

    expect(input).toHaveAttribute("aria-invalid", "true");
    expect(input).toHaveAccessibleDescription(
      "Timestamp exceeds audiobook duration",
    );
  });

  // A chapter can arrive past the end, from Fetch from Audible on a file of
  // another edition. The reader may be about to fix it, so the row marks it
  // quietly, keeps its size, and leaves Save to the server's check.
  describe("a start past the end that arrived with the chapter", () => {
    const renderPastEnd = () => {
      const onValidationChange = vi.fn();
      renderWithRouter(
        <ChapterRow
          chapter={{ ...chapter, start_timestamp_ms: 20000 }}
          chapterIndex={0}
          depth={0}
          fileType={FileTypeM4B}
          isEditing={true}
          maxDurationMs={9000}
          onDelete={vi.fn()}
          onPlay={vi.fn()}
          onStartTimestampChange={vi.fn()}
          onStop={vi.fn()}
          onTitleChange={vi.fn()}
          onValidationChange={onValidationChange}
          playingChapterIndex={null}
        />,
      );
      return {
        input: screen.getByRole("textbox", { name: "Start time" }),
        onValidationChange,
      };
    };

    it("marks it without an alert, a tooltip, or blocking Save", () => {
      const { input, onValidationChange } = renderPastEnd();

      expect(input).toHaveAttribute("aria-invalid", "true");
      expect(input).toHaveAccessibleDescription(
        "Starts after the file ends at 00:00:09.000",
      );
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
      expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
      expect(onValidationChange).not.toHaveBeenCalledWith(1, true);
    });

    it("says why on hover", async () => {
      const user = createUser();
      const { input } = renderPastEnd();

      await user.hover(input);

      expect(await screen.findByRole("tooltip")).toHaveTextContent(
        "Starts after the file ends at 00:00:09.000",
      );
    });

    it("stays quiet when the field is visited and left unchanged", async () => {
      const user = createUser();
      const { input, onValidationChange } = renderPastEnd();

      await user.click(input);
      await user.tab();

      expect(onValidationChange).not.toHaveBeenCalledWith(1, true);
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
      expect(input).toHaveAccessibleDescription(
        "Starts after the file ends at 00:00:09.000",
      );
    });

    it("closes its tooltip after a typed error is fixed and the field is left", async () => {
      const user = createUser();
      const { input } = renderPastEnd();

      // Keyboard focus opens the tooltip; a typed error then holds it open.
      act(() => input.focus());
      await user.clear(input);
      await user.type(input, "abc");
      await user.tab();
      expect(screen.getByRole("tooltip")).toHaveTextContent(
        "Enter a time as HH:MM:SS.mmm",
      );

      // Putting the original time back and leaving clears the error.
      act(() => input.focus());
      await user.clear(input);
      await user.type(input, "00:00:20.000");
      await user.tab();

      await waitFor(() =>
        expect(screen.queryByRole("tooltip")).not.toBeInTheDocument(),
      );
    });

    it("doesn't open its tooltip later from a visit while the time was inside the file", async () => {
      const props: Omit<ComponentProps<typeof ChapterRow>, "maxDurationMs"> = {
        chapter: { ...chapter, start_timestamp_ms: 5000 },
        chapterIndex: 0,
        depth: 0,
        fileType: FileTypeM4B,
        isEditing: true,
        onDelete: vi.fn(),
        onPlay: vi.fn(),
        onStartTimestampChange: vi.fn(),
        onStop: vi.fn(),
        onTitleChange: vi.fn(),
        onValidationChange: vi.fn(),
        playingChapterIndex: null,
      };
      const { rerender } = renderWithRouter(
        <ChapterRow {...props} maxDurationMs={9000} />,
      );
      const input = screen.getByRole("textbox", { name: "Start time" });
      act(() => input.focus());
      act(() => input.blur());

      // The file turns out shorter, so the time is now past its end.
      rerender(
        <MemoryRouter>
          <ChapterRow {...props} maxDurationMs={3000} />
        </MemoryRouter>,
      );

      expect(input).toHaveAttribute("aria-invalid", "true");
      expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    });

    it("clears once moved inside the file", async () => {
      const user = createUser();
      const { input } = renderPastEnd();

      await user.clear(input);
      await user.type(input, "00:00:05");
      await user.tab();

      expect(input).not.toHaveAttribute("aria-invalid");
      expect(input).toHaveAccessibleDescription("");
    });
  });
});
