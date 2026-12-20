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
  HistoryImportCard,
  HistoryImportCardParts,
  HistoryImportCombine,
  HistoryImportDuplicate,
  HistoryImportGroup,
  HistoryImportOutcome,
  HistoryImportOutcomeCombined,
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
  subtitle: null,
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
  ended: null,
  to_read: null,
  to_read_position: null,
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
  listening: null,
  left_out: false,
  ...overrides,
});

// audibleRow is an Audible entry stopped partway, which asks how it ended.
const audibleRow = (
  overrides: Partial<HistoryImportRowResponse> = {},
): HistoryImportRowResponse =>
  importRow(1, "The Glass Orchard", {
    group: "suggested",
    ready: false,
    data: {
      title: "The Glass Orchard",
      authors: ["Mara Quill"],
      identifiers: [{ type: "asin", value: "B0TESTORCH" }],
      format: "audio",
      status: "",
      passes: [
        {
          outcome: "",
          begin_day: "2026-03-01",
          end_day: "2026-03-02",
          paused: false,
        },
      ],
      read_count: 0,
      rating_units: null,
      shelves: [],
      to_read_order: null,
    },
    plan: plan({ creates: [], rating_applies: false }),
    listening: {
      first_day: "2026-03-01",
      last_day: "2026-03-02",
      seconds: 200 * 60,
      sessions: 2,
      new_sessions: 2,
      passes: [
        {
          seconds: 200 * 60,
          sessions: 2,
          begin_day: "2026-03-01",
          end_day: "2026-03-02",
          finish: "none",
          outcome: "",
          extra: false,
          asks: true,
          from_shisho: false,
        },
      ],
      extra: { seconds: 0, sessions: 0 },
    },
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
  existing_row_id: null,
  pass: 0,
  conflict: true,
  undated: false,
  shisho_days: { begin_day: "2026-03-01", end_day: "2026-03-10" },
  imported_days: { begin_day: "2026-03-01", end_day: "2026-03-09" },
};

// outcomeOf is what the server says applying one row on its own does,
// from its plan and choices.
const outcomeOf = (
  row: HistoryImportRowResponse,
): HistoryImportOutcome | null => {
  const p = row.plan;
  if (!p || row.target === null || row.target === "skip") return null;
  const choice = (pass: number) =>
    row.pass_choices[pass] ?? { keep_days: "book", duplicate: "" };
  // Shisho's call pairs a pass with no days with one that has them.
  const same = (c: HistoryImportCombine) => {
    const chosen = choice(c.pass).duplicate;
    return chosen === "" ? c.undated : chosen !== "separate";
  };
  const combined = [
    ...p.combines.map((c) => ({
      c,
      imported: c.conflict && choice(c.pass).keep_days === "read_through",
    })),
    ...p.duplicates.filter(same).map((c) => ({
      c,
      imported: choice(c.pass).duplicate === "same_imported_days",
    })),
  ].map(({ c, imported }): HistoryImportOutcomeCombined => {
    const after = {
      ...c.existing,
      ...(imported ? c.imported_days : c.shisho_days),
    };
    const filled =
      after.begin_day !== c.existing.begin_day ||
      after.end_day !== c.existing.end_day;
    return {
      before: c.existing,
      after,
      row_ids: [row.id],
      kind: imported
        ? "imported"
        : filled
          ? "filled"
          : c.conflict
            ? "kept"
            : "matched",
      conflict: c.conflict,
    };
  });
  return {
    created: p.creates.map((pass) => ({ pass, row_ids: [row.id] })),
    combined,
    apart: [],
    linked: Array.from({ length: p.links }, () => ({
      outcome: "finished" as const,
      begin_day: null,
      end_day: "2025-01-05",
      paused: false,
    })),
    joins: p.joins,
    rating_before: null,
    rating_after: p.rating_applies
      ? row.data.rating_units
      : p.links_rating
        ? 16
        : null,
    rating_row_id: p.rating_applies ? row.id : null,
    status_before: p.status ?? null,
    status_after: p.status_after ?? null,
  };
};

const SECTION_ORDER: HistoryImportGroup[] = [
  "needs_choice",
  "suggested",
  "confident",
  "unlinked",
];

// draftOf is a draft of the rows, each on a card of its own unless cards
// groups them by row id, with the outcome the server would give.
interface CardOf {
  rows: number[];
  outcome?: HistoryImportOutcome | null;
  rating?: number | null;
  parts?: HistoryImportCardParts | null;
}

const draftOf = (
  rows: HistoryImportRowResponse[],
  cards: CardOf[] = [],
): HistoryImportResponse => {
  const grouped = new Set(cards.flatMap((c) => c.rows));
  // A title left out is on no card.
  const all: CardOf[] = [
    ...cards,
    ...rows
      .filter((r) => !grouped.has(r.id) && !r.left_out)
      .map((r) => ({ rows: [r.id] })),
  ];
  const cardOf = ({
    rows: ids,
    outcome,
    rating = null,
    parts = null,
  }: CardOf): HistoryImportCard => {
    const of = rows.filter((r) => ids.includes(r.id));
    return {
      id: of[0].id,
      section: SECTION_ORDER.find((g) => of.some((r) => r.group === g))!,
      row_ids: of.map((r) => r.id),
      book_id:
        of.find((r) => r.target !== "unlinked" && r.book)?.book?.book.id ??
        null,
      outcome: outcome === undefined ? outcomeOf(of[0]) : outcome,
      rating,
      parts,
    };
  };
  return {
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
    sessions_created: 0,
    rows,
    undecided: rows.filter(
      (r) => !r.confirmed && r.target !== "skip" && !r.left_out,
    ).length,
    shelves: [],
    cards: all
      .map(cardOf)
      .sort((a, b) => (a.row_ids[0] ?? 0) - (b.row_ids[0] ?? 0)),
  };
};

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
        : new Response(null, { status: 204 });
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

// rowOf is the card of the book, or of the row with no book, by title.
const rowOf = (title: string) =>
  screen.getAllByRole("listitem", { name: title })[0];

// openSection opens a section, as one whose every book is decided starts
// closed.
const openSection = async (
  user: ReturnType<typeof userEvent.setup>,
  name: string,
) => {
  await user.click(
    screen.getByRole("button", { name: `Show ${name}`, expanded: false }),
  );
};

// expand opens a folded card, as a decided one starts.
const expand = async (
  user: ReturnType<typeof userEvent.setup>,
  title: string,
) => {
  await user.click(
    within(rowOf(title)).getByRole("button", {
      name: `Show ${title}`,
      expanded: false,
    }),
  );
};

// summaryOf is each line of a card's summary, without the lines under
// it, and those lines.
const summaryOf = (title: string) =>
  Array.from(
    within(rowOf(title)).getByRole("list", { name: "What importing does" })
      .children,
  ).map((item) => {
    const line = item.cloneNode(true) as HTMLElement;
    const items = Array.from(line.querySelectorAll("ul li")).map(
      (li) => li.textContent,
    );
    line.querySelector("ul")?.remove();
    return { line: line.textContent, items };
  });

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
      "Matched",
      "Suggested matches",
      "Needs a choice",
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
      await screen.findByText("Imported from Goodreads: 3 Read-throughs added"),
    ).toBeVisible();
  });

  it("chooses whose dates a conflict keeps", async () => {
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

  it("offers one way to join a duplicate when both keep the same dates", async () => {
    // Shisho's Read-through has no dates, so keeping its dates fills them
    // all from the import, as using the import's dates does.
    const undated: HistoryImportCombine = {
      ...conflict,
      conflict: false,
      existing: { ...conflict.existing, begin_day: null, end_day: null },
      imported: {
        ...conflict.imported,
        begin_day: "2026-03-01",
        end_day: "2026-03-09",
      },
      shisho_days: { begin_day: "2026-03-01", end_day: "2026-03-09" },
      imported_days: { begin_day: "2026-03-01", end_day: "2026-03-09" },
    };
    const render = (duplicate: HistoryImportDuplicate) =>
      renderPage({
        draft: draftOf([
          importRow(7, "Ember Tide", {
            plan: plan({ duplicates: [undated] }),
            pass_choices: [{ keep_days: "book", duplicate }],
          }),
        ]),
      });
    const same = async () => {
      await screen.findByRole("heading", { name: "Import from Goodreads" });
      const row = within(rowOf("Ember Tide"));
      expect(
        row.queryByRole("radio", { name: /keep Shisho's dates/ }),
      ).toBeNull();
      expect(
        row.queryByRole("radio", { name: /use Goodreads' dates/ }),
      ).toBeNull();
      return row.getByRole("radio", {
        name: "Same one Mar 1, 2026 to Mar 9, 2026",
      });
    };

    const { served, user } = render("separate");
    const choice = await same();
    expect(choice).not.toBeChecked();
    await user.click(choice);
    expect(last(served)?.body).toMatchObject({
      pass: 0,
      duplicate: "same_book_days",
    });
    cleanup();

    // Either way of saying it was the same one shows as this choice.
    render("same_imported_days");
    expect(await same()).toBeChecked();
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
    // Skipped, each folds out of the way until opened, and so does each
    // section.
    await openSection(user, "Needs a choice");
    await openSection(user, "Suggested matches");
    await openSection(user, "Staying unlinked");
    await expand(user, "Lantern Season");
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

    await expand(user, "Northbound");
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
    await expand(user, "Twin Tide");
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
    // The library follows "In Shisho", as a book's page names it.
    expect(
      within(rowOf("Lantern Season")).getByText("In Shisho"),
    ).toHaveTextContent(/^In Shisho$/);
    cleanup();

    const { user } = renderPage({ draft: draftOf(reviewRows), libraries: 2 });
    await screen.findByRole("heading", { name: "Import from Goodreads" });
    await waitFor(() =>
      expect(
        within(rowOf("Lantern Season")).getByText("In Shisho"),
      ).toHaveTextContent("In Shisho · Novels"),
    );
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
      existing_row_id: null,
      pass: 0,
      conflict: false,
      undated: false,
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
    const summary = (title: string) => summaryOf(title).map((l) => l.line);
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
    // A Read-through that takes a day it lacked is filled in, though
    // Shisho's other day won.
    expect(summary("Kept And Filled")).toContain(
      "Fills in missing dates on 1 Read-through you have",
    );
    expect(summary("Rated Unlinked")).toContainEqual(
      expect.stringMatching(
        /^Gives the book the Rating its unlinked Read-throughs have:/,
      ),
    );
    expect(
      within(rowOf("Rated Unlinked")).getByRole("img", {
        name: "Rated 4 stars",
      }),
    ).toBeVisible();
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
    expect(within(rowOf("Unread")).getByText("To Read, #1")).toBeVisible();
    expect(
      within(rowOf("Unread Elsewhere")).getByText("Shelves: favorites, owned"),
    ).toBeVisible();
    expect(summary("Unread Elsewhere")).toEqual(
      expect.arrayContaining([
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

  it("says Reference goes when a later entry removes it, whatever an earlier one chose", async () => {
    const pass = (outcome: "underway" | "finished") => ({
      outcome,
      begin_day: "2026-03-01",
      end_day: outcome === "finished" ? "2026-03-10" : null,
      paused: false,
    });
    const first = importRow(31, "Field Guide", {
      group: "needs_choice",
      reference: "finish",
      plan: plan({ creates: [pass("finished")], needs_reference_choice: true }),
    });
    const second = importRow(32, "Field Guide", {
      group: "needs_choice",
      reference: "remove_reference",
      plan: plan({ creates: [pass("underway")], needs_reference_choice: true }),
    });
    renderPage({
      draft: draftOf(
        [first, second],
        [
          {
            rows: [31, 32],
            outcome: {
              ...outcomeOf(first)!,
              status_before: "reference",
              status_after: "currently_reading",
            },
          },
        ],
      ),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const lines = summaryOf("Field Guide").map((l) => l.line);
    expect(lines).toContain("Removes Reference and marks it Currently Reading");
    expect(lines).not.toContain(
      "Marks it finished today and keeps it Reference",
    );
  });

  it("puts a book on a List only for its entries going to the book", async () => {
    const onBook = importRow(51, "Glass Orchard");
    const kept = importRow(52, "Glass Orchard", {
      group: "unlinked",
      target: "unlinked",
      book: null,
    });
    renderPage({
      draft: {
        ...draftOf(
          [onBook, { ...kept, data: { ...kept.data, shelves: ["favorites"] } }],
          [{ rows: [51, 52] }],
        ),
        shelves: [
          {
            name: "favorites",
            included: true,
            rows: 1,
            books: 0,
            list: { id: 9, name: "Favorites" },
          },
        ],
      },
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const lines = summaryOf("Glass Orchard").map((l) => l.line);
    expect(lines.some((line) => line?.startsWith("Goes on"))).toBe(false);
  });

  it("names where a card goes by its first entry not skipped", async () => {
    renderPage({
      draft: draftOf(
        [
          importRow(41, "Faraway Shore", {
            group: "unlinked",
            target: "skip",
            book: null,
          }),
          importRow(42, "Faraway Shore", {
            group: "unlinked",
            target: "unlinked",
            book: null,
          }),
        ],
        [{ rows: [41, 42] }],
      ),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const card = within(rowOf("Faraway Shore"));
    expect(
      card.getByRole("heading", { level: 3, name: "Unlinked" }),
    ).toBeVisible();
    expect(card.queryByText("Choose where this goes")).toBeNull();
  });

  // Two editions in the export that both match Court of Frost: one stopped,
  // one finished.
  const frost = suggestion(20, "Court of Frost");
  const stopped = {
    outcome: "abandoned" as const,
    begin_day: "2024-01-02",
    end_day: "2024-01-20",
    paused: false,
  };
  const finished = {
    outcome: "finished" as const,
    begin_day: "2025-02-01",
    end_day: "2025-02-09",
    paused: false,
  };
  const editions = (
    overrides: Partial<HistoryImportRowResponse> = {},
  ): HistoryImportRowResponse[] => [
    importRow(21, "Court of Frost (Illustrated)", {
      book: frost,
      candidates: [frost],
      data: {
        ...importRow(21, "Court of Frost (Illustrated)").data,
        status: "did_not_finish",
        passes: [stopped],
        rating_units: 12,
      },
      plan: plan({ creates: [stopped], status_after: "did_not_finish" }),
    }),
    importRow(22, "Court of Frost (Audio)", {
      group: "suggested",
      book: frost,
      candidates: [frost],
      data: {
        ...importRow(22, "Court of Frost (Audio)").data,
        passes: [finished],
        rating_units: 18,
      },
      plan: plan({ creates: [finished], status_after: "read" }),
      ...overrides,
    }),
  ];
  const editionsCard = {
    rows: [21, 22],
    outcome: {
      created: [
        { pass: stopped, row_ids: [21] },
        { pass: finished, row_ids: [22] },
      ],
      combined: [],
      linked: [],
      apart: [],
      joins: 0,
      rating_before: null,
      rating_after: 18,
      rating_row_id: 22,
      status_before: null,
      status_after: "read" as const,
    },
  };

  it("puts the entries matching one book on one card, counted as one book", async () => {
    const { served, user } = renderPage({
      draft: draftOf(editions(), [editionsCard]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    expect(
      screen.getAllByRole("listitem", { name: "Court of Frost" }),
    ).toHaveLength(1);
    // Its least sure entry is a suggestion, so the card is too.
    expect(
      within(section("Suggested matches")).getByRole("listitem", {
        name: "Court of Frost",
      }),
    ).toBeVisible();
    expect(screen.queryByRole("region", { name: /^Matched/ })).toBeNull();
    expect(
      within(section("Suggested matches")).getByRole("heading", { level: 2 }),
    ).toHaveTextContent(/1 book$/);
    expect(screen.getByText("1 book left to confirm or skip.")).toBeVisible();

    const card = within(rowOf("Court of Frost"));
    expect(card.getByText("From Goodreads · 2 entries")).toBeVisible();
    expect(
      card.getAllByRole("heading", { level: 4 }).map((h) => h.textContent),
    ).toEqual([
      "Entry 1: Court of Frost (Illustrated)",
      "Entry 2: Court of Frost (Audio)",
    ]);

    // The summary is the book's once both are in: each Read-through with
    // its dates and entry, the status the later one leaves, and whose
    // Rating it takes.
    const summary = summaryOf("Court of Frost");
    expect(summary[0].line).toBe("Adds 2 Read-throughs");
    expect(summary[0].items).toEqual([
      expect.stringMatching(/^Did Not Finish, .*\(entry 1\)$/),
      expect.stringMatching(/^Finished, .*\(entry 2\)$/),
    ]);
    expect(summary.map((l) => l.line)).toContain("Marks it Read");
    expect(summary.map((l) => l.line)).not.toContain("Marks it Did Not Finish");
    expect(summary.map((l) => l.line)).toContainEqual(
      expect.stringMatching(/^Brings in its Rating: .* \(entry 2\)$/),
    );
    expect(
      card.getAllByRole("img", { name: "Rated 4.5 stars" }),
    ).not.toHaveLength(0);

    // One Confirm confirms every entry of the card.
    await user.click(
      card.getByRole("button", { name: "Confirm Court of Frost" }),
    );
    expect(last(served)).toMatchObject({
      method: "POST",
      path: "/api/reading/imports/draft/rows/bulk",
      body: { id: 1, card: 21, confirm: true },
    });
  });

  it("asks which of two entries' dates to keep by their numbers on the card", async () => {
    const { served, user } = renderPage({
      draft: draftOf(
        editions({
          plan: plan({
            creates: [],
            combines: [{ ...conflict, existing_row_id: 21 }],
            status_after: "read",
          }),
        }),
        [editionsCard],
      ),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const card = within(rowOf("Court of Frost"));
    expect(
      card.queryByRole("radiogroup", {
        name: "Which dates should Shisho keep?",
      }),
      "a choice between entries isn't about Shisho's dates",
    ).toBeNull();
    const choice = within(
      card.getByRole("radiogroup", {
        name: "Entries 1 and 2 are one Read-through with different dates. Which should Shisho keep?",
      }),
    );
    expect(
      choice.getByRole("radio", { name: /Entry 1's dates/ }),
    ).toBeChecked();
    await user.click(choice.getByRole("radio", { name: /Entry 2's dates/ }));

    expect(last(served)).toMatchObject({
      method: "PATCH",
      path: "/api/reading/imports/draft/rows/22",
      body: { pass: 0, keep_days: "read_through" },
    });
  });

  it("keeps a skipped entry on its card, and undoing the skip puts it back on that book", async () => {
    const { served, user } = renderPage({
      draft: draftOf(
        editions({
          target: "skip",
          // It matched two books; the skip remembers which it was on.
          candidates: [frost, suggestion(30, "Court of Frost", "Comics")],
          plan: null,
        }),
        [{ ...editionsCard, outcome: outcomeOf(editions()[0]) }],
      ),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const card = within(rowOf("Court of Frost"));
    expect(card.getByText("Skipped")).toBeVisible();
    expect(summaryOf("Court of Frost")[0].line).toBe("Adds 1 Read-through");
    await user.click(
      card.getByRole("button", {
        name: "Undo skip entry 2, Court of Frost (Audio)",
      }),
    );

    expect(last(served)).toMatchObject({
      method: "PATCH",
      path: "/api/reading/imports/draft/rows/22",
      body: { target: "book", book_id: 20, confirmed: false },
    });
  });

  it("names what Shisho has when the export has a book underway that Shisho has ended", async () => {
    const underway = (begin: string | null) => ({
      outcome: "underway" as const,
      begin_day: begin,
      end_day: null,
      paused: false,
    });
    const ended = {
      pass: {
        outcome: "finished" as const,
        begin_day: "2025-11-01",
        end_day: "2025-12-20",
        paused: false,
      },
      row_id: null,
    };
    const reading = (
      id: number,
      title: string,
      begin: string | null,
    ): HistoryImportRowResponse =>
      importRow(id, title, {
        data: {
          ...importRow(id, title).data,
          status: "currently_reading",
          passes: [underway(begin)],
        },
        plan: plan({ creates: [underway(begin)], ended }),
      });
    renderPage({
      draft: draftOf([
        reading(1, "Jade Legacy", "2025-11-15"),
        reading(2, "Jade War", null),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    expect(
      within(rowOf("Jade Legacy")).getByText(/says you started/),
    ).toHaveTextContent(
      /^Goodreads says you started this on Nov 15, 2025 and are still reading it, but Shisho has you finishing it after that: Finished, .+\. Bringing it in adds a Read-through that's still going\. Skip it if you finished it and Goodreads is out of date\.$/,
    );
    expect(
      within(rowOf("Jade War")).getByText(/no start date/),
    ).toHaveTextContent(
      /^Goodreads says you're reading this, with no start date, and Shisho has you finishing it: Finished, .+\. Keep it if you started it again after that, and it comes in as a new Read-through that's still going\. Skip it if Goodreads is out of date\.$/,
    );
  });

  it("lists the sections surest first, closing one once every book in it is decided", async () => {
    const { user } = renderPage({
      draft: draftOf([
        importRow(1, "Glass Orchard", { confirmed: true }),
        importRow(2, "Lantern Season", { group: "suggested" }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    expect(
      screen.getByRole("button", { name: "Show Matched", expanded: false }),
    ).toBeVisible();
    expect(
      screen.queryByRole("listitem", { name: "Glass Orchard" }),
    ).toBeNull();
    expect(rowOf("Lantern Season")).toBeVisible();

    await openSection(user, "Matched");
    expect(rowOf("Glass Orchard")).toBeVisible();
    await user.click(
      screen.getByRole("button", {
        name: "Hide Suggested matches",
        expanded: true,
      }),
    );
    expect(
      screen.queryByRole("listitem", { name: "Lantern Season" }),
    ).toBeNull();
  });

  it("folds a decided card to a line, and opens it again to change it", async () => {
    const { served, user } = renderPage({
      draft: draftOf([
        importRow(1, "Glass Orchard", { confirmed: true }),
        importRow(2, "Lantern Season"),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    // The confirmed one is a line, with what it does in short.
    const folded = within(rowOf("Glass Orchard"));
    expect(folded.getByText("Confirmed")).toBeVisible();
    expect(folded.getByText(/^Adds 1 Read-through/)).toBeVisible();
    expect(folded.queryByText(/^From Goodreads/)).toBeNull();
    expect(folded.queryByRole("button", { name: /^Skip/ })).toBeNull();
    // The one to review stays open.
    expect(
      within(rowOf("Lantern Season")).getByText("From Goodreads"),
    ).toBeVisible();

    await expand(user, "Glass Orchard");
    const open = within(rowOf("Glass Orchard"));
    expect(open.getByText("From Goodreads")).toBeVisible();
    expect(
      open.getByRole("button", { name: "Hide Glass Orchard", expanded: true }),
    ).toBeVisible();
    await user.click(
      open.getByRole("button", { name: "Undo confirm Glass Orchard" }),
    );
    expect(last(served)).toMatchObject({
      method: "POST",
      path: "/api/reading/imports/draft/rows/bulk",
      body: {
        id: 1,
        card: 1,
        row_ids: [1],
        card_book_id: 1,
        unconfirm: true,
      },
    });
  });

  it("shows titles and subtitles apart, as a book's page does, with each Rating by its title", async () => {
    const row = importRow(1, "The Subtle Art: A Counterintuitive Approach", {
      book: {
        ...suggestion(1, "The Subtle Art"),
        subtitle: "A Counterintuitive Approach",
      },
    });
    renderPage({
      draft: draftOf([row], [{ rows: [1], rating: 12 }]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    // Named with its subtitle, which tells volumes of a series apart.
    const card = within(rowOf("The Subtle Art: A Counterintuitive Approach"));
    expect(card.getByRole("link", { name: "The Subtle Art" })).toBeVisible();
    expect(
      card.getByRole("heading", { level: 4, name: "The Subtle Art" }),
    ).toBeVisible();
    // The book's and the entry's.
    expect(card.getAllByText("A Counterintuitive Approach")).toHaveLength(2);
    expect(card.getAllByText("by Ann Author")).toHaveLength(2);
    const entry = within(
      card
        .getByRole("heading", { level: 4, name: "The Subtle Art" })
        .closest("li") as HTMLElement,
    );
    // Each Rating sits beside its own title.
    expect(
      card.getByRole("link", { name: "The Subtle Art" }).parentElement,
    ).toContainElement(card.getByRole("img", { name: "Rated 3 stars" }));
    expect(
      entry.getByRole("heading", { level: 4 }).parentElement,
    ).toContainElement(entry.getByRole("img", { name: "Rated 4.5 stars" }));
    expect(entry.getByText(/^Finished, /)).not.toContainElement(
      entry.getByRole("img", { name: "Rated 4.5 stars" }),
    );
  });

  it("says where on To Read a book joining it lands, or stays", async () => {
    renderPage({
      draft: draftOf([
        importRow(9, "Queued", {
          data: {
            ...importRow(9, "Queued").data,
            status: "to_read",
            passes: [],
            rating_units: null,
          },
          to_read_place: 2,
          plan: plan({
            creates: [],
            rating_applies: false,
            status: "to_read",
            status_after: "to_read",
            to_read: "queued",
            to_read_position: 4,
          }),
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
            to_read_position: 18,
          }),
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    expect(summaryOf("Unread").map((l) => l.line)).toContain(
      "Adds it to the end of your To Read, at #18",
    );
    expect(summaryOf("Queued").map((l) => l.line)).toContain(
      "Already on your To Read at #4, where it stays",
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
        toReadRow(2, "First Pick", 1, {
          plan: plan({
            creates: [],
            rating_applies: false,
            to_read: "add",
            to_read_position: 5,
          }),
        }),
        toReadRow(3, "Second Pick", 2, {
          target: "skip",
          book: null,
          plan: null,
        }),
        toReadRow(5, "Fourth Pick", 4, {
          group: "unlinked",
          candidates: [],
          target: "unlinked",
          book: null,
          plan: plan({
            creates: [],
            rating_applies: false,
            to_read: "unlinked",
          }),
        }),
        importRow(4, "Read Book"),
      ]),
    });

    const toRead = await screen.findByRole("region", { name: "To Read" });
    expect(toRead).toHaveTextContent(
      "4 books on your Goodreads To Read. Applying adds 1 book to the end of your To Read, at #5, in Goodreads' order.",
    );
    await user.click(
      within(toRead).getByRole("button", { name: "Show the order" }),
    );
    const order = () =>
      within(toRead)
        .getAllByRole("listitem")
        .map((item) => item.textContent);
    // Books Shisho doesn't have add nothing, so they wait for the switch.
    expect(order()).toEqual([
      "1.First PickJoins your To Read at #5",
      "3.Third PickNot added: has a Read-through",
    ]);
    await user.click(
      within(toRead).getByRole("switch", {
        name: "Include the 2 books not in Shisho",
      }),
    );
    expect(order()).toEqual([
      "1.First PickJoins your To Read at #5",
      "2.Second PickNot added: skipped",
      "3.Third PickNot added: has a Read-through",
      "4.Fourth PickNot added: no book in Shisho",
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

  it("says how to get Audible's export and takes its zip", async () => {
    const { served, user } = renderPage({
      respond: ({ method }) =>
        method === "POST"
          ? Response.json(
              { ...draftOf([audibleRow()]), service: "audible" },
              { status: 201 },
            )
          : undefined,
    });

    await screen.findByRole("button", { name: "Upload export" });
    expect(
      screen.getByRole("link", { name: "data request page" }),
    ).toHaveAttribute(
      "href",
      "https://www.amazon.com/hz/privacy-central/data-requests/preview.html",
    );
    expect(screen.getByText(/can take up to a month/)).toBeVisible();
    expect(
      screen.getByText(/Shisho reads only the listening history and library/),
    ).toBeVisible();
    expect(screen.getByLabelText("Export file")).toHaveAttribute(
      "accept",
      expect.stringContaining(".zip"),
    );
    await chooseFile(user, "Audible.zip");

    expect(
      await screen.findByRole("heading", { name: "Import from Audible" }),
    ).toBeVisible();
    expect(served.find((r) => r.method === "POST")?.path).toBe(
      "/api/reading/imports",
    );
  });

  it("says each Audible book's listening and how Shisho decided it finished", async () => {
    renderPage({
      draft: {
        ...draftOf([
          audibleRow({
            group: "confident",
            listening: {
              first_day: "2026-01-01",
              last_day: "2026-05-03",
              seconds: 23 * 3600,
              sessions: 9,
              new_sessions: 9,
              passes: [
                {
                  seconds: 10 * 3600,
                  sessions: 4,
                  begin_day: "2026-01-01",
                  end_day: "2026-01-12",
                  finish: "reset",
                  outcome: "finished",
                  extra: false,
                  asks: false,
                  from_shisho: false,
                },
                {
                  seconds: 10 * 3600,
                  sessions: 3,
                  begin_day: "2026-05-01",
                  end_day: "2026-05-03",
                  finish: "end",
                  outcome: "finished",
                  extra: false,
                  asks: false,
                  from_shisho: false,
                },
              ],
              extra: { seconds: 3 * 3600, sessions: 2 },
            },
            data: {
              ...audibleRow().data,
              passes: [
                {
                  outcome: "finished",
                  begin_day: "2026-01-01",
                  end_day: "2026-01-12",
                  paused: false,
                },
                {
                  outcome: "finished",
                  begin_day: "2026-05-01",
                  end_day: "2026-05-03",
                  paused: false,
                },
              ],
            },
          }),
        ]),
        service: "audible",
      },
    });

    await screen.findByRole("heading", { name: "Import from Audible" });
    const row = within(rowOf("The Glass Orchard"));
    // The card's summary says the whole, so there's no line for it.
    expect(row.queryByText(/^Listened Jan/)).toBeNull();
    expect(
      row.getByText(
        "Finished, Jan 1, 2026 to Jan 12, 2026: 10h 0m in 4 sessions, listened to the end",
      ),
    ).toBeVisible();
    expect(
      row.getByText(
        "Finished, May 1, 2026 to May 3, 2026: 10h 0m in 3 sessions, listened to the end",
      ),
    ).toBeVisible();
    expect(
      row.getByText(
        "Listened again after finishing: 3h 0m in 2 sessions, with no Read-through of its own",
      ),
    ).toBeVisible();
  });

  it("says a book's listening once, by its pass", async () => {
    renderPage({
      draft: {
        ...draftOf([
          audibleRow({
            listening: {
              ...audibleRow().listening!,
              new_sessions: 1,
            },
          }),
        ]),
        service: "audible",
      },
    });

    await screen.findByRole("heading", { name: "Import from Audible" });
    const row = within(rowOf("The Glass Orchard"));
    expect(
      row.getByText(
        "Stopped partway, Mar 1, 2026 to Mar 2, 2026: 3h 20m in 2 sessions",
      ),
    ).toBeVisible();
    expect(row.queryByText(/^Listened /)).toBeNull();
    expect(row.queryByText(/1 new/)).toBeNull();
  });

  it("opens a pass's listening sessions, to show where each began and ended", async () => {
    const { served, user } = renderPage({
      draft: { ...draftOf([audibleRow()]), service: "audible" },
      respond: (request) =>
        request.method === "GET" &&
        request.path === "/api/reading/imports/draft/rows/1/sessions"
          ? Response.json([
              {
                day: "2026-02-01",
                seconds: 60,
                start_percentage: 0,
                end_percentage: 0.001,
                pass: 0,
              },
              {
                day: "2026-03-01",
                seconds: 3600,
                start_percentage: 0,
                end_percentage: 0.3,
                pass: 0,
              },
              {
                day: "2026-03-09",
                seconds: 600,
                start_percentage: 0.1,
                end_percentage: 0.12,
                pass: -1,
              },
            ])
          : undefined,
    });

    await screen.findByRole("heading", { name: "Import from Audible" });
    const row = within(rowOf("The Glass Orchard"));
    expect(
      served.some((r) => r.path.endsWith("/sessions")),
      "fetched only when opened",
    ).toBe(false);
    await user.click(row.getByRole("button", { name: "Show sessions" }));

    const list = await row.findByRole("list", { name: "Listening sessions" });
    expect(
      within(list)
        .getAllByRole("listitem")
        .map((item) => item.textContent),
    ).toEqual(["Feb 1, 2026 · 1m · at 0%", "Mar 1, 2026 · 1h 0m · 0% to 30%"]);

    await user.click(row.getByRole("button", { name: "Hide sessions" }));
    expect(row.queryByRole("list", { name: "Listening sessions" })).toBeNull();
  });

  it("asks how an Audible book that stopped partway ended before it can be confirmed", async () => {
    const { served, user } = renderPage({
      draft: { ...draftOf([audibleRow()]), service: "audible" },
    });

    await screen.findByRole("heading", { name: "Import from Audible" });
    const row = within(rowOf("The Glass Orchard"));
    expect(
      row.getByText(
        "Stopped partway, Mar 1, 2026 to Mar 2, 2026: 3h 20m in 2 sessions",
      ),
    ).toBeVisible();
    expect(
      row.queryByRole("button", { name: "Confirm The Glass Orchard" }),
    ).toBeNull();
    expect(
      row.getByRole("radio", { name: /Did Not Finish/ }),
    ).not.toBeChecked();
    await user.click(row.getByRole("radio", { name: /Still listening/ }));

    expect(last(served)).toMatchObject({
      method: "PATCH",
      path: "/api/reading/imports/draft/rows/1",
      body: { pass: 0, outcome: "underway" },
    });
  });

  it("says an unanswered Audible book waits on the answer, and stays open once answered", async () => {
    const answered = audibleRow({
      confirmed: true,
      ready: true,
      data: {
        ...audibleRow().data,
        passes: [
          {
            outcome: "underway",
            begin_day: "2026-03-01",
            end_day: null,
            paused: false,
          },
        ],
      },
      listening: {
        ...audibleRow().listening!,
        passes: [{ ...audibleRow().listening!.passes[0], outcome: "underway" }],
      },
    });
    // Another book left to decide keeps the section open.
    const other = importRow(2, "Saltwater Hymn", { group: "suggested" });
    const { user } = renderPage({
      draft: { ...draftOf([audibleRow(), other]), service: "audible" },
      respond: (request, replace) => {
        if (request.method !== "PATCH") return undefined;
        const next = {
          ...draftOf([answered, other]),
          service: "audible" as const,
        };
        replace(next);
        return Response.json(next);
      },
    });

    await screen.findByRole("heading", { name: "Import from Audible" });
    expect(
      screen.getByText("Waits for your answer below about how it ended"),
    ).toBeVisible();
    expect(screen.getByText("Adds 2 listening sessions")).toBeVisible();
    const row = within(rowOf("The Glass Orchard"));
    await user.click(row.getByRole("radio", { name: /Still listening/ }));

    await waitFor(() =>
      expect(
        screen.queryByText("Waits for your answer below about how it ended"),
      ).toBeNull(),
    );
    // Answering confirms it, but it stays open to show what it brings in.
    expect(
      within(rowOf("The Glass Orchard")).getByRole("radio", {
        name: /Still listening/,
      }),
    ).toBeChecked();
  });

  it("keeps a section open when its last book left to decide is answered", async () => {
    const answered = audibleRow({
      confirmed: true,
      ready: true,
      data: {
        ...audibleRow().data,
        passes: [
          {
            outcome: "underway",
            begin_day: "2026-03-01",
            end_day: null,
            paused: false,
          },
        ],
      },
      listening: {
        ...audibleRow().listening!,
        passes: [{ ...audibleRow().listening!.passes[0], outcome: "underway" }],
      },
    });
    const { user } = renderPage({
      draft: { ...draftOf([audibleRow()]), service: "audible" },
      respond: (request, replace) => {
        if (request.method !== "PATCH") return undefined;
        const next = { ...draftOf([answered]), service: "audible" as const };
        replace(next);
        return Response.json(next);
      },
    });

    await screen.findByRole("heading", { name: "Import from Audible" });
    const row = within(rowOf("The Glass Orchard"));
    await user.click(row.getByRole("radio", { name: /Still listening/ }));

    await waitFor(() =>
      expect(
        screen.queryByText("Waits for your answer below about how it ended"),
      ).toBeNull(),
    );
    expect(
      within(rowOf("The Glass Orchard")).getByRole("radio", {
        name: /Still listening/,
      }),
    ).toBeChecked();
  });

  it("says Audible's matches without authors were found by title alone", async () => {
    const authorless = audibleRow({
      data: { ...audibleRow().data, authors: [] },
    });
    renderPage({ draft: { ...draftOf([authorless]), service: "audible" } });

    expect(
      await screen.findByText(
        "Check the matches Shisho found by title alone, since the export names no authors.",
      ),
    ).toBeVisible();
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
    const { user } = renderPage({
      draft: draftOf([
        importRow(3, "Lantern Season", {
          group: "suggested",
          target: "skip",
          book: null,
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    await openSection(user, "Suggested matches");
    const card = within(rowOf("Lantern Season"));
    expect(card.getByText("Skipped")).toBeVisible();
    expect(card.getByText("Nothing from Goodreads comes in")).toBeVisible();
    await expand(user, "Lantern Season");
    expect(
      within(rowOf("Lantern Season")).getByText(
        "Skipped: nothing from Goodreads comes in for this book in this import, and what Shisho has stays as it is.",
      ),
    ).toBeVisible();
  });

  it("says keeping a book with no match unlinked lets it be linked later", async () => {
    const { user } = renderPage({
      draft: draftOf([
        importRow(4, "Faraway Shore", {
          group: "unlinked",
          target: "unlinked",
          book: null,
        }),
        importRow(5, "Distant Harbor", {
          group: "unlinked",
          target: "unlinked",
          book: null,
          confirmed: true,
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    expect(
      screen.getByText(
        "Shisho found no match. Keep a book unlinked to bring it in as Read-throughs you can link to a book later in Reading History. Skip it and none of it comes in.",
      ),
    ).toBeVisible();
    expect(summaryOf("Faraway Shore")[0].line).toBe(
      "Adds 1 unlinked Read-through, to link to a book later",
    );
    // Its buttons say what confirming does.
    expect(
      screen.getByRole("button", { name: "Keep all unlinked" }),
    ).toBeVisible();
    expect(
      within(rowOf("Faraway Shore")).getByRole("button", {
        name: "Keep unlinked Faraway Shore",
      }),
    ).toBeVisible();
    expect(
      within(rowOf("Distant Harbor")).getByText("Kept unlinked"),
    ).toBeVisible();
    await expand(user, "Distant Harbor");
    expect(
      within(rowOf("Distant Harbor")).getByRole("button", {
        name: "Undo keep Distant Harbor",
      }),
    ).toBeVisible();
    expect(
      screen.queryByRole("button", { name: /^(Undo )?Confirm/ }),
    ).toBeNull();
    expect(screen.queryByText("Confirmed")).toBeNull();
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

  it("takes a Read-through with no dates as the same one as Shisho's unless told otherwise", async () => {
    const undated: HistoryImportCombine = {
      ...conflict,
      conflict: false,
      undated: true,
      existing: { ...conflict.existing, begin_day: null, end_day: null },
      shisho_days: { begin_day: "2026-03-01", end_day: "2026-03-09" },
      imported_days: { begin_day: "2026-03-01", end_day: "2026-03-09" },
    };
    const { served, user } = renderPage({
      draft: draftOf([
        importRow(7, "Ember Tide", {
          plan: plan({ duplicates: [undated] }),
          pass_choices: [{ keep_days: "book", duplicate: "" }],
        }),
      ]),
    });

    await screen.findByRole("heading", { name: "Import from Goodreads" });
    const row = within(rowOf("Ember Tide"));
    expect(
      row.getByRole("radio", { name: "Same one Mar 1, 2026 to Mar 9, 2026" }),
    ).toBeChecked();
    await user.click(row.getByRole("radio", { name: /They're separate/ }));
    expect(last(served)?.body).toMatchObject({
      pass: 0,
      duplicate: "separate",
    });
  });

  describe("an Audible book's corrections", () => {
    const finished = audibleRow({
      group: "confident",
      ready: true,
      data: {
        ...audibleRow().data,
        passes: [
          {
            outcome: "finished",
            begin_day: "2026-03-01",
            end_day: "2026-03-02",
            paused: false,
          },
        ],
      },
      listening: {
        ...audibleRow().listening!,
        passes: [
          {
            ...audibleRow().listening!.passes[0],
            finish: "end",
            outcome: "finished",
            asks: false,
          },
        ],
        extra: { seconds: 3600, sessions: 2 },
      },
    });

    it("changes a finish Shisho worked out", async () => {
      const { served, user } = renderPage({
        draft: { ...draftOf([finished]), service: "audible" },
      });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const row = within(rowOf("The Glass Orchard"));
      expect(row.queryByRole("radio", { name: /Did Not Finish/ })).toBeNull();
      await user.click(
        row.getByRole("button", { name: "Change how it ended" }),
      );
      expect(
        row.getByRole("radio", { name: /Finished As Shisho/ }),
      ).toBeChecked();
      await user.click(row.getByRole("radio", { name: /Did Not Finish/ }));
      expect(last(served)).toMatchObject({
        method: "PATCH",
        path: "/api/reading/imports/draft/rows/1",
        body: { pass: 0, outcome: "abandoned" },
      });
    });

    it("says a finish the user changed, and can put it back", async () => {
      const changed = {
        ...finished,
        listening: {
          ...finished.listening!,
          passes: [
            { ...finished.listening!.passes[0], outcome: "abandoned" as const },
          ],
        },
      };
      const { served, user } = renderPage({
        draft: { ...draftOf([changed]), service: "audible" },
      });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const row = within(rowOf("The Glass Orchard"));
      expect(
        row.getByText(
          "Did Not Finish, Mar 1, 2026 to Mar 2, 2026: 3h 20m in 2 sessions, you changed it from finished",
        ),
      ).toBeVisible();
      await user.click(row.getByRole("radio", { name: /Finished As Shisho/ }));
      expect(last(served)?.body).toMatchObject({ pass: 0, outcome: "" });
    });

    it("makes listening after a finish a Read-through of its own", async () => {
      const { served, user } = renderPage({
        draft: { ...draftOf([finished]), service: "audible" },
      });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const row = within(rowOf("The Glass Orchard"));
      await user.click(
        row.getByRole("switch", {
          name: "Count the listening after finishing as a Read-through of its own",
        }),
      );
      expect(last(served)?.body).toMatchObject({ extra_pass: true });
    });

    it("doesn't offer still listening after a Read-through Shisho has still going", async () => {
      const going = {
        ...finished,
        listening: {
          ...finished.listening!,
          passes: [
            {
              ...finished.listening!.passes[0],
              outcome: "underway" as const,
              from_shisho: true,
            },
            {
              ...finished.listening!.passes[0],
              finish: "none" as const,
              outcome: "" as const,
              extra: true,
              asks: true,
            },
          ],
          extra: { seconds: 0, sessions: 0 },
        },
      };
      renderPage({ draft: { ...draftOf([going]), service: "audible" } });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const row = within(rowOf("The Glass Orchard"));
      expect(
        row.getByRole("radiogroup", {
          name: "You stopped partway through listening again. Did you give up on it?",
        }),
      ).toBeVisible();
      expect(row.getByRole("radio", { name: /Did Not Finish/ })).toBeVisible();
      expect(row.queryByRole("radio", { name: /Still listening/ })).toBeNull();
    });

    it("says a Read-through you have that now ends differently", async () => {
      renderPage({
        draft: {
          ...draftOf(
            [finished],
            [
              {
                rows: [1],
                outcome: {
                  ...outcomeOf(finished)!,
                  created: [],
                  combined: [
                    {
                      before: {
                        outcome: "abandoned",
                        begin_day: "2026-10-05",
                        end_day: "2026-10-20",
                        paused: false,
                      },
                      after: {
                        outcome: "finished",
                        begin_day: "2026-10-05",
                        end_day: "2026-12-03",
                        paused: false,
                      },
                      row_ids: [1],
                      kind: "updated",
                      conflict: false,
                    },
                  ],
                },
              },
            ],
          ),
          service: "audible",
        },
      });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const lines = summaryOf("The Glass Orchard");
      const updated = lines.find(
        (l) => l.line === "Updates 1 Read-through you have",
      );
      expect(updated?.items).toEqual([
        "Finished, Oct 5, 2026 to Dec 3, 2026, was Did Not Finish, Oct 5, 2026 to Oct 20, 2026",
      ]);
    });

    it("names the Read-through each question about how it ended is for", async () => {
      const twice = {
        ...finished,
        listening: {
          ...finished.listening!,
          passes: [
            finished.listening!.passes[0],
            {
              ...finished.listening!.passes[0],
              begin_day: "2026-05-01",
              end_day: "2026-05-03",
            },
          ],
        },
      };
      const { user } = renderPage({
        draft: { ...draftOf([twice]), service: "audible" },
      });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const row = within(rowOf("The Glass Orchard"));
      for (const button of row.getAllByRole("button", {
        name: /^Change how the Read-through/,
      })) {
        await user.click(button);
      }
      expect(
        row.getByRole("radiogroup", {
          name: "How did the Read-through (Mar 1, 2026 to Mar 2, 2026) end?",
        }),
      ).toBeVisible();
      expect(
        row.getByRole("radiogroup", {
          name: "How did the Read-through (May 1, 2026 to May 3, 2026) end?",
        }),
      ).toBeVisible();
    });

    it("says listening after a Read-through that didn't finish came after it ended", async () => {
      const stopped = {
        ...finished,
        listening: {
          ...finished.listening!,
          passes: [
            {
              ...finished.listening!.passes[0],
              outcome: "abandoned" as const,
            },
          ],
        },
      };
      renderPage({ draft: { ...draftOf([stopped]), service: "audible" } });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const row = within(rowOf("The Glass Orchard"));
      expect(
        row.getByRole("switch", {
          name: "Count the listening after it ended as a Read-through of its own",
        }),
      ).toBeVisible();
      expect(row.getByText(/^Listened again after it ended: /)).toBeVisible();
    });

    it("says a Read-through with no dates that nothing pairs with stays separate", async () => {
      renderPage({
        draft: {
          ...draftOf(
            [finished],
            [
              {
                rows: [1],
                outcome: {
                  ...outcomeOf(finished)!,
                  apart: [
                    {
                      outcome: "finished",
                      begin_day: null,
                      end_day: null,
                      paused: false,
                    },
                  ],
                },
              },
            ],
          ),
          service: "audible",
        },
      });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const apart = summaryOf("The Glass Orchard").find(
        (l) =>
          l.line === "Keeps 1 Read-through you have with no dates separate",
      );
      expect(apart?.items).toHaveLength(1);
    });

    it("lists the titles left out apart, and brings one in", async () => {
      const brief = importRow(2, "A Short Walk", {
        left_out: true,
        listening: { ...audibleRow().listening!, seconds: 240, sessions: 1 },
      });
      const { served, user } = renderPage({
        draft: { ...draftOf([finished, brief]), service: "audible" },
      });

      await screen.findByRole("heading", { name: "Import from Audible" });
      expect(
        screen.queryAllByRole("listitem", { name: "A Short Walk" }),
      ).toHaveLength(0);
      const leftOut = screen.getByRole("region", { name: "Left out" });
      expect(
        within(leftOut).getByText(/1 title with under 5 minutes of listening/),
      ).toBeVisible();
      expect(within(leftOut).queryByText("A Short Walk")).toBeNull();
      await user.click(
        within(leftOut).getByRole("button", { name: /Show the titles/ }),
      );
      expect(within(leftOut).getByText("4m in 1 session")).toBeVisible();
      await user.click(
        within(leftOut).getByRole("button", { name: "Bring in A Short Walk" }),
      );
      expect(last(served)).toMatchObject({
        method: "PATCH",
        path: "/api/reading/imports/draft/rows/2",
        body: { left_out: false },
      });
    });
  });

  describe("an Audible book's parts", () => {
    const part = (id: number, n: number, asks: boolean) =>
      audibleRow({
        id,
        position: id,
        group: "confident",
        ready: true,
        data: {
          ...audibleRow().data,
          title: `Tidewater (${n} of 3)`,
          passes: [
            {
              outcome: asks ? "" : "finished",
              begin_day: "2026-07-01",
              end_day: "2026-07-04",
              paused: false,
            },
          ],
        },
        listening: {
          ...audibleRow().listening!,
          passes: [
            {
              ...audibleRow().listening!.passes[0],
              finish: asks ? "none" : "end",
              outcome: asks ? "" : "finished",
              asks,
            },
          ],
        },
      });
    const parts = (
      overrides: Partial<HistoryImportCardParts> = {},
    ): HistoryImportCardParts => ({
      combined: true,
      numbered: true,
      row_id: 1,
      passes: [
        {
          seconds: 0,
          sessions: 0,
          begin_day: "2026-07-01",
          end_day: "2026-07-14",
          finish: "none",
          outcome: "",
          extra: false,
          asks: true,
          from_shisho: false,
        },
      ],
      ...overrides,
    });
    const rows = [part(1, 1, false), part(2, 2, true)];

    it("asks once how combined parts ended, and lets them separate", async () => {
      const { served, user } = renderPage({
        draft: {
          ...draftOf(rows, [{ rows: [1, 2], parts: parts() }]),
          service: "audible",
        },
      });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const card = within(rowOf("The Glass Orchard"));
      expect(
        card.getByText("Waits for your answer below about how it ended"),
      ).toBeVisible();
      // The part that stopped partway is asked about for the whole book.
      expect(
        card.getAllByRole("radio", { name: /Still listening/ }),
      ).toHaveLength(1);
      await user.click(card.getByRole("radio", { name: /Did Not Finish/ }));
      expect(last(served)).toMatchObject({
        method: "PATCH",
        path: "/api/reading/imports/draft/rows/1",
        body: { pass: 0, outcome: "abandoned" },
      });

      const combine = card.getByRole("switch", {
        name: "Combine the 2 titles into one Read-through",
      });
      expect(combine).toBeChecked();
      await user.click(combine);
      expect(last(served)).toMatchObject({
        method: "POST",
        path: "/api/reading/imports/draft/rows/bulk",
        body: { id: 1, card: 1, row_ids: [1, 2], combine_parts: false },
      });
    });

    it("offers still listening only for the last combined Read-through", async () => {
      const [first] = parts().passes;
      renderPage({
        draft: {
          ...draftOf(rows, [
            {
              rows: [1, 2],
              parts: parts({
                passes: [
                  first,
                  { ...first, begin_day: "2026-09-01", end_day: "2026-09-04" },
                ],
              }),
            },
          ]),
          service: "audible",
        },
      });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const card = within(rowOf("The Glass Orchard"));
      expect(
        card.getByRole("radiogroup", {
          name: /2026\) was finished\. Did you give up on it\?$/,
        }),
      ).toBeVisible();
      expect(
        card.getAllByRole("radio", { name: /Did Not Finish/ }),
      ).toHaveLength(2);
      expect(
        card.getAllByRole("radio", { name: /Still listening/ }),
      ).toHaveLength(1);
    });

    it("names a combined Read-through asked about by its days, before and after the answer", async () => {
      const [first] = parts().passes;
      const asked = {
        ...first,
        begin_day: "2026-09-01",
        end_day: "2026-09-04",
      };
      const name =
        "Not every part of the combined Read-through (Sep 1, 2026 to Sep 4, 2026) was finished. Did you give up, or are you still listening?";
      for (const outcome of ["", "abandoned"] as const) {
        renderPage({
          draft: {
            ...draftOf(rows, [
              {
                rows: [1, 2],
                parts: parts({ passes: [first, { ...asked, outcome }] }),
              },
            ]),
            service: "audible",
          },
        });

        await screen.findByRole("heading", { name: "Import from Audible" });
        const card = within(rowOf("The Glass Orchard"));
        expect(card.getByRole("radiogroup", { name })).toBeVisible();
        cleanup();
      }
    });

    it("says what the switch does as it stands", async () => {
      const cases = [
        {
          parts: parts({ numbered: false, combined: true }),
          text: "Their titles don't say they're parts of one book, but you've combined them. Turn this off to keep them separate, as for two editions.",
        },
        {
          parts: parts({ numbered: false, combined: false }),
          text: "Their titles don't say they're parts of one book, so Shisho keeps them separate, as for two editions. Turn this on if they're parts.",
        },
        {
          parts: parts({ numbered: true, combined: false }),
          text: "Their titles say they're parts of one book, but you've kept them separate. Turn this on to combine them.",
        },
        {
          parts: parts({ numbered: true, combined: true }),
          text: "Their titles say they're parts of one book, so Shisho combines them. Turn this off if they're separate.",
        },
      ];
      for (const c of cases) {
        renderPage({
          draft: {
            ...draftOf(rows, [{ rows: [1, 2], parts: c.parts }]),
            service: "audible",
          },
        });

        await screen.findByRole("heading", { name: "Import from Audible" });
        expect(
          within(rowOf("The Glass Orchard")).getByText(c.text),
        ).toBeVisible();
        cleanup();
      }
    });

    it("asks whether combined parts are a Read-through Shisho has beside the switch", async () => {
      const undated: HistoryImportCombine = {
        ...conflict,
        conflict: false,
        undated: true,
        existing: { ...conflict.existing, begin_day: null, end_day: null },
      };
      const withPairing = [
        { ...rows[0], plan: plan({ duplicates: [undated] }) },
        rows[1],
      ];
      renderPage({
        draft: {
          ...draftOf(withPairing, [{ rows: [1, 2], parts: parts() }]),
          service: "audible",
        },
      });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const partsBox = screen
        .getByRole("switch", {
          name: "Combine the 2 titles into one Read-through",
        })
        .closest(".bg-card") as HTMLElement;
      expect(
        within(partsBox).getByRole("radiogroup", {
          name: /Is it the same one\?$/,
        }),
      ).toBeVisible();
      expect(
        screen.getAllByRole("radiogroup", { name: /Is it the same one\?$/ }),
      ).toHaveLength(1);
    });

    it("asks about each part on its own once they're separate", async () => {
      renderPage({
        draft: {
          ...draftOf(rows, [
            { rows: [1, 2], parts: parts({ combined: false, passes: [] }) },
          ]),
          service: "audible",
        },
      });

      await screen.findByRole("heading", { name: "Import from Audible" });
      const card = within(rowOf("The Glass Orchard"));
      expect(
        card.getByRole("switch", {
          name: "Combine the 2 titles into one Read-through",
        }),
      ).not.toBeChecked();
      expect(
        card.getByRole("radio", { name: /Still listening/ }),
      ).toBeInTheDocument();
      expect(
        card.getByRole("button", { name: "Change how it ended" }),
      ).toBeInTheDocument();
    });
  });
});
