// An audiobook of an Upload's Book: one audiobook File, made of the audio
// files that are its Tracks (ADR 0035). The user can put its Tracks in
// order, make each one a File of its own, combine it with another of the
// Book's audiobooks of its file type, or move or remove it whole.
import {
  Check,
  Combine,
  FilePlus2,
  FolderInput,
  ListOrdered,
  Loader2,
  MoreHorizontal,
  Paperclip,
  Scissors,
  Trash2,
} from "lucide-react";
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from "react";

import {
  TrackOrderList,
  type TrackOrderRow,
} from "@/components/library/TrackOrderList";
import { Button } from "@/components/ui/button";
import {
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { FormDialog } from "@/components/ui/form-dialog";
import { AddedFileName } from "@/components/uploads/AddedFileName";
import { PickBookDialog } from "@/components/uploads/PickBookDialog";
import { TypeBadge } from "@/components/uploads/TypeBadge";
import {
  MenuSlot,
  MenuSpace,
  MetadataCell,
} from "@/components/uploads/UploadMetadata";
import {
  audiobookFiles,
  audiobookPaths,
  audiobooksOf,
  fileTrackRow,
  includedFiles,
  moveTo,
  otherBooks,
  shownAsFile,
  trackNames,
} from "@/components/uploads/uploadReview";
import {
  useCombineUploadAudiobooks,
  useMoveUploadFile,
  useOrderUploadAudiobook,
  useRemoveUploadAudiobook,
  useRemoveUploadFile,
  useSetUploadFileRole,
  useSplitUploadAudiobook,
} from "@/hooks/queries/uploads";
import { useCan } from "@/hooks/useCan";
import { useFormDialogClose } from "@/hooks/useFormDialogClose";
import { toastRequestError } from "@/libraries/api";
import { cn } from "@/libraries/utils";
import type {
  UploadAudiobookResponse,
  UploadBookResponse,
  UploadFileResponse,
  UploadResponse,
} from "@/types";
import { formatCount, formatFileSize, formatPlayerTime } from "@/utils/format";
import { ROUTE_PERMISSIONS } from "@/utils/permissions";

// The order the rows are in, as a key that changes only when it does.
const orderKey = (rows: TrackOrderRow[]) => rows.map((r) => r.key).join(",");

const fileIdOf = (row: TrackOrderRow) => Number(row.key.slice("file:".length));

/**
 * Puts an audiobook's Tracks in the order they play, with the same list the
 * Book page's Reorder Tracks uses.
 */
const ReorderDialog = ({
  upload,
  audiobook,
  open,
  onOpenChange,
  returnFocusRef,
}: {
  upload: UploadResponse;
  audiobook: UploadAudiobookResponse;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  returnFocusRef?: RefObject<HTMLElement | null>;
}) => {
  const order = useOrderUploadAudiobook();
  const files = audiobookFiles(upload, audiobook);
  const names = trackNames(upload, files);
  const rows = files.map((f, i) => fileTrackRow(f, names[i]));
  // The same rows until the Tracks or their order change, as an Upload
  // update for a file still arriving leaves them.
  const rowsKey = rows
    .map(
      (r) => `${r.key}\u0000${r.title ?? ""}\u0000${r.durationSeconds ?? ""}`,
    )
    .join("\u0001");
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const serverRows = useMemo(() => rows, [rowsKey]);
  const [listed, setListed] = useState(serverRows);
  const [ordered, setOrdered] = useState(serverRows);
  // Filled in from the Tracks as they are when the dialog opens, and again
  // when they change after a refused save.
  const wasOpen = useRef(false);
  const reloadOnChange = useRef(false);
  // The Tracks as of the latest render, for a refused save to compare with
  // once it returns.
  const latestRows = useRef(serverRows);
  useEffect(() => {
    latestRows.current = serverRows;
  }, [serverRows]);
  useEffect(() => {
    const opening = open && !wasOpen.current;
    wasOpen.current = open;
    if (!open) return;
    if (
      opening ||
      (reloadOnChange.current && orderKey(serverRows) !== orderKey(listed))
    ) {
      reloadOnChange.current = false;
      setListed(serverRows);
      setOrdered(serverRows);
    }
    // listed is read only to see whether the Tracks changed.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, serverRows]);
  const hasChanges = orderKey(ordered) !== orderKey(listed);
  const { requestClose } = useFormDialogClose(open, onOpenChange, hasChanges);
  const saving = order.isPending;
  const save = async () => {
    try {
      await order.mutateAsync({
        audiobookId: audiobook.id,
        fileIds: ordered.map(fileIdOf),
      });
      setListed(ordered);
      requestClose();
    } catch (error) {
      toastRequestError(error, "Failed to reorder tracks");
      // Tracks that changed while the user was ordering them, and made the
      // save stale, are there already, so the list starts over now. Others
      // replace the list when the Upload reloads.
      const latest = latestRows.current;
      if (orderKey(latest) !== orderKey(listed)) {
        setListed(latest);
        setOrdered(latest);
      } else {
        reloadOnChange.current = true;
      }
    }
  };
  return (
    <FormDialog hasChanges={hasChanges} onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="max-w-lg"
        closeDisabled={saving}
        returnFocusRef={returnFocusRef}
      >
        <DialogHeader>
          <DialogTitle>Reorder Tracks</DialogTitle>
          <DialogDescription>
            The audiobook plays its Tracks in this order, and later scans keep
            it.
          </DialogDescription>
        </DialogHeader>
        <DialogBody>
          <TrackOrderList
            disabled={saving}
            onReorder={setOrdered}
            rows={ordered}
          />
        </DialogBody>
        <DialogFooter>
          <Button
            disabled={saving}
            onClick={() => onOpenChange(false)}
            size="sm"
            variant="outline"
          >
            Cancel
          </Button>
          <Button disabled={saving || !hasChanges} onClick={save} size="sm">
            {saving && <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />}
            Save order
          </Button>
        </DialogFooter>
      </DialogContent>
    </FormDialog>
  );
};

// An audiobook named by its first Track, to tell it from the Book's others.
const audiobookName = (
  upload: UploadResponse,
  audiobook: UploadAudiobookResponse,
  paths: Map<number, string>,
) => {
  const files = audiobookFiles(upload, audiobook);
  const first = files[0]
    ? (paths.get(files[0].id) ?? files[0].name)
    : "audiobook";
  return files.length > 1
    ? `${first} and ${formatCount(files.length - 1, "more Track")}`
    : first;
};

const AudiobookMenu = ({
  upload,
  book,
  audiobook,
  files,
  single,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  audiobook: UploadAudiobookResponse;
  files: UploadFileResponse[];
  /** Shown as its one file, which can then be made a supplement. */
  single: boolean;
}) => {
  const [moving, setMoving] = useState(false);
  const setRole = useSetUploadFileRole();
  const [reordering, setReordering] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const split = useSplitUploadAudiobook();
  const combine = useCombineUploadAudiobooks();
  const move = useMoveUploadFile();
  const remove = useRemoveUploadAudiobook();
  const canMove =
    useCan(ROUTE_PERMISSIONS.libraryBooks) ||
    otherBooks(upload, book.id).length > 0;
  // Others of its file type in the Book, which it can be combined with.
  // None while files that could join either are still arriving.
  const others = audiobook.arriving
    ? []
    : audiobooksOf(upload, book.id).filter(
        (a) =>
          a.id !== audiobook.id &&
          a.file_type === audiobook.file_type &&
          !a.arriving,
      );
  const orderable = files.length > 1 && !audiobook.arriving;
  const ids = new Set(audiobook.file_ids);
  const anotherMain = includedFiles(upload, book.id).some(
    (f) => !ids.has(f.id) && !f.supplement,
  );
  // Moving one of its files moves all of them.
  const first = files[0];
  const failed = (action: string) => (err: unknown) =>
    toastRequestError(err, `Failed to ${action}`);
  // Named by its Tracks, to tell it from the Book's other audiobooks, or
  // as a file when it's shown as one.
  const paths = audiobookPaths(upload, book.id);
  const name =
    single && first
      ? (paths.get(first.id) ?? first.name)
      : `the audiobook of ${audiobookName(upload, audiobook, paths)}`;
  const what = single ? "file" : "audiobook";
  // A Book keeps a main file, unless its files join a library's Book.
  const canLeaveBook = anotherMain || book.target_book_id !== null;
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            aria-label={`More for ${name}`}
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
          {/* First, as in a file's menu. */}
          {single && first && canLeaveBook && (
            <DropdownMenuItem
              onSelect={() =>
                setRole.mutate(
                  { fileId: first.id, supplement: true },
                  { onError: failed("change what the file is") },
                )
              }
            >
              <Paperclip />
              Make supplement
            </DropdownMenuItem>
          )}
          {orderable && (
            <DropdownMenuItem
              // Opens after the menu closes, so the dialog keeps focus.
              onSelect={() => setTimeout(() => setReordering(true), 0)}
            >
              <ListOrdered />
              Reorder Tracks
            </DropdownMenuItem>
          )}
          {orderable && (
            <DropdownMenuItem
              onSelect={() =>
                split.mutate(audiobook.id, {
                  onError: failed("split the audiobook"),
                })
              }
            >
              <Scissors />
              Split into separate Files
            </DropdownMenuItem>
          )}
          {others.map((other) => (
            <DropdownMenuItem
              key={other.id}
              onSelect={() =>
                combine.mutate(
                  { audiobookId: audiobook.id, others: [other.id] },
                  { onError: failed("combine the audiobooks") },
                )
              }
            >
              <Combine />
              {others.length === 1
                ? "Combine with the other audiobook"
                : `Combine with ${audiobookName(upload, other, paths)}`}
            </DropdownMenuItem>
          ))}
          {first && canLeaveBook && (
            <DropdownMenuItem
              onSelect={() =>
                move.mutate(
                  { fileId: first.id, to: { separate: true } },
                  { onError: failed("make a separate book") },
                )
              }
            >
              <FilePlus2 />
              Make a separate book
            </DropdownMenuItem>
          )}
          {first && canMove && (
            <DropdownMenuItem
              onSelect={() => setTimeout(() => setMoving(true), 0)}
            >
              <FolderInput />
              Move to another book
            </DropdownMenuItem>
          )}
          <DropdownMenuItem
            onSelect={() =>
              remove.mutate(audiobook.id, {
                onError: failed(`remove the ${what}`),
              })
            }
          >
            <Trash2 />
            Remove from upload
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {reordering && (
        <ReorderDialog
          audiobook={audiobook}
          onOpenChange={setReordering}
          open={reordering}
          returnFocusRef={trigger}
          upload={upload}
        />
      )}
      {moving && first && (
        <PickBookDialog
          action={single ? "Move file" : "Move audiobook"}
          books={otherBooks(upload, book.id)}
          description={`Choose the book ${name} belongs to.`}
          excludeBookId={book.target_book_id ?? undefined}
          onOpenChange={setMoving}
          onPick={(picked) =>
            move.mutate(
              { fileId: first.id, to: moveTo(picked) },
              { onError: failed(`move the ${what}`) },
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

const TrackMenu = ({
  upload,
  book,
  file,
  name,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  file: UploadFileResponse;
  /** The Track as the list names it, which can repeat a file name. */
  name: string;
}) => {
  const setRole = useSetUploadFileRole();
  const removeFile = useRemoveUploadFile();
  // A Book keeps a main file, unless its files join a library's Book.
  const canBeSupplement =
    book.target_book_id !== null ||
    includedFiles(upload, book.id).some(
      (f) => f.id !== file.id && !f.supplement,
    );
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button aria-label={`More for ${name}`} size="icon-sm" variant="ghost">
          <MoreHorizontal />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {canBeSupplement && (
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
            <Paperclip />
            Make supplement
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
  );
};

/**
 * An audiobook in a Book's files: a row for the audiobook File it makes,
 * then its Tracks in the order they play, or for one file that joins no
 * library File, a row for that file.
 */
export const AudiobookRows = ({
  upload,
  book,
  audiobook,
  editable,
  added,
  label,
  metadata,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  audiobook: UploadAudiobookResponse;
  editable: boolean;
  /** Shown on an audiobook added before the rest of its row's files. */
  added?: boolean;
  /** Its format, numbered when the Book has two of it. */
  label?: string;
  /**
   * How it gets its metadata, or what came of it, from its first Track,
   * with a label that tells it apart from the Book's other audiobooks.
   */
  metadata?: (first: UploadFileResponse, label: string) => ReactNode;
}) => {
  const included = new Set(includedFiles(upload, book.id).map((f) => f.id));
  const files = audiobookFiles(upload, audiobook).filter((f) =>
    included.has(f.id),
  );
  if (files.length === 0) return null;
  const size = files.reduce((n, f) => n + (f.converted_size ?? f.size), 0);
  const seconds = files.reduce((n, f) => n + (f.duration_seconds ?? 0), 0);
  const joining =
    audiobook.join !== null &&
    audiobook.answer === "tracks" &&
    !audiobook.asking_join;
  const { joined } = audiobook;
  // Where they are, or go, in the library Book's folder once they join its
  // File, else their own folders where names repeat.
  const paths = audiobookPaths(upload, book.id);
  const own = files.map((f) => paths.get(f.id) ?? f.name);
  const pathOf = (f: UploadFileResponse, i: number) => {
    const at = audiobook.file_ids.indexOf(f.id);
    return (
      joined?.paths[at] ??
      (joining ? audiobook.join_paths[at] : undefined) ??
      own[i]
    );
  };
  const single = shownAsFile(audiobook, files.length);
  // Numbered by their places in the library's File, once they joined it.
  const place = (f: UploadFileResponse, i: number) =>
    joined?.places[audiobook.file_ids.indexOf(f.id)] ?? i + 1;
  return (
    <div className="border-t bg-background/60 text-xs">
      <div
        className={cn(
          "flex items-center gap-2 px-3 py-2 md:px-4 md:pl-14",
          metadata && "flex-wrap @min-[40rem]:flex-nowrap @min-[40rem]:gap-x-3",
        )}
      >
        <TypeBadge label={label} type={audiobook.file_type} />
        <span className="min-w-0 flex-1 wrap-anywhere">
          {single ? (
            <AddedFileName file={files[0]} name={own[0]} />
          ) : (
            <span className="font-medium">
              {joined
                ? `${formatCount(files.length, "Track")} added to the audiobook in the library, of ${formatCount(joined.of, "Track")}`
                : joining
                  ? `${formatCount(files.length, "Track")} for the audiobook in the library`
                  : `Audiobook, ${formatCount(files.length, "Track")}`}
            </span>
          )}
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
        {seconds > 0 && (
          <span className="hidden font-mono text-muted-foreground sm:inline">
            {formatPlayerTime(seconds)}
          </span>
        )}
        {metadata && (
          <MetadataCell>
            {metadata(
              files[0],
              single
                ? `Metadata for ${own[0]}`
                : `Metadata for the audiobook starting with ${own[0]}`,
            )}
          </MetadataCell>
        )}
        <span
          className={cn(
            "text-muted-foreground tabular-nums",
            metadata && "shrink-0 text-right @min-[40rem]:w-20",
          )}
        >
          {formatFileSize(size)}
        </span>
        {editable ? (
          <MenuSlot aligned={metadata !== undefined}>
            <AudiobookMenu
              audiobook={audiobook}
              book={book}
              files={files}
              single={single}
              upload={upload}
            />
          </MenuSlot>
        ) : (
          metadata && <MenuSpace />
        )}
      </div>
      {!single && (
        <ol aria-label="Tracks">
          {files.map((f, i) => (
            <li
              className="flex items-center gap-2 px-3 py-1.5 md:px-4 md:pl-14"
              key={f.id}
            >
              <span className="w-12 shrink-0 text-right text-muted-foreground tabular-nums">
                {place(f, i).toLocaleString()}
              </span>
              <span className="min-w-0 flex-1 wrap-anywhere">
                {pathOf(f, i)}
                {f.track_title && (
                  <span className="block text-muted-foreground">
                    {f.track_title}
                  </span>
                )}
              </span>
              {f.duration_seconds !== null && (
                <span className="hidden font-mono text-muted-foreground sm:inline">
                  {formatPlayerTime(f.duration_seconds)}
                </span>
              )}
              <span className="text-muted-foreground tabular-nums">
                {formatFileSize(f.converted_size ?? f.size)}
              </span>
              {editable && (
                <TrackMenu
                  book={book}
                  file={f}
                  name={pathOf(f, i)}
                  upload={upload}
                />
              )}
            </li>
          ))}
        </ol>
      )}
    </div>
  );
};
