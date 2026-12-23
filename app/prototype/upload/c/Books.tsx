import {
  ChevronRight,
  FilePlus2,
  FolderInput,
  Loader2,
  MoreHorizontal,
  Paperclip,
  Scissors,
  Trash2,
} from "lucide-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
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
import { cn } from "@/libraries/utils";
import { formatCount } from "@/utils/format";

import {
  DestSelect,
  size,
  TrackList,
  trackSummary,
  TypeBadge,
} from "../shared";
import {
  actions,
  fileMeta,
  included,
  isLeftOut,
  useUpload,
  type MetaChoice,
  type UBook,
  type UFile,
} from "../store";
import { PickBook } from "./PickBook";

const FileMenu = ({ book, file }: { book: UBook; file: UFile }) => {
  const { books } = useUpload();
  const [moving, setMoving] = useState(false);
  const others = books.filter(
    (b) =>
      b.id !== book.id &&
      b.status === "review" &&
      !isLeftOut(b) &&
      !b.joinTracks &&
      !b.files.some((f) => f.duplicate),
  );
  const anotherMain = included(book).some(
    (f) => f.id !== file.id && !f.supplement,
  );
  const canMove = file.supplement || anotherMain || book.files.length === 1;
  const joined = book.joinTracks && file.tracks;
  return (
    <>
      {moving && (
        <PickBook
          action="Move file"
          books={others}
          description={`Choose the book ${file.name} belongs to.`}
          onOpenChange={setMoving}
          onPick={(pick) => actions.moveFile(file.id, pick)}
          open={moving}
          title="Move to another book"
        />
      )}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            aria-label={`More for ${file.name}`}
            size="icon-sm"
            variant="ghost"
          >
            <MoreHorizontal />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          className="max-h-80 max-w-[90vw] overflow-y-auto"
          collisionPadding={{ bottom: 52 }}
        >
          {anotherMain && !file.supplementOnly && !joined && (
            <DropdownMenuItem
              onSelect={() =>
                actions.supplement(book.id, file.id, !file.supplement)
              }
            >
              <Paperclip />
              {file.supplement ? "Make main file" : "Make supplement"}
            </DropdownMenuItem>
          )}
          {file.tracks && !joined && !file.supplement && (
            <DropdownMenuItem
              disabled={file.progress < 1}
              onSelect={() => actions.splitTracks(file.id)}
            >
              <Scissors />
              Split into one file per Track
            </DropdownMenuItem>
          )}
          {anotherMain && !file.supplement && !joined && (
            <DropdownMenuItem onSelect={() => actions.moveFile(file.id, "new")}>
              <FilePlus2 />
              Make a separate book
            </DropdownMenuItem>
          )}
          {canMove && !joined && (
            <DropdownMenuItem onSelect={() => setMoving(true)}>
              <FolderInput />
              Move to another book
            </DropdownMenuItem>
          )}
          <DropdownMenuItem
            disabled={!canMove}
            onSelect={() => actions.removeFile(file.id)}
          >
            <Trash2 />
            Remove from upload
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  );
};

const Metadata = ({
  label,
  value,
  onChange,
  bulk = false,
}: {
  label: string;
  value: MetaChoice | "";
  onChange: (m: MetaChoice) => void;
  bulk?: boolean;
}) => (
  <Select onValueChange={onChange} value={value}>
    <SelectTrigger
      aria-label={label}
      className={cn(
        "h-8 gap-2 text-xs",
        bulk
          ? "bg-background px-2"
          : "w-28 px-2 shadow-none hover:bg-muted @min-[44rem]:border-transparent",
      )}
    >
      <SelectValue placeholder="Mixed" />
    </SelectTrigger>
    <SelectContent>
      <SelectItem value="identify">Identify</SelectItem>
      <SelectItem value="auto">Automatic</SelectItem>
    </SelectContent>
  </Select>
);

const grid =
  "grid items-center gap-x-3 gap-y-1 px-3 py-2.5 md:px-4 @min-[44rem]:grid-cols-[minmax(0,1fr)_6.25rem_12rem_7rem_4rem]";
