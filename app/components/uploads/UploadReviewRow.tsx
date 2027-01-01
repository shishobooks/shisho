// A Book on the review step of an Upload (ADR 0040): a card with the Book
// as its matches would add it, a line for each File with its own menu, and
// each File's changes side by side with what it holds now when opened.
import { useIsMutating } from "@tanstack/react-query";
import {
  AlertTriangle,
  BookMarked,
  Check,
  ChevronDown,
  Circle,
  CircleDot,
  Loader2,
  MoreHorizontal,
  Search,
} from "lucide-react";
import { useEffect, useMemo, useState, type ReactNode } from "react";

import CoverImage from "@/components/library/CoverImage";
import CoverViewer, {
  type CoverViewerImage,
} from "@/components/library/CoverViewer";
import { coverPageOf } from "@/components/library/identify-review";
import { pluginFailureReason } from "@/components/library/identify-utils";
import { ConfidenceBadge } from "@/components/library/IdentifySearch";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import PillList from "@/components/library/PillList";
import QueryError from "@/components/library/QueryError";
import TruncatedText from "@/components/library/TruncatedText";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { useUserLibrary } from "@/hooks/queries/libraries";
import { usePluginIdentifierTypes } from "@/hooks/queries/plugins";
import {
  ADD_BOOKS,
  useSaveUploadMatch,
  useSetUploadDetailsFile,
  useSetUploadFileRole,
  useUploadBookPreview,
} from "@/hooks/queries/uploads";
import { useFilePageUrl } from "@/hooks/useFilePageUrl";
import { toastRequestError } from "@/libraries/api";
import { cn } from "@/libraries/utils";
import type {
  Book,
  File,
  PluginApplyPayload,
  UploadBookResponse,
  UploadDestination,
  UploadMatchResponse,
  UploadResponse,
} from "@/types";
import { selectCoverFile } from "@/utils/coverSelection";
import { fileCoverUrl } from "@/utils/coverUrl";
import { isAudiobookFileType } from "@/utils/fileTypes";
import { formatCount, formatIdentifierType } from "@/utils/format";
import { pageThumbnailSize } from "@/utils/pageUrl";

import { UploadIdentifyDialog } from "./UploadIdentifyDialog";
import {
  fileChanges,
  isWeak,
  matchPayload,
  resultOf,
  reviewStatus,
  skips,
  summarizeChanges,
  takesMatch,
  type IdentifierTypeName,
  type MatchChange,
  type ReviewStatus,
} from "./uploadMatchReview";
import {
  fileLabels,
  fileOf,
  filledFiles,
  libraryBook,
  libraryBookId,
  mainUnits,
  matchFileName,
} from "./uploadReview";

type PageUrl = ReturnType<typeof useFilePageUrl>;

/** Names identifier types, plugin ones by the name their plugin gives. */
const useIdentifierTypeName = (): IdentifierTypeName => {
  const { data: pluginTypes } = usePluginIdentifierTypes();
  return useMemo(
    () => (type: string) => formatIdentifierType(type, pluginTypes),
    [pluginTypes],
  );
};

/** A File's new cover from its match, if the match brings one. */
const payloadCover = (
  file: File | undefined,
  payload: PluginApplyPayload,
  pageUrl: PageUrl,
  size?: number,
) => {
  const fields = payload.fields as { cover_url?: string; cover_page?: number };
  if (fields.cover_url) return fields.cover_url;
  if (file && fields.cover_page != null) {
    return pageUrl(file, fields.cover_page, pageThumbnailSize(size ?? 0));
  }
  return undefined;
};

type FilePayload = { match: UploadMatchResponse; payload: PluginApplyPayload };

/** What a Book's matches change, worked out as Add would. */
const useChanges = (
  book: Book | undefined,
  matches: UploadMatchResponse[],
  allSkipped: boolean,
) => {
  const pageUrl = useFilePageUrl();
  const typeName = useIdentifierTypeName();
  const [changes, setChanges] = useState<
    | {
        shown: MatchChange[];
        more: number;
        error?: string;
        payloads: FilePayload[];
      }
    | undefined
  >();
  useEffect(() => {
    if (!book) return;
    let cancelled = false;
    void (async () => {
      const payloads: FilePayload[] = [];
      let error: string | undefined;
      for (const match of matches.filter((m) => takesMatch(m, allSkipped))) {
        const out = await matchPayload(book, match, pageUrl);
        if (!out) continue;
        if ("error" in out) {
          error = out.error;
          continue;
        }
        payloads.push({ match, payload: out.payload });
      }
      const summary = summarizeChanges(
        book,
        payloads,
        (match, payload) =>
          payloadCover(findPreviewFile(book, match), payload, pageUrl) ?? "",
        typeName,
      );
      if (!cancelled) setChanges({ ...summary, error, payloads });
    })();
    return () => {
      cancelled = true;
    };
  }, [book, matches, pageUrl, allSkipped, typeName]);
  // None once there's nothing to work them out from, as when the Book has
  // no match left.
  return book ? changes : undefined;
};

