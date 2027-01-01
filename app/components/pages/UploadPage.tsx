// Uploading books from the browser (ADR 0040): files are listed as soon as
// they're chosen, grouped into Books as they arrive, and added to a Library
// when the user says so, once every file has arrived.
import {
  ArrowLeft,
  Check,
  ChevronRight,
  Clock,
  FilePlus2,
  FolderInput,
  Loader2,
  MoreHorizontal,
  Paperclip,
  Trash2,
  Undo2,
  Upload,
  WifiOff,
  X,
} from "lucide-react";
import {
  memo,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type MouseEvent,
  type ReactNode,
} from "react";
import {
  Link,
  useLocation,
  useNavigate,
  useSearchParams,
} from "react-router-dom";

import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import TopNav from "@/components/library/TopNav";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Progress } from "@/components/ui/progress";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { AddedFileName } from "@/components/uploads/AddedFileName";
import { PickBookDialog } from "@/components/uploads/PickBookDialog";
import { TypeBadge } from "@/components/uploads/TypeBadge";
import { AudiobookRows } from "@/components/uploads/UploadAudiobook";
import { UploadDropTarget } from "@/components/uploads/uploadEntry";
import {
  MenuSlot,
  MenuSpace,
  MetadataCell,
  MetadataOutcome,
  MetadataSelect,
} from "@/components/uploads/UploadMetadata";
import { UploadQuestions } from "@/components/uploads/UploadQuestions";
import {
  addedType,
  audiobookOf,
  audiobooksOf,
  audiobookTitle,
  bookLibraryId,
  bookMetadataChoice,
  describeAdding,
  filledFiles,
  includedFiles,
  isLeftOut,
  joinsLibraryAudiobook,
  joinsLibraryBook,
  libraryBook,
  libraryBookId,
  mainUnits,
  matchOfFile,
  moveTo,
  otherBooks,
  outcomesSummary,
  questionsOf,
  trackName,
} from "@/components/uploads/uploadReview";
import { ReviewBar, ReviewList } from "@/components/uploads/UploadReviewStep";
import { useBook } from "@/hooks/queries/books";
import {
  useAddUploadBooks,
  useAnswerUploadCopy,
  useCurrentUpload,
  useDiscardUpload,
  useFinishUpload,
  useMoveUploadBook,
  useMoveUploadFile,
  useRemoveUploadBook,
  useRemoveUploadFile,
  useRestoreUploadFile,
  useSetUploadBookDestination,
  useSetUploadBookMetadata,
  useSetUploadDestination,
  useSetUploadFileMetadata,
  useSetUploadFileRole,
  useSetUploadMetadata,
  useStartUploadReview,
  useUploadOptions,
} from "@/hooks/queries/uploads";
import { useCan } from "@/hooks/useCan";
import { usePageTitle } from "@/hooks/usePageTitle";
import {
  uploadIsDone,
  useCanUpload,
  useSendChosenFiles,
  type UploadPageState,
} from "@/hooks/useUploadEntry";
import { toastRequestError } from "@/libraries/api";
import {
  arrivedBytes,
  arrivedWith,
  transferOf,
  transfers,
  uploadProgress,
  useTransfers,
  type Transfer,
} from "@/libraries/uploadTransfers";
import { cn } from "@/libraries/utils";
import type {
  UploadBookResponse,
  UploadDestination,
  UploadFileResponse,
  UploadMetadataMode,
  UploadResponse,
} from "@/types";
import { filesFromDrop, filesFromInput } from "@/utils/chosenFiles";
import { formatCount, formatFileSize, formatList } from "@/utils/format";
import { pathTails } from "@/utils/pathTails";
import { ROUTE_PERMISSIONS } from "@/utils/permissions";

const PROBLEMS: Record<string, string> = {
  drm: "It's DRM-protected, so Shisho can't open it.",
  damaged: "Shisho can't read it. It may be damaged or not what its name says.",
};

const problemText = (file: UploadFileResponse) =>
  (file.problem && PROBLEMS[file.problem]) ??
  `Shisho can't open ${file.file_type ? `.${file.file_type} files` : "this file"}.`;

const scrollToSection = (id: string) =>
  requestAnimationFrame(() =>
    document.getElementById(id)?.scrollIntoView({
      behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches
        ? "auto"
        : "smooth",
      block: "start",
    }),
  );

const destinationKey = (libraryId: number | null, pathId: number | null) =>
  libraryId && pathId ? `${libraryId}:${pathId}` : "";

