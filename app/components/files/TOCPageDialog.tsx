import equal from "fast-deep-equal";
import { GripVertical, Loader2, Minus, Plus, Trash2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import PageAreaSelect from "@/components/files/PageAreaSelect";
import PagePicker from "@/components/files/PagePicker";
import TOCPageImage, {
  type LineRow,
  type OutlinedLine,
} from "@/components/files/TOCPageImage";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormDialog } from "@/components/ui/form-dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  SortableList,
  type DragHandleProps,
} from "@/components/ui/SortableList";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { useParseTOCPages } from "@/hooks/queries/chapters";
import { useFilePageUrl } from "@/hooks/useFilePageUrl";
import { useValueWhileOpen } from "@/hooks/useValueWhileOpen";
import { isDemoModeError, requestErrorMessage } from "@/libraries/api";
import {
  readsLanguage,
  recognizePage,
  type RecognitionArea,
  type RecognitionStatus,
} from "@/libraries/textRecognition";
import { cn } from "@/libraries/utils";
import {
  FileTypePDF,
  TOCPageRowFlagCorrectedDigits,
  TOCPageRowFlagGoesBackward,
  TOCPageRowFlagNoPage,
  TOCPageRowFlagRomanNumeral,
  TOCPageRowFlagUnreadablePage,
  TOCPageSourceNeedsRecognition,
  TOCPageSourceTextLayer,
  type ChapterInput,
  type File,
  type ParseTOCPagesResponse,
  type TOCPageInput,
  type TOCPageLine,
  type TOCPageRowFlag,
} from "@/types";
import { formatCount } from "@/utils/format";
import { pageThumbnailSize } from "@/utils/pageUrl";

import {
  addRow,
  displayTitle,
  editPrintedPage,
  fromResponse,
  mergeResponse,
  moveAll,
  moveRow,
  pickStartPage,
  removeRow,
  rowFlags,
  rowProblem,
  startsInFile,
  toChapters,
  updateRow,
  type ReviewRow,
  type ReviewState,
  type RowProblem,
} from "./tocPageRows";

// The pick grid shows this many pages at a time; table of contents pages are
// near the front.
const PICK_PAGES = 24;

// The server renders a PDF's pages one at a time, so the pick grid loads a
// PDF's tiles a few at a time, as the file page's grid does, and the larger
// view waits behind no more than those few.
const pickLoadsAtOnce = (file: File) =>
  file.file_type === FileTypePDF ? 3 : PICK_PAGES;

const FLAG_LABELS: Record<TOCPageRowFlag, string> = {
  [TOCPageRowFlagNoPage]: "No page",
  [TOCPageRowFlagRomanNumeral]: "Roman numeral",
  [TOCPageRowFlagGoesBackward]: "Goes backward",
  [TOCPageRowFlagCorrectedDigits]: "Corrected digits",
  [TOCPageRowFlagUnreadablePage]: "Page unreadable",
};

// What each flag means, in its tooltip.
const FLAG_HELP: Record<TOCPageRowFlag, string> = {
  [TOCPageRowFlagNoPage]:
    "No page number was read for this row, as for a part heading. It's left unchecked; check it and pick its start page to keep it.",
  [TOCPageRowFlagRomanNumeral]:
    "The page number is a Roman numeral, as front matter uses, so the offset can't place it. Pick its start page.",
  [TOCPageRowFlagGoesBackward]:
    "This page number is lower than the one above it, which usually means one of them was misread.",
  [TOCPageRowFlagCorrectedDigits]:
    "Letters that look like digits were read as digits, as l for 1, O for 0, or s for 5. Check the page number against the page.",
  [TOCPageRowFlagUnreadablePage]:
    "Text recognition couldn't read this page number. Type it in, or pick the start page.",
};

const PROBLEM_LABELS: Record<RowProblem, string> = {
  past_end: "Past the last page",
  before_start: "Before the first page",
  no_start_page: "Needs a start page",
};

const PROBLEM_HELP: Record<RowProblem, string> = {
  past_end:
    "The page number plus the offset lands past the file's last page. Check the page number, or uncheck the row.",
  before_start:
    "The page number plus the offset lands before the file's first page. Check the page number and the offset.",
  no_start_page:
    "This row has no page number to place it by. Type one in, or pick the page it starts on.",
};