const findPreviewFile = (book: Book, match: UploadMatchResponse) =>
  book.files?.find((f) => f.id === match.preview_file_id);

/** A File of the card: its match, its covers, and what its match changes. */
type FileView = {
  match: UploadMatchResponse;
  file?: File;
  label: string;
  payload?: PluginApplyPayload;
  currentCover?: string;
  /**
   * The current cover as large as the viewer shows it: its page, drawn as
   * the new one is, when the match brings a page.
   */
  currentCoverLarge?: string;
  newCover?: string;
  /** The new cover as large as the viewer shows it. */
  newCoverLarge?: string;
  /** An audiobook's cover is square, an ebook's a page. */
  square: boolean;
  page: boolean;
  changes: MatchChange[];
};

// The size of the covers in a File's table, for a page's thumbnail, and of
// one shown in the viewer.
const TABLE_COVER_PX = 80;
const VIEWER_COVER_PX = 1024;

const useFileViews = ({
  preview,
  matches,
  labels,
  payloads,
  libraryId,
}: {
  preview?: Book;
  matches: UploadMatchResponse[];
  labels: Map<number, string>;
  payloads?: FilePayload[];
  libraryId?: number;
}) => {
  const pageUrl = useFilePageUrl();
  const typeName = useIdentifierTypeName();
  const library = useUserLibrary(libraryId);
  const aspect = library.data?.cover_aspect_ratio ?? "book";
  return useMemo(() => {
    const views: FileView[] = matches.map((match) => {
      const file = preview && findPreviewFile(preview, match);
      const payload = payloads?.find(
        (x) => x.match.upload_file_id === match.upload_file_id,
      )?.payload;
      const fields = (payload?.fields ?? {}) as { cover_page?: number };
      const currentPage = coverPageOf(file);
      return {
        match,
        file,
        label: labels.get(match.upload_file_id) ?? "",
        payload,
        currentCover: file?.cover_image_filename
          ? fileCoverUrl(file)
          : undefined,
        currentCoverLarge:
          file?.cover_image_filename &&
          fields.cover_page != null &&
          currentPage !== undefined
            ? pageUrl(file, currentPage, pageThumbnailSize(VIEWER_COVER_PX))
            : undefined,
        newCover: payload
          ? payloadCover(file, payload, pageUrl, TABLE_COVER_PX)
          : undefined,
        newCoverLarge: payload
          ? payloadCover(file, payload, pageUrl, VIEWER_COVER_PX)
          : undefined,
        square: !!file && isAudiobookFileType(file.file_type),
        page: fields.cover_page != null,
        changes:
          preview && payload
            ? fileChanges(
                preview,
                match,
                payload,
                () => payloadCover(file, payload, pageUrl) ?? "",
                typeName,
              )
            : [],
      };
    });
    // The Book's cover once added: the library's pick among its main
    // Files, counting one its match gives a cover as having one. Of two
    // Files of one type, it picks the one added first: the library's by
    // id, then the new ones, whose ids are below zero here, in the order
    // the preview lists them, which is the order they're added in.
    const files = preview?.files ?? [];
    const top = Math.max(0, ...files.map((f) => f.id));
    const ranked: File[] = files.map((f, i) => {
      const view = views.find((v) => v.file?.id === f.id);
      return {
        ...f,
        id: f.id > 0 ? f.id : top + 1 + i,
        cover_image_filename:
          view?.newCover && !f.cover_image_filename
            ? "new"
            : f.cover_image_filename,
      };
    });
    const pick = selectCoverFile(ranked, aspect);
    const lead = pick ? files[ranked.indexOf(pick)] : undefined;
    const leadView = views.find((v) => v.file?.id === lead?.id);
    const cover = leadView
      ? {
          src: leadView.newCover ?? leadView.currentCover,
          large: leadView.newCoverLarge ?? leadView.currentCover,
          isNew: !!leadView.newCover,
          square: leadView.square,
          page: leadView.page && !!leadView.newCover,
        }
      : lead
        ? {
            src: fileCoverUrl(lead),
            isNew: false,
            square: isAudiobookFileType(lead.file_type),
            page: false,
          }
        : undefined;
    return { views, cover };
  }, [preview, matches, labels, payloads, aspect, pageUrl, typeName]);
};

// ---------------------------------------------------------------------------
// The card
// ---------------------------------------------------------------------------

