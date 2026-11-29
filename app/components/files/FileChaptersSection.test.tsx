import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { forwardRef, useImperativeHandle } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { File } from "@/types";

import FileChaptersSection from "./FileChaptersSection";

const editor = vi.hoisted(() => ({
  chapters: [] as unknown[],
  editing: false,
  fetchFromAudible: vi.fn(),
  addChapter: vi.fn(),
  cancel: vi.fn(),
  save: vi.fn(),
}));

// Whether the browser can run text recognition, set per test.
const recognition = vi.hoisted(() => ({ supported: true }));
vi.mock("@/libraries/textRecognition", async (importActual) => ({
  ...(await importActual<typeof import("@/libraries/textRecognition")>()),
  canRecognizeText: () => Promise.resolve(recognition.supported),
}));

// The table of contents page dialog builds page URLs, which read the auth
// state.
vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

vi.mock("@/hooks/queries/chapters", () => ({
  useFileChapters: () => ({ data: editor.chapters }),
  useParseTOCPages: () => ({ mutateAsync: vi.fn() }),
}));

// The real editor is covered by FileChaptersEditor.test.tsx; this stand-in
// shows which mode the section asked for and records handle calls.
vi.mock("@/components/files/FileChaptersEditor", () => ({
  default: forwardRef<unknown, { isEditing: boolean }>(function Editor(
    { isEditing },
    ref,
  ) {
    editor.editing = isEditing;
    useImperativeHandle(ref, () => ({
      fetchFromAudible: editor.fetchFromAudible,
      addChapter: editor.addChapter,
      cancel: editor.cancel,
      save: editor.save,
    }));
    return <div>{isEditing ? "editor" : "chapter list"}</div>;
  }),
}));

const file = (overrides: Partial<File> = {}) =>
  ({
    id: 42,
    book_id: 7,
    library_id: 1,
    file_type: "m4b",
    file_role: "main",
    ...overrides,
  }) as File;

const renderSection = (props: { file?: File; canEdit?: boolean } = {}) =>
  render(
    <FileChaptersSection
      canEdit={props.canEdit ?? true}
      file={props.file ?? file()}
      onActionStateChange={vi.fn()}
    />,
  );

const user = () => userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

beforeEach(() => {
  recognition.supported = true;
  editor.chapters = [{ id: 1 }, { id: 2 }];
  vi.clearAllMocks();
});

describe("FileChaptersSection", () => {
  it("counts the chapters above their window", () => {
    renderSection();

    expect(
      screen.getByRole("heading", { name: "2 chapters" }),
    ).toBeInTheDocument();
    expect(screen.getByText("chapter list")).toBeInTheDocument();
  });

  it("fetches from Audible in one click, straight into edit mode", async () => {
    renderSection();

    await user().click(
      screen.getByRole("button", { name: "Fetch from Audible" }),
    );

    expect(editor.fetchFromAudible).toHaveBeenCalledOnce();
    expect(editor.editing).toBe(true);
    expect(
      screen.getByRole("heading", { name: "Editing chapters" }),
    ).toBeInTheDocument();
  });

  it("puts every edit action in the bar while editing", async () => {
    renderSection();
    const u = user();

    await u.click(screen.getByRole("button", { name: "Edit chapters" }));
    await u.click(screen.getByRole("button", { name: "Add chapter" }));
    await u.click(screen.getByRole("button", { name: "Cancel" }));

    expect(editor.addChapter).toHaveBeenCalledOnce();
    expect(editor.cancel).toHaveBeenCalledOnce();
    expect(
      screen.getByRole("button", { name: "Fetch from Audible" }),
    ).toBeInTheDocument();
    // Save waits for the editor to say there is something to save.
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("offers Fetch from Audible on an audiobook with no chapters yet", () => {
    editor.chapters = [];
    renderSection();

    expect(
      screen.getByRole("heading", { name: "Chapters" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Fetch from Audible" }),
    ).toBeInTheDocument();
  });

  it("offers no editing for an EPUB with no chapters, which cannot gain any", () => {
    editor.chapters = [];
    renderSection({ file: file({ file_type: "epub" }) });

    expect(
      screen.queryByRole("button", { name: "Edit chapters" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Fetch from Audible" }),
    ).not.toBeInTheDocument();
  });

  it("leaves out a supplement's section when it has no chapters", () => {
    editor.chapters = [];
    const { container } = renderSection({
      file: file({ file_role: "supplement", file_type: "pdf" }),
    });

    expect(container).toBeEmptyDOMElement();
  });

  it("offers Use table of contents page for CBZ and PDF Files only", () => {
    const { unmount } = renderSection({
      file: file({ file_type: "cbz", page_count: 10 }),
    });
    expect(
      screen.getByRole("button", { name: "Use table of contents page" }),
    ).toBeInTheDocument();
    unmount();

    renderSection({ file: file({ file_type: "pdf", page_count: 10 }) });
    expect(
      screen.getByRole("button", { name: "Use table of contents page" }),
    ).toBeInTheDocument();
  });

  it("explains why a browser that can't run text recognition can't use a table of contents page", async () => {
    recognition.supported = false;
    renderSection({ file: file({ file_type: "cbz", page_count: 10 }) });

    const button = () =>
      screen.getByRole("button", { name: "Use table of contents page" });
    await waitFor(() => expect(button()).toBeDisabled());
    // The disabled button can't take focus, so its wrapper does.
    act(() => (button().parentElement as HTMLElement).focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      /newer browser/,
    );
  });

  it("still offers a table of contents page for typing rows in another language", async () => {
    recognition.supported = false;
    renderSection({
      file: file({ file_type: "cbz", page_count: 10, language: "ja" }),
    });

    await act(async () => {});
    expect(
      screen.getByRole("button", { name: "Use table of contents page" }),
    ).toBeEnabled();
  });

  it("leaves Use table of contents page out for a CBZ whose pages aren't counted", () => {
    renderSection({ file: file({ file_type: "cbz" }) });
    expect(
      screen.queryByRole("button", { name: "Use table of contents page" }),
    ).not.toBeInTheDocument();
  });

  it("leaves Use table of contents page out for an M4B or EPUB", () => {
    const { unmount } = renderSection();
    expect(
      screen.queryByRole("button", { name: "Use table of contents page" }),
    ).not.toBeInTheDocument();
    unmount();

    renderSection({ file: file({ file_type: "epub" }) });
    expect(
      screen.queryByRole("button", { name: "Use table of contents page" }),
    ).not.toBeInTheDocument();
  });

  it("shows no actions to a role that cannot edit", () => {
    renderSection({ canEdit: false });
    expect(screen.queryByRole("button")).not.toBeInTheDocument();

    renderSection({
      canEdit: false,
      file: file({ file_type: "cbz", page_count: 10 }),
    });
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
