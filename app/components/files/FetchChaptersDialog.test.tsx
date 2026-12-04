import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

import { API, ShishoAPIError } from "@/libraries/api";
import { ALL_PERMISSIONS, setAuth } from "@/testing/auth";
import type { ChapterInput } from "@/types";

import FetchChaptersDialog from "./FetchChaptersDialog";

// Query hooks check the role's permissions; this test grants them all.
vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

setAuth({ permissions: ALL_PERMISSIONS });

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

const createUser = () =>
  userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

const createQueryClient = () =>
  new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });

const renderWithClient = (ui: React.ReactElement) => {
  const queryClient = createQueryClient();
  return render(
    <QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>,
  );
};

// ---------------------------------------------------------------------------
// Shared fixtures
// ---------------------------------------------------------------------------

const defaultEditedChapters: ChapterInput[] = [
  { title: "Intro", start_timestamp_ms: 0, children: [] },
  { title: "Chapter 1", start_timestamp_ms: 60000, children: [] },
];

const defaultProps = {
  open: true,
  onOpenChange: vi.fn(),
  onApply: vi.fn(),
  editedChapters: defaultEditedChapters,
  fileDurationMs: 7200000, // 2 hours
  hasChanges: false,
};

const audnexusResponse = {
  asin: "B0AAAATEST",
  is_accurate: true,
  runtime_length_ms: 7200000,
  brand_intro_duration_ms: 0,
  brand_outro_duration_ms: 0,
  chapters: [
    { title: "Audnexus Intro", start_offset_ms: 0, length_ms: 60000 },
    { title: "Audnexus Chapter 1", start_offset_ms: 60000, length_ms: 7140000 },
  ],
};

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