type Viewer = {
  title: string;
  images: CoverViewerImage[];
  start?: number;
  /** The cover clicked, which focus goes back to. */
  opener: HTMLElement;
};

/** Opens a cover larger: the one at src, from the button opener. */
type OpenCover = (src: string, opener: HTMLElement) => void;

/** A Book the Upload adds, with what its Files' matches change. */
export const ReviewRow = ({
  upload,
  book,
  matches,
  destinations,
  loading,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  matches: UploadMatchResponse[];
  destinations: UploadDestination[];
  loading: boolean;
}) => {
  const [opening, setOpening] = useState<number | null>(null);
  const [expanded, setExpanded] = useState(false);
  const [viewer, setViewer] = useState<Viewer | null>(null);
  // What Add is working out the matches from stays as it is.
  const adding = useIsMutating({ mutationKey: ADD_BOOKS }) > 0;
  const preview = useUploadBookPreview(book.id);
  const allSkipped = upload.matches_skipped;
  const changes = useChanges(
    matches.length > 0 ? preview.data : undefined,
    matches,
    allSkipped,
  );
  const labels = useMemo(() => fileLabels(upload, matches), [upload, matches]);
  const target = libraryBook(upload, libraryBookId(book));
  const libraryId = target?.library_id ?? book.library_id ?? undefined;
  const library = destinations.find((d) => d.library_id === libraryId);
  const { views, cover } = useFileViews({
    preview: preview.data,
    matches,
    labels,
    payloads: changes?.payloads,
    libraryId,
  });
  const searching = matches.some((m) => m.status === "searching");
  const { status, reviewed, total } = reviewStatus(matches, allSkipped);
  // Marked until the user goes through it.
  const weak = matches.some((m) => {
    const r = resultOf(m);
    return !m.reviewed && !skips(m, allSkipped) && r && isWeak(r);
  });
  // Where Review starts: the first File not gone through, matched or not,
  // else the first.
  const next =
    matches.find((m) => !m.reviewed && !skips(m, allSkipped)) ?? matches[0];
  const canReview = !searching && !!preview.data && !adding;
  // The Book as it will be added; the change lines say what it was. With
  // no change, it's as its preview has it, named after the file that sets
  // its details, as Add names it.
  const titleChange = changes?.shown.find((c) => c.key === "title");
  const authorsChange = changes?.shown.find((c) => c.key === "authors");
  const now = preview.data;
  const title = titleChange?.to || (target?.title ?? now?.title ?? book.title);
  // Authors cleared by a match say so, as an empty line.
  const authors = authorsChange
    ? authorsChange.to
    : [
        ...new Set(
          target?.authors ??
            (now?.authors
              ? now.authors.flatMap((a) => (a.person ? [a.person.name] : []))
              : book.authors),
        ),
      ].join(", ");
  // A library without metadata plugins fills in nothing, nor do Tracks
  // joining a library's File.
  const automatic =
    !!library?.identifies &&
    filledFiles(upload, book.id).some(
      (f) => (f.metadata ?? book.metadata) === "automatic",
    );
  const openReview = (fileId?: number) =>
    setOpening(fileId ?? next?.upload_file_id ?? null);

  return (
    <article
      aria-label={title}
      className={cn(
        "rounded-md border bg-card",
        status === "reviewed"
          ? "border-green-600/50"
          : weak
            ? "border-amber-500/60"
            : "",
      )}
      id={`upload-book-${book.id}`}
    >
      <div className="flex gap-3 p-3 sm:gap-4 sm:p-4">
        <BookCover
          cover={cover}
          loading={preview.isLoading}
          onOpen={(src, opener) =>
            setViewer({
              title,
              opener,
              images: [
                {
                  label: "Cover",
                  src: cover?.large ?? src,
                  alt: `${title} cover`,
                  page: cover?.page,
                },
              ],
            })
          }
        />
        <div className="min-w-0 flex-1 space-y-2">
          <div className="flex flex-wrap items-start justify-between gap-x-3 gap-y-1.5">
            <div className="min-w-0 basis-64 grow">
              <h3 className="font-semibold wrap-anywhere">{title}</h3>
              <p className="text-xs text-muted-foreground">
                {[
                  authors,
                  library &&
                    (target
                      ? `Joins the book in ${library.library_name}`
                      : library.library_name),
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </p>
              {/* As the files step says. */}
              {book.target_lost && (
                <p className="text-xs text-amber-700 dark:text-amber-400">
                  You can no longer add to the book you chose, so these files
                  will make a new book.
                </p>
              )}
            </div>
            <div className="flex shrink-0 items-center gap-2">
              <StatusBadge
                reviewed={reviewed}
                status={status}
                total={total}
                weak={weak}
              />
              {next && (
                <Button
                  aria-label={`${status === "reviewed" ? "Change" : "Review"} ${title}`}
                  disabled={!canReview}
                  onClick={() => openReview()}
                  size="sm"
                  variant={status === "reviewed" ? "ghost" : "outline"}
                >
                  {status === "reviewed" ? "Change" : "Review"}
                </Button>
              )}
              <BookMenu matches={matches} title={title} upload={upload} />
            </div>
          </div>
          <ChangesSummary
            automatic={automatic}
            canReview={canReview}
            changes={changes}
            files={mainUnits(upload, book.id).length}
            loading={loading || (matches.length > 0 && !changes)}
            matches={matches}
            onMore={() => openReview()}
            searching={searching}
            upload={upload}
          />
          {automatic && matches.length > 0 && (
            <p className="text-xs text-muted-foreground">
              Files on Automatic are filled in when added
            </p>
          )}
          {preview.error && !preview.data && (
            <QueryError fallback="Failed to load the book" query={preview} />
          )}
          {views.length > 0 && (
            <div className="divide-y border-t">
              {views.map((v) => (
                <FileLine
                  book={book}
                  canReview={canReview}
                  key={v.match.upload_file_id}
                  onSearch={() => openReview(v.match.upload_file_id)}
                  upload={upload}
                  view={v}
                />
              ))}
            </div>
          )}
          {views.some((v) => v.payload) && (
            <Button
              aria-expanded={expanded}
              className="gap-1 text-xs text-muted-foreground hover:text-foreground"
              onClick={() => setExpanded((o) => !o)}
              variant="link"
            >
              <ChevronDown
                aria-hidden="true"
                className={cn("transition", !expanded && "-rotate-90")}
              />
              {expanded ? "Hide each file's changes" : "Compare each file"}
            </Button>
          )}
        </div>
      </div>
      {expanded && (
        <div className="space-y-3 rounded-b-md border-t bg-muted/30 p-3 sm:p-4">
          {views.map((v) => (
            <FileCompare
              book={book}
              canReview={canReview}
              key={v.match.upload_file_id}
              onCover={(images, start, opener) =>
                setViewer({
                  title: `${title} · ${v.label}`,
                  images,
                  start,
                  opener,
                })
              }
              onMore={() => openReview(v.match.upload_file_id)}
              upload={upload}
              view={v}
            />
          ))}
        </div>
      )}
      {viewer && (
        <CoverViewer
          images={viewer.images}
          onOpenChange={(o) => !o && setViewer(null)}
          opener={viewer.opener}
          start={viewer.start}
          title={viewer.title}
        />
      )}
      {preview.data && opening !== null && (
        <UploadIdentifyDialog
          allSkipped={allSkipped}
          book={preview.data}
          labels={labels}
          matches={matches}
          onOpenChange={(open) => !open && setOpening(null)}
          start={opening}
        />
      )}
    </article>
  );
};

/** The Book's cover once added, marked when a match brings it. */
const BookCover = ({
  cover,
  loading,
  onOpen,
}: {
  cover?: {
    src?: string;
    large?: string;
    isNew: boolean;
    square: boolean;
    page: boolean;
  };
  loading: boolean;
  onOpen: OpenCover;
}) => (
  // One width for every card, a square cover shorter, so titles line up.
  <div className="relative w-16 shrink-0 sm:w-[5.35rem]">
    {loading ? (
      <div className="flex aspect-[2/3] w-full items-center justify-center rounded-sm border bg-muted">
        <LoadingSpinner className="py-0" />
      </div>
    ) : (
      <Thumb
        className={cn(
          "w-full",
          cover?.square ? "aspect-square" : "aspect-[2/3]",
        )}
        label={cover?.isNew ? "new cover" : "cover"}
        onOpen={onOpen}
        page={cover?.page}
        src={cover?.src}
        stored={!cover?.isNew}
      />
    )}
    {cover?.isNew && (
      <span className="pointer-events-none absolute top-1 left-1 rounded bg-background/90 px-1 text-[10px] font-medium shadow-sm">
        New
      </span>
    )}
  </div>
);

/** A cover that opens larger, or an empty frame. */
const Thumb = ({
  src,
  label,
  page,
  stored,
  className,
  onOpen,
}: {
  src?: string;
  label: string;
  page?: boolean;
  /** A cover the server keeps, asked for as a thumbnail its box's size. */
  stored?: boolean;
  className: string;
  onOpen: OpenCover;
}) =>
  src ? (
    <Button
      aria-label={`View the ${label} larger`}
      className={cn(
        "block shrink-0 cursor-zoom-in overflow-hidden rounded-sm border bg-muted transition hover:ring-2 hover:ring-primary/50",
        className,
      )}
      onClick={(e) => onOpen(src, e.currentTarget)}
      variant="unstyled"
    >
      {stored ? (
        <CoverImage
          alt=""
          className="size-full object-cover"
          key={src}
          src={src}
        />
      ) : (
        <img
          alt=""
          className={cn(
            "size-full",
            page ? "bg-white object-contain" : "object-cover",
          )}
          src={src}
        />
      )}
    </Button>
  ) : (
    <span
      className={cn(
        "flex shrink-0 items-center justify-center rounded-sm border border-dashed text-[10px] text-muted-foreground",
        className,
      )}
    >
      No cover
    </span>
  );

/** How far a Book's matches have been gone through, as a pill. */
const StatusBadge = ({
  status,
  reviewed,
  total,
  weak,
}: {
  status: ReviewStatus;
  reviewed: number;
  total: number;
  weak: boolean;
}) => {
  if (status === "none") return null;
  if (status === "reviewed") {
    return (
      <span className="inline-flex items-center gap-1 rounded-full bg-green-600/15 px-2 py-0.5 text-xs font-medium text-green-700 dark:text-green-400">
        <Check aria-hidden="true" className="size-3" />
        Reviewed
      </span>
    );
  }
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium",
        weak
          ? "bg-amber-500/15 text-amber-700 dark:text-amber-400"
          : "bg-muted text-muted-foreground",
      )}
    >
      {status === "partly" ? (
        <CircleDot aria-hidden="true" className="size-3" />
      ) : (
        <Circle aria-hidden="true" className="size-3" />
      )}
      {status === "partly"
        ? `${reviewed} of ${total} reviewed`
        : weak
          ? "Weak match"
          : "Not reviewed"}
    </span>
  );
};

