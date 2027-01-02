import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, Outlet, RouterProvider } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

import { NavigationHistoryProvider } from "@/contexts/NavigationHistory";

import { useLeaveReader } from "./useLeaveReader";

const BackButton = () => {
  const leave = useLeaveReader(2, 7);
  return (
    <>
      <button onClick={leave} type="button">
        Back
      </button>
      {/* A key held on the last page, or a second click before the reader
          goes, asks again. */}
      <button
        onClick={() => {
          leave();
          leave();
        }}
        type="button"
      >
        Leave twice
      </button>
    </>
  );
};

const setup = (initialEntries: string[]) => {
  const router = createMemoryRouter(
    [
      {
        path: "/",
        element: (
          <NavigationHistoryProvider>
            <Outlet />
          </NavigationHistoryProvider>
        ),
        children: [
          { path: "libraries/:libraryId", element: <p>library</p> },
          {
            path: "libraries/:libraryId/currently-reading",
            element: <p>currently reading</p>,
          },
          { path: "libraries/:libraryId/books/:id", element: <p>book</p> },
          {
            path: "libraries/:libraryId/books/:bookId/files/:fileId/read",
            element: <BackButton />,
          },
        ],
      },
    ],
    { initialEntries },
  );
  render(<RouterProvider router={router} />);
  return router;
};

// One act per navigation, so the provider records each.
const visit = async (router: ReturnType<typeof setup>, ...paths: string[]) => {
  for (const path of paths) await act(() => router.navigate(path));
};

const at = (router: ReturnType<typeof setup>) =>
  router.state.location.pathname + router.state.location.search;

const clickBack = async () => {
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
  await user.click(screen.getByRole("button", { name: "Back" }));
};

const READER = "/libraries/2/books/7/files/9/read";

describe("useLeaveReader", () => {
  // Back, not a new entry, so the browser's Back from the book page doesn't
  // open the reader again.
  it("goes Back to the book page it was opened from", async () => {
    const router = setup(["/libraries/2"]);
    await visit(router, "/libraries/2/books/7", READER);

    await clickBack();

    expect(at(router)).toBe("/libraries/2/books/7");
    expect(router.state.historyAction).toBe("POP");
    await act(() => router.navigate(-1));
    expect(at(router)).toBe("/libraries/2");
  });

  // Always the book's page, in place of the reader, so the browser's Back
  // from it returns to where the reader was opened.
  it("replaces itself with the book page when opened from another page", async () => {
    const router = setup(["/libraries/2/currently-reading"]);
    await visit(router, READER);

    await clickBack();

    expect(at(router)).toBe("/libraries/2/books/7");
    expect(router.state.historyAction).toBe("REPLACE");
    await act(() => router.navigate(-1));
    expect(at(router)).toBe("/libraries/2/currently-reading");
  });

  it("walks back past the reader's own entries", async () => {
    const router = setup(["/libraries/2/books/7"]);
    await visit(router, `${READER}?page=1`, `${READER}?page=4`);

    await clickBack();

    expect(at(router)).toBe("/libraries/2/books/7");
    expect(router.state.historyAction).toBe("POP");
  });

  it("goes Back only once when asked again before it has left", async () => {
    const router = setup(["/libraries/2"]);
    await visit(router, "/libraries/2/books/7", READER);

    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    await user.click(screen.getByRole("button", { name: "Leave twice" }));

    expect(at(router)).toBe("/libraries/2/books/7");
  });

  // Opened from a link or after a reload, with nothing known before it.
  it("replaces itself with the book page when nothing came before", async () => {
    const router = setup([READER]);

    await clickBack();

    expect(at(router)).toBe("/libraries/2/books/7");
    expect(router.state.historyAction).toBe("REPLACE");
  });
});
