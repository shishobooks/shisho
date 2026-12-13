import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { toast, Toaster } from "sonner";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AuthProvider } from "@/components/contexts/Auth";
import { MobileNavProvider } from "@/contexts/MobileNav";
import { mockCoverDimensions } from "@/testing/coverDimensions";
import type {
  HistoryImportCombine,
  HistoryImportResponse,
  HistoryImportRowPlan,
  HistoryImportRowResponse,
  ReadThroughSuggestion,
} from "@/types";

import HistoryImportPage from "./HistoryImportPage";

afterEach(() => {
  toast.dismiss();
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const suggestion = (
  id: number,
  title: string,
  libraryName = "Novels",
): ReadThroughSuggestion => ({
  book: { id, library_id: 7, cover_cache_key: "" },
  title,
  authors: ["Ann Author"],
  library_name: libraryName,
});

const plan = (overrides: Partial<HistoryImportRowPlan> = {}) => ({
  creates: [
    {
      outcome: "finished" as const,
      begin_day: null,
      end_day: "2026-03-09",
      paused: false,
    },
  ],
  combines: [],
  duplicates: [],
  links: 0,
  joins: 0,
  rating_applies: true,
  links_rating: false,
  status: null,
  status_after: null,
  needs_reference_choice: false,
  underway_after_ended: false,
  to_read: null,
  ...overrides,
});

const importRow = (
  id: number,
  title: string,
  overrides: Partial<HistoryImportRowResponse> = {},
): HistoryImportRowResponse => ({
  id,
  position: id,
  data: {
    title,
    authors: ["Ann Author"],
    identifiers: [],
    format: "",
    status: "read",
    passes: [
      {
        outcome: "finished",
        begin_day: null,
        end_day: "2026-03-09",
        paused: false,
      },
    ],
    read_count: 1,
    rating_units: 18,
    shelves: [],
    to_read_order: null,
  },
  group: "confident",
  candidates: [suggestion(id, title)],
  target: "book",
  book: suggestion(id, title),
  unlinked: null,
  confirmed: false,
  ready: true,
  pass_choices: [{ keep_days: "book", duplicate: "separate" }],
  reference: null,
  to_read_place: null,
  plan: plan(),
  ...overrides,
});

const conflict: HistoryImportCombine = {
  existing: {
    outcome: "finished",
    begin_day: "2026-03-01",
    end_day: "2026-03-10",
    paused: false,
  },
  imported: {
    outcome: "finished",
    begin_day: null,
    end_day: "2026-03-09",
    paused: false,
  },
  pass: 0,
  conflict: true,
  shisho_days: { begin_day: "2026-03-01", end_day: "2026-03-10" },
  imported_days: { begin_day: "2026-03-01", end_day: "2026-03-09" },
};

const draftOf = (rows: HistoryImportRowResponse[]): HistoryImportResponse => ({
  id: 1,
  created_at: "2026-03-01T00:00:00Z",
  updated_at: "2026-03-01T00:00:00Z",
  service: "goodreads",
  applied_at: null,
  read_throughs_created: 0,
  unlinked_created: 0,
  read_throughs_updated: 0,
  read_throughs_linked: 0,
  ratings_set: 0,
  rows_skipped: 0,
  to_read_added: 0,
  lists_created: 0,
  list_entries_added: 0,
  rows,
  undecided: rows.filter((r) => !r.confirmed && r.target !== "skip").length,
  shelves: [],
});

const reviewRows = [
  importRow(1, "Twin Tide", {
    group: "needs_choice",
    candidates: [
      suggestion(1, "Twin Tide"),
      suggestion(2, "Twin Tide", "Comics"),
    ],
    target: null,
    book: null,
    plan: null,
    ready: false,
  }),
  importRow(3, "Lantern Season", { group: "suggested" }),
  importRow(4, "Glass Orchard", {
    plan: plan({ creates: [], combines: [conflict] }),
  }),
  importRow(5, "Northbound", {
    group: "unlinked",
    candidates: [],
    target: "unlinked",
    book: null,
  }),
];

interface Served {
  method: string;
  path: string;
  body: unknown;
}

const last = (served: Served[]) => served[served.length - 1];

const LocationDisplay = () => (
  <output data-testid="location">{useLocation().pathname}</output>
);

const renderPage = ({
  draft = null,
  demoMode = false,
  libraries = 1,
  proxyNotFound = false,
  respond,
}: {
  draft?: HistoryImportResponse | null;
  demoMode?: boolean;
  // libraries is how many libraries the user can access.
  libraries?: number;
  // proxyNotFound answers the draft with a 404 from something in front of
  // the server, with no Shisho error body.
  proxyNotFound?: boolean;
  // respond answers a write, or undefined for the draft as it stands. It
  // can replace the draft, as another tab would.
  respond?: (
    request: Served,
    replace: (draft: HistoryImportResponse | null) => void,
  ) => Response | undefined;
} = {}) => {
  mockCoverDimensions();
  vi.stubGlobal("__APP_VERSION__", "test");
  vi.stubGlobal(
    "matchMedia",
    vi.fn(() => ({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  );
  const served: Served[] = [];
  let current = draft;
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const path = String(input).split("?")[0];
    const method = init?.method ?? "GET";
    if (path === "/api/auth/status")
      return Response.json({ needs_setup: false, demo_mode: demoMode });
    if (path === "/api/auth/me")
      return Response.json({
        id: 1,
        username: "reader",
        permissions: ["books:read"],
        role_name: "viewer",
      });
    if (path === "/api/user/libraries")
      return Response.json(
        Array.from({ length: libraries }, (_, i) => ({
          id: i + 1,
          name: `Library ${i + 1}`,
        })),
      );
    if (path === "/api/reading/imports/draft" && method === "GET") {
      if (proxyNotFound) {
        return new Response("<html>Not Found</html>", { status: 404 });
      }
      return current
        ? Response.json(current)
        : Response.json(
            { error: { code: "not_found", message: "Import not found." } },
            { status: 404 },
          );
    }
    if (path.startsWith("/api/reading/imports")) {
      const body =
        init?.body instanceof FormData
          ? Object.fromEntries(init.body.entries())
          : init?.body
            ? JSON.parse(String(init.body))
            : null;
      const request = { method, path, body };
      served.push(request);
      const answer = respond?.(request, (next) => {
        current = next;
      });
      if (answer) {
        if (answer.ok && path === "/api/reading/imports/draft/apply") {
          current = null;
        }
        return answer;
      }
      if (method === "DELETE") {
        current = null;
        return new Response(null, { status: 204 });
      }
      return Response.json(current);
    }
    if (path === "/api/books") return Response.json({ items: [], total: 0 });
    return Response.json({});
  });
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <AuthProvider>
        <MobileNavProvider>
          <MemoryRouter initialEntries={["/reading-history/import"]}>
            <Routes>
              <Route
                element={<HistoryImportPage />}
                path="/reading-history/import"
              />
              <Route element={<p>Reading History</p>} path="/reading-history" />
            </Routes>
            <LocationDisplay />
            <Toaster />
          </MemoryRouter>
        </MobileNavProvider>
      </AuthProvider>
    </QueryClientProvider>,
  );
  return {
    served,
    user: userEvent.setup({ advanceTimers: vi.advanceTimersByTime }),
  };
};

const section = (name: string) =>
  screen.getByRole("region", { name: new RegExp(`^${name}`) });

const rowOf = (title: string) =>
  screen.getAllByText(title)[0].closest("li") as HTMLElement;

const chooseFile = async (
  user: ReturnType<typeof userEvent.setup>,
  name = "goodreads_library_export.csv",
) => {
  await screen.findByRole("button", { name: "Upload export" });
  const input = screen.getByLabelText("Export file");
  await user.upload(
    input,
    new File(["Book Id,Title"], name, { type: "text/csv" }),
  );
};

describe("HistoryImportPage", () => {
  it("uploads an export, then reviews it in its four groups", async () => {
    const { served, user } = renderPage({
      respond: ({ method }) =>
        method === "POST"
          ? Response.json(draftOf(reviewRows), { status: 201 })
          : undefined,
    });

    expect(
      await screen.findByRole("heading", { name: "Import reading history" }),
    ).toBeVisible();
    await chooseFile(user);

    expect(
      await screen.findByRole("heading", { name: "Import from Goodreads" }),
    ).toBeVisible();
    const upload = served.find((r) => r.method === "POST");
    expect(upload?.path).toBe("/api/reading/imports");
    expect(upload?.body).toMatchObject({ today: expect.any(String) });
    expect(
      screen
        .getAllByRole("heading", { level: 2 })
        .map((h) => h.textContent?.replace(/\d+ books?$/, "").trim()),
    ).toEqual([
      "Needs a choice",
      "Suggested matches",
      "Matched",
      "Staying unlinked",
    ]);
    expect(
      within(section("Needs a choice")).getByText(
        "Matched 2 books: choose one",
      ),
    ).toBeVisible();
    expect(within(rowOf("Northbound")).getByText("Unlinked")).toBeVisible();
    expect(screen.getByText("4 books left to confirm or skip.")).toBeVisible();
    expect(
      screen.getByRole("progressbar", { name: "Books reviewed" }),
    ).toHaveAttribute("aria-valuenow", "0");
    expect(screen.getByRole("button", { name: "Apply" })).toBeDisabled();
  });

  it("says what to upload when the file isn't an export", async () => {
    const { user } = renderPage({
      respond: () =>
        Response.json(
          {
            error: {
              code: "validation_error",
              message: "This file isn't a Goodreads or StoryGraph export.",
            },
          },
          { status: 422 },
        ),
    });

    await screen.findByRole("heading", { name: "Import reading history" });
    await chooseFile(user, "notes.csv");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "This file isn't a Goodreads or StoryGraph export.",
    );
  });

  it("refuses the upload in Demo Mode with the demo's message", async () => {
    const { user } = renderPage({
      demoMode: true,
      respond: () =>
        Response.json(
          {
            error: {
              code: "demo_mode",
              message: "This action is unavailable in the demo.",
            },
          },
          { status: 403 },
        ),
    });

    await screen.findByRole("heading", { name: "Import reading history" });
    await chooseFile(user);

    expect(
      await screen.findAllByText("This action is unavailable in the demo."),
    ).not.toHaveLength(0);
    // The toast says it; there's no inline error besides.
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("resumes a draft, confirms a group, and applies once every row is decided", async () => {
    const decided = reviewRows.map((r) =>
      r.target === null
        ? { ...r, target: "skip" as const }
        : { ...r, confirmed: true },
    );
    const { served, user } = renderPage({
      draft: draftOf(reviewRows),
      respond: ({ path }) => {
        if (path.endsWith("/bulk")) return Response.json(draftOf(decided));
        if (path.endsWith("/apply"))
          return Response.json({
            ...draftOf([]),
            applied_at: "2026-03-10T00:00:00Z",
            read_throughs_created: 3,
          });
        return undefined;
      },
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    await user.click(
      within(section("Matched")).getByRole("button", {
        name: "Confirm all Matched",
      }),
    );

    const bulk = served.find((r) => r.path.endsWith("/bulk"));
    expect(bulk?.body).toMatchObject({ group: "confident", confirm: true });
    expect(await screen.findByText("Every book is decided.")).toBeVisible();
    expect(
      screen.getByRole("progressbar", { name: "Books reviewed" }),
    ).toHaveAttribute("aria-valuenow", "100");
    await user.click(screen.getByRole("button", { name: "Apply" }));

    await waitFor(() =>
      expect(screen.getByTestId("location")).toHaveTextContent(
        "/reading-history",
      ),
    );
    // It applies the draft the page showed, by its id.
    expect(served.find((r) => r.path.endsWith("/apply"))?.body).toMatchObject({
      id: 1,
    });
    expect(
      await screen.findByText("Imported 3 Read-throughs from Goodreads"),
    ).toBeVisible();
  });

  it("chooses whose dates a conflict keeps, one row or every row", async () => {
    const { served, user } = renderPage({ draft: draftOf(reviewRows) });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const row = within(rowOf("Glass Orchard"));
    expect(
      row.getByRole("radio", { name: /Keep Shisho's dates/ }),
    ).toBeChecked();
    await user.click(row.getByRole("radio", { name: /Use Goodreads' dates/ }));

    expect(last(served)).toMatchObject({
      method: "PATCH",
      path: "/api/reading/imports/draft/rows/4",
      body: { pass: 0, keep_days: "read_through" },
    });

    await user.click(
      screen.getByRole("button", { name: "Use Goodreads' dates for all" }),
    );
    expect(last(served)).toMatchObject({
      method: "POST",
      path: "/api/reading/imports/draft/rows/bulk",
      body: { id: 1, keep_days: "read_through" },
    });
  });

  it("asks what a pass underway on a Reference Book becomes before it can be confirmed", async () => {
    const { served, user } = renderPage({
      draft: draftOf([
        importRow(6, "Quiet Engines", {
          group: "needs_choice",
          plan: plan({ needs_reference_choice: true }),
          ready: false,
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const row = within(rowOf("Quiet Engines"));
    expect(
      row.queryByRole("button", { name: "Confirm Quiet Engines" }),
    ).toBeNull();
    await user.click(row.getByRole("radio", { name: /Remove Reference/ }));

    expect(last(served)).toMatchObject({
      method: "PATCH",
      path: "/api/reading/imports/draft/rows/6",
      body: { reference: "remove_reference" },
    });
  });

  it("asks whether a possible duplicate is the same Read-through", async () => {
    const { served, user } = renderPage({
      draft: draftOf([
        importRow(7, "Ember Tide", {
          plan: plan({ duplicates: [{ ...conflict, conflict: false }] }),
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const row = within(rowOf("Ember Tide"));
    expect(row.getByRole("radio", { name: /They're separate/ })).toBeChecked();
    await user.click(
      row.getByRole("radio", { name: /Same one, use Goodreads' dates/ }),
    );

    expect(last(served)?.body).toMatchObject({
      pass: 0,
      duplicate: "same_imported_days",
    });
  });

  it("asks whose dates each conflict of a book keeps on its own", async () => {
    const second: HistoryImportCombine = {
      ...conflict,
      existing: { ...conflict.existing, end_day: "2025-06-20" },
      imported: { ...conflict.imported, end_day: "2025-06-18" },
      pass: 1,
      shisho_days: { begin_day: "2026-03-01", end_day: "2025-06-20" },
      imported_days: { begin_day: "2026-03-01", end_day: "2025-06-18" },
    };
    const { served, user } = renderPage({
      draft: draftOf([
        importRow(4, "Glass Orchard", {
          pass_choices: [
            { keep_days: "read_through", duplicate: "separate" },
            { keep_days: "book", duplicate: "separate" },
          ],
          plan: plan({ creates: [], combines: [conflict, second] }),
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const row = within(rowOf("Glass Orchard"));
    const groups = row.getAllByRole("radiogroup", {
      name: /Which dates should Shisho keep for the Read-through/,
    });
    expect(groups).toHaveLength(2);
    expect(
      within(groups[0]).getByRole("radio", { name: /Use Goodreads' dates/ }),
    ).toBeChecked();
    expect(
      within(groups[1]).getByRole("radio", { name: /Keep Shisho's dates/ }),
    ).toBeChecked();
    await user.click(
      within(groups[1]).getByRole("radio", { name: /Use Goodreads' dates/ }),
    );

    expect(last(served)).toMatchObject({
      method: "PATCH",
      path: "/api/reading/imports/draft/rows/4",
      body: { pass: 1, keep_days: "read_through" },
    });
  });

  it("asks about each possible duplicate of a book on its own", async () => {
    const second: HistoryImportCombine = {
      ...conflict,
      conflict: false,
      existing: { ...conflict.existing, end_day: "2025-06-20" },
      imported: { ...conflict.imported, end_day: "2025-06-20" },
      pass: 1,
    };
    const { served, user } = renderPage({
      draft: draftOf([
        importRow(7, "Ember Tide", {
          pass_choices: [
            { keep_days: "book", duplicate: "same_book_days" },
            { keep_days: "book", duplicate: "separate" },
          ],
          plan: plan({
            duplicates: [{ ...conflict, conflict: false }, second],
          }),
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const row = within(rowOf("Ember Tide"));
    const groups = row.getAllByRole("radiogroup", {
      name: /Is it the same one\?/,
    });
    expect(groups).toHaveLength(2);
    expect(
      within(groups[0]).getByRole("radio", {
        name: /Same one, keep Shisho's dates/,
      }),
    ).toBeChecked();
    expect(
      within(groups[1]).getByRole("radio", { name: /They're separate/ }),
    ).toBeChecked();
    await user.click(
      within(groups[1]).getByRole("radio", {
        name: /Same one, use Goodreads' dates/,
      }),
    );

    expect(last(served)?.body).toMatchObject({
      pass: 1,
      duplicate: "same_imported_days",
    });
  });

  it("points a row at one of the Books it matched, or skips it", async () => {
    const { served, user } = renderPage({ draft: draftOf(reviewRows) });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    await user.click(
      within(rowOf("Twin Tide")).getByRole("button", {
        name: "Change where Twin Tide goes",
      }),
    );
    const dialog = await screen.findByRole("dialog");
    const matches = within(dialog).getByRole("radiogroup", {
      name: "Books it matched",
    });
    await user.click(within(matches).getAllByRole("radio")[1]);
    await user.click(within(dialog).getByRole("button", { name: "Save" }));

    await waitFor(() =>
      expect(last(served)).toMatchObject({
        method: "PATCH",
        path: "/api/reading/imports/draft/rows/1",
        body: { target: "book", book_id: 2 },
      }),
    );

    await user.click(
      within(rowOf("Lantern Season")).getByRole("button", {
        name: "Skip Lantern Season",
      }),
    );
    expect(last(served)).toMatchObject({
      path: "/api/reading/imports/draft/rows/3",
      body: { target: "skip" },
    });
  });

  it("points a row at an Unlinked Read-through the user has", async () => {
    const { served, user } = renderPage({
      draft: draftOf(reviewRows),
      respond: ({ path, method }) =>
        method === "GET" && path === "/api/reading/imports/unlinked"
          ? Response.json([
              {
                read_through_id: 40,
                title: "Northbound (Abridged)",
                authors: ["Ann Author"],
                count: 2,
              },
            ])
          : undefined,
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    await user.click(
      within(rowOf("Northbound")).getByRole("button", {
        name: "Change where Northbound goes",
      }),
    );
    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Unlinked" }));
    await user.click(
      await within(dialog).findByRole("radio", {
        name: /With Northbound \(Abridged\)/,
      }),
    );
    await user.click(within(dialog).getByRole("button", { name: "Save" }));

    await waitFor(() =>
      expect(last(served)).toMatchObject({
        method: "PATCH",
        path: "/api/reading/imports/draft/rows/5",
        body: { target: "unlinked", read_through_id: 40 },
      }),
    );
  });

  it("discards the draft after confirming", async () => {
    const { served, user } = renderPage({ draft: draftOf(reviewRows) });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    await user.click(screen.getByRole("button", { name: "Discard" }));
    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Discard" }));

    expect(
      await screen.findByRole("heading", { name: "Import reading history" }),
    ).toBeVisible();
    expect(last(served)).toMatchObject({
      method: "DELETE",
      path: "/api/reading/imports/draft",
    });
  });

  it("says the import failed to load when a proxy answers 404, rather than offering an upload", async () => {
    renderPage({ proxyNotFound: true });

    expect(
      await screen.findByText(/Failed to load the import|Not Found/),
    ).toBeVisible();
    expect(screen.queryByRole("button", { name: "Upload export" })).toBeNull();
  });

  it("says how many books use the export's dates in a conflict", async () => {
    renderPage({
      draft: draftOf([
        importRow(4, "Glass Orchard", {
          pass_choices: [{ keep_days: "read_through", duplicate: "separate" }],
          plan: plan({ creates: [], combines: [conflict] }),
        }),
      ]),
    });

    expect(
      await screen.findByText(/\(Goodreads' dates for 1 book\)/),
    ).toBeVisible();
  });

  it("leaves no Confirm all on the rows that each need a choice", async () => {
    renderPage({ draft: draftOf(reviewRows) });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    expect(
      within(section("Needs a choice")).queryByRole("button", {
        name: /Confirm all/,
      }),
    ).toBeNull();
  });

  it("undoes a skip, back to what the row matched", async () => {
    const { served, user } = renderPage({
      draft: draftOf([
        importRow(1, "Twin Tide", {
          group: "needs_choice",
          candidates: [
            suggestion(1, "Twin Tide"),
            suggestion(2, "Twin Tide", "Comics"),
          ],
          target: "skip",
          book: null,
          plan: null,
          ready: false,
        }),
        importRow(3, "Lantern Season", {
          group: "suggested",
          target: "skip",
          book: null,
        }),
        importRow(5, "Northbound", {
          group: "unlinked",
          candidates: [],
          target: "skip",
          book: null,
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    await user.click(
      within(rowOf("Lantern Season")).getByRole("button", {
        name: "Undo skip Lantern Season",
      }),
    );
    expect(last(served)).toMatchObject({
      method: "PATCH",
      path: "/api/reading/imports/draft/rows/3",
      body: { target: "book", book_id: 3, confirmed: false },
    });

    await user.click(
      within(rowOf("Northbound")).getByRole("button", {
        name: "Undo skip Northbound",
      }),
    );
    expect(last(served)).toMatchObject({
      path: "/api/reading/imports/draft/rows/5",
      body: { target: "unlinked", confirmed: false },
    });

    // A row that matched several Books asks which one.
    await user.click(
      within(rowOf("Twin Tide")).getByRole("button", {
        name: "Undo skip Twin Tide",
      }),
    );
    expect(
      await screen.findByRole("dialog", { name: "Where does this go?" }),
    ).toBeVisible();
  });

  it("says when the unlinked Read-throughs a row was going with are gone", async () => {
    renderPage({
      draft: draftOf([
        importRow(5, "Northbound", {
          group: "unlinked",
          candidates: [],
          target: "unlinked",
          book: null,
          confirmed: false,
          plan: null,
          ready: false,
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    expect(
      within(rowOf("Northbound")).getByText(
        "The unlinked Read-throughs this was going with are gone. Choose where it goes.",
      ),
    ).toBeVisible();
  });

  it("shows the draft that replaced this one when Apply is refused for it", async () => {
    const decided = reviewRows.map((r) =>
      r.target === null
        ? { ...r, target: "skip" as const }
        : { ...r, confirmed: true },
    );
    const { user } = renderPage({
      draft: draftOf(decided),
      respond: ({ path }, replace) => {
        if (!path.endsWith("/apply")) return undefined;
        replace({
          ...draftOf([importRow(9, "Wintering Light")]),
          id: 2,
        });
        return Response.json(
          {
            error: {
              code: "conflict",
              message: "This import was discarded and another uploaded.",
            },
          },
          { status: 409 },
        );
      },
    });

    await screen.findByText("Every book is decided.");
    await user.click(screen.getByRole("button", { name: "Apply" }));

    expect(
      await screen.findByText(
        "This import was discarded and another uploaded.",
      ),
    ).toBeVisible();
    expect(
      await screen.findByRole("button", {
        name: "Change where Wintering Light goes",
      }),
    ).toBeVisible();
    expect(screen.getByTestId("location")).toHaveTextContent(
      "/reading-history/import",
    );
  });

  it("names each book's library only when the user has more than one", async () => {
    renderPage({ draft: draftOf(reviewRows) });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    expect(within(rowOf("Lantern Season")).queryByText("Novels")).toBeNull();
    cleanup();

    const { user } = renderPage({ draft: draftOf(reviewRows), libraries: 2 });
    await screen.findByRole("heading", { name: "Import from Goodreads" });
    expect(
      await within(rowOf("Lantern Season")).findByText("Novels"),
    ).toBeVisible();
    await user.click(
      within(rowOf("Twin Tide")).getByRole("button", {
        name: "Change where Twin Tide goes",
      }),
    );
    expect(
      await within(await screen.findByRole("dialog")).findByText(
        "Ann Author · Comics",
      ),
    ).toBeVisible();
  });

  it("leaves out the library in the dialog when there's only one", async () => {
    const { user } = renderPage({ draft: draftOf(reviewRows) });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    await user.click(
      within(rowOf("Twin Tide")).getByRole("button", {
        name: "Change where Twin Tide goes",
      }),
    );
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getAllByText("Ann Author")).not.toHaveLength(0);
    expect(within(dialog).queryByText(/Comics/)).toBeNull();
  });

  it("says in each book's summary everything applying it does", async () => {
    const underway = {
      outcome: "underway" as const,
      begin_day: "2026-03-01",
      end_day: null,
      paused: false,
    };
    const finished = {
      outcome: "finished" as const,
      begin_day: "2026-03-01",
      end_day: "2026-03-10",
      paused: false,
    };
    const matching = {
      existing: finished,
      imported: { ...finished, begin_day: null },
      pass: 0,
      conflict: false,
      shisho_days: { begin_day: "2026-03-01", end_day: "2026-03-10" },
      imported_days: { begin_day: "2026-03-01", end_day: "2026-03-10" },
    };
    const filling = {
      ...matching,
      existing: { ...finished, begin_day: null },
      imported: finished,
    };
    renderPage({
      draft: draftOf([
        importRow(1, "Started", {
          plan: plan({
            creates: [underway],
            status_after: "currently_reading",
          }),
        }),
        importRow(2, "Paused One", {
          plan: plan({ creates: [underway], status_after: "paused" }),
        }),
        importRow(11, "Finished Fresh", {
          plan: plan({ creates: [finished], status_after: "read" }),
        }),
        importRow(12, "Older Finish", {
          plan: plan({
            creates: [finished],
            status: "did_not_finish",
            status_after: "did_not_finish",
          }),
        }),
        importRow(13, "Choice Pending", {
          group: "needs_choice",
          plan: plan({
            creates: [underway],
            needs_reference_choice: true,
            status: "reference",
            status_after: "reference",
          }),
        }),
        importRow(14, "Kept And Filled", {
          plan: plan({
            creates: [],
            combines: [
              {
                ...conflict,
                existing: { ...conflict.existing, begin_day: null },
                imported: { ...conflict.imported, begin_day: "2026-02-28" },
                shisho_days: { begin_day: "2026-02-28", end_day: "2026-03-10" },
              },
            ],
          }),
        }),
        importRow(15, "Rated Unlinked", {
          plan: plan({ links: 1, links_rating: true, rating_applies: false }),
        }),
        importRow(3, "Their Dates", {
          pass_choices: [{ keep_days: "read_through", duplicate: "separate" }],
          plan: plan({ creates: [], combines: [conflict] }),
        }),
        importRow(4, "Our Dates", {
          plan: plan({ creates: [], combines: [conflict] }),
        }),
        importRow(5, "Gaps", {
          plan: plan({ creates: [], combines: [filling] }),
        }),
        importRow(6, "Same Days", {
          plan: plan({ creates: [], combines: [matching] }),
        }),
        importRow(7, "Same One", {
          pass_choices: [
            { keep_days: "book", duplicate: "same_imported_days" },
          ],
          plan: plan({ creates: [], duplicates: [conflict] }),
        }),
        importRow(8, "Unread", {
          data: {
            ...importRow(8, "Unread").data,
            status: "to_read",
            passes: [],
            rating_units: null,
          },
          to_read_place: 1,
          plan: plan({
            creates: [],
            rating_applies: false,
            status_after: "to_read",
            to_read: "add",
          }),
        }),
        importRow(16, "Unread Elsewhere", {
          group: "unlinked",
          candidates: [],
          target: "unlinked",
          book: null,
          data: {
            ...importRow(16, "Unread Elsewhere").data,
            status: "to_read",
            passes: [],
            rating_units: null,
            shelves: ["favorites", "owned"],
          },
          to_read_place: 2,
          plan: plan({
            creates: [],
            rating_applies: false,
            to_read: "unlinked",
          }),
        }),
        importRow(9, "Was Reference", {
          group: "needs_choice",
          reference: "remove_reference",
          plan: plan({
            creates: [underway],
            needs_reference_choice: true,
            status: "reference",
            status_after: "paused",
          }),
        }),
        importRow(10, "Stays Reference", {
          group: "needs_choice",
          reference: "finish",
          plan: plan({ creates: [finished], needs_reference_choice: true }),
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const summary = (title: string) =>
      within(rowOf(title))
        .getAllByRole("listitem")
        .map((item) => item.textContent);
    expect(summary("Started")).toContain("Marks it Currently Reading");
    expect(summary("Paused One")).toContain("Marks it Paused");
    expect(summary("Finished Fresh")).toContain("Marks it Read");
    expect(
      summary("Older Finish").some((line) => line?.startsWith("Marks it")),
    ).toBe(false);
    expect(
      summary("Choice Pending").some((line) => line?.startsWith("Marks it")),
      "the status waits on the Reference choice",
    ).toBe(false);
    expect(summary("Kept And Filled")).toEqual(
      expect.arrayContaining([
        "Fills in missing dates on 1 Read-through you have",
        "Keeps Shisho's dates for 1 Read-through you have",
      ]),
    );
    expect(summary("Rated Unlinked")).toContain(
      "Gives the book the Rating its unlinked Read-throughs have",
    );
    expect(summary("Rated Unlinked")).not.toContain(
      "Keeps the Rating you have",
    );
    expect(summary("Their Dates")).toContain(
      "Uses Goodreads' dates for 1 Read-through you have",
    );
    expect(summary("Our Dates")).toContain(
      "Keeps Shisho's dates for 1 Read-through you have",
    );
    expect(summary("Gaps")).toContain(
      "Fills in missing dates on 1 Read-through you have",
    );
    expect(summary("Same Days")).toContain(
      "Matches 1 Read-through you have, which stays as it is",
    );
    expect(summary("Same One")).toContain(
      "Uses Goodreads' dates for 1 Read-through you have",
    );
    expect(summary("Unread")).toContain("Adds it to the end of your To Read");
    expect(
      summary("Unread"),
      "joining To Read says the status it leaves",
    ).not.toContain("Marks it To Read");
    expect(summary("Unread")).toContain("To Read, #1");
    expect(summary("Unread Elsewhere")).toEqual(
      expect.arrayContaining([
        "Shelves: favorites, owned",
        "Leaves it off To Read, which needs a book in Shisho",
        "Leaves out its 2 shelves, since Lists need a book in Shisho",
      ]),
    );
    expect(summary("Was Reference")).toContain(
      "Removes Reference and marks it Paused",
    );
    expect(summary("Was Reference")).not.toContain("Marks it Paused");
    expect(summary("Stays Reference")).toContain(
      "Marks it finished today and keeps it Reference",
    );
  });

  it("lists the export's To Read in its order, with what each book does", async () => {
    const toReadRow = (
      id: number,
      title: string,
      place: number,
      overrides: Partial<HistoryImportRowResponse> = {},
    ) =>
      importRow(id, title, {
        data: {
          ...importRow(id, title).data,
          status: "to_read",
          passes: [],
          rating_units: null,
        },
        to_read_place: place,
        plan: plan({ creates: [], rating_applies: false, to_read: "add" }),
        ...overrides,
      });
    const { user } = renderPage({
      draft: draftOf([
        toReadRow(1, "Third Pick", 3, {
          plan: plan({ creates: [], to_read: "read" }),
        }),
        toReadRow(2, "First Pick", 1),
        toReadRow(3, "Second Pick", 2, {
          target: "skip",
          book: null,
          plan: null,
        }),
        importRow(4, "Read Book"),
      ]),
    });

    const toRead = await screen.findByRole("region", { name: "To Read" });
    expect(toRead).toHaveTextContent(
      "3 books on your Goodreads To Read. Applying adds 1 book to the end of your To Read, in Goodreads' order.",
    );
    await user.click(
      within(toRead).getByRole("button", { name: "Show the order" }),
    );
    expect(
      within(toRead)
        .getAllByRole("listitem")
        .map((item) => item.textContent),
    ).toEqual([
      "1.First PickJoins your To Read",
      "2.Second PickNot added: skipped",
      "3.Third PickNot added: has a Read-through",
    ]);
  });

  it("summarizes the shelves and reveals every choice on demand", async () => {
    const { user } = renderPage({
      draft: {
        ...draftOf([importRow(1, "Glass Orchard")]),
        shelves: Array.from({ length: 12 }, (_, i) => ({
          name: `Shelf ${i}`,
          included: i < 9,
          rows: 1,
          books: 1,
          list: null,
        })),
      },
    });
    const shelves = within(
      await screen.findByRole("region", { name: "Shelves as Lists" }),
    );
    expect(shelves.getByText("9 of 12 ticked")).toBeVisible();
    const toggle = shelves.getByRole("button", {
      name: "Show shelves",
      expanded: false,
    });
    expect(shelves.queryByRole("group")).toBeNull();
    // The toggle points at a list that's there while it's closed.
    expect(
      document.getElementById(toggle.getAttribute("aria-controls") ?? ""),
    ).not.toBeNull();
    await user.click(toggle);
    const group = shelves.getByRole("group", { name: "Shelves as Lists" });
    expect(toggle).toHaveAttribute("aria-controls", group.id);
    expect(within(group).getAllByRole("checkbox")).toHaveLength(12);
    await user.click(
      shelves.getByRole("button", { name: "Hide shelves", expanded: true }),
    );
    expect(shelves.queryByRole("group")).toBeNull();
  });

  it("ticks and unticks each shelf, saving each choice as it's made", async () => {
    const draft = {
      ...draftOf([importRow(1, "Glass Orchard")]),
      shelves: [
        {
          name: "favorites",
          included: true,
          rows: 3,
          books: 2,
          list: { id: 9, name: "Favorites" },
        },
        { name: "cozy", included: true, rows: 1, books: 1, list: null },
        { name: "lost", included: true, rows: 2, books: 0, list: null },
        { name: "owned", included: false, rows: 4, books: 4, list: null },
      ],
    };
    const { served, user } = renderPage({ draft });

    const shelves = await screen.findByRole("region", {
      name: "Shelves as Lists",
    });
    // A few shelves start hidden too, so every import reads the same.
    expect(within(shelves).queryByRole("group")).toBeNull();
    await user.click(
      within(shelves).getByRole("button", { name: "Show shelves" }),
    );
    const outcome = (name: string) =>
      within(shelves).getByText(name).closest("li")?.textContent;
    expect(outcome("favorites")).toContain(
      "Adds 2 books to your List Favorites",
    );
    expect(outcome("cozy")).toContain("Creates a List with 1 book");
    expect(outcome("lost")).toContain("No matched books, so no List");
    expect(outcome("owned")).toContain("Left out");
    expect(
      within(shelves).getByRole("checkbox", { name: /^owned/ }),
    ).not.toBeChecked();

    await user.click(
      within(shelves).getByRole("checkbox", { name: /^favorites/ }),
    );
    await waitFor(() =>
      expect(last(served)).toMatchObject({
        method: "PATCH",
        path: "/api/reading/imports/draft/shelves",
        body: { id: 1, name: "favorites", included: false },
      }),
    );
  });

  it("says which Lists a matched book goes on, by its ticked shelves", async () => {
    const row = importRow(1, "Glass Orchard");
    // The server cuts a shelf's name to the longest List name, so this
    // one's List is "aaa…a".
    const long = "a".repeat(199) + " b";
    renderPage({
      draft: {
        ...draftOf([
          {
            ...row,
            data: {
              ...row.data,
              shelves: ["favorites", "FAVORITES", "owned", long],
            },
          },
        ]),
        shelves: [
          {
            name: "favorites",
            included: true,
            rows: 1,
            books: 1,
            list: { id: 9, name: "Favorites" },
          },
          { name: "owned", included: false, rows: 1, books: 1, list: null },
          // The server names a shelf as the export first has it; its List
          // gets the name cut to 200 characters.
          {
            name: long,
            included: true,
            rows: 1,
            books: 1,
            list: null,
          },
        ],
      },
    });
    await screen.findByRole("heading", { name: "Import from Goodreads" });
    // Each List by the name it has or will get, a long one cut short, with
    // the full names as a tooltip and for screen readers.
    const card = within(rowOf("Glass Orchard"));
    const clipped = `${"a".repeat(59)}…`;
    const lists = `Goes on 2 Lists: Favorites, ${"a".repeat(199)}`;
    expect(
      card.getByText(`Goes on 2 Lists: Favorites, ${clipped}`).closest("li"),
    ).toHaveAttribute("title", lists);
    expect(card.getByText(lists)).toHaveClass("sr-only");
    const shelves = `Shelves: favorites, FAVORITES, owned, ${long}`;
    expect(
      card
        .getByText(`Shelves: favorites, FAVORITES, owned, ${clipped}`)
        .closest("li"),
    ).toHaveAttribute("title", shelves);
  });

  it("cuts a long List name short in a shelf's outcome", async () => {
    const name = "b".repeat(120);
    const { user } = renderPage({
      draft: {
        ...draftOf([importRow(1, "Glass Orchard")]),
        shelves: [
          {
            name,
            included: true,
            rows: 1,
            books: 1,
            list: { id: 9, name },
          },
        ],
      },
    });
    const shelves = await screen.findByRole("region", {
      name: "Shelves as Lists",
    });
    await user.click(
      within(shelves).getByRole("button", { name: "Show shelves" }),
    );
    const outcome = within(shelves).getByText(
      `Adds 1 book to your List ${"b".repeat(59)}…`,
      { exact: false },
    );
    expect(outcome.closest("[title]")).toHaveAttribute(
      "title",
      `Adds 1 book to your List ${name}`,
    );
    expect(within(shelves).getByText(name)).toHaveClass("truncate");
    // Screen readers hear the List's whole name.
    expect(
      within(shelves).getByRole("checkbox", {
        name: new RegExp(`Adds 1 book to your List ${name} · 1 book`),
      }),
    ).toBeInTheDocument();
  });

  it("calls StoryGraph's shelves tags", async () => {
    renderPage({
      draft: {
        ...draftOf([importRow(1, "Glass Orchard")]),
        service: "storygraph",
        shelves: [
          { name: "comfort", included: true, rows: 1, books: 1, list: null },
        ],
      },
    });
    expect(
      await screen.findByRole("region", { name: "Tags as Lists" }),
    ).toBeVisible();
  });

  it("closes a Skip all left open on a draft another tab replaced", async () => {
    const unlinkedRow = (id: number, title: string) =>
      importRow(id, title, {
        group: "unlinked",
        candidates: [],
        target: "unlinked",
        book: null,
      });
    const { user } = renderPage({
      draft: draftOf([unlinkedRow(3, "Nowhere")]),
      respond: ({ path }, replace) => {
        if (!path.endsWith("/rows/bulk")) return undefined;
        replace({ ...draftOf([unlinkedRow(9, "Elsewhere")]), id: 2 });
        return Response.json(
          {
            error: {
              code: "conflict",
              message: "This import was discarded and another uploaded.",
            },
          },
          { status: 409 },
        );
      },
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    await user.click(
      screen.getByRole("button", { name: /Skip all Staying unlinked/ }),
    );
    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: /Skip/ }));

    expect(
      await screen.findByRole("button", {
        name: "Change where Elsewhere goes",
      }),
    ).toBeVisible();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("says what skipping a book does", async () => {
    renderPage({
      draft: draftOf([
        importRow(3, "Lantern Season", {
          group: "suggested",
          target: "skip",
          book: null,
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    expect(
      within(rowOf("Lantern Season")).getByText(
        "Skipped: nothing from Goodreads comes in for this book in this import, and what Shisho has stays as it is.",
      ),
    ).toBeVisible();
  });

  it("skips every book of a group after asking", async () => {
    const { served, user } = renderPage({ draft: draftOf(reviewRows) });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    await user.click(
      within(section("Staying unlinked")).getByRole("button", {
        name: "Skip all Staying unlinked",
      }),
    );
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent(
      "Nothing from the 1 book in Staying unlinked comes in with this import. You can undo the skips.",
    );
    await user.click(within(dialog).getByRole("button", { name: "Skip all" }));

    await waitFor(() =>
      expect(last(served)).toMatchObject({
        method: "POST",
        path: "/api/reading/imports/draft/rows/bulk",
        body: { id: 1, group: "unlinked", skip: true },
      }),
    );
  });

  it("offers Undo skip all once every book of a group is skipped", async () => {
    const { served, user } = renderPage({
      draft: draftOf([
        importRow(3, "Lantern Season", { group: "suggested" }),
        importRow(5, "Northbound", {
          group: "unlinked",
          candidates: [],
          target: "skip",
          book: null,
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    expect(
      within(section("Suggested matches")).queryByRole("button", {
        name: /Undo skip all/,
      }),
    ).toBeNull();
    expect(
      within(section("Staying unlinked")).queryByRole("button", {
        name: /^Skip all/,
      }),
    ).toBeNull();
    await user.click(
      within(section("Staying unlinked")).getByRole("button", {
        name: "Undo skip all Staying unlinked",
      }),
    );

    expect(last(served)).toMatchObject({
      method: "POST",
      path: "/api/reading/imports/draft/rows/bulk",
      body: { id: 1, group: "unlinked", unskip: true },
    });
  });
});