/** "And N more changes", which opens Identify to see them. */
const MoreChanges = ({
  count,
  shownAny,
  disabled,
  onClick,
}: {
  count: number;
  shownAny: boolean;
  disabled: boolean;
  onClick: () => void;
}) =>
  count > 0 ? (
    <Button
      className="text-xs"
      disabled={disabled}
      onClick={onClick}
      variant="link"
    >
      {shownAny
        ? `and ${formatCount(count, "more change")}`
        : formatCount(count, "change")}
    </Button>
  ) : null;

const ChangeLine = ({ change }: { change: MatchChange }) => (
  <div className="flex min-w-0 items-baseline gap-2 text-xs">
    <span className="w-20 shrink-0 text-muted-foreground">{change.label}</span>
    <span className="line-clamp-2 min-w-0 wrap-anywhere">
      {"from" in change && change.from && (
        <span className="text-muted-foreground">{change.from} → </span>
      )}
      <span className="font-medium">{change.to || "None"}</span>
    </span>
  </div>
);

/** What the Book's matches change, or why there's nothing to show. */
const ChangesSummary = ({
  upload,
  matches,
  changes,
  loading,
  searching,
  automatic,
  canReview,
  files,
  onMore,
}: {
  upload: UploadResponse;
  matches: UploadMatchResponse[];
  changes?: { shown: MatchChange[]; more: number; error?: string };
  loading: boolean;
  searching: boolean;
  automatic: boolean;
  canReview: boolean;
  /** How many main files the Book adds, an audiobook as one. */
  files: number;
  onMore: () => void;
}) => {
  const keeps = (n: number) =>
    n > 1 ? "Keeps the files' metadata" : "Keeps the file's metadata";
  const note = (text: string) => (
    <p className="text-xs text-muted-foreground">{text}</p>
  );
  if (loading || searching) {
    return (
      <p className="flex items-center gap-2 text-xs text-muted-foreground">
        <Loader2 aria-hidden="true" className="size-3.5 animate-spin" />
        {searching ? "Searching…" : "Working out the changes…"}
      </p>
    );
  }
  if (matches.length === 0) {
    return note(
      automatic ? "Filled in automatically when added" : keeps(files),
    );
  }
  // Those on Automatic are still filled in, which a note below says.
  if (matches.every((m) => skips(m, upload.matches_skipped))) {
    return note(keeps(matches.length));
  }
  if (!matches.some((m) => !!resultOf(m))) {
    const failed = matches.some(
      (m) => m.status === "failed" || !!m.results?.errors?.length,
    );
    return note(
      failed
        ? "The search failed. Try again."
        : "Nothing found. Try another search.",
    );
  }
  if (!changes) return null;
  // The cover has the card's own picture; the rest are listed.
  const lines = changes.shown.filter((c) => c.key !== "cover");
  const shown = lines.slice(0, 3);
  const more = changes.more + lines.length - shown.length;
  return (
    <div className="min-w-0 space-y-0.5">
      {shown.length === 0 && more === 0 ? (
        // Still applied, which marks its Files identified, so not "nothing".
        changes.shown.length > 0 ? (
          note("A new cover")
        ) : (
          note("Matches what it already has")
        )
      ) : (
        <>
          {shown.map((c) => (
            <ChangeLine change={c} key={c.key} />
          ))}
          <MoreChanges
            count={more}
            disabled={!canReview}
            onClick={onMore}
            shownAny={shown.length > 0}
          />
        </>
      )}
      {changes.error && (
        <p className="text-xs text-amber-700 dark:text-amber-400">
          {changes.error}
        </p>
      )}
    </div>
  );
};