const FileRow = ({ book, file }: { book: UBook; file: UFile }) => {
  const [show, setShow] = useState(false);
  return (
    <div className="border-t bg-background/60">
      <div className={cn(grid, "grid-cols-[minmax(0,1fr)_auto] text-xs")}>
        <div className="min-w-0 @min-[44rem]:col-span-3 @min-[44rem]:pl-10">
          <div className="flex flex-wrap items-center gap-2">
            <TypeBadge type={file.type} />
            <span className="wrap-anywhere font-medium">{file.name}</span>
            <span className="text-muted-foreground">{size(file.mb)}</span>
          </div>
          {file.convertedFrom && (
            <p className="mt-1 text-muted-foreground">
              Converted from {file.convertedFrom}
            </p>
          )}
          {file.tracks && (
            <Button
              aria-expanded={show}
              className="mt-1 flex items-center gap-1 text-xs text-primary"
              onClick={() => setShow(!show)}
              variant="unstyled"
            >
              <ChevronRight className={cn("size-3.5", show && "rotate-90")} />
              {trackSummary(file)}
            </Button>
          )}
        </div>
        <div className="col-start-1 flex items-center gap-2 @min-[44rem]:col-start-4">
          {file.supplement ? (
            <span className="flex items-center gap-1.5 text-muted-foreground">
              <Paperclip className="size-3.5" />
              Supplement
            </span>
          ) : book.joinTracks && file.tracks ? (
            <span className="text-muted-foreground">New Tracks</span>
          ) : (
            <div className="flex items-center gap-2 @min-[44rem]:-ml-[9px]">
              <span className="text-muted-foreground @min-[44rem]:hidden">
                Metadata
              </span>
              <Metadata
                label={`Metadata for ${file.name}`}
                onChange={(meta) => actions.file(file.id, { meta })}
                value={fileMeta(book, file)}
              />
            </div>
          )}
        </div>
        <div className="col-start-2 row-start-1 justify-self-end @min-[44rem]:col-start-5">
          <FileMenu book={book} file={file} />
        </div>
      </div>
      {show && file.tracks && (
        <div className="px-3 pb-3 md:px-4">
          <TrackList
            onReorder={(next) => actions.reorder(file.id, next)}
            tracks={file.tracks}
          />
        </div>
      )}
    </div>
  );
};

const metadataFiles = (b: UBook) =>
  included(b).filter((f) => !f.supplement && !(b.joinTracks && f.tracks));

const BookRow = ({ book, expanded }: { book: UBook; expanded: boolean }) => {
  const [open, setOpen] = useState(expanded);
  const files = included(book);
  const editable = metadataFiles(book);
  const mixed = new Set(editable.map((f) => fileMeta(book, f))).size > 1;
  const mb = files.reduce((sum, f) => sum + f.mb, 0);
  const done = files.reduce((sum, f) => sum + f.mb * f.progress, 0);
  const adding = book.status === "adding";
  const types = [
    ...new Set(files.filter((f) => !f.supplement).map((f) => f.type)),
  ];
  return (
    <div className="scroll-mt-44" id={book.id} role="rowgroup">
      <div
        className={cn(
          grid,
          "grid-cols-[minmax(0,1fr)_7rem] text-sm",
          open && "bg-muted/40",
        )}
        role="row"
      >
        <div
          className="col-span-2 col-start-1 row-start-1 mr-16 min-w-0 @min-[44rem]:col-span-1 @min-[44rem]:mr-0"
          role="cell"
        >
          <Button
            aria-expanded={open}
            aria-label={`Files of ${book.title}`}
            className="flex w-full items-center gap-2 text-left hover:text-primary"
            onClick={() => setOpen(!open)}
            variant="unstyled"
          >
            <ChevronRight
              className={cn(
                "size-4 shrink-0 text-muted-foreground",
                open && "rotate-90",
              )}
            />
            <span className="min-w-0">
              <span
                className="block font-medium wrap-anywhere @min-[44rem]:truncate"
                title={book.title}
              >
                {book.title}
              </span>
              <span
                className="block truncate text-xs text-muted-foreground"
                title={book.author}
              >
                {book.author}
              </span>
            </span>
          </Button>
        </div>
        <div
          className="col-span-2 mb-1 flex flex-wrap items-center gap-1 pl-6 @min-[44rem]:mb-0 @min-[44rem]:col-span-1 @min-[44rem]:pl-0"
          role="cell"
        >
          {types.map((type) => (
            <TypeBadge key={type} type={type} />
          ))}
          {files.some((f) => f.supplement) && (
            <Paperclip
              aria-label="Includes supplements"
              className="size-3.5 text-muted-foreground"
            />
          )}
        </div>
        <div className="flex min-w-0 items-center gap-1 text-xs" role="cell">
          <span className="sr-only">Destination</span>
          {book.target === "existing" || adding ? (
            <span className="px-[9px] py-2 text-muted-foreground @min-[44rem]:px-0">
              {book.target === "existing"
                ? `Existing book in ${book.existing?.library}`
                : book.library}
            </span>
          ) : (
            <DestSelect
              className="w-full min-w-0 px-2 shadow-none hover:bg-muted @min-[44rem]:-ml-[9px] @min-[44rem]:border-transparent"
              label={`Library for ${book.title}`}
              library={book.library}
              onChange={(library, path) =>
                actions.book(book.id, { library, path })
              }
              path={book.path}
            />
          )}
        </div>
        <div className="flex min-w-0 items-center gap-1 text-xs" role="cell">
          <span className="sr-only">Metadata</span>
          {editable.length === 0 ? (
            <span className="px-[9px] text-muted-foreground @min-[44rem]:px-0">
              Unchanged
            </span>
          ) : adding ? (
            "Adding…"
          ) : (
            <div className="@min-[44rem]:-ml-[9px]">
              <Metadata
                label={`Metadata for ${book.title}`}
                onChange={(meta) =>
                  actions.book(book.id, {
                    meta,
                    files: book.files.map((f) => ({ ...f, meta: undefined })),
                  })
                }
                value={mixed ? "" : fileMeta(book, editable[0])}
              />
            </div>
          )}
        </div>
        <div
          className="col-start-2 row-start-1 justify-self-end text-right text-xs text-muted-foreground tabular-nums @min-[44rem]:col-start-5"
          role="cell"
        >
          {adding ? (
            <Loader2 className="ml-auto size-4 animate-spin" />
          ) : done < mb ? (
            <div className="w-16 space-y-1">
              {Math.round((done / mb) * 100)}%
              <Progress
                aria-label={`Uploading ${book.title}`}
                className="h-1"
                value={(done / mb) * 100}
              />
            </div>
          ) : (
            size(mb)
          )}
        </div>
      </div>
      {open && !adding && (
        <div role="row">
          <div
            aria-colspan={5}
            className="max-h-96 overflow-y-auto"
            role="cell"
          >
            {files.map((f) => (
              <FileRow book={book} file={f} key={f.id} />
            ))}
          </div>
        </div>
      )}
    </div>
  );
};