describe("FetchChaptersDialog", () => {
  describe("Entry stage", () => {
    it("looks the file's ASIN up as soon as it opens", async () => {
      const request = vi
        .spyOn(API, "request")
        .mockResolvedValue(audnexusResponse);
      request.mockClear();
      renderWithClient(
        <FetchChaptersDialog {...defaultProps} initialAsin="b0aaaatest" />,
      );

      expect(
        await screen.findByText(/2 chapters from audible/i),
      ).toBeInTheDocument();
      expect(request.mock.calls[0][1]).toContain("B0AAAATEST");
      expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    });

    it("goes back to the ASIN field from the results", async () => {
      const user = createUser();
      vi.spyOn(API, "request").mockResolvedValue(audnexusResponse);
      renderWithClient(
        <FetchChaptersDialog {...defaultProps} initialAsin="B0AAAATEST" />,
      );

      await user.click(
        await screen.findByRole("button", { name: "Use a different ASIN" }),
      );

      expect(screen.getByRole("textbox")).toHaveValue("B0AAAATEST");
      expect(
        screen.getByRole("button", { name: /fetch chapters/i }),
      ).not.toBeDisabled();
    });

    it("waits for an ASIN that is not a valid one", () => {
      const request = vi.spyOn(API, "request");
      request.mockClear();
      renderWithClient(
        <FetchChaptersDialog {...defaultProps} initialAsin="SHORT" />,
      );

      expect(screen.getByRole("textbox")).toHaveValue("SHORT");
      expect(request).not.toHaveBeenCalled();
    });

    it("disables Fetch when ASIN is empty", () => {
      renderWithClient(<FetchChaptersDialog {...defaultProps} />);

      const fetchButton = screen.getByRole("button", {
        name: /fetch chapters/i,
      });
      expect(fetchButton).toBeDisabled();
    });

    it("disables Fetch for invalid ASIN (fewer than 10 chars)", async () => {
      const user = createUser();
      renderWithClient(<FetchChaptersDialog {...defaultProps} />);

      const input = screen.getByRole("textbox");
      await user.type(input, "SHORT");

      const fetchButton = screen.getByRole("button", {
        name: /fetch chapters/i,
      });
      expect(fetchButton).toBeDisabled();
    });

    it("enables Fetch when ASIN is exactly 10 alphanumeric characters", async () => {
      const user = createUser();
      renderWithClient(<FetchChaptersDialog {...defaultProps} />);

      const input = screen.getByRole("textbox");
      await user.type(input, "B0AAAATEST");

      const fetchButton = screen.getByRole("button", {
        name: /fetch chapters/i,
      });
      expect(fetchButton).not.toBeDisabled();
    });

    it("disables Fetch for 10 characters with special chars", async () => {
      const user = createUser();
      renderWithClient(<FetchChaptersDialog {...defaultProps} />);

      const input = screen.getByRole("textbox");
      // The input uppercases but special chars are not alphanumeric
      await user.type(input, "B0AAAA!@#$");

      const fetchButton = screen.getByRole("button", {
        name: /fetch chapters/i,
      });
      expect(fetchButton).toBeDisabled();
    });
  });

  describe("Loading and result stages", () => {
    it("shows result stage after successful fetch", async () => {
      const user = createUser();

      vi.spyOn(API, "request").mockResolvedValue(audnexusResponse);

      renderWithClient(<FetchChaptersDialog {...defaultProps} />);

      // Type a valid ASIN and click Fetch
      const input = screen.getByRole("textbox");
      await user.type(input, "B0AAAATEST");
      await user.click(screen.getByRole("button", { name: /fetch chapters/i }));

      // Wait for result stage. The mock resolves in the microtask queue, so
      // the loading spinner may be visible for only one tick and the DOM
      // lands in the result stage before our next assertion.
      await waitFor(() => {
        expect(
          screen.getByText(/2 chapters from audible/i),
        ).toBeInTheDocument();
      });

      // Confirm result-stage action buttons are present
      expect(
        screen.getByRole("button", { name: /apply titles only/i }),
      ).toBeInTheDocument();
    });

    it("clicking 'Apply titles only' calls onApply with titles replaced and timestamps preserved", async () => {
      const user = createUser();
      const onApply = vi.fn();

      vi.spyOn(API, "request").mockResolvedValue(audnexusResponse);

      renderWithClient(
        <FetchChaptersDialog {...defaultProps} onApply={onApply} />,
      );

      const input = screen.getByRole("textbox");
      await user.type(input, "B0AAAATEST");
      await user.click(screen.getByRole("button", { name: /fetch chapters/i }));

      await waitFor(() => {
        expect(
          screen.getByRole("button", { name: /apply titles only/i }),
        ).toBeInTheDocument();
      });

      await user.click(
        screen.getByRole("button", { name: /apply titles only/i }),
      );

      expect(onApply).toHaveBeenCalledOnce();
      const applied: ChapterInput[] = onApply.mock.calls[0][0];

      // Titles should come from Audnexus
      expect(applied[0].title).toBe("Audnexus Intro");
      expect(applied[1].title).toBe("Audnexus Chapter 1");

      // Timestamps should be preserved from editedChapters
      expect(applied[0].start_timestamp_ms).toBe(0);
      expect(applied[1].start_timestamp_ms).toBe(60000);
    });
  });

  describe("Apply titles only with a chapter count mismatch", () => {
    it("disables 'Apply titles only' when chapter counts differ", async () => {
      const user = createUser();

      // Audnexus returns 2 chapters; editedChapters has 2, so make them differ
      const mismatchedChapters: ChapterInput[] = [
        { title: "Only One", start_timestamp_ms: 0, children: [] },
      ];

      vi.spyOn(API, "request").mockResolvedValue(audnexusResponse);

      renderWithClient(
        <FetchChaptersDialog
          {...defaultProps}
          editedChapters={mismatchedChapters}
        />,
      );

      const input = screen.getByRole("textbox");
      await user.type(input, "B0AAAATEST");
      await user.click(screen.getByRole("button", { name: /fetch chapters/i }));

      await waitFor(() => {
        // Result stage shows chapter count mismatch info
        expect(screen.getByText(/1/)).toBeInTheDocument();
      });

      // The "Apply titles only" button should be disabled (counts differ: 1 vs 2)
      await waitFor(() => {
        const applyTitlesBtn = screen.getByRole("button", {
          name: /apply titles only/i,
        });
        expect(applyTitlesBtn).toBeDisabled();
      });
    });
  });

  it("explains from the keyboard why 'Apply titles only' is disabled", async () => {
    const user = createUser();
    vi.spyOn(API, "request").mockResolvedValue(audnexusResponse);

    renderWithClient(
      <FetchChaptersDialog
        {...defaultProps}
        editedChapters={[
          { title: "Only One", start_timestamp_ms: 0, children: [] },
        ]}
      />,
    );

    await user.type(screen.getByRole("textbox"), "B0AAAATEST");
    await user.click(screen.getByRole("button", { name: /fetch chapters/i }));
    const applyTitles = await screen.findByRole("button", {
      name: /apply titles only/i,
    });
    expect(applyTitles).toBeDisabled();

    // The disabled button cannot take focus, so its wrapper does: Tab from
    // the button before it lands there.
    act(() =>
      screen
        .getByRole("button", { name: /apply titles \+ timestamps/i })
        .focus(),
    );
    await user.tab();
    expect(applyTitles.parentElement).toHaveFocus();
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      /chapter count/i,
    );
  });

  describe("Overwrite warning", () => {
    it("shows overwrite warning when hasChanges is true", async () => {
      const user = createUser();

      vi.spyOn(API, "request").mockResolvedValue(audnexusResponse);

      renderWithClient(
        <FetchChaptersDialog {...defaultProps} hasChanges={true} />,
      );

      const input = screen.getByRole("textbox");
      await user.type(input, "B0AAAATEST");
      await user.click(screen.getByRole("button", { name: /fetch chapters/i }));

      await waitFor(() => {
        expect(
          screen.getByText(/unsaved changes will be overwritten/i),
        ).toBeInTheDocument();
      });
    });

    it("does not show overwrite warning when hasChanges is false", async () => {
      const user = createUser();

      vi.spyOn(API, "request").mockResolvedValue(audnexusResponse);

      renderWithClient(
        <FetchChaptersDialog {...defaultProps} hasChanges={false} />,
      );

      const input = screen.getByRole("textbox");
      await user.type(input, "B0AAAATEST");
      await user.click(screen.getByRole("button", { name: /fetch chapters/i }));

      await waitFor(() => {
        expect(
          screen.queryByText(/unsaved changes will be overwritten/i),
        ).not.toBeInTheDocument();
      });
    });

    it("doesn't warn about the chapters it applies while it closes", async () => {
      const user = createUser();
      vi.spyOn(API, "request").mockResolvedValue(audnexusResponse);
      // Hold the dialog through its exit animation, as a browser does; jsdom
      // otherwise unmounts it at once.
      const style = document.createElement("style");
      style.textContent =
        '[role="dialog"][data-state="closed"] { animation-name: exit; }';
      document.head.append(style);

      // Applying gives the parent editor unsaved changes, as it does on the
      // file page.
      const Parent = () => {
        const [open, setOpen] = useState(true);
        const [hasChanges, setHasChanges] = useState(false);
        return (
          <FetchChaptersDialog
            {...defaultProps}
            hasChanges={hasChanges}
            initialAsin="B0AAAATEST"
            onApply={() => setHasChanges(true)}
            onOpenChange={setOpen}
            open={open}
          />
        );
      };

      try {
        renderWithClient(<Parent />);
        await user.click(
          await screen.findByRole("button", {
            name: /apply titles \+ timestamps/i,
          }),
        );

        expect(
          screen.getByText("Fetch chapters from Audible"),
        ).toBeInTheDocument();
        expect(
          screen.queryByText(/unsaved changes will be overwritten/i),
        ).not.toBeInTheDocument();
      } finally {
        style.remove();
      }
    });

    it("keeps its buttons while it closes after the counts come to match", async () => {
      const user = createUser();
      vi.spyOn(API, "request").mockResolvedValue(audnexusResponse);
      // Hold the dialog through its exit animation, as a browser does; jsdom
      // otherwise unmounts it at once.
      const style = document.createElement("style");
      style.textContent =
        '[role="dialog"][data-state="closed"] { animation-name: exit; }';
      document.head.append(style);

      // The file has one chapter and Audible two; applying puts Audible's
      // into the parent editor, as it does on the file page.
      const Parent = () => {
        const [open, setOpen] = useState(true);
        const [edited, setEdited] = useState<ChapterInput[]>([
          { title: "Whole book", start_timestamp_ms: 0, children: [] },
        ]);
        return (
          <FetchChaptersDialog
            {...defaultProps}
            editedChapters={edited}
            initialAsin="B0AAAATEST"
            onApply={setEdited}
            onOpenChange={setOpen}
            open={open}
          />
        );
      };

      try {
        renderWithClient(<Parent />);
        await user.click(
          await screen.findByRole("button", {
            name: /apply titles \+ timestamps/i,
          }),
        );

        expect(
          screen.getByText("Fetch chapters from Audible"),
        ).toBeInTheDocument();
        expect(screen.getByText("(file has 1)")).toBeInTheDocument();
        expect(
          screen.getByText("Apply titles only").closest("button"),
        ).toBeDisabled();
      } finally {
        style.remove();
      }
    });
  });

  describe("Error state", () => {
    it("shows not_found error message when ASIN is not found on Audible", async () => {
      const user = createUser();

      vi.spyOn(API, "request").mockRejectedValue(
        new ShishoAPIError("not found", "not_found", 404),
      );

      renderWithClient(<FetchChaptersDialog {...defaultProps} />);

      const input = screen.getByRole("textbox");
      await user.type(input, "B0AAAATEST");
      await user.click(screen.getByRole("button", { name: /fetch chapters/i }));

      await waitFor(() => {
        expect(screen.getByText(/lookup failed/i)).toBeInTheDocument();
      });

      expect(
        screen.getByText(/we couldn't find this asin on audible/i),
      ).toBeInTheDocument();
    });

    it("shows generic error message for unknown error codes", async () => {
      const user = createUser();

      vi.spyOn(API, "request").mockRejectedValue(
        new ShishoAPIError("server error", "server_error", 500),
      );

      renderWithClient(<FetchChaptersDialog {...defaultProps} />);

      const input = screen.getByRole("textbox");
      await user.type(input, "B0AAAATEST");
      await user.click(screen.getByRole("button", { name: /fetch chapters/i }));

      await waitFor(() => {
        expect(screen.getByText(/lookup failed/i)).toBeInTheDocument();
      });

      expect(screen.getByText(/couldn't reach audible/i)).toBeInTheDocument();
    });

    it("shows Retry button in error state", async () => {
      const user = createUser();

      vi.spyOn(API, "request").mockRejectedValue(
        new ShishoAPIError("not found", "not_found", 404),
      );

      renderWithClient(<FetchChaptersDialog {...defaultProps} />);

      const input = screen.getByRole("textbox");
      await user.type(input, "B0AAAATEST");
      await user.click(screen.getByRole("button", { name: /fetch chapters/i }));

      await waitFor(() => {
        expect(
          screen.getByRole("button", { name: /retry/i }),
        ).toBeInTheDocument();
      });
    });

    it("refetches when Retry is clicked", async () => {
      const user = createUser();

      const apiMock = vi
        .spyOn(API, "request")
        .mockRejectedValue(new ShishoAPIError("not found", "not_found", 404));

      renderWithClient(<FetchChaptersDialog {...defaultProps} />);

      const input = screen.getByRole("textbox");
      await user.type(input, "B0AAAATEST");
      await user.click(screen.getByRole("button", { name: /fetch chapters/i }));

      await waitFor(() => {
        expect(
          screen.getByRole("button", { name: /retry/i }),
        ).toBeInTheDocument();
      });

      const callsBefore = apiMock.mock.calls.length;
      await user.click(screen.getByRole("button", { name: /retry/i }));

      // Retry should fire a fresh upstream call rather than replaying the
      // cached error.
      await waitFor(() => {
        expect(apiMock.mock.calls.length).toBeGreaterThan(callsBefore);
      });
    });
  });
});