const SetsBookIcon = () => (
  <Tooltip>
    <TooltipTrigger asChild>
      <span className="inline-flex shrink-0 text-muted-foreground">
        <BookMarked
          aria-label="Sets the book's details"
          className="size-3.5"
          role="img"
        />
      </span>
    </TooltipTrigger>
    <TooltipContent>
      Sets the book's details: its title, authors, and series
    </TooltipContent>
  </Tooltip>
);

/** Whether a File's match sets the Book's details, and whether it's accepted. */
const FileMarks = ({
  match,
  skipped,
}: {
  match: UploadMatchResponse;
  skipped: boolean;
}) =>
  skipped ? null : (
    <>
      {match.sets_book && <SetsBookIcon />}
      {match.reviewed && (
        <Check
          aria-label="Accepted"
          className="size-3.5 shrink-0 text-green-700 dark:text-green-400"
          role="img"
        />
      )}
    </>
  );

/** A File of the card: its format, what its match is, and its menu. */
const FileLine = ({
  upload,
  book,
  view,
  canReview,
  onSearch,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  view: FileView;
  canReview: boolean;
  onSearch: () => void;
}) => {
  const { match } = view;
  const result = resultOf(match);
  const skipped = skips(match, upload.matches_skipped);
  const failure = match.results?.errors?.[0];
  let status: ReactNode;
  if (match.status === "searching") {
    status = <span className="text-muted-foreground">Searching…</span>;
  } else if (skipped) {
    status = <span className="text-muted-foreground">Not identified</span>;
  } else if (match.status === "failed" || (!result && failure)) {
    // Found nothing because a plugin failed: not the same as no match.
    status = (
      <span className="flex min-w-0 items-center gap-2">
        <span
          className="flex min-w-0 items-center gap-1 text-amber-700 dark:text-amber-400"
          title={
            failure
              ? `${failure.plugin_name}: ${pluginFailureReason(failure.message)}`
              : undefined
          }
        >
          <AlertTriangle aria-hidden="true" className="size-3.5 shrink-0" />
          <span className="truncate">
            {failure ? `${failure.plugin_name} failed` : "Search failed"}
          </span>
        </span>
        <SearchLink disabled={!canReview} onClick={onSearch} />
      </span>
    );
  } else if (!result) {
    status = (
      <span className="flex items-center gap-2">
        <span className="text-muted-foreground">No match</span>
        <SearchLink disabled={!canReview} onClick={onSearch} />
      </span>
    );
  } else {
    status = (
      <span className="flex min-w-0 items-center gap-1.5">
        <ConfidenceBadge className="shrink-0" result={result} />
        {isWeak(result) && !match.reviewed && (
          <span className="shrink-0 font-medium text-amber-700 dark:text-amber-400">
            Weak
          </span>
        )}
        <TruncatedText className="truncate text-muted-foreground">
          {result.plugin_name}
        </TruncatedText>
      </span>
    );
  }
  return (
    <div className="flex min-w-0 items-center gap-2 py-1 text-xs">
      <Badge
        className="min-w-12 shrink-0 justify-center font-mono text-[10px]"
        title={matchFileName(upload, match)}
        variant="outline"
      >
        {view.label}
      </Badge>
      {status}
      <span className="ml-auto flex shrink-0 items-center gap-1.5">
        <FileMarks match={match} skipped={skipped} />
        <FileMenu book={book} upload={upload} view={view} />
      </span>
    </div>
  );
};