export const Books = ({
  books,
  expanded,
}: {
  books: UBook[];
  expanded: string;
}) => {
  const pending = books.filter((b) => b.status === "review");
  const fresh = pending.filter((b) => b.target === "new");
  const dests = new Set(fresh.map((b) => b.library + b.path));
  const common = dests.size === 1 ? fresh[0] : undefined;
  const metas = new Set(
    pending.flatMap((b) => metadataFiles(b).map((f) => fileMeta(b, f))),
  );
  const mixed = metas.size > 1;
  return (
    <section className="@container scroll-mt-44 space-y-3" id="upload-books">
      <div>
        <h2 className="text-xl font-semibold">
          {formatCount(books.length, "book")} to add
        </h2>
        <p className="mt-1 text-sm text-muted-foreground">
          Choose Identify to review matches yourself, or Automatic to let
          plugins fill in metadata.
        </p>
      </div>
      <div className="divide-y rounded-md border bg-card">
        {(fresh.length > 0 || metas.size > 0) && (
          <div
            className={cn(
              grid,
              "grid-cols-[minmax(0,1fr)_7rem] gap-y-2 py-3 text-sm",
            )}
          >
            <span className="col-span-2 font-medium @min-[44rem]:pl-6">
              Set for all
            </span>
            {fresh.length > 0 && (
              <div className="grid min-w-0 gap-1.5 @min-[44rem]:col-start-3">
                <span className="text-xs text-muted-foreground">
                  Destination for new books
                </span>
                <DestSelect
                  className="w-full min-w-0 bg-background px-2"
                  label="Destination for new books"
                  library={common?.library ?? ""}
                  onChange={actions.destAll}
                  path={common?.path ?? ""}
                />
              </div>
            )}
            {metas.size > 0 && (
              <div className="grid gap-1.5 @min-[44rem]:col-start-4">
                <span className="text-xs text-muted-foreground">Metadata</span>
                <Metadata
                  bulk
                  label="Metadata for every book"
                  onChange={actions.metaAll}
                  value={mixed ? "" : [...metas][0]}
                />
              </div>
            )}
          </div>
        )}
        <div aria-label="Books to add" className="divide-y" role="table">
          <div
            className={cn(
              grid,
              "hidden bg-muted/50 text-xs font-medium text-muted-foreground @min-[44rem]:grid",
            )}
            role="row"
          >
            <div className="pl-6" role="columnheader">
              Book
            </div>
            <div role="columnheader">Files</div>
            <div role="columnheader">Destination</div>
            <div role="columnheader">Metadata</div>
            <div className="text-right" role="columnheader">
              Size
            </div>
          </div>
          {books.map((b) => (
            <BookRow
              book={b}
              expanded={expanded === b.id}
              key={b.id + (expanded === b.id ? "-open" : "")}
            />
          ))}
        </div>
      </div>
    </section>
  );
};