/** A flag or problem badge whose tooltip says what it means. */
const NoteBadge = ({
  label,
  help,
  variant,
}: {
  label: string;
  help: string;
  variant: "outline" | "destructive";
}) => (
  <Tooltip>
    <TooltipTrigger asChild>
      <Badge className="cursor-help" tabIndex={0} variant={variant}>
        {label}
      </Badge>
    </TooltipTrigger>
    <TooltipContent className="max-w-xs">{help}</TooltipContent>
  </Tooltip>
);

const statusText = (status: RecognitionStatus | null, page: number) =>
  status === "loading"
    ? "Loading text recognition..."
    : `Reading page ${(page + 1).toLocaleString()}...`;

type Stage = "pick" | "confirm" | "reading" | "review" | "error";
type Note = "other_language" | "nothing_found";

export interface TOCPageDialogProps {
  file: File;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Called with the checked rows when the user applies them. */
  onApply: (chapters: ChapterInput[]) => void;
  /** True if the chapter editor has unsaved edits that applying replaces. */
  hasChanges: boolean;
}

/**
 * Turns a CBZ's or PDF's table of contents page into chapter rows: pick the
 * page, confirm it, have it read, and review the rows the server parsed
 * from it. The server reads a born-digital PDF's page from its text layer;
 * any other page is read by text recognition in the browser. Applying
 * hands the checked rows to the chapter editor, unsaved.
 */