/** A Library path to add Books to, the path shown when there are several. */
const DestinationSelect = ({
  destinations,
  libraryId,
  libraryPathId,
  onChange,
  label,
  className,
  disabled,
  several = "Several",
}: {
  destinations: UploadDestination[];
  libraryId: number | null;
  libraryPathId: number | null;
  onChange: (d: UploadDestination) => void;
  label: string;
  className?: string;
  disabled?: boolean;
  /** What it says with no library chosen. */
  several?: string;
}) => {
  // A library's folders are told apart by the end of their paths.
  const tails = useMemo(() => {
    const byLibrary = new Map<number, string[]>();
    for (const d of destinations) {
      byLibrary.set(d.library_id, [
        ...(byLibrary.get(d.library_id) ?? []),
        d.path,
      ]);
    }
    const out = new Map<number, string>();
    for (const d of destinations) {
      const paths = byLibrary.get(d.library_id) ?? [];
      if (paths.length > 1) {
        out.set(d.library_path_id, pathTails(paths).get(d.path) ?? d.path);
      }
    }
    return out;
  }, [destinations]);
  // A library the user can no longer add to isn't among them.
  const known = destinations.some(
    (d) => d.library_id === libraryId && d.library_path_id === libraryPathId,
  );
  return (
    <Select
      disabled={disabled}
      onValueChange={(v) => {
        const d = destinations.find(
          (d) => destinationKey(d.library_id, d.library_path_id) === v,
        );
        if (d) onChange(d);
      }}
      value={known ? destinationKey(libraryId, libraryPathId) : ""}
    >
      <SelectTrigger
        aria-label={label}
        className={cn("h-8 gap-2 text-xs", className)}
      >
        <SelectValue
          placeholder={libraryId === null ? several : "Choose a library"}
        />
      </SelectTrigger>
      <SelectContent className="max-w-[calc(100vw-2rem)]">
        {destinations.map((d) => (
          <SelectItem
            disabled={d.unavailable_reason !== null}
            key={d.library_path_id}
            title={tails.has(d.library_path_id) ? d.path : undefined}
            value={destinationKey(d.library_id, d.library_path_id)}
          >
            <span>
              {d.library_name}
              {tails.has(d.library_path_id) && (
                <span className="ml-1.5 font-mono text-muted-foreground wrap-anywhere">
                  {tails.get(d.library_path_id)}
                </span>
              )}
              {d.unavailable_reason && (
                <span className="block text-xs text-muted-foreground">
                  {d.unavailable_reason}
                </span>
              )}
            </span>
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
};

const ChooseButtons = ({
  onChoose,
  disabled,
  compact,
}: {
  onChoose: (files: FileList | null) => void;
  disabled?: boolean;
  compact?: boolean;
}) => {
  const filesRef = useRef<HTMLInputElement>(null);
  const folderRef = useRef<HTMLInputElement>(null);
  const handle = (e: ChangeEvent<HTMLInputElement>) => {
    const list = e.target.files;
    onChoose(list);
    e.target.value = "";
  };
  return (
    <>
      <input
        aria-label="Files to upload"
        className="hidden"
        multiple
        onChange={handle}
        ref={filesRef}
        type="file"
      />
      <input
        aria-label="Folder to upload"
        className="hidden"
        multiple
        onChange={handle}
        ref={folderRef}
        type="file"
        // Not in React's types, but every browser Shisho supports has it.
        {...{ webkitdirectory: "" }}
      />
      <Button
        disabled={disabled}
        onClick={() => filesRef.current?.click()}
        size={compact ? "sm" : "default"}
        variant={compact ? "outline" : "default"}
      >
        Choose files
      </Button>
      {!compact && (
        <Button
          disabled={disabled}
          onClick={() => folderRef.current?.click()}
          variant="outline"
        >
          Choose a folder
        </Button>
      )}
    </>
  );
};

// How many files the choose-again list names before counting the rest.
const NAMED_AGAIN = 3;

/**
 * Files still to arrive that this tab doesn't have, as after a reload,
 * named beside the button that chooses them again.
 */
const ChooseAgain = ({
  files,
  sending,
  onChoose,
}: {
  files: UploadFileResponse[];
  sending: Transfer[];
  onChoose: (files: FileList | null) => void;
}) => (
  <div className="rounded-md border border-dashed bg-muted/40 p-3">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <p className="text-sm">
        Choose{" "}
        {files.length === 1
          ? "this file"
          : `these ${files.length.toLocaleString()}`}{" "}
        again to finish sending {files.length === 1 ? "it" : "them"}.
      </p>
      <ChooseButtons compact onChoose={onChoose} />
    </div>
    <ul aria-label="Files to choose again" className="mt-2 space-y-1.5">
      {files.slice(0, NAMED_AGAIN).map((f) => (
        <li className="flex items-center gap-2 text-xs" key={f.id}>
          <TypeBadge type={f.file_type} />
          <span className="min-w-0 flex-1 truncate font-medium" title={f.name}>
            {f.name}
          </span>
          <span className="shrink-0 text-muted-foreground tabular-nums">
            {formatFileSize(Math.max(0, f.size - arrivedBytes(f, sending)))}{" "}
            left
          </span>
        </li>
      ))}
      {files.length > NAMED_AGAIN && (
        <li className="text-xs text-muted-foreground">
          and {formatCount(files.length - NAMED_AGAIN, "more file")}, listed
          below
        </li>
      )}
    </ul>
  </div>
);

const Start = ({
  libraryId,
  bookId,
  disabledReason,
}: {
  libraryId?: number;
  bookId?: number;
  disabledReason: string | null;
}) => {
  const send = useSendChosenFiles(libraryId, bookId);
  const [over, setOver] = useState(false);
  const [busy, setBusy] = useState(false);
  const run = async (chosen: Parameters<typeof send>[0]) => {
    setBusy(true);
    try {
      await send(chosen);
    } finally {
      setBusy(false);
    }
  };
  if (disabledReason) {
    return (
      <Alert>
        <AlertDescription>{disabledReason}</AlertDescription>
      </Alert>
    );
  }
  return (
    <div
      className={cn(
        "flex flex-col items-center rounded-md border-2 border-dashed bg-card px-4 py-12 text-center md:py-16",
        over && "border-primary bg-primary/5",
      )}
      onDragLeave={() => setOver(false)}
      onDragOver={(e) => {
        e.preventDefault();
        setOver(true);
      }}
      onDrop={(e) => {
        // Taken here: the page's drop target takes drops anywhere else.
        e.preventDefault();
        setOver(false);
        void filesFromDrop(e.dataTransfer).then(run);
      }}
    >
      {busy ? (
        <Loader2
          aria-hidden="true"
          className="size-8 animate-spin text-primary"
        />
      ) : (
        <Upload aria-hidden="true" className="size-8 text-primary" />
      )}
      <h2 className="mt-4 text-lg font-semibold">
        {bookId === undefined
          ? "Drop books or folders here"
          : "Drop files or folders here"}
      </h2>
      <p className="mt-1 max-w-sm text-sm text-muted-foreground">
        {bookId === undefined
          ? "Upload ebooks, comics, and audiobooks. You can review them before they're added to a library."
          : "Every file you choose is added to this book. Files Shisho can't open are kept as supplements."}
      </p>
      <div className="mt-5 flex flex-wrap justify-center gap-2">
        <ChooseButtons
          disabled={busy}
          onChoose={(list) => void run(filesFromInput(list))}
        />
      </div>
    </div>
  );
};

const FileMenu = ({
  upload,
  book,
  file,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  file: UploadFileResponse;
}) => {
  const [moving, setMoving] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const move = useMoveUploadFile();
  // Somewhere to move it: another of the Upload's Books, or the library's
  // for a user who can see them.
  const canMove =
    useCan(ROUTE_PERMISSIONS.libraryBooks) ||
    otherBooks(upload, book.id).length > 0;
  const setRole = useSetUploadFileRole();
  const removeFile = useRemoveUploadFile();
  const anotherMain = includedFiles(upload, book.id).some(
    (f) => f.id !== file.id && !f.supplement,
  );
  const role = (supplement: boolean) =>
    setRole.mutate(
      { fileId: file.id, supplement },
      {
        onError: (err) =>
          toastRequestError(err, "Failed to change what the file is"),
      },
    );
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            aria-label={`More for ${file.name}`}
            ref={trigger}
            size="icon-sm"
            variant="ghost"
          >
            <MoreHorizontal />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          onCloseAutoFocus={(e) => e.preventDefault()}
        >
          {file.supplement
            ? file.can_be_main && (
                <DropdownMenuItem onSelect={() => role(false)}>
                  <Paperclip />
                  Make main file
                </DropdownMenuItem>
              )
            : (anotherMain || book.target_book_id !== null) && (
                <DropdownMenuItem onSelect={() => role(true)}>
                  <Paperclip />
                  Make supplement
                </DropdownMenuItem>
              )}
          {!file.supplement &&
            file.can_be_main &&
            (anotherMain || book.target_book_id !== null) && (
              <DropdownMenuItem
                onSelect={() =>
                  move.mutate(
                    { fileId: file.id, to: { separate: true } },
                    {
                      onError: (err) =>
                        toastRequestError(
                          err,
                          "Failed to make a separate book",
                        ),
                    },
                  )
                }
              >
                <FilePlus2 />
                Make a separate book
              </DropdownMenuItem>
            )}
          {canMove && (
            <DropdownMenuItem
              // Opens after the menu closes, so the dialog keeps focus.
              onSelect={() => setTimeout(() => setMoving(true), 0)}
            >
              <FolderInput />
              Move to another book
            </DropdownMenuItem>
          )}
          <DropdownMenuItem
            onSelect={() =>
              removeFile.mutate(file.id, {
                onError: (err) =>
                  toastRequestError(err, "Failed to remove the file"),
              })
            }
          >
            <Trash2 />
            Remove from upload
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {moving && (
        <PickBookDialog
          action="Move file"
          books={otherBooks(upload, book.id)}
          description={`Choose the book ${file.name} belongs to.`}
          excludeBookId={book.target_book_id ?? undefined}
          onOpenChange={setMoving}
          onPick={(picked) =>
            move.mutate(
              { fileId: file.id, to: moveTo(picked) },
              {
                onError: (err) =>
                  toastRequestError(err, "Failed to move the file"),
              },
            )
          }
          open={moving}
          returnFocusRef={trigger}
          title="Move to another book"
        />
      )}
    </>
  );
};

/**
 * A Book's own menu: moving all its files into another Book, as when two
 * Books are one, and taking it out of the Upload.
 */
const BookMenu = ({
  upload,
  book,
  title,
  shared,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  title: string;
  /** Whether some of the row's files were added already. */
  shared: boolean;
}) => {
  const [moving, setMoving] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const move = useMoveUploadBook();
  const removeBook = useRemoveUploadBook();
  const canMove =
    useCan(ROUTE_PERMISSIONS.libraryBooks) ||
    otherBooks(upload, book.id).length > 0;
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            aria-label={`More for ${title}`}
            ref={trigger}
            size="icon-sm"
            variant="ghost"
          >
            <MoreHorizontal />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          onCloseAutoFocus={(e) => e.preventDefault()}
        >
          {canMove && (
            <DropdownMenuItem
              // Opens after the menu closes, so the dialog keeps focus.
              onSelect={() => setTimeout(() => setMoving(true), 0)}
            >
              <FolderInput />
              Move files to another book
            </DropdownMenuItem>
          )}
          <DropdownMenuItem
            onSelect={() =>
              removeBook.mutate(book.id, {
                onError: (err) =>
                  toastRequestError(err, "Failed to remove the book"),
              })
            }
          >
            <Trash2 />
            {shared ? "Remove the files not added yet" : "Remove from upload"}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {moving && (
        <PickBookDialog
          action="Move files"
          books={otherBooks(upload, book.id)}
          description={`Choose the book the files of ${title} belong to. They join its files, and ${title} is taken out of the upload.`}
          excludeBookId={book.target_book_id ?? undefined}
          onOpenChange={setMoving}
          onPick={(picked) =>
            move.mutate(
              { bookId: book.id, to: moveTo(picked) },
              {
                onError: (err) =>
                  toastRequestError(err, "Failed to move the files"),
              },
            )
          }
          open={moving}
          returnFocusRef={trigger}
          title="Move files to another book"
        />
      )}
    </>
  );
};

const FileRow = ({
  upload,
  book,
  file,
  editable,
  added,
  label,
  metadata,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  file: UploadFileResponse;
  editable: boolean;
  /** Shown on a file added before the rest of its row's files. */
  added?: boolean;
  /** Its format, numbered when the Book has two of it. */
  label?: string;
  /**
   * How it gets its metadata, or what came of it, in the Metadata column:
   * undefined when the review shows no column, and null for an empty cell,
   * as a supplement's.
   */
  metadata?: ReactNode;
}) => (
  <div
    className={cn(
      "flex items-center gap-2 border-t bg-background/60 px-3 py-2 text-xs md:px-4 md:pl-14",
      metadata !== undefined &&
        "flex-wrap @min-[40rem]:flex-nowrap @min-[40rem]:gap-x-3",
    )}
  >
    <TypeBadge label={label} type={addedType(file)} />
    <span className="min-w-0 flex-1 wrap-anywhere">
      <AddedFileName file={file} />
    </span>
    {added && (
      <span className="flex shrink-0 items-center gap-1 text-muted-foreground">
        <Check
          aria-hidden="true"
          className="size-3.5 text-green-700 dark:text-green-400"
        />
        Added
      </span>
    )}
    {file.supplement && (
      <span className="flex shrink-0 items-center gap-1 text-muted-foreground">
        <Paperclip aria-hidden="true" className="size-3.5" />
        Supplement
      </span>
    )}
    {metadata !== undefined && <MetadataCell>{metadata}</MetadataCell>}
    <span
      className={cn(
        "text-muted-foreground tabular-nums",
        metadata !== undefined && "shrink-0 text-right @min-[40rem]:w-20",
      )}
    >
      {formatFileSize(file.converted_size ?? file.size)}
    </span>
    {editable ? (
      <MenuSlot aligned={metadata !== undefined}>
        <FileMenu book={book} file={file} upload={upload} />
      </MenuSlot>
    ) : (
      metadata !== undefined && <MenuSpace />
    )}
  </div>
);

// What a click on a row's own controls does is theirs, as is one in a
// menu they open, which React passes up through its portal, and one that
// ends selecting text.
const toggleFromRow = (e: MouseEvent<HTMLElement>, toggle: () => void) => {
  const target = e.target as Element;
  if (!e.currentTarget.contains(target)) return;
  if (
    target.closest("a, button, input, label, select, textarea, [role=combobox]")
  ) {
    return;
  }
  if (window.getSelection()?.toString()) return;
  toggle();
};

// The Files column widens once there's room, so a Book of an ebook and an
// audiobook with a supplement fits its badges on one line.
const grid =
  "grid items-center gap-x-3 gap-y-1 px-3 py-2.5 md:px-4 @min-[40rem]:grid-cols-[minmax(0,1fr)_6.25rem_14rem_5rem_2rem] @min-[52rem]:grid-cols-[minmax(0,1fr)_9rem_14rem_5rem_2rem]";
// With a Metadata column after Library.
const metadataGrid =
  "grid items-center gap-x-3 gap-y-1 px-3 py-2.5 md:px-4 @min-[40rem]:grid-cols-[minmax(0,1fr)_6.25rem_11rem_10rem_5rem_2rem] @min-[52rem]:grid-cols-[minmax(0,1fr)_9rem_11rem_10rem_5rem_2rem]";

/** How the Files of a Book or file get their metadata, as the review shows
 *  it: who can choose, and where Identify can be. */
type MetadataColumn = {
  /** Whether the user can choose Identify; others get Automatic. */
  canIdentify: boolean;
  /** Whether a library can identify, by id. */
  identifies: (libraryId: number | null) => boolean;
};

/** The choice for a file in the review, or what came of it once added. */
const FileMetadata = ({
  upload,
  book,
  file,
  column,
  editable,
  label = `Metadata for ${file.name}`,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  file: UploadFileResponse;
  column: MetadataColumn;
  editable: boolean;
  label?: string;
}) => {
  const setFileMetadata = useSetUploadFileMetadata();
  const match = matchOfFile(upload, file);
  if (match) return <MetadataOutcome match={match} />;
  // Tracks joining an audiobook in the library keep its File's metadata.
  if (!file.supplement && joinsLibraryAudiobook(upload, file)) {
    return editable && column.identifies(bookLibraryId(upload, book)) ? (
      <span className="truncate text-muted-foreground">
        Keeps the file's metadata
      </span>
    ) : null;
  }
  if (
    !editable ||
    file.supplement ||
    !column.canIdentify ||
    !column.identifies(bookLibraryId(upload, book))
  ) {
    return null;
  }
  return (
    <MetadataSelect
      className="w-36 min-w-0 px-2 shadow-none hover:bg-muted @min-[40rem]:-ml-[9px] @min-[40rem]:w-full @min-[40rem]:border-transparent"
      label={label}
      onChange={(metadata) =>
        setFileMetadata.mutate(
          { fileId: file.id, metadata },
          {
            onError: (err) =>
              toastRequestError(
                err,
                "Failed to change how the file gets its metadata",
              ),
          },
        )
      }
      value={(file.metadata ?? book.metadata) as UploadMetadataMode}
    />
  );
};

const BookRow = ({
  upload,
  book,
  members,
  destinations,
  column,
}: {
  upload: UploadResponse;
  /** The Book the row shows the state of and changes. */
  book: UploadBookResponse;
  /**
   * Every Book of the Upload in the row, book included: those whose files
   * went to the same Book in a library.
   */
  members: UploadBookResponse[];
  destinations: UploadDestination[];
  /** Set when the review shows how Books get their metadata. */
  column?: MetadataColumn;
}) => {
  const [open, setOpen] = useState(false);
  const setDestination = useSetUploadBookDestination();
  const setBookMetadata = useSetUploadBookMetadata();
  const canReadBooks = useCan(ROUTE_PERMISSIONS.libraryBooks);
  // Only a Book in the review can change; the rest show how far they've
  // got in the same place.
  const inReview = book.status === "review";
  const added = book.status === "added";
  // Supplements alone, as ones that arrived after their Book was added,
  // take no metadata.
  const supplementsOnly = !includedFiles(upload, book.id).some(
    (f) => !f.supplement,
  );
  // Nor do Tracks joining an audiobook in the library, which keeps its
  // File's metadata.
  const joinsOnly =
    !supplementsOnly && filledFiles(upload, book.id).length === 0;
  // The library's Book its files went or go to, when it's one already
  // there.
  const target = libraryBook(upload, libraryBookId(book));
  const library = destinations.find((d) => d.library_id === book.library_id);
  const libraryName = target?.library_name ?? library?.library_name;
  // Named as the library's Book its files joined or join.
  const title = target?.title ?? book.title;
  // A person with two roles, as a comic's writer and artist, is named once.
  const authors = [...new Set(target?.authors ?? book.authors)];
  // Linked only while the user can still reach its library.
  const addedTo = target?.library_id ?? book.library_id;
  const reachable = destinations.some((d) => d.library_id === addedTo);
  // A new Book in a library the user can no longer add to has nothing to
  // choose about its metadata until it has another, which the row says.
  const noLibrary = inReview && !target && book.library_id !== null && !library;
  // Main files first, as on the Book.
  const rows = members
    .flatMap((m) => includedFiles(upload, m.id).map((file) => ({ file, m })))
    .sort((a, b) => Number(a.file.supplement) - Number(b.file.supplement));
  const files = rows.map((r) => r.file);
  // Each format once, with how many of it the Book adds, in the order its
  // files list below; each file's own label, numbered as the review
  // numbers it, is on its row.
  const units = members.flatMap((m) =>
    mainUnits(upload, m.id)
      .map((u) => ({
        u,
        place: detailsPlace(
          m,
          u.files.map((f) => f.id),
        ),
      }))
      .sort((a, b) => a.place - b.place)
      .map(({ u }) => u),
  );
  const typeCounts = new Map<string | null, number>();
  for (const u of units) {
    typeCounts.set(u.type, (typeCounts.get(u.type) ?? 0) + 1);
  }
  const labels = new Map(
    units.flatMap((u) => u.files.map((f) => [f.id, u.label] as const)),
  );
  // In review, the size of what's still to add, beside the files of Books
  // already added to the same library Book.
  const total = files
    .filter((f) => !inReview || f.status !== "added")
    .reduce((sum, f) => sum + (f.converted_size ?? f.size), 0);
  const shared = members.some((m) => m.status === "added");
  // What came of the metadata of the row's added Files.
  const outcome = outcomesSummary(
    files.flatMap((f) => {
      const match = matchOfFile(upload, f);
      return match ? [match] : [];
    }),
  );
  const metadataFor = (
    m: UploadBookResponse,
    f: UploadFileResponse,
    label?: string,
  ) =>
    column && (
      <FileMetadata
        book={m}
        column={column}
        editable={m.status === "review"}
        file={f}
        label={label}
        upload={upload}
      />
    );
  // Each Book's main files, an audiobook as one, in the order the review
  // lists them: the one that sets the Book's details first.
  const positions = new Map(upload.files.map((f) => [f.id, f.position]));
  const mainRows = members.flatMap((m) => {
    // As the format badges go: by the order details are filled in, then
    // the order the files were chosen in.
    const place = (ids: number[]) => detailsPlace(m, ids);
    const chosen = (ids: number[]) =>
      Math.min(...ids.map((id) => positions.get(id) ?? Infinity));
    return [
      ...audiobooksOf(upload, m.id).map((a) => ({
        place: place(a.file_ids),
        chosen: chosen(a.file_ids),
        row: (
          <AudiobookRows
            added={m.status === "added" && !added}
            audiobook={a}
            book={m}
            editable={m.status === "review"}
            key={`audiobook-${a.id}`}
            label={a.file_ids.map((id) => labels.get(id)).find(Boolean)}
            metadata={
              column && ((first, label) => metadataFor(m, first, label))
            }
            upload={upload}
          />
        ),
      })),
      ...includedFiles(upload, m.id)
        .filter((f) => !f.supplement && !audiobookOf(upload, f.id))
        .map((f) => ({
          place: place([f.id]),
          chosen: f.position,
          row: (
            <FileRow
              added={m.status === "added" && !added}
              book={m}
              editable={m.status === "review"}
              file={f}
              key={f.id}
              label={labels.get(f.id)}
              metadata={column && metadataFor(m, f)}
              upload={upload}
            />
          ),
        })),
    ]
      .sort((a, b) => a.place - b.place || a.chosen - b.chosen)
      .map((r) => r.row);
  });
  return (
    <div className="scroll-mt-44" id={`upload-book-${book.id}`}>
      {/* The whole row opens its files; the chevron is the control for
          the keyboard and screen readers. */}
      <div
        className={cn(
          column ? metadataGrid : grid,
          "cursor-pointer grid-cols-[minmax(0,1fr)_auto] text-sm hover:bg-muted/40",
          open && "bg-muted/40",
        )}
        onClick={(e) => toggleFromRow(e, () => setOpen(!open))}
      >
        <div className="col-span-1 flex min-w-0 items-center gap-2">
          {/* Negative margin widens the target without moving the title. */}
          <Button
            aria-expanded={open}
            aria-label={`Files of ${title}`}
            className="-m-1.5 shrink-0 rounded p-1.5 text-muted-foreground hover:text-primary"
            onClick={() => setOpen(!open)}
            variant="unstyled"
          >
            <ChevronRight
              aria-hidden="true"
              className={cn("size-4", open && "rotate-90")}
            />
          </Button>
          <span className="min-w-0">
            {added && canReadBooks && book.book_id && reachable ? (
              <Link
                className="block font-medium wrap-anywhere hover:underline"
                to={`/libraries/${addedTo}/books/${book.book_id}`}
              >
                {title}
              </Link>
            ) : (
              <span className="block font-medium wrap-anywhere">{title}</span>
            )}
            {authors.length > 0 && (
              <span
                className="block truncate text-xs text-muted-foreground"
                title={authors.join(", ")}
              >
                {authors.join(", ")}
              </span>
            )}
          </span>
        </div>
        <div className="col-span-2 flex flex-wrap items-center gap-1 pl-6 @min-[40rem]:col-span-1 @min-[40rem]:pl-0">
          {[...typeCounts].map(([type, count]) => (
            <TypeBadge count={count} key={type ?? ""} type={type} />
          ))}
          {files.some((f) => f.supplement) && (
            <Paperclip
              aria-label="Includes supplements"
              className="size-3.5 text-muted-foreground"
              role="img"
            />
          )}
        </div>
        <div className="col-span-2 flex min-w-0 items-center gap-1 pl-6 text-xs @min-[40rem]:col-span-1 @min-[40rem]:pl-0">
          {added ? (
            <span className="flex h-8 min-w-0 items-center gap-2">
              <Check
                aria-hidden="true"
                className="size-3.5 shrink-0 text-green-700 dark:text-green-400"
              />
              <span className="truncate">
                Added{libraryName && ` to ${libraryName}`}
              </span>
            </span>
          ) : book.status === "adding" ? (
            <span className="flex h-8 items-center gap-2 text-muted-foreground">
              <Loader2 aria-hidden="true" className="size-3.5 animate-spin" />
              Adding…
            </span>
          ) : !inReview ? (
            <span className="flex h-8 items-center gap-2 text-muted-foreground">
              <Clock aria-hidden="true" className="size-3.5" />
              Waiting to be added
            </span>
          ) : joinsLibraryBook(book) ? (
            <span className="flex h-8 min-w-0 items-center">
              <span className="truncate" title={libraryName}>
                To the book in {libraryName ?? "a library"}
              </span>
            </span>
          ) : (
            <DestinationSelect
              className="w-full min-w-0 px-2 shadow-none hover:bg-muted @min-[40rem]:-ml-[9px] @min-[40rem]:border-transparent"
              destinations={destinations}
              label={`Library for ${book.title}`}
              libraryId={book.library_id}
              libraryPathId={book.library_path_id}
              onChange={(d) =>
                setDestination.mutate(
                  {
                    bookId: book.id,
                    payload: {
                      library_id: d.library_id,
                      library_path_id: d.library_path_id,
                    },
                  },
                  {
                    onError: (err) =>
                      toastRequestError(
                        err,
                        "Failed to change where the book goes",
                      ),
                  },
                )
              }
              several="Choose a library"
            />
          )}
        </div>
        {column && (
          <div className="col-span-2 flex min-w-0 items-center gap-1 pl-6 text-xs @min-[40rem]:col-span-1 @min-[40rem]:pl-0">
            {outcome ? (
              <span className="truncate text-muted-foreground" title={outcome}>
                {outcome}
              </span>
            ) : noLibrary ? null : !column.identifies(
                target?.library_id ?? book.library_id,
              ) ? (
              added && book.book_id && canReadBooks && reachable ? (
                <Link
                  className="truncate text-primary hover:underline"
                  to={`/libraries/${addedTo}/books/${book.book_id}`}
                >
                  Edit the book
                </Link>
              ) : (
                <span className="truncate text-muted-foreground">
                  No metadata plugins
                </span>
              )
            ) : inReview && supplementsOnly ? null : inReview && joinsOnly ? (
              <span className="truncate text-muted-foreground">
                Keeps the file's metadata
              </span>
            ) : inReview && column.canIdentify ? (
              <MetadataSelect
                className="w-full min-w-0 px-2 shadow-none hover:bg-muted @min-[40rem]:-ml-[9px] @min-[40rem]:border-transparent"
                label={`Metadata for ${book.title}`}
                onChange={(metadata) =>
                  setBookMetadata.mutate(
                    { bookId: book.id, metadata },
                    {
                      onError: (err) =>
                        toastRequestError(
                          err,
                          "Failed to change how the book gets its metadata",
                        ),
                    },
                  )
                }
                value={bookMetadataChoice(upload, book)}
              />
            ) : inReview ? (
              <span className="truncate text-muted-foreground">Automatic</span>
            ) : added ? (
              // Its Files took nothing to fill in, as Tracks added to an
              // audiobook already in the library.
              <span className="truncate text-muted-foreground">
                Kept the file's metadata
              </span>
            ) : null}
          </div>
        )}
        <div className="hidden text-right text-xs text-muted-foreground tabular-nums @min-[40rem]:block">
          {formatFileSize(total)}
        </div>
        <div
          className={cn(
            "col-start-2 row-start-1 justify-self-end",
            column ? "@min-[40rem]:col-start-6" : "@min-[40rem]:col-start-5",
          )}
        >
          {inReview && (
            <BookMenu
              book={book}
              shared={shared}
              title={title}
              upload={upload}
            />
          )}
        </div>
        {book.error && (
          <p
            className="col-span-full pl-6 text-xs text-destructive"
            role="alert"
          >
            {book.error}
          </p>
        )}
        {inReview && book.converting && (
          <p className="col-span-full flex items-center gap-1.5 pl-6 text-xs text-muted-foreground">
            <Loader2 aria-hidden="true" className="size-3 animate-spin" />
            Converting for {libraryName ?? "its library"}. It can be added once
            that's done.
          </p>
        )}
        {/* Asked again instead, when the Book it was asked about remains. */}
        {inReview && book.target_lost && !book.asking && (
          <p className="col-span-full pl-6 text-xs text-amber-700 dark:text-amber-400">
            You can no longer add to the book you chose, so these files will
            make a new book.
          </p>
        )}
        {inReview && !book.converting && book.blocked && (
          <p className="col-span-full pl-6 text-xs text-amber-700 dark:text-amber-400">
            {book.blocked}
          </p>
        )}
      </div>
      {open && (
        <div>
          {/* An audiobook's files show under it. */}
          {mainRows}
          {rows
            .filter(({ file: f }) => f.supplement)
            .map(({ file: f, m }) => (
              <FileRow
                added={m.status === "added" && !added}
                book={m}
                editable={m.status === "review"}
                file={f}
                key={f.id}
                label={labels.get(f.id)}
                metadata={column && (f.supplement ? null : metadataFor(m, f))}
                upload={upload}
              />
            ))}
        </div>
      )}
    </div>
  );
};

// The Set for all row, the column heads, and the Books, in the card the
// files still arriving share.
const BookRowsBody = ({
  upload,
  books,
  destinations,
  column,
}: {
  upload: UploadResponse;
  books: UploadBookResponse[];
  destinations: UploadDestination[];
  column?: MetadataColumn;
}) => {
  const setAll = useSetUploadDestination();
  const setAllMetadata = useSetUploadMetadata();
  const review = books.filter((b) => b.status === "review");
  // Once none is in the review, the row stays and says where they went,
  // so the table doesn't move as Books are added. Before any Book, it
  // sets where they'll start.
  const shown = review.length > 0 ? review : books;
  const keys = new Set(
    shown.map((b) => destinationKey(b.library_id, b.library_path_id)),
  );
  const common =
    books.length === 0 ? upload : keys.size === 1 ? shown[0] : undefined;
  const allAdded = books.every((b) => b.status === "added");
  // Once none can change, where they went, as text: a Library some
  // joined a library's Book in, or the one set for them.
  const went =
    review.length === 0 && books.length > 0
      ? formatList([
          ...new Set(
            books.flatMap((b) => {
              const name =
                libraryBook(upload, libraryBookId(b))?.library_name ??
                destinations.find((d) => d.library_id === b.library_id)
                  ?.library_name;
              return name ? [name] : [];
            }),
          ),
        ])
      : null;
  // Books whose files went to the same library Book share a row, with at
  // most one of them still to be added, which the row shows.
  const groups: UploadBookResponse[][] = [];
  const byLibraryBook = new Map<number, UploadBookResponse[]>();
  for (const b of books) {
    const id = libraryBookId(b);
    const group = id === null ? undefined : byLibraryBook.get(id);
    if (
      group &&
      (b.status === "added" || group.every((m) => m.status === "added"))
    ) {
      group.push(b);
      continue;
    }
    groups.push([b]);
    if (id !== null) byLibraryBook.set(id, groups[groups.length - 1]);
  }
  // The Books' choice when they share one; before any Book, the one new
  // Books start with. Books whose files keep their own metadata, as
  // Tracks joining an audiobook in the library, have none.
  const filling = (review.length > 0 ? review : books).filter(
    (b) => filledFiles(upload, b.id).length > 0,
  );
  const choices = new Set(filling.map((b) => bookMetadataChoice(upload, b)));
  const commonMetadata =
    books.length === 0
      ? upload.metadata
      : choices.size === 1
        ? [...choices][0]
        : undefined;
  const choosing =
    column?.canIdentify &&
    (books.length === 0 || review.length > 0) &&
    (books.length === 0
      ? destinations.some((d) => d.identifies)
      : review.some(
          (b) =>
            column.identifies(bookLibraryId(upload, b)) &&
            filledFiles(upload, b.id).length > 0,
        ));
  const layout = column ? metadataGrid : grid;
  return (
    <>
      <div className={cn(layout, "grid-cols-1 gap-y-2 py-3 text-sm")}>
        <span className="font-medium @min-[40rem]:col-span-2 @min-[40rem]:pl-6">
          {review.length > 0 || books.length === 0
            ? "Set for all"
            : allAdded
              ? "Added to"
              : "Adding to"}
        </span>
        {went !== null ? (
          <span
            className={cn(
              "flex h-9 min-w-0 items-center px-2 text-sm",
              column && "@min-[40rem]:col-span-2",
            )}
          >
            <span className="truncate" title={went}>
              {went}
            </span>
          </span>
        ) : (
          <DestinationSelect
            className="w-full min-w-0 bg-background px-2"
            destinations={destinations}
            disabled={books.length > 0 && review.length === 0}
            label="Library for every book"
            libraryId={common?.library_id ?? null}
            libraryPathId={common?.library_path_id ?? null}
            onChange={(d) =>
              setAll.mutate(
                {
                  library_id: d.library_id,
                  library_path_id: d.library_path_id,
                },
                {
                  onError: (err) =>
                    toastRequestError(
                      err,
                      "Failed to change where the books go",
                    ),
                },
              )
            }
          />
        )}
        {column &&
          went === null &&
          (choosing ? (
            <MetadataSelect
              className="w-full min-w-0 bg-background px-2"
              label="Metadata for every book"
              onChange={(metadata) =>
                setAllMetadata.mutate(metadata, {
                  onError: (err) =>
                    toastRequestError(
                      err,
                      "Failed to change how the books get their metadata",
                    ),
                })
              }
              value={commonMetadata}
            />
          ) : (
            <span aria-hidden="true" />
          ))}
      </div>
      <div
        className={cn(
          layout,
          "hidden bg-muted/50 text-xs font-medium text-muted-foreground @min-[40rem]:grid",
        )}
      >
        <div className="pl-6">Book</div>
        <div>Files</div>
        <div>Library</div>
        {column && <div>Metadata</div>}
        <div className="text-right">Size</div>
      </div>
      {books.length > 0 && (
        <div aria-label="Books" className="divide-y" role="list">
          {groups.map((group) => (
            <div key={group[0].id} role="listitem">
              <BookRow
                book={group.find((m) => m.status !== "added") ?? group[0]}
                column={column}
                destinations={destinations}
                members={group}
                upload={upload}
              />
            </div>
          ))}
        </div>
      )}
    </>
  );
};

// Memoized: transfers re-render the page several times a second.
const BookRows = memo(BookRowsBody);

// Files still arriving, as rows below the Books they'll join, so a file
// becomes a Book where it already is.
const Arriving = ({
  files,
  sending,
  metadataColumn,
}: {
  files: UploadFileResponse[];
  sending: Transfer[];
  /** Whether the Books above have a Metadata column, which rows keep. */
  metadataColumn: boolean;
}) => (
  <div aria-label="Still arriving" className="divide-y" role="list">
    {files.map((f) => (
      <ArrivingRow
        file={f}
        folderArriving={files.some(
          (other) =>
            other.status !== "ready" && topFolder(other) === topFolder(f),
        )}
        key={f.id}
        local={transferOf(f, sending)}
        metadataColumn={metadataColumn}
      />
    ))}
  </div>
);

const topFolder = (f: UploadFileResponse) => f.folder.split("/")[0];

// Memoized: a transfer's progress changes only its own file's row.
const ArrivingRow = memo(function ArrivingRow({
  file: f,
  folderArriving,
  local,
  metadataColumn,
}: {
  file: UploadFileResponse;
  /**
   * Whether another file of its top folder is still arriving. A file
   * checked once they all have waits for its Book to be added.
   */
  folderArriving: boolean;
  local?: Transfer;
  metadataColumn: boolean;
}) {
  const removeFile = useRemoveUploadFile();
  const arrived = arrivedWith(f, local);
  const percent = f.size ? Math.round((arrived / f.size) * 100) : 100;
  return (
    <div
      className={cn(
        metadataColumn ? metadataGrid : grid,
        "grid-cols-[minmax(0,1fr)_auto] text-sm",
      )}
      role="listitem"
    >
      {/* As tall as a Book's title and authors, so the row keeps its
          height when it becomes one. */}
      <div className="flex min-h-9 min-w-0 flex-col justify-center pl-6">
        <p className="font-medium wrap-anywhere">{f.name}</p>
        {f.status === "checking" ||
        f.status === "ready" ? null : local?.status === "failed" ? (
          <p className="text-xs text-destructive" role="alert">
            {local.error}
          </p>
        ) : !local ? (
          <p className="text-xs text-muted-foreground">
            Choose this file again to continue sending it.
          </p>
        ) : null}
      </div>
      <div className="col-span-2 pl-6 @min-[40rem]:col-span-1 @min-[40rem]:pl-0">
        <TypeBadge type={f.file_type} />
      </div>
      <div
        className={cn(
          "col-span-2 flex h-8 min-w-0 items-center gap-2 pl-6 text-xs text-muted-foreground @min-[40rem]:pl-0",
          !metadataColumn && "@min-[40rem]:col-span-1",
        )}
      >
        {f.status === "checking" ? (
          <>
            <Loader2 aria-hidden="true" className="size-3.5 animate-spin" />
            Checking…
          </>
        ) : f.status === "ready" ? (
          <>
            <Clock aria-hidden="true" className="size-3.5 shrink-0" />
            <span className="truncate">
              {f.folder && folderArriving
                ? `Waiting for the other files in ${topFolder(f)}`
                : "Waiting for its book to be added"}
            </span>
          </>
        ) : (
          <>
            <Progress
              aria-label={`Uploading ${f.name}`}
              className="h-1 grow"
              value={percent}
            />
            <span className="w-10 shrink-0 text-right whitespace-nowrap tabular-nums">
              {percent}%
            </span>
          </>
        )}
      </div>
      <div className="hidden text-right text-xs text-muted-foreground tabular-nums @min-[40rem]:block">
        {formatFileSize(f.size)}
      </div>
      <div
        className={cn(
          "col-start-2 row-start-1 justify-self-end",
          metadataColumn
            ? "@min-[40rem]:col-start-6"
            : "@min-[40rem]:col-start-5",
        )}
      >
        <Button
          aria-label={`Remove ${f.name} from the upload`}
          onClick={() =>
            removeFile.mutate(f.id, {
              onError: (err) =>
                toastRequestError(err, "Failed to remove the file"),
            })
          }
          size="icon-sm"
          variant="ghost"
        >
          <X />
        </Button>
      </div>
    </div>
  );
});

// The library most of the added Books went to, the first to get that
// many on a tie.
const mostAddedTo = (books: UploadBookResponse[]) => {
  const counts = new Map<number, number>();
  let most: number | undefined;
  let mostCount = 0;
  for (const b of books) {
    if (b.status !== "added" || b.library_id === null) continue;
    const count = (counts.get(b.library_id) ?? 0) + 1;
    counts.set(b.library_id, count);
    if (count > mostCount) {
      most = b.library_id;
      mostCount = count;
    }
  }
  return most;
};

type ListedFile = {
  id: number;
  name: string;
  type: string | null;
  detail?: string;
};

const NameListBody = ({
  id,
  title,
  items,
  action,
}: {
  id: string;
  title: string;
  items: ListedFile[];
  action?: (item: ListedFile) => ReactNode;
}) => (
  <section className="scroll-mt-44 space-y-3" id={id}>
    <h2 className="font-semibold">{title}</h2>
    <ul className="divide-y rounded-md border bg-card text-sm">
      {items.map((item) => (
        <li className="flex items-center gap-3 p-3 md:px-4" key={item.id}>
          <TypeBadge type={item.type} />
          <div className="min-w-0 flex-1">
            <p className="font-medium wrap-anywhere">{item.name}</p>
            {item.detail && (
              <p className="mt-0.5 text-xs text-muted-foreground">
                {item.detail}
              </p>
            )}
          </div>
          {action?.(item)}
        </li>
      ))}
    </ul>
  </section>
);

// Files taken out of the Upload, which Shisho keeps until it ends. Once an
// Add has completed the Upload, they stay out.
const RemovedBody = ({
  items,
  canPutBack,
}: {
  items: ListedFile[];
  canPutBack: boolean;
}) => {
  const restore = useRestoreUploadFile();
  return (
    <NameList
      action={(item) =>
        canPutBack && (
          <Button
            aria-label={`Put ${item.name} back`}
            onClick={() =>
              restore.mutate(item.id, {
                onError: (err) =>
                  toastRequestError(err, "Failed to put the file back"),
              })
            }
            size="sm"
            variant="ghost"
          >
            <Undo2 aria-hidden="true" />
            Put back
          </Button>
        )
      }
      id="upload-removed"
      items={items}
      title="Removed"
    />
  );
};

// A file Shisho can't open, which can still be a supplement of a Book in
// the Upload or a library.
const AttachButton = ({
  upload,
  item,
}: {
  upload: UploadResponse;
  item: ListedFile;
}) => {
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const move = useMoveUploadFile();
  const canReadBooks = useCan(ROUTE_PERMISSIONS.libraryBooks);
  // Nowhere to keep it for a user who can't see the library's Books.
  if (!canReadBooks && otherBooks(upload).length === 0) return null;
  return (
    <>
      <Button
        aria-label={`Add ${item.name} as a supplement`}
        onClick={() => setOpen(true)}
        ref={trigger}
        size="sm"
        variant="ghost"
      >
        <Paperclip aria-hidden="true" />
        Add as supplement
      </Button>
      {open && (
        <PickBookDialog
          action="Add as supplement"
          books={otherBooks(upload)}
          description={`Choose the book to keep ${item.name} with.`}
          onOpenChange={setOpen}
          onPick={(picked) =>
            move.mutate(
              { fileId: item.id, to: moveTo(picked) },
              {
                onError: (err) =>
                  toastRequestError(err, "Failed to add the supplement"),
              },
            )
          }
          open={open}
          returnFocusRef={trigger}
          title="Add as supplement"
        />
      )}
    </>
  );
};

// Files Shisho can't add, those it can't open can be supplements.
const ProblemsBody = ({
  upload,
  items,
}: {
  upload: UploadResponse;
  items: (ListedFile & { attachable: boolean })[];
}) => (
  <NameList
    action={(item) =>
      items.find((i) => i.id === item.id)?.attachable ? (
        <AttachButton item={item} upload={upload} />
      ) : null
    }
    id="upload-problems"
    items={items}
    title="Can't be added"
  />
);

// Where a Book's main file, or an audiobook's Tracks, come in the order
// its details are filled in, the order its files are listed in.
const detailsPlace = (book: UploadBookResponse, ids: number[]) => {
  const at = ids
    .map((id) => book.details_order.indexOf(id))
    .filter((i) => i >= 0);
  return at.length ? Math.min(...at) : Number.MAX_SAFE_INTEGER;
};

// Files left out, one row for an audiobook that's a copy: adding it adds
// every Track. The row is its file that names what it's a copy of.
const leftOutRows = (files: UploadFileResponse[]) => {
  const rows: { file: UploadFileResponse; tracks: number }[] = [];
  const byAudiobook = new Map<
    number,
    { file: UploadFileResponse; tracks: number }
  >();
  for (const f of files) {
    const id = f.copy_of_upload_file_id === null ? f.upload_audiobook_id : null;
    if (id === null) {
      rows.push({ file: f, tracks: 1 });
      continue;
    }
    const row = byAudiobook.get(id);
    if (!row) {
      const added = { file: f, tracks: 1 };
      byAudiobook.set(id, added);
      rows.push(added);
      continue;
    }
    row.tracks++;
    if (row.file.copy_of_book_id === null && f.copy_of_book_id !== null) {
      row.file = f;
    }
  }
  return rows;
};

// Copies left out, which can still be added.
const LeftOutBody = ({ items }: { items: ListedFile[] }) => {
  const answer = useAnswerUploadCopy();
  return (
    <NameList
      action={(item) => (
        <Button
          aria-label={`Add ${item.name} anyway`}
          onClick={() =>
            answer.mutate(
              { fileId: item.id, answer: "add" },
              {
                onError: (err) =>
                  toastRequestError(err, "Failed to add the file"),
              },
            )
          }
          size="sm"
          variant="ghost"
        >
          Add it anyway
        </Button>
      )}
      id="upload-left-out"
      items={items}
      title="Left out"
    />
  );
};

const Review = ({
  upload,
  libraryId,
  destinations,
  disabledReason,
}: {
  upload: UploadResponse;
  libraryId?: number;
  destinations: UploadDestination[];
  disabledReason: string | null;
}) => {
  const sending = useTransfers();
  const send = useSendChosenFiles(libraryId, upload.book_id ?? undefined);
  const add = useAddUploadBooks();
  const startReview = useStartUploadReview();
  const finish = useFinishUpload();
  const discard = useDiscardUpload();
  const navigate = useNavigate();
  // A library page needs Books Read; without it, Done leaves the user here
  // to start another Upload.
  const canReadBooks = useCan(ROUTE_PERMISSIONS.libraryBooks);
  // Identify edits Books; without Books Write, every Book is filled in
  // automatically.
  // Identify lists the Books it searches for, and applying a match edits
  // them.
  const canIdentify = useCan(["books:read", "books:write"]);
  const hasMatches = upload.outcomes.length > 0;
  const column = useMemo<MetadataColumn | undefined>(() => {
    const any = destinations.some((d) => d.identifies);
    // Shown to those who can choose, or edit what plugins can't fill in,
    // and to anyone once there's something to say about it.
    if (!canIdentify && !any && !hasMatches) return undefined;
    return {
      canIdentify,
      // A Book with no library yet goes wherever the user picks.
      identifies: (libraryId) =>
        libraryId === null
          ? any
          : destinations.some(
              (d) => d.library_id === libraryId && d.identifies,
            ),
    };
  }, [canIdentify, destinations, hasMatches]);
  const filling = upload.outcomes.filter(
    (m) => m.state === "waiting" || m.state === "filling",
  ).length;
  // The Upload a discard was asked for: the confirmation closes if the
  // page comes to show another.
  const [discarding, setDiscarding] = useState<number | null>(null);

  // Kept between transfer updates, so the lists given to memoized
  // sections stay the same.
  const {
    arriving,
    problems,
    removed,
    leftOut,
    books,
    added,
    pending,
    questions,
  } = useMemo(() => {
    const titles = new Map(upload.books.map((b) => [b.id, b.title]));
    // A copy left out of a Book added without it can still go to the
    // library's Book that Book became.
    const leftOutOf = new Set(
      upload.books.filter((b) => b.takes_copies).map((b) => b.id),
    );
    return {
      // Files still arriving, being checked, or waiting for the rest of
      // their folder to say which Book they're in or for their Book to be
      // added.
      arriving: upload.files.filter(
        (f) =>
          f.status === "waiting" ||
          f.status === "checking" ||
          (f.status === "ready" && f.upload_book_id === null),
      ),
      problems: upload.files
        .filter((f) => f.status === "problem")
        .map((f) => ({
          id: f.id,
          name: f.name,
          type: f.file_type,
          detail: problemText(f),
          attachable: f.problem === "unsupported",
        })),
      leftOut: leftOutRows(
        upload.files.filter(
          (f) =>
            f.status === "ready" &&
            isLeftOut(f) &&
            f.upload_book_id !== null &&
            leftOutOf.has(f.upload_book_id),
        ),
      ).map(({ file: f, tracks }) => {
        const copyOf = libraryBook(upload, f.copy_of_book_id);
        // Named by the Track it was asked of, as its question was.
        return {
          id: f.id,
          name: audiobookOf(upload, f.id)
            ? audiobookTitle(trackName(upload, f), tracks)
            : f.name,
          type: f.file_type,
          detail:
            f.copy_of_upload_file_id !== null
              ? "Chosen more than once in this upload"
              : copyOf
                ? `Already in ${copyOf.library_name}, in ${copyOf.title}`
                : "Already in one of your libraries",
        };
      }),
      // Files taken out, alone or with their Book, each with the Book it
      // was part of.
      removed: upload.files
        .filter((f) => f.status === "removed")
        .map((f) => ({
          id: f.id,
          name: f.name,
          type: f.file_type,
          detail:
            f.upload_book_id !== null
              ? titles.get(f.upload_book_id)
              : undefined,
        })),
      // Every Book not taken out or left out, each keeping its place as
      // it's added.
      books: upload.books.filter((b) => b.status !== "removed" && !b.left_out),
      added: upload.books.filter((b) => b.status === "added"),
      pending: upload.books.filter(
        (b) =>
          (b.status === "review" && !b.left_out) ||
          b.status === "queued" ||
          b.status === "adding",
      ),
      questions: questionsOf(upload),
    };
  }, [upload]);
  const ready = pending.filter((b) => b.addable);
  const adding = pending.filter((b) => b.status !== "review").length;
  // Going through the matches before adding, once every file has arrived
  // and every question is answered (ADR 0040). A question can come back
  // during the review, as when the Book a Book was to join is deleted, so
  // the files are shown with it until it's answered.
  const reviewing =
    upload.reviewing && adding === 0 && upload.questions_left === 0;
  // Books that can't be added as they are. The others are added without
  // them.
  const stuck =
    upload.questions_left === 0
      ? pending.filter((b) => b.status === "review" && !b.addable).length
      : 0;
  const done = uploadIsDone(upload);
  // Nothing to arrive or add, though what was taken out can still be put
  // back until the user finishes it.
  const idle = !upload.pending;
  const firstQuestion = questions.find((q) => q.asking);
  const libraryName = (id: number | null) =>
    destinations.find((d) => d.library_id === id)?.library_name;
  // From "Add files", every file goes to one Book.
  const into = libraryBook(upload, upload.book_id);
  const waiting = arriving.filter((f) => f.status === "waiting");
  const unheld = waiting.filter((f) => !transfers.has(f.id));
  const reconnecting = sending.some(
    (t) => t.reconnecting && (t.status === "queued" || t.status === "sending"),
  );
  const { arrived, total } = uploadProgress(upload, sending);

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="min-w-0">
          <h1 className="text-2xl font-semibold">
            {done
              ? "Upload complete"
              : into
                ? `Add files to ${into.title}`
                : "Add books"}
          </h1>
        </div>
        {!done && adding === 0 && (
          <Button
            className="shrink-0"
            onClick={() => setDiscarding(upload.id)}
            size="sm"
            variant="outline"
          >
            Discard upload
          </Button>
        )}
      </div>

      {disabledReason && (
        <Alert>
          <AlertDescription>{disabledReason}</AlertDescription>
        </Alert>
      )}

      <div
        className={cn(
          "sticky top-[calc(var(--banner-height,0px)+3.5rem+1px)] z-20 flex items-center gap-3 rounded-md border bg-card p-3 shadow-sm md:top-[calc(var(--banner-height,0px)+4rem+1px)] md:p-4",
          // On phones the review's summary sits over its buttons.
          reviewing && "flex-wrap sm:flex-nowrap",
        )}
      >
        {reviewing && <ReviewBar upload={upload} />}
        {/* As tall as the button beside it, so the card keeps its height
            when the button goes. */}
        <div
          className={cn(
            "flex min-h-9 min-w-0 grow flex-col justify-center space-y-2",
            reviewing && "hidden",
          )}
        >
          {waiting.length > 0 ? (
            <>
              <div className="flex flex-wrap items-baseline justify-between gap-x-3">
                <p className="text-sm font-medium">
                  {unheld.length < waiting.length
                    ? `Uploading ${formatCount(waiting.length, "file")}`
                    : "Upload paused"}
                </p>
                {reconnecting ? (
                  <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
                    <WifiOff aria-hidden="true" className="size-3.5" />
                    Can't reach Shisho. Trying again…
                  </p>
                ) : (
                  <p className="text-xs text-muted-foreground">
                    {formatFileSize(Math.max(0, total - arrived))} left
                  </p>
                )}
              </div>
              <Progress
                aria-label="Upload progress"
                className="h-1.5"
                value={total ? (arrived / total) * 100 : 0}
              />
              {unheld.length > 0 && (
                <ChooseAgain
                  files={unheld}
                  onChoose={(list) => void send(filesFromInput(list))}
                  sending={sending}
                />
              )}
            </>
          ) : (
            <div className="flex flex-wrap items-center gap-2 text-sm font-medium">
              {adding > 0 ? (
                <>
                  <Loader2 aria-hidden="true" className="size-4 animate-spin" />
                  Adding books
                  <span className="font-normal text-muted-foreground">
                    {added.length.toLocaleString()} of{" "}
                    {books.length.toLocaleString()} added
                  </span>
                </>
              ) : arriving.length > 0 ? (
                <>
                  <Loader2 aria-hidden="true" className="size-4 animate-spin" />
                  Checking {formatCount(arriving.length, "file")}
                </>
              ) : filling > 0 ? (
                <>
                  <Loader2 aria-hidden="true" className="size-4 animate-spin" />
                  Filling in {formatCount(filling, "file")}
                </>
              ) : idle ? (
                <>
                  {/* Not a success when nothing was added. */}
                  {added.length > 0 && (
                    <Check
                      aria-hidden="true"
                      className="size-4 text-green-700 dark:text-green-400"
                    />
                  )}
                  {describeAdding(upload, added) || "Nothing"} added
                  {leftOut.length > 0 && (
                    <Button
                      className="font-normal"
                      onClick={() => scrollToSection("upload-left-out")}
                      variant="link"
                    >
                      {formatCount(leftOut.length, "copy", "copies")} left out,
                      which you can still add
                    </Button>
                  )}
                  {problems.length > 0 && (
                    <Button
                      className="font-normal"
                      onClick={() => scrollToSection("upload-problems")}
                      variant="link"
                    >
                      {formatCount(problems.length, "file")} couldn't be added
                    </Button>
                  )}
                </>
              ) : stuck > 0 ? (
                <span className="font-normal text-amber-700 dark:text-amber-400">
                  {upload.review_ready
                    ? `${formatCount(stuck, "book")} can't be added yet. The others can be added without ${stuck === 1 ? "it" : "them"}.`
                    : "Some books can't be added yet. Fix them or take them out to continue."}
                </span>
              ) : (
                <>
                  <Check
                    aria-hidden="true"
                    className="size-4 text-green-700 dark:text-green-400"
                  />
                  All files uploaded
                </>
              )}
            </div>
          )}
        </div>
        {idle && !reviewing && (
          <Button
            className="shrink-0"
            disabled={finish.isPending}
            onClick={() => {
              // Caught here, not in mutate's callbacks, which don't run
              // once the page has left.
              finish
                .mutateAsync(upload.id)
                .catch((err) =>
                  toastRequestError(err, "Failed to finish the upload"),
                );
              if (!canReadBooks) return;
              // Left before the answer, or the page shows the start of a new
              // Upload first. flushSync commits the move at once: as a
              // transition, the default, a slow render of the next page can
              // let the answer land first. Back to the Book files were added
              // to, else the library it was opened from, else the one most
              // Books went to, else the default.
              if (into) {
                navigate(`/libraries/${into.library_id}/books/${into.id}`, {
                  flushSync: true,
                });
                return;
              }
              const to =
                destinations.find((d) => d.library_id === libraryId)
                  ?.library_id ??
                mostAddedTo(
                  books.filter((b) =>
                    destinations.some((d) => d.library_id === b.library_id),
                  ),
                );
              navigate(to ? `/libraries/${to}` : "/", { flushSync: true });
            }}
          >
            {done ? "Done" : "Finish upload"}
          </Button>
        )}
        {reviewing ? null : firstQuestion ? (
          <Button
            className="shrink-0"
            onClick={() => scrollToSection(firstQuestion.id)}
            variant="outline"
          >
            {formatCount(upload.questions_left, "question")} left
          </Button>
        ) : (
          upload.review_ready &&
          (upload.needs_review ? (
            <Button
              className="shrink-0"
              disabled={startReview.isPending}
              onClick={() =>
                startReview.mutate(undefined, {
                  onError: (err) =>
                    toastRequestError(err, "Failed to start the review"),
                })
              }
            >
              Review metadata
            </Button>
          ) : (
            <Button
              className="shrink-0"
              disabled={add.isPending}
              onClick={() =>
                add.mutate([], {
                  onError: (err) =>
                    toastRequestError(err, "Failed to add the books"),
                })
              }
            >
              Add {describeAdding(upload, ready)}
            </Button>
          ))
        )}
      </div>

      {reviewing && <ReviewList destinations={destinations} upload={upload} />}

      {!reviewing && (
        <UploadQuestions
          libraryName={libraryName}
          questions={questions}
          upload={upload}
        />
      )}

      {!reviewing && (books.length > 0 || arriving.length > 0) && (
        <section className="@container space-y-3" id="upload-books">
          <h2 className="flex flex-wrap items-baseline gap-x-3 text-xl font-semibold">
            {describeAdding(upload, books) || "Books"}
            {/* Beside what's still to add, so the count isn't mistaken
                for what the Add button adds. */}
            {added.length > 0 && pending.length > 0 && (
              <span className="text-sm font-normal text-muted-foreground">
                {describeAdding(upload, added)} added
              </span>
            )}
            {arriving.length > 0 && (
              <span className="text-sm font-normal text-muted-foreground">
                {formatCount(arriving.length, "file")} still arriving
              </span>
            )}
          </h2>
          <div className="divide-y rounded-md border bg-card">
            <BookRows
              books={books}
              column={column}
              destinations={destinations}
              upload={upload}
            />
            {arriving.length > 0 && (
              <Arriving
                files={arriving}
                metadataColumn={column !== undefined}
                sending={sending}
              />
            )}
          </div>
        </section>
      )}
      {!reviewing && leftOut.length > 0 && <LeftOut items={leftOut} />}
      {!reviewing && problems.length > 0 && (
        <Problems items={problems} upload={upload} />
      )}
      {!reviewing && removed.length > 0 && (
        <Removed canPutBack={!done} items={removed} />
      )}

      <ConfirmDialog
        confirmLabel="Discard upload"
        description={
          added.length > 0
            ? "The files you haven't added are deleted from the server. Books you've already added stay in your library."
            : "The files you've sent are deleted from the server. Nothing is added to your library."
        }
        isPending={discard.isPending}
        onConfirm={() =>
          discard.mutate(upload.id, {
            onSuccess: () => {
              setDiscarding(null);
              transfers.clear();
            },
            onError: (err) =>
              toastRequestError(err, "Failed to discard the upload"),
          })
        }
        onOpenChange={(open) => setDiscarding(open ? upload.id : null)}
        open={discarding === upload.id}
        title="Discard this upload?"
        variant="destructive"
      />
    </div>
  );
};

// Memoized: transfers re-render the page several times a second.
const NameList = memo(NameListBody);
const Removed = memo(RemovedBody);
const LeftOut = memo(LeftOutBody);
const Problems = memo(ProblemsBody);

const UploadPage = () => {
  // The library the page was opened from, where new Books start.
  const [params] = useSearchParams();
  const id = params.get("library") ? Number(params.get("library")) : undefined;
  // The Book "Add files" was chosen on, which every file goes to.
  const bookId = params.get("book") ? Number(params.get("book")) : undefined;
  const intoBook = useBook(bookId === undefined ? undefined : String(bookId));
  const canUpload = useCanUpload();
  const options = useUploadOptions();
  const current = useCurrentUpload();
  usePageTitle(
    bookId !== undefined || current.data?.book_id ? "Add files" : "Add books",
  );
  // Add books is finishing this Upload, which had nothing left to do.
  const location = useLocation();
  const navigate = useNavigate();
  const { finishing } = (location.state as UploadPageState) ?? {};
  // Refused, as when another tab put a file back, it isn't being finished
  // anymore: forgotten, so its summary shows once it's done again.
  const resumed =
    current.data?.id === finishing &&
    !!current.data &&
    !uploadIsDone(current.data);
  useEffect(() => {
    if (!resumed) return;
    navigate(
      { pathname: location.pathname, search: location.search },
      { replace: true, state: null, preventScrollReset: true },
    );
  }, [resumed, navigate, location.pathname, location.search]);
  const failed = [current, options].find((q) => q.error && !q.data);

  let body;
  if (!canUpload) {
    body = (
      <Alert>
        <AlertDescription>Uploading isn't available here.</AlertDescription>
      </Alert>
    );
  } else if (failed) {
    body = <QueryError fallback="Failed to load the upload" query={failed} />;
  } else if (!options.data || current.data === undefined) {
    body = <LoadingSpinner />;
  } else if (
    current.data === null ||
    (current.data.id === finishing && uploadIsDone(current.data))
  ) {
    body = (
      <>
        <h1 className="mb-6 text-2xl font-semibold">
          {bookId === undefined
            ? "Add books"
            : intoBook.data
              ? `Add files to ${intoBook.data.title}`
              : "Add files"}
        </h1>
        <Start
          bookId={bookId}
          disabledReason={options.data.disabled_reason}
          libraryId={id}
        />
      </>
    );
  } else {
    body = (
      <Review
        destinations={options.data.destinations}
        disabledReason={options.data.disabled_reason}
        libraryId={id}
        upload={current.data}
      />
    );
  }

  const from = options.data?.destinations.find((d) => d.library_id === id);
  const canReadBooks = useCan(ROUTE_PERMISSIONS.libraryBooks);
  return (
    <div>
      <TopNav />
      <div className="mx-auto max-w-5xl px-4 py-4 wrap-anywhere md:px-6 md:py-8">
        {from && canReadBooks && (
          <Button asChild className="mb-2 -ml-2" size="sm" variant="ghost">
            <Link to={`/libraries/${from.library_id}`}>
              <ArrowLeft aria-hidden="true" className="h-4 w-4" />
              {from.library_name}
            </Link>
          </Button>
        )}
        {body}
      </div>
      {canUpload && <UploadDropTarget bookId={bookId} libraryId={id} />}
    </div>
  );
};

export default UploadPage;
