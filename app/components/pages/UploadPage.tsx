// Uploading books from the browser (ADR 0040): files are listed as soon as
// they're chosen, grouped into Books as they arrive, and added to a Library
// when the user says so, while the rest keep arriving.
import {
  ArrowLeft,
  Check,
  ChevronRight,
  Clock,
  Loader2,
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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Progress } from "@/components/ui/progress";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { UploadDropTarget } from "@/components/uploads/uploadEntry";
import {
  useAddUploadBooks,
  useCurrentUpload,
  useDiscardUpload,
  useFinishUpload,
  useRemoveUploadBook,
  useRemoveUploadFile,
  useRestoreUploadFile,
  useSetUploadBookDestination,
  useSetUploadDestination,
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
  UploadBook,
  UploadDestination,
  UploadFileResponse,
  UploadResponse,
} from "@/types";
import { filesFromDrop, filesFromInput } from "@/utils/chosenFiles";
import { fileTypeLabel, formatCount, formatFileSize } from "@/utils/format";
import { pathTails } from "@/utils/pathTails";
import { ROUTE_PERMISSIONS } from "@/utils/permissions";

const PROBLEMS: Record<string, string> = {
  drm: "It's DRM-protected, so Shisho can't open it.",
  damaged: "Shisho can't read it. It may be damaged or not what its name says.",
  audio: "Audiobooks can't be uploaded yet.",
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

// A shared minimum width lines up the names beside the badges.
const TypeBadge = ({ type }: { type: string | null }) => (
  <Badge className="min-w-12 shrink-0 font-mono text-[10px]" variant="outline">
    {type ? fileTypeLabel(type) : "?"}
  </Badge>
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
}: {
  destinations: UploadDestination[];
  libraryId: number | null;
  libraryPathId: number | null;
  onChange: (d: UploadDestination) => void;
  label: string;
  className?: string;
  disabled?: boolean;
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
  return (
    <Select
      disabled={disabled}
      onValueChange={(v) => {
        const d = destinations.find(
          (d) => destinationKey(d.library_id, d.library_path_id) === v,
        );
        if (d) onChange(d);
      }}
      value={destinationKey(libraryId, libraryPathId)}
    >
      <SelectTrigger
        aria-label={label}
        className={cn("h-8 gap-2 text-xs", className)}
      >
        <SelectValue placeholder="Several" />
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
  disabledReason,
}: {
  libraryId?: number;
  disabledReason: string | null;
}) => {
  const send = useSendChosenFiles(libraryId);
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
      <h2 className="mt-4 text-lg font-semibold">Drop books or folders here</h2>
      <p className="mt-1 max-w-sm text-sm text-muted-foreground">
        Upload ebooks and comics. You can review them before they're added to a
        library.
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

const FileRow = ({
  file,
  onRemove,
  removable,
}: {
  file: UploadFileResponse;
  onRemove: () => void;
  removable: boolean;
}) => (
  <div className="flex items-center gap-2 border-t bg-background/60 px-3 py-2 text-xs md:px-4 md:pl-14">
    <TypeBadge type={file.file_type} />
    <span className="min-w-0 flex-1 font-medium wrap-anywhere">
      {file.name}
    </span>
    <span className="text-muted-foreground tabular-nums">
      {formatFileSize(file.size)}
    </span>
    {removable && (
      <Button
        aria-label={`Remove ${file.name} from the upload`}
        onClick={onRemove}
        size="icon-sm"
        variant="ghost"
      >
        <X />
      </Button>
    )}
  </div>
);

const grid =
  "grid items-center gap-x-3 gap-y-1 px-3 py-2.5 md:px-4 @min-[40rem]:grid-cols-[minmax(0,1fr)_6.25rem_14rem_5rem_2rem]";

const BookRow = ({
  book,
  files,
  destinations,
}: {
  book: UploadBook;
  files: UploadFileResponse[];
  destinations: UploadDestination[];
}) => {
  const [open, setOpen] = useState(false);
  const setDestination = useSetUploadBookDestination();
  const removeBook = useRemoveUploadBook();
  const removeFile = useRemoveUploadFile();
  const canReadBooks = useCan(ROUTE_PERMISSIONS.libraryBooks);
  // Only a Book in the review can change; the rest show how far they've
  // got in the same place.
  const inReview = book.status === "review";
  const added = book.status === "added";
  const library = destinations.find((d) => d.library_id === book.library_id);
  const types = [...new Set(files.map((f) => f.file_type))];
  const total = files.reduce((sum, f) => sum + f.size, 0);
  return (
    <div className="scroll-mt-44" id={`upload-book-${book.id}`}>
      <div
        className={cn(
          grid,
          "grid-cols-[minmax(0,1fr)_auto] text-sm",
          open && "bg-muted/40",
        )}
      >
        <div className="col-span-1 flex min-w-0 items-center gap-2">
          {/* Negative margin widens the target without moving the title. */}
          <Button
            aria-expanded={open}
            aria-label={`Files of ${book.title}`}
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
            {added && canReadBooks && library && book.book_id ? (
              <Link
                className="block font-medium wrap-anywhere hover:underline"
                to={`/libraries/${library.library_id}/books/${book.book_id}`}
              >
                {book.title}
              </Link>
            ) : (
              <span className="block font-medium wrap-anywhere">
                {book.title}
              </span>
            )}
            {book.authors.length > 0 && (
              <span
                className="block truncate text-xs text-muted-foreground"
                title={book.authors.join(", ")}
              >
                {book.authors.join(", ")}
              </span>
            )}
          </span>
        </div>
        <div className="col-span-2 flex flex-wrap items-center gap-1 pl-6 @min-[40rem]:col-span-1 @min-[40rem]:pl-0">
          {types.map((type) => (
            <TypeBadge key={type ?? ""} type={type} />
          ))}
        </div>
        <div className="col-span-2 flex min-w-0 items-center gap-1 pl-6 text-xs @min-[40rem]:col-span-1 @min-[40rem]:pl-0">
          {added ? (
            <span className="flex h-8 min-w-0 items-center gap-2">
              <Check
                aria-hidden="true"
                className="size-3.5 shrink-0 text-green-700 dark:text-green-400"
              />
              <span className="truncate">
                Added{library && ` to ${library.library_name}`}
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
            />
          )}
        </div>
        <div className="hidden text-right text-xs text-muted-foreground tabular-nums @min-[40rem]:block">
          {formatFileSize(total)}
        </div>
        <div className="col-start-2 row-start-1 justify-self-end @min-[40rem]:col-start-5">
          {inReview && (
            <Button
              aria-label={`Remove ${book.title} from the upload`}
              onClick={() =>
                removeBook.mutate(book.id, {
                  onError: (err) =>
                    toastRequestError(err, "Failed to remove the book"),
                })
              }
              size="icon-sm"
              variant="ghost"
            >
              <Trash2 />
            </Button>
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
      </div>
      {open && (
        <div>
          {files.map((f) => (
            <FileRow
              file={f}
              key={f.id}
              onRemove={() =>
                removeFile.mutate(f.id, {
                  onError: (err) =>
                    toastRequestError(err, "Failed to remove the file"),
                })
              }
              removable={inReview}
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
}: {
  upload: UploadResponse;
  books: UploadBook[];
  destinations: UploadDestination[];
}) => {
  const setAll = useSetUploadDestination();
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
  return (
    <>
      <div className={cn(grid, "grid-cols-1 gap-y-2 py-3 text-sm")}>
        <span className="font-medium @min-[40rem]:col-span-2 @min-[40rem]:pl-6">
          {review.length > 0 || books.length === 0
            ? "Set for all"
            : allAdded
              ? "Added to"
              : "Adding to"}
        </span>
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
                  toastRequestError(err, "Failed to change where the books go"),
              },
            )
          }
        />
      </div>
      <div
        className={cn(
          grid,
          "hidden bg-muted/50 text-xs font-medium text-muted-foreground @min-[40rem]:grid",
        )}
      >
        <div className="pl-6">Book</div>
        <div>Files</div>
        <div>Library</div>
        <div className="text-right">Size</div>
      </div>
      {books.length > 0 && (
        <div aria-label="Books" className="divide-y" role="list">
          {books.map((b) => (
            <div key={b.id} role="listitem">
              <BookRow
                book={b}
                destinations={destinations}
                files={upload.files.filter(
                  (f) =>
                    f.upload_book_id === b.id &&
                    (f.status === "ready" || f.status === "added"),
                )}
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
}: {
  files: UploadFileResponse[];
  sending: Transfer[];
}) => (
  <div aria-label="Still arriving" className="divide-y" role="list">
    {files.map((f) => (
      <ArrivingRow file={f} key={f.id} local={transferOf(f, sending)} />
    ))}
  </div>
);

// Memoized: a transfer's progress changes only its own file's row.
const ArrivingRow = memo(function ArrivingRow({
  file: f,
  local,
}: {
  file: UploadFileResponse;
  local?: Transfer;
}) {
  const removeFile = useRemoveUploadFile();
  const arrived = arrivedWith(f, local);
  const percent = f.size ? Math.round((arrived / f.size) * 100) : 100;
  return (
    <div
      className={cn(grid, "grid-cols-[minmax(0,1fr)_auto] text-sm")}
      role="listitem"
    >
      {/* As tall as a Book's title and authors, so the row keeps its
          height when it becomes one. */}
      <div className="flex min-h-9 min-w-0 flex-col justify-center pl-6">
        <p className="font-medium wrap-anywhere">{f.name}</p>
        {f.status === "checking" ? null : local?.status === "failed" ? (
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
      <div className="col-span-2 flex h-8 min-w-0 items-center gap-2 pl-6 text-xs text-muted-foreground @min-[40rem]:col-span-1 @min-[40rem]:pl-0">
        {f.status === "checking" ? (
          <>
            <Loader2 aria-hidden="true" className="size-3.5 animate-spin" />
            Checking…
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
      <div className="col-start-2 row-start-1 justify-self-end @min-[40rem]:col-start-5">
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
const mostAddedTo = (books: UploadBook[]) => {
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

// Files taken out of the Upload, which Shisho keeps until it ends.
const RemovedBody = ({ items }: { items: ListedFile[] }) => {
  const restore = useRestoreUploadFile();
  return (
    <NameList
      action={(item) => (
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
      )}
      id="upload-removed"
      items={items}
      title="Removed"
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
  const send = useSendChosenFiles(libraryId);
  const add = useAddUploadBooks();
  const finish = useFinishUpload();
  const discard = useDiscardUpload();
  const navigate = useNavigate();
  // A library page needs Books Read; without it, Done leaves the user here
  // to start another Upload.
  const canReadBooks = useCan(ROUTE_PERMISSIONS.libraryBooks);
  // The Upload a discard was asked for: the confirmation closes if the
  // page comes to show another.
  const [discarding, setDiscarding] = useState<number | null>(null);

  // Kept between transfer updates, so the lists given to memoized
  // sections stay the same.
  const { arriving, problems, removed, books, added, pending } = useMemo(() => {
    const titles = new Map(upload.books.map((b) => [b.id, b.title]));
    return {
      arriving: upload.files.filter(
        (f) => f.status === "waiting" || f.status === "checking",
      ),
      problems: upload.files
        .filter((f) => f.status === "problem")
        .map((f) => ({
          id: f.id,
          name: f.name,
          type: f.file_type,
          detail: problemText(f),
        })),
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
      // Every Book not taken out, each keeping its place as it's added.
      books: upload.books.filter((b) => b.status !== "removed"),
      added: upload.books.filter((b) => b.status === "added"),
      pending: upload.books.filter(
        (b) =>
          b.status === "review" ||
          b.status === "queued" ||
          b.status === "adding",
      ),
    };
  }, [upload]);
  const ready = pending.filter(
    (b) => b.status === "review" && b.library_path_id !== null,
  );
  const adding = pending.filter((b) => b.status !== "review").length;
  const done = arriving.length === 0 && pending.length === 0;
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
            {done ? "Upload complete" : "Add books"}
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

      <div className="sticky top-[calc(var(--banner-height,0px)+3.5rem+1px)] z-20 flex items-center gap-3 rounded-md border bg-card p-3 shadow-sm md:top-[calc(var(--banner-height,0px)+4rem+1px)] md:p-4">
        {/* As tall as the button beside it, so the card keeps its height
            when the button goes. */}
        <div className="flex min-h-9 min-w-0 grow flex-col justify-center space-y-2">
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
              ) : done ? (
                <>
                  <Check
                    aria-hidden="true"
                    className="size-4 text-green-700 dark:text-green-400"
                  />
                  {formatCount(added.length, "book")} added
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
        {done && (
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
              // Upload first. Back to the library it was opened from, else
              // the one most Books went to, else the default.
              const to =
                destinations.find((d) => d.library_id === libraryId)
                  ?.library_id ??
                mostAddedTo(
                  books.filter((b) =>
                    destinations.some((d) => d.library_id === b.library_id),
                  ),
                );
              navigate(to ? `/libraries/${to}` : "/");
            }}
          >
            Done
          </Button>
        )}
        {ready.length > 0 && (
          <Button
            className="shrink-0"
            disabled={add.isPending}
            onClick={() =>
              add.mutate(undefined, {
                onError: (err) =>
                  toastRequestError(err, "Failed to add the books"),
              })
            }
          >
            Add {formatCount(ready.length, "book")}
          </Button>
        )}
      </div>

      {(books.length > 0 || arriving.length > 0) && (
        <section className="@container space-y-3" id="upload-books">
          <h2 className="flex flex-wrap items-baseline gap-x-3 text-xl font-semibold">
            {books.length > 0 ? formatCount(books.length, "book") : "Books"}
            {arriving.length > 0 && (
              <span className="text-sm font-normal text-muted-foreground">
                {formatCount(arriving.length, "file")} still arriving
              </span>
            )}
          </h2>
          <div className="divide-y rounded-md border bg-card">
            <BookRows
              books={books}
              destinations={destinations}
              upload={upload}
            />
            {arriving.length > 0 && (
              <Arriving files={arriving} sending={sending} />
            )}
          </div>
        </section>
      )}
      {problems.length > 0 && (
        <NameList
          id="upload-problems"
          items={problems}
          title="Can't be added"
        />
      )}
      {removed.length > 0 && <Removed items={removed} />}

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

const UploadPage = () => {
  usePageTitle("Add books");
  // The library the page was opened from, where new Books start.
  const [params] = useSearchParams();
  const id = params.get("library") ? Number(params.get("library")) : undefined;
  const canUpload = useCanUpload();
  const options = useUploadOptions();
  const current = useCurrentUpload();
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
        <h1 className="mb-6 text-2xl font-semibold">Add books</h1>
        <Start disabledReason={options.data.disabled_reason} libraryId={id} />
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
      {canUpload && <UploadDropTarget libraryId={id} />}
    </div>
  );
};

export default UploadPage;