const TOCPageDialog = ({
  file,
  open,
  onOpenChange,
  onApply,
  hasChanges,
}: TOCPageDialogProps) => {
  const filePageUrl = useFilePageUrl();
  const parse = useParseTOCPages(file.id);
  // Applying gives the chapter editor unsaved changes while this dialog is
  // still closing, so the warning keeps the editor as it was before Apply.
  const shownHasChanges = useValueWhileOpen(open, hasChanges);
  const pageCount = file.page_count ?? 0;
  const english = readsLanguage(file.language);
  const isPDF = file.file_type === FileTypePDF;
  // Whether a page can be read rather than typed in: by recognition, or
  // from a PDF's text layer in any language.
  const canRead = english || isPDF;

  const [stage, setStage] = useState<Stage>("pick");
  const [shownPages, setShownPages] = useState(PICK_PAGES);
  const [loadedTiles, setLoadedTiles] = useState<ReadonlySet<number>>(
    () => new Set(),
  );
  const [candidate, setCandidate] = useState(0);
  const [status, setStatus] = useState<RecognitionStatus | null>(null);
  const [readingPage, setReadingPage] = useState<number | null>(null);
  const [pages, setPages] = useState<TOCPageInput[]>([]);
  // Which reading of each page the server kept, for its outlines.
  const [alternateUsed, setAlternateUsed] = useState<Set<number>>(
    () => new Set(),
  );
  // The lines the server read from each PDF page's text layer, for its
  // outlines.
  const [textLayerLines, setTextLayerLines] = useState<
    ReadonlyMap<number, TOCPageLine[]>
  >(() => new Map());
  const [review, setReview] = useState<ReviewState | null>(null);
  const [initialReview, setInitialReview] = useState<ReviewState | null>(null);
  const [note, setNote] = useState<Note | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [keepCapitalization, setKeepCapitalization] = useState(false);
  const [offsetDraft, setOffsetDraft] = useState<string | null>(null);
  // The key of the row whose start page the picker is open for. Add next
  // page can change the rows while it's open, so it's found again by key.
  const [pickerRow, setPickerRow] = useState<string | null>(null);
  const [confirmingFlags, setConfirmingFlags] = useState(false);
  // The part of the page to read, or null for all of it.
  const [area, setArea] = useState<RecognitionArea | null>(null);
  const [zoomPage, setZoomPage] = useState<number | null>(null);
  // The row whose title takes focus once it renders, after the user adds it.
  const [focusRow, setFocusRow] = useState<number | null>(null);
  const rowList = useRef<HTMLDivElement>(null);
  const pickerReturnRef = useRef<HTMLButtonElement | null>(null);

  // A read still running when the dialog closes or starts over is ignored.
  const run = useRef(0);

  useEffect(() => {
    if (!open) return;
    run.current++;
    setStage("pick");
    setShownPages(PICK_PAGES);
    setLoadedTiles(new Set());
    setCandidate(0);
    setStatus(null);
    setReadingPage(null);
    setPages([]);
    setAlternateUsed(new Set());
    setTextLayerLines(new Map());
    setReview(null);
    setInitialReview(null);
    setNote(null);
    setError(null);
    setKeepCapitalization(false);
    setOffsetDraft(null);
    setPickerRow(null);
    setConfirmingFlags(false);
    setArea(null);
    setZoomPage(null);
  }, [open]);

  /**
   * Reads `page`, or only `within` it, and parses it after the pages
   * already read. A PDF's page goes to the server first, which reads it
   * from its text layer when it has one; recognition reads the rest. A File
   * in a language recognition doesn't read sends no lines, which opens the
   * empty grid.
   */
  const readPage = useCallback(
    async (
      page: number,
      before: TOCPageInput[],
      within: RecognitionArea | null = null,
    ) => {
      const id = ++run.current;
      setReadingPage(page);
      setError(null);
      if (before.length === 0) setStage("reading");
      try {
        const onStatus = (next: RecognitionStatus) => {
          if (run.current === id) setStatus(next);
        };
        let read: TOCPageInput[] = [];
        let response: ParseTOCPagesResponse | null = null;
        if (isPDF) {
          read = [...before, { page, ...(within ? { area: within } : {}) }];
          response = await parse.mutateAsync({ pages: read });
          if (run.current !== id) return;
        }
        const recognize =
          !response ||
          response.pages.find((p) => p.page === page)?.source ===
            TOCPageSourceNeedsRecognition;
        if (recognize) {
          const url = filePageUrl(file, page);
          const lines = english
            ? await recognizePage(url, onStatus, "column", within)
            : [];
          read = [...before, { page, lines }];
          response = await parse.mutateAsync({ pages: read });
          if (run.current !== id) return;
          // A page the server finds unclear gets read a second way, and the
          // server keeps whichever reading parses better.
          if (english && response.pages.find((p) => p.page === page)?.unclear) {
            const alternate = await recognizePage(
              url,
              onStatus,
              "sparse",
              within,
            );
            read = [...before, { page, lines, alternate_lines: alternate }];
            response = await parse.mutateAsync({ pages: read });
            if (run.current !== id) return;
          }
        }
        if (!response) return;
        setPages(read);
        setAlternateUsed(
          new Set(
            response.pages.filter((p) => p.alternate_used).map((p) => p.page),
          ),
        );
        setTextLayerLines(
          new Map(
            response.pages
              .filter((p) => p.source === TOCPageSourceTextLayer)
              .map((p) => [p.page, p.lines ?? []]),
          ),
        );
        if (before.length === 0) {
          const state = fromResponse(response, pageCount);
          setReview(state);
          setInitialReview(state);
          setNote(
            recognize && !english
              ? "other_language"
              : response.rows.every((row) => row.front_matter)
                ? "nothing_found"
                : null,
          );
        } else {
          setReview((prev) => (prev ? mergeResponse(prev, response) : prev));
        }
        setStage("review");
      } catch (err) {
        if (run.current !== id) return;
        // checkStatus already toasts a Demo Mode refusal.
        if (isDemoModeError(err)) {
          setStage(before.length === 0 ? "confirm" : "review");
          return;
        }
        setError(
          requestErrorMessage(
            err,
            "Couldn't read the page. Try again, or pick another page.",
          ),
        );
        setStage(before.length === 0 ? "error" : "review");
      } finally {
        if (run.current === id) {
          setStatus(null);
          setReadingPage(null);
        }
      }
    },
    [english, file, filePageUrl, isPDF, pageCount, parse],
  );

  const rows = review?.rows ?? [];
  const problems = rows.map((row) => rowProblem(row, pageCount));
  const blocked = problems.filter((p) => p !== null).length;
  const checkedCount = rows.filter((row) => row.checked).length;
  const flags = rowFlags(rows);
  const flaggedCount = rows.filter(
    (row, i) => row.checked && flags[i].length > 0,
  ).length;
  const lastPage = pages[pages.length - 1]?.page;
  const canAddPage = lastPage !== undefined && lastPage + 1 < pageCount;

  const dialogHasChanges = useMemo(
    () => review !== null && !equal(review, initialReview),
    [review, initialReview],
  );

  useEffect(() => {
    if (focusRow === null) return;
    const titles =
      rowList.current?.querySelectorAll<HTMLInputElement>("[data-row-title]");
    titles?.[focusRow]?.focus();
    setFocusRow(null);
  }, [focusRow]);

  const change = (next: (state: ReviewState) => ReviewState) => {
    setConfirmingFlags(false);
    setReview((prev) => (prev ? next(prev) : prev));
  };

  const handleApply = () => {
    if (!review || blocked > 0 || checkedCount === 0) return;
    if (flaggedCount > 0 && !confirmingFlags) {
      setConfirmingFlags(true);
      return;
    }
    onApply(toChapters(review, keepCapitalization));
    onOpenChange(false);
  };

  // A tile loads once loaded or among the first pages still waiting.
  const tileLoaded = (page: number) =>
    setLoadedTiles((prev) => (prev.has(page) ? prev : new Set(prev).add(page)));
  const loadsTile = (page: number) => {
    if (loadedTiles.has(page)) return true;
    let waiting = 0;
    for (let p = 0; p < page; p++) if (!loadedTiles.has(p)) waiting++;
    return waiting < pickLoadsAtOnce(file);
  };

  // How each recognized line shows on the page: in a checked row, in an
  // unchecked one, or in none; a removed row's lines and the lines the server
  // skipped aren't shown.
  const lineRows = new Map<string, LineRow>();
  for (const row of rows) {
    for (const ref of row.lines) {
      const key = `${ref.page}:${ref.index}`;
      if (row.checked || !lineRows.has(key)) {
        lineRows.set(key, row.checked ? "checked" : "unchecked");
      }
    }
  }
  const removedLines = new Set(
    [...(review?.removedLines ?? []), ...(review?.skippedLines ?? [])].map(
      (ref) => `${ref.page}:${ref.index}`,
    ),
  );

  const readLines = (p: TOCPageInput) =>
    (alternateUsed.has(p.page) ? p.alternate_lines : p.lines) ??
    textLayerLines.get(p.page) ??
    [];
  const outlinedLines = (p: TOCPageInput): OutlinedLine[] =>
    readLines(p).flatMap((line, index) => {
      const key = `${p.page}:${index}`;
      if (removedLines.has(key)) return [];
      return [{ line, index, row: lineRows.get(key) ?? "none" }];
    });
  const zoomed = pages.find((p) => p.page === zoomPage);

  const pickerOpen = pickerRow !== null;
  const pickerStart = rows.find((row) => row.key === pickerRow)?.startPage;

  return (
    <>
      <FormDialog
        hasChanges={dialogHasChanges}
        onOpenChange={onOpenChange}
        open={open}
      >
        <DialogContent className="max-w-6xl overflow-x-hidden">
          <DialogHeader>
            <DialogTitle>Chapters from a table of contents page</DialogTitle>
            <DialogDescription>
              {stage === "pick"
                ? "Pick the page that lists the book's chapters."
                : stage === "review"
                  ? "Check the rows, then apply them to the chapter list."
                  : "Read the book's table of contents page into chapter rows."}
            </DialogDescription>
          </DialogHeader>

          {/* On a wide screen the page and the rows scroll apart, so the page
              stays in view down a long list. */}
          <DialogBody
            className={cn(
              stage === "review" && "md:flex md:flex-col md:overflow-hidden",
            )}
          >
            {stage === "pick" && (
              <div className="space-y-3">
                <div className="grid grid-cols-[repeat(auto-fill,minmax(96px,1fr))] gap-3">
                  {Array.from(
                    { length: Math.min(shownPages, pageCount) },
                    (_, page) => (
                      <Button
                        aria-label={`Page ${(page + 1).toLocaleString()}`}
                        className="flex flex-col items-center gap-1 rounded-md border border-border p-1 hover:border-primary/60"
                        key={page}
                        onClick={() => {
                          setCandidate(page);
                          setArea(null);
                          setStage("confirm");
                        }}
                        variant="unstyled"
                      >
                        {loadsTile(page) ? (
                          <img
                            alt=""
                            className="aspect-[3/4] w-full rounded-sm bg-muted object-contain"
                            loading="lazy"
                            onError={() => tileLoaded(page)}
                            onLoad={() => tileLoaded(page)}
                            src={filePageUrl(
                              file,
                              page,
                              pageThumbnailSize(128),
                            )}
                          />
                        ) : (
                          <span className="aspect-[3/4] w-full animate-pulse rounded-sm bg-muted" />
                        )}
                        <span className="text-xs tabular-nums text-muted-foreground">
                          {(page + 1).toLocaleString()}
                        </span>
                      </Button>
                    ),
                  )}
                </div>
                {shownPages < pageCount && (
                  <Button
                    onClick={() => setShownPages((n) => n + PICK_PAGES)}
                    size="sm"
                    variant="outline"
                  >
                    Show more pages
                  </Button>
                )}
              </div>
            )}

            {stage === "confirm" && (
              <div className="flex flex-col items-center gap-3">
                {canRead ? (
                  <>
                    <p className="text-sm text-muted-foreground">
                      Optional: drag a box around the chapter list to read only
                      that part. It helps when art surrounds the list.
                    </p>
                    <PageAreaSelect
                      alt={`Page ${(candidate + 1).toLocaleString()}`}
                      area={area}
                      imageClassName="max-h-[60vh] w-auto max-w-full rounded border border-border bg-muted"
                      onAreaChange={setArea}
                      src={filePageUrl(
                        file,
                        candidate,
                        pageThumbnailSize(1200),
                      )}
                    />
                    {area && (
                      <Button
                        onClick={() => setArea(null)}
                        size="sm"
                        variant="outline"
                      >
                        Read the whole page
                      </Button>
                    )}
                  </>
                ) : (
                  <img
                    alt={`Page ${(candidate + 1).toLocaleString()}`}
                    className="max-h-[60vh] w-auto rounded border border-border bg-muted object-contain"
                    src={filePageUrl(file, candidate, pageThumbnailSize(720))}
                  />
                )}
                {/* A PDF's page may have text to read in any language, which
                    isn't known until it's read; the rows explain if it hasn't. */}
                {!canRead && (
                  <p className="text-sm text-muted-foreground">
                    Text recognition only reads English, so you'll type the rows
                    in beside the page.
                  </p>
                )}
              </div>
            )}

            {stage === "reading" && (
              <div className="flex flex-col items-center gap-3 py-8 text-muted-foreground">
                <LoadingSpinner className="py-0" />
                <span className="text-sm" role="status">
                  {statusText(status, readingPage ?? candidate)}
                </span>
              </div>
            )}

            {stage === "error" && (
              <div className="rounded-md border border-destructive/20 bg-destructive/10 p-3">
                <p className="text-sm font-medium text-destructive">
                  Couldn't read the page
                </p>
                <p className="mt-1 text-sm text-destructive/80">{error}</p>
              </div>
            )}

            {stage === "review" && review && shownHasChanges && (
              <div className="mb-4 rounded-md border border-destructive/20 bg-destructive/10 p-3">
                <p className="text-sm font-medium text-destructive">
                  Unsaved changes will be overwritten
                </p>
                <p className="mt-1 text-sm text-destructive/80">
                  Applying replaces the chapter edits you haven't saved.
                </p>
              </div>
            )}

            {stage === "review" && review && (
              <div className="grid gap-4 md:min-h-0 md:flex-1 md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)] md:grid-rows-[minmax(0,1fr)]">
                <div className="space-y-2 md:overflow-y-auto md:pr-1">
                  {pages.some((p) => readLines(p).length > 0) && (
                    <p className="text-xs text-muted-foreground">
                      Outlines show the lines read from the page. Select a page
                      to zoom in.
                    </p>
                  )}
                  {pages.map((p) => (
                    <Button
                      aria-label={`Zoom in on page ${(p.page + 1).toLocaleString()}`}
                      className="mx-auto block w-fit cursor-zoom-in md:w-full"
                      key={p.page}
                      onClick={() => setZoomPage(p.page)}
                      variant="unstyled"
                    >
                      <TOCPageImage
                        alt={`Table of contents page ${(p.page + 1).toLocaleString()}`}
                        imageClassName="h-auto max-h-64 w-auto rounded bg-muted ring-1 ring-border md:max-h-none md:w-full"
                        lines={outlinedLines(p)}
                        src={filePageUrl(file, p.page, pageThumbnailSize(480))}
                      />
                    </Button>
                  ))}
                  {canRead && pages.length > 0 && (
                    <Button
                      className="w-full"
                      disabled={readingPage !== null}
                      onClick={() => {
                        setCandidate(pages[0].page);
                        setStage("confirm");
                      }}
                      size="sm"
                      variant="outline"
                    >
                      Read again
                    </Button>
                  )}
                </div>

                <div className="min-w-0 space-y-3 md:overflow-y-auto md:pr-1">
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                    <div
                      aria-labelledby="toc-offset-label"
                      className="flex items-center gap-1"
                      role="group"
                    >
                      <span
                        className="mr-1 text-sm text-muted-foreground"
                        id="toc-offset-label"
                      >
                        Page offset
                      </span>
                      <Button
                        aria-label="Move every row back a page"
                        onClick={() => change((s) => moveAll(s, -1))}
                        size="icon-sm"
                        variant="outline"
                      >
                        <Minus aria-hidden="true" className="h-3.5 w-3.5" />
                      </Button>
                      <Input
                        aria-label="Page offset in pages"
                        className="h-7 w-16 text-center tabular-nums"
                        inputMode="numeric"
                        onBlur={() => setOffsetDraft(null)}
                        onChange={(e) => {
                          // A half-typed value ("", "-") stays in the box
                          // without moving the rows.
                          setOffsetDraft(e.target.value);
                          const next = Number(e.target.value);
                          if (
                            e.target.value.trim() !== "" &&
                            Number.isSafeInteger(next) &&
                            Math.abs(next) <= pageCount
                          ) {
                            change((s) => moveAll(s, next - s.offset));
                          }
                        }}
                        type="number"
                        value={offsetDraft ?? String(review.offset)}
                      />
                      <span className="text-sm text-muted-foreground">
                        pages
                      </span>
                      <Button
                        aria-label="Move every row forward a page"
                        onClick={() => change((s) => moveAll(s, 1))}
                        size="icon-sm"
                        variant="outline"
                      >
                        <Plus aria-hidden="true" className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                    <Button
                      disabled={!canAddPage || readingPage !== null}
                      onClick={() =>
                        lastPage !== undefined &&
                        void readPage(lastPage + 1, pages)
                      }
                      size="sm"
                      variant="outline"
                    >
                      {readingPage !== null && (
                        <Loader2
                          aria-hidden="true"
                          className="h-3.5 w-3.5 animate-spin"
                        />
                      )}
                      Add next page
                    </Button>
                    <div className="flex items-center gap-2">
                      <Checkbox
                        checked={keepCapitalization}
                        id="toc-keep-capitalization"
                        onCheckedChange={(checked) =>
                          setKeepCapitalization(Boolean(checked))
                        }
                      />
                      <Label
                        className="cursor-pointer"
                        htmlFor="toc-keep-capitalization"
                      >
                        Keep original capitalization
                      </Label>
                    </div>
                  </div>

                  {readingPage !== null && (
                    <p className="text-sm text-muted-foreground" role="status">
                      {statusText(status, readingPage)}
                    </p>
                  )}
                  {error && (
                    <p className="text-sm text-destructive" role="alert">
                      {error}
                    </p>
                  )}
                  {note && (
                    <p className="rounded-md border border-border bg-muted p-3 text-sm text-muted-foreground">
                      {note === "other_language"
                        ? "Text recognition only reads English, and this file is in another language. Add the rows by hand, using the page beside them."
                        : "No text was found on this page. Add the rows by hand, using the page beside them."}
                    </p>
                  )}

                  {rows.length > 0 && (
                    <div
                      aria-hidden="true"
                      className="sticky top-0 z-10 flex gap-2 bg-background px-2 py-1 text-xs text-muted-foreground"
                    >
                      <span className="w-[3.25rem] shrink-0" />
                      <span className="min-w-0 flex-1">Title</span>
                      <span className="w-20 shrink-0">Printed page</span>
                      <span className="w-14 shrink-0 text-center">
                        Starts on
                      </span>
                      <span className="w-7 shrink-0" />
                    </div>
                  )}
                  <div aria-label="Chapter rows" ref={rowList} role="list">
                    <SortableList<ReviewRow>
                      getItemId={(row) => row.key}
                      items={rows}
                      onMove={(from, to) => change((s) => moveRow(s, from, to))}
                      renderItem={(row, index, drag: DragHandleProps) => {
                        const problem = problems[index];
                        const n = (index + 1).toLocaleString();
                        return (
                          <div
                            className={cn(
                              "flex items-start gap-2 rounded-md border border-border bg-background p-2",
                              !row.checked && "opacity-60",
                            )}
                            role="listitem"
                          >
                            <Button
                              aria-label={`Drag row ${n}`}
                              className="mt-2 cursor-grab touch-none text-muted-foreground hover:text-foreground"
                              variant="unstyled"
                              {...drag.attributes}
                              {...drag.listeners}
                            >
                              <GripVertical
                                aria-hidden="true"
                                className="h-4 w-4"
                              />
                            </Button>
                            <Checkbox
                              aria-label={`Include row ${n}`}
                              checked={row.checked}
                              className="mt-2"
                              onCheckedChange={(checked) =>
                                change((s) =>
                                  updateRow(s, index, {
                                    checked: Boolean(checked),
                                  }),
                                )
                              }
                            />
                            <div className="min-w-0 flex-1 space-y-1">
                              <div className="flex gap-2">
                                <Input
                                  aria-label={`Title of row ${n}`}
                                  className="min-w-0 flex-1"
                                  data-row-title
                                  onChange={(e) =>
                                    change((s) =>
                                      updateRow(s, index, {
                                        title: e.target.value,
                                        titleCase: undefined,
                                      }),
                                    )
                                  }
                                  value={displayTitle(row, keepCapitalization)}
                                />
                                <Input
                                  aria-label={`Printed page of row ${n}`}
                                  className="w-20 shrink-0 tabular-nums"
                                  inputMode="numeric"
                                  onChange={(e) =>
                                    change((s) =>
                                      editPrintedPage(s, index, e.target.value),
                                    )
                                  }
                                  // The Cover and the Table of Contents aren't
                                  // listed, so they have no Printed page.
                                  placeholder={row.fixed ? "None" : undefined}
                                  value={row.printedPage}
                                />
                              </div>
                              {(flags[index].length > 0 || problem) && (
                                <div className="flex flex-wrap gap-1">
                                  {problem && (
                                    <NoteBadge
                                      help={PROBLEM_HELP[problem]}
                                      label={PROBLEM_LABELS[problem]}
                                      variant="destructive"
                                    />
                                  )}
                                  {flags[index].map((flag) => (
                                    <NoteBadge
                                      help={FLAG_HELP[flag]}
                                      key={flag}
                                      label={FLAG_LABELS[flag]}
                                      variant="outline"
                                    />
                                  ))}
                                </div>
                              )}
                            </div>
                            <Button
                              aria-label={
                                row.startPage === null
                                  ? `Pick the start page of row ${n}`
                                  : `Row ${n} starts on page ${(row.startPage + 1).toLocaleString()}. Pick another`
                              }
                              className="flex w-14 shrink-0 flex-col items-center gap-0.5"
                              onClick={(e) => {
                                pickerReturnRef.current = e.currentTarget;
                                setPickerRow(row.key);
                              }}
                              variant="unstyled"
                            >
                              {startsInFile(row, pageCount) ? (
                                <img
                                  alt=""
                                  className="h-16 w-12 rounded-sm border border-border bg-muted object-contain"
                                  loading="lazy"
                                  src={filePageUrl(
                                    file,
                                    row.startPage,
                                    pageThumbnailSize(64),
                                  )}
                                />
                              ) : (
                                <span className="flex h-16 w-12 items-center justify-center rounded-sm border border-dashed border-border text-xs text-muted-foreground">
                                  Pick
                                </span>
                              )}
                              {row.startPage !== null && (
                                <span className="text-xs tabular-nums text-muted-foreground">
                                  p. {(row.startPage + 1).toLocaleString()}
                                </span>
                              )}
                            </Button>
                            <Button
                              aria-label={`Remove row ${n}`}
                              className="mt-1 shrink-0 text-muted-foreground"
                              onClick={() => change((s) => removeRow(s, index))}
                              size="icon-sm"
                              variant="ghost"
                            >
                              <Trash2
                                aria-hidden="true"
                                className="h-3.5 w-3.5"
                              />
                            </Button>
                          </div>
                        );
                      }}
                    />
                  </div>
                  <Button
                    onClick={() => {
                      change(addRow);
                      setFocusRow(rows.length);
                    }}
                    size="sm"
                    variant="outline"
                  >
                    <Plus aria-hidden="true" className="h-3.5 w-3.5" />
                    Add row
                  </Button>
                </div>
              </div>
            )}
          </DialogBody>

          <DialogFooter className="sm:items-center">
            {stage === "review" && (
              <div className="mr-auto space-y-1 text-sm">
                {blocked > 0 && (
                  <p className="text-destructive">
                    Fix or uncheck {formatCount(blocked, "row")} before
                    applying.
                  </p>
                )}
                {blocked === 0 && confirmingFlags && (
                  <p className="text-amber-600 dark:text-amber-400">
                    Some checked rows are flagged. Look them over, or apply
                    anyway.
                  </p>
                )}
              </div>
            )}
            <Button onClick={() => onOpenChange(false)} variant="outline">
              Cancel
            </Button>
            {stage === "confirm" && (
              <>
                <Button onClick={() => setStage("pick")} variant="outline">
                  Choose another page
                </Button>
                <Button onClick={() => void readPage(candidate, [], area)}>
                  {!canRead
                    ? "Use this page"
                    : area
                      ? "Read this area"
                      : "Read this page"}
                </Button>
              </>
            )}
            {stage === "error" && (
              <>
                <Button onClick={() => setStage("pick")} variant="outline">
                  Choose another page
                </Button>
                <Button onClick={() => void readPage(candidate, [], area)}>
                  Try again
                </Button>
              </>
            )}
            {stage === "review" && (
              <Button
                disabled={
                  blocked > 0 || checkedCount === 0 || readingPage !== null
                }
                onClick={handleApply}
              >
                {confirmingFlags ? "Apply anyway" : "Apply"}
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </FormDialog>

      <Dialog
        onOpenChange={(next) => !next && setZoomPage(null)}
        open={zoomed !== undefined}
      >
        <DialogContent className="max-w-[95vw]">
          <DialogHeader>
            <DialogTitle>
              Table of contents page{" "}
              {((zoomed?.page ?? 0) + 1).toLocaleString()}
            </DialogTitle>
            <DialogDescription className="sr-only">
              The page at full size, with the lines read from it outlined.
            </DialogDescription>
          </DialogHeader>
          <DialogBody>
            {zoomed && (
              <TOCPageImage
                alt={`Table of contents page ${(zoomed.page + 1).toLocaleString()}`}
                imageClassName="h-auto w-full"
                lines={outlinedLines(zoomed)}
                // The whole page, so small printed digits can be checked
                // against the rows.
                src={filePageUrl(file, zoomed.page)}
              />
            )}
          </DialogBody>
        </DialogContent>
      </Dialog>

      <PagePicker
        currentPage={pickerStart ?? null}
        description="Browse pages and pick the one this chapter starts on."
        file={file}
        onOpenChange={(next) => !next && setPickerRow(null)}
        onSelect={(page) => {
          change((s) => {
            const index = s.rows.findIndex((row) => row.key === pickerRow);
            return index < 0 ? s : pickStartPage(s, index, page);
          });
        }}
        open={pickerOpen}
        pageCount={pageCount}
        returnFocusRef={pickerReturnRef}
        title="Pick the start page"
      />
    </>
  );
};

export default TOCPageDialog;