const SearchLink = ({
  disabled,
  onClick,
}: {
  disabled: boolean;
  onClick: () => void;
}) => (
  <Button
    className="gap-1 text-xs [&_svg]:size-3"
    disabled={disabled}
    onClick={onClick}
    variant="link"
  >
    <Search aria-hidden="true" />
    Search
  </Button>
);

/** Sets whether a match is used, keeping what the user chose for it. */
const useSetSkipped = () => {
  const save = useSaveUploadMatch();
  return (m: UploadMatchResponse, skipped: boolean) =>
    save.mutate(
      {
        fileId: m.upload_file_id,
        picked: m.picked,
        draft: m.draft,
        reviewed: m.reviewed,
        skipped,
      },
      {
        onError: (err) => toastRequestError(err, "Failed to change the match"),
      },
    );
};

/**
 * A File's own menu: whether it's identified, whether its match sets the
 * Book's details, and making it a supplement, which a Book allows while it
 * keeps another main File or audiobook.
 */
const FileMenu = ({
  upload,
  book,
  view,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  view: FileView;
}) => {
  const adding = useIsMutating({ mutationKey: ADD_BOOKS }) > 0;
  const setSkipped = useSetSkipped();
  const setRole = useSetUploadFileRole();
  const setDetails = useSetUploadDetailsFile();
  const { match } = view;
  const file = fileOf(upload, match);
  const units = mainUnits(upload, book.id);
  const canSupplement =
    units.length > 1 &&
    !!file &&
    file.upload_audiobook_id === null &&
    units.some((u) => u.files.some((f) => f.id === file.id && f.can_be_main));
  const canSkip = !upload.matches_skipped;
  // A Book that joins one in a library keeps that Book's details.
  const canLead =
    !match.sets_book && !match.joins && !skips(match, upload.matches_skipped);
  if (!canSkip && !canSupplement && !canLead) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          aria-label={`More for the ${view.label}`}
          disabled={adding}
          size="icon-xs"
          variant="ghost"
        >
          <MoreHorizontal />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {canSkip && (
          <DropdownMenuItem onSelect={() => setSkipped(match, !match.skipped)}>
            {match.skipped ? "Identify this file" : "Don't identify this file"}
          </DropdownMenuItem>
        )}
        {canLead && (
          <DropdownMenuItem
            onSelect={() =>
              setDetails.mutate(
                { bookId: book.id, fileId: match.upload_file_id },
                {
                  onError: (err) =>
                    toastRequestError(
                      err,
                      "Failed to change which file sets the book's details",
                    ),
                },
              )
            }
          >
            Use for the book's details
          </DropdownMenuItem>
        )}
        {canSupplement && (
          <DropdownMenuItem
            onSelect={() =>
              setRole.mutate(
                { fileId: file.id, supplement: true },
                {
                  onError: (err) =>
                    toastRequestError(err, "Failed to change what the file is"),
                },
              )
            }
          >
            Make supplement
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
};

/** The Book's menu, for a Book of several Files to switch them at once. */
const BookMenu = ({
  upload,
  matches,
  title,
}: {
  upload: UploadResponse;
  matches: UploadMatchResponse[];
  title: string;
}) => {
  const adding = useIsMutating({ mutationKey: ADD_BOOKS }) > 0;
  const setSkipped = useSetSkipped();
  if (upload.matches_skipped || matches.length < 2) return null;
  const allOff = matches.every((m) => m.skipped);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          aria-label={`More for ${title}`}
          disabled={adding}
          size="icon-sm"
          variant="ghost"
        >
          <MoreHorizontal />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem
          onSelect={() =>
            matches
              .filter((m) => m.skipped === allOff)
              .forEach((m) => setSkipped(m, !allOff))
          }
        >
          {allOff ? "Identify every file" : "Don't identify this book"}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
};

// ---------------------------------------------------------------------------
// A File, opened
// ---------------------------------------------------------------------------

// Past this, a value shows its start until the user asks for all of it, so
// a long list of tags doesn't push the other fields away.
const LONG_VALUE = 240;

const LongValue = ({ text }: { text: string }) => {
  const [all, setAll] = useState(false);
  if (text.length <= LONG_VALUE) return text;
  return (
    <>
      {all ? text : `${text.slice(0, LONG_VALUE - 1)}…`}{" "}
      <Button
        className="text-xs font-normal"
        onClick={() => setAll((a) => !a)}
        variant="link"
      >
        {all ? "Show less" : "Show all"}
      </Button>
    </>
  );
};

/**
 * A field's value in a File's table as the site shows it elsewhere: pills
 * for genres, tags, and identifiers, a link by its host for a URL.
 */
const ChangeValue = ({
  field,
  text,
  items,
}: {
  field: string;
  text?: string;
  items?: string[];
}) => {
  if (items) {
    return items.length > 0 ? (
      <PillList
        items={items.map((name, i) => ({
          key: `${i}-${name}`,
          to: null,
          name,
        }))}
      />
    ) : (
      "None"
    );
  }
  if (!text) return "None";
  if (field === "url") {
    let host = text;
    try {
      host = new URL(text).host.replace(/^www\./, "");
    } catch {
      // Not a URL the browser can parse: show it as it is.
    }
    return (
      <a
        className="underline decoration-foreground/25 underline-offset-4 transition-colors hover:decoration-foreground"
        href={text}
        rel="noopener noreferrer"
        target="_blank"
      >
        {host}
      </a>
    );
  }
  return <LongValue text={text} />;
};

/** One File's changes, each beside what it holds now, its cover first. */
const FileCompare = ({
  upload,
  book,
  view,
  canReview,
  onCover,
  onMore,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  view: FileView;
  canReview: boolean;
  onCover: (
    images: CoverViewerImage[],
    start: number,
    opener: HTMLElement,
  ) => void;
  onMore: () => void;
}) => {
  const { match } = view;
  const skipped = skips(match, upload.matches_skipped);
  const images: CoverViewerImage[] = [
    ...(view.currentCover
      ? [
          {
            label: view.newCover ? "Current" : "Cover",
            src: view.currentCoverLarge ?? view.currentCover,
            alt: `${view.label} current cover`,
            page: !!view.currentCoverLarge,
          },
        ]
      : []),
    ...(view.newCover
      ? [
          {
            label: "New",
            src: view.newCoverLarge ?? view.newCover,
            alt: `${view.label} new cover`,
            page: view.page,
          },
        ]
      : []),
  ];
  const rows = view.changes.filter((c) => c.key !== "cover");
  const cover = cn("w-12", view.square ? "aspect-square" : "aspect-[2/3]");
  const cell = "px-3 py-2 align-top";
  return (
    <section
      aria-label={view.label}
      className="min-w-0 overflow-hidden rounded-md border bg-card text-xs"
    >
      <div className="flex min-w-0 items-center gap-2 px-3 py-2">
        <Badge
          className="min-w-12 shrink-0 justify-center font-mono text-[10px]"
          variant="outline"
        >
          {view.label}
        </Badge>
        <TruncatedText className="truncate font-medium">
          {matchFileName(upload, match)}
        </TruncatedText>
        <FileMarks match={match} skipped={skipped} />
        {!skipped && (
          <Button
            className="ml-auto shrink-0 text-xs"
            disabled={!canReview}
            onClick={onMore}
            variant="link"
          >
            {resultOf(match) ? "Review this file" : "Search for this file"}
          </Button>
        )}
        <span className={cn("shrink-0", skipped && "ml-auto")}>
          <FileMenu book={book} upload={upload} view={view} />
        </span>
      </div>
      {skipped || !view.payload ? (
        <p className="border-t px-3 py-2 text-muted-foreground">
          {skipped
            ? "Not identified, so the file's metadata is kept"
            : resultOf(match)
              ? "Matches what it already has"
              : "No match"}
        </p>
      ) : (
        <table className="w-full table-fixed border-t">
          <colgroup>
            <col className="w-24 sm:w-28" />
            <col />
            <col />
          </colgroup>
          <thead className="bg-muted/50 text-muted-foreground">
            <tr>
              <th className="px-3 py-1.5 text-left font-medium" scope="col">
                Field
              </th>
              <th className="px-3 py-1.5 text-left font-medium" scope="col">
                Now
              </th>
              <th className="px-3 py-1.5 text-left font-medium" scope="col">
                After
              </th>
            </tr>
          </thead>
          <tbody className="divide-y border-t">
            <tr>
              <th
                className={cn(
                  cell,
                  "text-left font-normal text-muted-foreground",
                )}
                scope="row"
              >
                Cover
              </th>
              <td className={cell}>
                <Thumb
                  className={cover}
                  label={`${view.label}'s current cover`}
                  onOpen={(_, opener) => onCover(images, 0, opener)}
                  src={view.currentCover}
                  stored
                />
              </td>
              <td className={cell}>
                {view.newCover ? (
                  <Thumb
                    className={cover}
                    label={`${view.label}'s new cover`}
                    onOpen={(_, opener) =>
                      onCover(images, images.length - 1, opener)
                    }
                    page={view.page}
                    src={view.newCover}
                  />
                ) : (
                  <span className="text-muted-foreground">No change</span>
                )}
              </td>
            </tr>
            {rows.map((c) => (
              <tr key={c.key}>
                <th
                  className={cn(
                    cell,
                    "text-left font-normal text-muted-foreground",
                  )}
                  scope="row"
                >
                  {c.label}
                </th>
                <td className={cn(cell, "text-muted-foreground wrap-anywhere")}>
                  <ChangeValue
                    field={c.key}
                    items={"fromItems" in c ? c.fromItems : undefined}
                    text={"from" in c ? c.from : undefined}
                  />
                </td>
                <td className={cn(cell, "font-medium wrap-anywhere")}>
                  <ChangeValue
                    field={c.key}
                    items={"toItems" in c ? c.toItems : undefined}
                    text={c.to}
                  />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
};
