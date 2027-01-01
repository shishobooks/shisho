import { QueryClient } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";

import { reviewPayload } from "@/components/library/identify-review";
import type { PluginSearchResult } from "@/hooks/queries/plugins";
import { API } from "@/libraries/api";
import {
  DataSourceEPUBMetadata,
  FileRoleMain,
  FileTypeEPUB,
  type Book,
  type File,
  type UploadMatchResponse,
} from "@/types";

import {
  fileChanges,
  isWeak,
  resultOf,
  sameResult,
  summarizeChanges,
  takenMatches,
  takesMatch,
} from "./uploadMatchReview";

const file = (overrides: Partial<File> = {}): File =>
  ({
    id: -5,
    book_id: 0,
    library_id: 1,
    filepath: "/library/Dune/Dune.epub",
    file_type: FileTypeEPUB,
    file_role: FileRoleMain,
    filesize_bytes: 1000,
    created_at: "",
    updated_at: "2024-01-01T00:00:00Z",
    narrators: [],
    identifiers: [],
    ...overrides,
  }) as File;

// The preview of a Book not added yet: id 0, its Files negative.
const preview = (overrides: Partial<Book> = {}): Book =>
  ({
    id: 0,
    library_id: 1,
    filepath: "/library/Dune",
    title: "Dune: Deluxe Edition",
    // As parsed from the file, which a match may replace.
    title_source: DataSourceEPUBMetadata,
    sort_title: "",
    sort_title_source: DataSourceEPUBMetadata,
    author_source: DataSourceEPUBMetadata,
    authors: [{ role: "", person: { name: "Frank Herbert" } }],
    files: [file()],
    created_at: "",
    updated_at: "",
    ...overrides,
  }) as Book;

const result = (
  overrides: Partial<PluginSearchResult> = {},
): PluginSearchResult => ({
  title: "Dune",
  subtitle: "",
  authors: [{ name: "Frank Herbert", role: "" }],
  narrators: [],
  series: "",
  genres: [],
  tags: [],
  description: "",
  publisher: "Ace",
  url: "",
  cover_mime_type: "",
  cover_url: "",
  duration: 0,
  bitrate_bps: 0,
  identifiers: [],
  chapters: [],
  plugin_scope: "local",
  plugin_id: "alpha",
  plugin_name: "Alpha",
  confidence: 0.95,
  ...overrides,
});

const match = (
  overrides: Partial<UploadMatchResponse> = {},
): UploadMatchResponse => ({
  id: 1,
  updated_at: "",
  upload_file_id: 5,
  library_id: 1,
  sets_book: true,
  joins: false,
  status: "found",
  error: null,
  reviewed: false,
  skipped: false,
  upload_book_id: 2,
  preview_file_id: -5,
  search: { query: "Dune" },
  results: { results: [result()], total_plugins: 1 },
  picked: null,
  draft: null,
  ...overrides,
});

const pageUrl = () => "";

afterEach(() => {
  vi.restoreAllMocks();
});

describe("upload matches", () => {
  it("uses the result picked, else the best", () => {
    const low = result({ title: "Dune Messiah", confidence: 0.5 });
    const m = match({
      results: { results: [low, result()], total_plugins: 1 },
    });
    expect(resultOf(m)?.title).toBe("Dune");
    expect(resultOf({ ...m, picked: low })?.title).toBe("Dune Messiah");
    expect(
      resultOf(match({ results: { results: [], total_plugins: 1 } })),
    ).toBeUndefined();
  });

  it("calls a result weak only under its library's scan threshold", () => {
    expect(isWeak(result({ confidence: 0.5 }))).toBe(false);
    expect(isWeak(result({ confidence: 0.5, confidence_threshold: 0.8 }))).toBe(
      true,
    );
    expect(isWeak(result({ confidence: 0.9, confidence_threshold: 0.8 }))).toBe(
      false,
    );
  });

  it("adds what Identify's review would apply, for the matches not skipped", async () => {
    const book = preview();
    vi.spyOn(API, "request").mockResolvedValue(book);
    const queryClient = new QueryClient();
    const taken = match();
    const skipped = match({ upload_file_id: 6, skipped: true });
    const nothing = match({
      upload_file_id: 7,
      results: { results: [], total_plugins: 1 },
    });

    const out = await takenMatches(
      queryClient,
      [taken, skipped, nothing],
      pageUrl,
      () => "Dune.epub",
    );

    const expected = await reviewPayload({
      book,
      fileId: -5,
      result: result(),
      pageUrl,
    });
    if (!("payload" in expected)) throw new Error("no payload");
    expect(out).toEqual({
      taken: [
        {
          file_id: 5,
          fields: expected.payload.fields,
          file_name: expected.payload.file_name,
          sources: expected.payload.sources,
          plugin_scope: "local",
          plugin_id: "alpha",
        },
      ],
    });
    // The colon is part of the title the match replaces.
    expect(expected.payload.fields.title).toBe("Dune");
  });

  it("leaves the Book's fields to the File that sets them", async () => {
    const book = preview();
    vi.spyOn(API, "request").mockResolvedValue(book);
    const out = await takenMatches(
      new QueryClient(),
      [match({ sets_book: false })],
      pageUrl,
      () => "Dune.epub",
    );
    if (!("taken" in out)) throw new Error(out.error);
    expect(out.taken[0].fields).not.toHaveProperty("title");
    expect(out.taken[0].fields.publisher).toBe("Ace");
  });

  it("names the file whose review can't be applied", async () => {
    vi.spyOn(API, "request").mockResolvedValue(preview());
    const draft = { title: "", decisions: { title: true } };
    const out = await takenMatches(
      new QueryClient(),
      [match({ draft: draft as unknown })],
      pageUrl,
      () => "Dune.epub",
    );
    expect(out).toEqual({ error: "Dune.epub: Title cannot be blank" });
  });

  it("shows a title, authors, and series change, and counts the rest", () => {
    const book = preview();
    const summary = summarizeChanges(
      book,
      [
        {
          match: match(),
          payload: {
            book_id: 0,
            fields: {
              title: "Dune",
              authors: [{ name: "Frank Herbert" }, { name: "Brian Herbert" }],
              series: [{ name: "Dune", number: 1 }],
              publisher: "Ace",
            },
            plugin_scope: "local",
            plugin_id: "alpha",
          },
        },
      ],
      () => "",
    );
    expect(summary.shown).toEqual([
      {
        key: "title",
        label: "Title",
        from: "Dune: Deluxe Edition",
        to: "Dune",
      },
      {
        key: "authors",
        label: "Authors",
        from: "Frank Herbert",
        to: "Frank Herbert, Brian Herbert",
      },
      { key: "series", label: "Series", from: undefined, to: "Dune #1" },
    ]);
    expect(summary.more).toBe(1);
  });

  it("shows a comic's series volume and range as the book page does", () => {
    const book = preview();
    const comic = { ...book, files: [{ ...book.files![0], file_type: "cbz" }] };
    const [series] = fileChanges(
      comic as Book,
      match(),
      {
        book_id: 0,
        fields: {
          series: [
            {
              name: "Saga",
              number: 1,
              series_number_end: 3,
              series_number_unit: "volume",
            },
          ],
        },
        plugin_scope: "local",
        plugin_id: "alpha",
      },
      () => "",
    );
    expect(series).toMatchObject({ key: "series", to: "Saga Vol. 1-3" });
  });

  it("shows the Book's fields as Add leaves them, the later file's last", () => {
    const payload = (fields: Record<string, unknown>) => ({
      book_id: 0,
      fields,
      plugin_scope: "local",
      plugin_id: "alpha",
    });
    const summary = summarizeChanges(
      preview(),
      [
        // Listed before the file that sets the Book's details, which Add
        // applies first.
        {
          match: match({ upload_file_id: 2, sets_book: false }),
          payload: payload({ title: "Dune (Ace)", publisher: "Ace" }),
        },
        {
          match: match(),
          payload: payload({ title: "Dune", publisher: "Chilton" }),
        },
      ],
      () => "",
    );
    expect(summary.shown).toEqual([
      {
        key: "title",
        label: "Title",
        from: "Dune: Deluxe Edition",
        to: "Dune (Ace)",
      },
    ]);
  });

  it("names the first changes when none of the main fields change", () => {
    const summary = summarizeChanges(
      preview(),
      [
        {
          match: match(),
          payload: {
            book_id: 0,
            fields: {
              publisher: "Ace",
              description: "A desert planet",
              page_count: 412,
            },
            plugin_scope: "local",
            plugin_id: "alpha",
          },
        },
      ],
      () => "",
    );
    expect(summary.shown).toEqual([
      { key: "publisher", label: "Publisher", to: "Ace" },
      { key: "description", label: "Description", to: "A desert planet" },
    ]);
    expect(summary.more).toBe(1);
  });

  it("names the first changes when only the cover of the main fields changes", () => {
    const summary = summarizeChanges(
      preview(),
      [
        {
          match: match(),
          payload: {
            book_id: 0,
            fields: {
              cover_url: "https://covers.example/dune.jpg",
              publisher: "Ace",
              description: "A desert planet",
              page_count: 412,
            },
            plugin_scope: "local",
            plugin_id: "alpha",
          },
        },
      ],
      (_, payload) => `${(payload.fields as { cover_url: string }).cover_url}`,
    );
    expect(summary.shown.map((c) => c.key)).toEqual([
      "cover",
      "publisher",
      "description",
    ]);
    expect(summary.more).toBe(1);
  });

  it("lists every change one file's match makes beside what the file holds now", () => {
    const book = preview({
      description: "An old blurb",
      files: [
        file({
          name: "Dune",
          publisher: { id: 1, name: "Chilton" } as File["publisher"],
          release_date: "1965-08-01T00:00:00Z",
        }),
      ],
    });
    const changes = fileChanges(
      book,
      match(),
      {
        book_id: 0,
        fields: {
          title: "Dune",
          cover_page: 0,
          publisher: "Ace",
          release_date: "1990-09-01",
          description: "A desert planet",
          abridged: false,
          language: "en",
          genres: ["Science Fiction", "Classics"],
        },
        file_name: "Dune (Ace)",
        plugin_scope: "local",
        plugin_id: "alpha",
      },
      () => "/page/0",
    );
    expect(changes).toEqual([
      {
        key: "title",
        label: "Title",
        from: "Dune: Deluxe Edition",
        to: "Dune",
      },
      { key: "cover", label: "Cover Image", to: "/page/0" },
      { key: "publisher", label: "Publisher", from: "Chilton", to: "Ace" },
      {
        key: "release_date",
        label: "Release Date",
        from: "Aug 1, 1965",
        to: "Sep 1, 1990",
      },
      {
        key: "description",
        label: "Description",
        from: "An old blurb",
        to: "A desert planet",
      },
      { key: "abridged", label: "Abridged", to: "No" },
      { key: "language", label: "Language", to: "English (en)" },
      {
        key: "genres",
        label: "Genres",
        to: "Science Fiction, Classics",
        fromItems: [],
        toItems: ["Science Fiction", "Classics"],
      },
      { key: "file_name", label: "Name", from: "Dune", to: "Dune (Ace)" },
    ]);
  });

  it("names each author's role and each identifier's type", () => {
    const book = preview({
      authors: [
        { role: "writer", person: { name: "Isayama Hajime" } },
        { role: "penciller", person: { name: "Isayama Hajime" } },
      ] as Book["authors"],
      files: [
        file({
          identifiers: [
            { type: "asin", value: "B003TFE0C2" },
          ] as File["identifiers"],
        }),
      ],
    });
    const changes = fileChanges(
      book,
      match(),
      {
        book_id: 0,
        fields: {
          authors: [
            { name: "Hajime Isayama", role: "writer" },
            { name: "Hajime Isayama", role: "penciller" },
          ],
          identifiers: [
            { type: "goodreads", value: "8658213" },
            { type: "asin", value: "B003TFE0C2" },
            { type: "comicvine", value: "4000-1" },
          ],
        },
        plugin_scope: "local",
        plugin_id: "alpha",
      },
      () => "",
      (type) => (type === "comicvine" ? "Comic Vine" : type.toUpperCase()),
    );
    expect(changes).toEqual([
      {
        key: "authors",
        label: "Authors",
        from: "Isayama Hajime (Writer, Penciller)",
        to: "Hajime Isayama (Writer, Penciller)",
      },
      {
        key: "identifiers",
        label: "Identifiers",
        from: "ASIN: B003TFE0C2",
        to: "GOODREADS: 8658213, ASIN: B003TFE0C2, Comic Vine: 4000-1",
        fromItems: ["ASIN: B003TFE0C2"],
        toItems: [
          "GOODREADS: 8658213",
          "ASIN: B003TFE0C2",
          "Comic Vine: 4000-1",
        ],
      },
    ]);
  });

  it("takes no match while every match is skipped", async () => {
    expect(takesMatch(match())).toBe(true);
    expect(takesMatch(match(), true)).toBe(false);
    vi.spyOn(API, "request").mockResolvedValue(preview());
    const out = await takenMatches(
      new QueryClient(),
      [match()],
      pageUrl,
      () => "Dune.epub",
      true,
    );
    expect(out).toEqual({ taken: [] });
  });

  it("takes a match that changes nothing, which still identifies its file", async () => {
    // The Book already has what the result proposes.
    const book = preview({
      title: "Dune",
      title_source: "plugin",
      files: [file({ name: "Dune" })],
    });
    vi.spyOn(API, "request").mockResolvedValue(book);
    const out = await takenMatches(
      new QueryClient(),
      [
        match({
          results: { results: [result({ publisher: "" })], total_plugins: 1 },
        }),
      ],
      pageUrl,
      () => "Dune.epub",
    );
    if (!("taken" in out)) throw new Error(out.error);
    expect(out.taken.map((t) => t.file_id)).toEqual([5]);
  });

  it("tells two editions with the same title and score apart", () => {
    const ace = result({ identifiers: [{ type: "isbn_13", value: "1" }] });
    expect(sameResult(ace, { ...ace })).toBe(true);
    expect(
      sameResult(ace, { ...ace, publisher: "Chilton", identifiers: [] }),
    ).toBe(false);
  });
});
