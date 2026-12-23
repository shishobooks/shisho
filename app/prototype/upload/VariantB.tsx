// PROTOTYPE, throwaway. B: workbench. No steps: every Book stays in one list,
// grouped by what it needs next, and the pane beside it shows the one selected,
// from upload through Identify.
import { ArrowLeft, Loader2, Plus } from "lucide-react";
import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { cn } from "@/libraries/utils";
import { formatCount } from "@/utils/format";

import {
  AddedCheck,
  CompareFields,
  ConfidenceBadge,
  Cover,
  DestSelect,
  DropZone,
  EditByHand,
  FileMenu,
  MetaToggle,
  OUTCOMES,
  setJoin,
  size,
  TrackList,
  trackSummary,
  TypeBadge,
} from "./shared";
import {
  actions,
  candidates,
  fileMeta,
  identifyItems,
  included,
  isLeftOut,
  isReady,
  isTransferring,
  totals,
  useUpload,
  type QueueItem,
  type State,
  type UBook,
} from "./store";

const needsLook = (b: UBook) =>
  b.status === "review" &&
  !b.answered &&
  (!!b.existing || b.files.some((f) => f.orderGuessed));

const groupsOf = (s: State) => {
  const waiting = new Set(
    identifyItems(s)
      .filter((i) => i.file.outcome === "waiting")
      .map((i) => i.book.id),
  );
  const noMatch = (b: UBook) => b.files.some((f) => f.outcome === "nomatch");
  const added = s.books.filter((b) => b.status === "added");
  const left = (b: UBook) => !needsLook(b) && isLeftOut(b);
  const open = s.books.filter((b) => b.status !== "added" && !left(b));
  return [
    { title: "Needs a look", books: open.filter(needsLook) },
    {
      title: "Ready to add",
      books: open.filter((b) => !needsLook(b) && !isTransferring(b)),
    },
    {
      title: "Uploading",
      books: open.filter((b) => !needsLook(b) && isTransferring(b)),
    },
    { title: "To identify", books: added.filter((b) => waiting.has(b.id)) },
    {
      title: "No match found",
      books: added.filter((b) => !waiting.has(b.id) && noMatch(b)),
    },
    {
      title: "Finished",
      books: added.filter((b) => !waiting.has(b.id) && !noMatch(b)),
    },
    { title: "Left out", books: s.books.filter(left) },
  ].filter((g) => g.books.length > 0);
};

const Row = ({
  book,
  selected,
  onSelect,
}: {
  book: UBook;
  selected: boolean;
  onSelect: () => void;
}) => {
  const moving = included(book).filter((f) => f.progress < 1);
  const progress = moving.length
    ? (moving.reduce((n, f) => n + f.progress, 0) / moving.length) * 100
    : 100;
  return (
    <Button
      aria-current={selected ? "true" : undefined}
      className={cn(
        "flex w-full items-center gap-3 rounded-md px-2 py-1.5 text-left",
        selected ? "bg-accent" : "hover:bg-accent/50",
      )}
      onClick={onSelect}
      variant="unstyled"
    >
      <Cover book={book} className="w-7" />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm">{book.title}</span>
        <span className="block truncate text-xs text-muted-foreground">
          {included(book)
            .map((f) => f.type)
            .join(", ") || "Left out"}
          {book.status === "review" &&
            (book.target === "existing"
              ? " · Joins a book you have"
              : ` · ${book.library}`)}
        </span>
        {moving.length > 0 && (
          <Progress className="mt-1 h-1" value={progress} />
        )}
      </span>
      {book.status === "adding" && <Loader2 className="size-4 animate-spin" />}
    </Button>
  );
};

const Choice = ({
  title,
  options,
}: {
  title: string;
  options: { label: string; detail: string; on: boolean; pick: () => void }[];
}) => (
  <section className="mt-6">
    <h3 className="text-sm font-medium">{title}</h3>
    <div className="mt-2 grid gap-2 sm:grid-cols-2">
      {options.map((o) => (
        <Button
          aria-pressed={o.on}
          className={cn(
            "rounded-lg border-2 p-3 text-left text-sm",
            o.on
              ? "border-primary bg-primary/5"
              : "border-border hover:bg-muted/50",
          )}
          key={o.label}
          onClick={o.pick}
          variant="unstyled"
        >
          <span className="block font-medium">{o.label}</span>
          <span className="block text-xs text-muted-foreground">
            {o.detail}
          </span>
        </Button>
      ))}
    </div>
  </section>
);

const ReviewPane = ({ book }: { book: UBook }) => {
  const ex = book.existing;
  const dup = book.files.find((f) => f.duplicate);
  const settle = (patch: Partial<UBook>) =>
    actions.book(book.id, { ...patch, answered: true });
  return (
    <>
      {dup ? (
        <Choice
          options={[
            {
              label: "Leave it out",
              detail: `The exact same file is already in ${ex?.library}`,
              on: !!dup.excluded,
              pick: () => {
                actions.file(dup.id, { excluded: true });
                settle({});
              },
            },
            {
              label: "Add it anyway",
              detail: "You'd have two copies",
              on: !dup.excluded,
              pick: () => {
                actions.file(dup.id, { excluded: false });
                settle({});
              },
            },
          ]}
          title="You already have this file"
        />
      ) : (
        ex && (
          <Choice
            options={[
              {
                label: `Add to the one in ${ex.library}`,
                detail: `It has ${ex.files.join(" and ")}. ${ex.why}.`,
                on: book.target === "existing",
                pick: () => settle({ target: "existing" }),
              },
              {
                label: "Make a new book",
                detail: `Goes in ${book.library}`,
                on: book.target === "new",
                pick: () => settle({ target: "new" }),
              },
            ]}
            title="You already have a book like this"
          />
        )
      )}
      {ex?.joinable && book.target === "existing" && (
        <Choice
          options={[
            {
              label: "Keep it as its own audiobook",
              detail: "Two recordings side by side",
              on: !book.joinTracks,
              pick: () => setJoin(book, false),
            },
            {
              label: "Add as Tracks to the one you have",
              detail: ex.joinable.label,
              on: !!book.joinTracks,
              pick: () => setJoin(book, true),
            },
          ]}
          title="Is this part of that audiobook?"
        />
      )}
      <section className="mt-6">
        <h3 className="text-sm font-medium">
          {formatCount(book.files.length, "file")}
        </h3>
        <ul className="mt-2 divide-y rounded-lg border">
          {book.files.map((f) => (
            <li
              className={cn("px-3 py-2", f.excluded && "opacity-60")}
              key={f.id}
            >
              <div className="flex items-center gap-2">
                <TypeBadge type={f.type} />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm">{f.name}</p>
                  <p className="text-xs text-muted-foreground">
                    {[
                      size(f.mb),
                      trackSummary(f),
                      f.narrator && `Read by ${f.narrator}`,
                      f.supplement && "Supplement",
                      f.convertedFrom && `Converted from ${f.convertedFrom}`,
                      f.progress < 1 &&
                        `${Math.floor(f.progress * 100)}% uploaded`,
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </p>
                </div>
                {!f.supplement && book.files.length > 1 && (
                  <MetaToggle
                    label={`Metadata for ${f.name}`}
                    onChange={(meta) => actions.file(f.id, { meta })}
                    small
                    value={fileMeta(book, f)}
                  />
                )}
                <FileMenu book={book} file={f} />
              </div>
              {f.tracks && (
                <div className="mt-2">
                  {f.orderGuessed && (
                    <div className="mb-2 flex items-center gap-2 text-xs text-amber-600 dark:text-amber-400">
                      <span className="flex-1">
                        No track numbers, so this is file name order.
                      </span>
                      <Button
                        className="text-xs"
                        onClick={() => {
                          actions.file(f.id, { orderGuessed: false });
                        }}
                        variant="link"
                      >
                        It's right
                      </Button>
                    </div>
                  )}
                  <TrackList
                    onReorder={(next) => actions.reorder(f.id, next)}
                    tracks={f.tracks}
                  />
                </div>
              )}
            </li>
          ))}
        </ul>
      </section>
      <section className="mt-6 grid gap-6 sm:grid-cols-2">
        {book.target === "new" && (
          <div>
            <h3 className="mb-2 text-sm font-medium">Where it goes</h3>
            <DestSelect
              label={`Library for ${book.title}`}
              library={book.library}
              onChange={(library, path) =>
                actions.book(book.id, { library, path })
              }
              path={book.path}
            />
            <p className="mt-1.5 break-all font-mono text-xs text-muted-foreground">
              {book.path}/[{book.author}] {book.title}
            </p>
          </div>
        )}
        <div>
          <h3 className="mb-2 text-sm font-medium">Metadata</h3>
          <MetaToggle
            label={`Metadata for ${book.title}`}
            onChange={(meta) =>
              actions.book(book.id, {
                meta,
                files: book.files.map((f) => ({ ...f, meta: undefined })),
              })
            }
            value={book.files.some((f) => f.meta) ? null : book.meta}
          />
        </div>
      </section>
      <div className="mt-8 flex gap-2">
        <Button
          disabled={!isReady(book)}
          onClick={() => actions.add([book.id])}
        >
          {isTransferring(book) ? "Still uploading" : "Add to library"}
        </Button>
        <Button onClick={() => actions.removeBook(book.id)} variant="ghost">
          Remove
        </Button>
      </div>
    </>
  );
};

const IdentifyPane = ({ items }: { items: QueueItem[] }) => {
  const [fileId, setFileId] = useState<string>();
  const [picks, setPicks] = useState<Record<string, number>>({});
  const item =
    items.find((i) => i.file.id === fileId && i.file.outcome === "waiting") ??
    items.find((i) => i.file.outcome === "waiting");
  if (!item) return null;
  const { book, file } = item;
  const found = candidates(book, file);
  const pick = picks[file.id] ?? 0;
  return (
    <div className="mt-6">
      {items.length > 1 && (
        <div className="mb-4 flex gap-1 border-b">
          {items.map((i) => (
            <Button
              aria-pressed={i.file.id === file.id}
              className={cn(
                "-mb-px rounded-none border-b-2",
                i.file.id === file.id
                  ? "border-primary"
                  : "border-transparent text-muted-foreground",
              )}
              key={i.file.id}
              onClick={() => setFileId(i.file.id)}
              size="sm"
              variant="ghost"
            >
              {i.file.type}
              {i.file.outcome !== "waiting" && <AddedCheck />}
            </Button>
          ))}
        </div>
      )}
      {found.length === 0 ? (
        <p className="rounded-lg border px-4 py-8 text-center text-sm text-muted-foreground">
          No plugin found a match for "{book.title}".
        </p>
      ) : (
        <>
          <div className="flex gap-2 overflow-x-auto pb-2">
            {found.map((c, i) => (
              <Button
                aria-pressed={pick === i}
                className={cn(
                  "w-56 shrink-0 rounded-lg border-2 p-3 text-left text-sm",
                  pick === i ? "border-primary bg-primary/5" : "border-border",
                )}
                key={`${c.plugin}-${c.date}`}
                onClick={() => setPicks({ ...picks, [file.id]: i })}
                variant="unstyled"
              >
                <span className="flex items-start justify-between gap-2">
                  <span className="line-clamp-2 font-medium">{c.title}</span>
                  <ConfidenceBadge value={c.confidence} />
                </span>
                <span className="mt-1 block text-xs text-muted-foreground">
                  {c.publisher}, {c.date}
                </span>
                <span className="block text-xs text-muted-foreground">
                  {c.plugin}
                </span>
              </Button>
            ))}
          </div>
          <div className="mt-4 max-w-2xl">
            <CompareFields
              item={item}
              key={`${file.id}-${pick}`}
              match={found[pick]}
            />
          </div>
        </>
      )}
      <div className="sticky bottom-0 mt-4 flex flex-wrap gap-2 border-t bg-background py-3">
        <Button
          disabled={found.length === 0}
          onClick={() => actions.resolve(file.id, "identified")}
        >
          Save
        </Button>
        <Button
          onClick={() =>
            actions.resolve(file.id, file.noMatch ? "nomatch" : "auto")
          }
          variant="outline"
        >
          Fill in automatically
        </Button>
        <EditByHand item={item} onDone={() => undefined}>
          Edit by hand
        </EditByHand>
        <Button
          onClick={() => actions.resolve(file.id, "skipped")}
          variant="ghost"
        >
          Skip
        </Button>
      </div>
    </div>
  );
};

const Pane = ({ book, children }: { book: UBook; children?: ReactNode }) => {
  const state = useUpload();
  const items = identifyItems(state).filter((i) => i.book.id === book.id);
  const waiting = items.some((i) => i.file.outcome === "waiting");
  return (
    <div className="mx-auto max-w-3xl">
      {children}
      <div className="flex gap-4">
        <Cover book={book} className="w-20 self-start" />
        <div>
          <h2 className="text-xl font-semibold">{book.title}</h2>
          <p className="text-sm text-muted-foreground">{book.author}</p>
          {book.status === "added" && (
            <p className="mt-2 flex items-center gap-1.5 text-sm">
              <AddedCheck /> In {book.library}
            </p>
          )}
        </div>
      </div>
      {book.status !== "added" ? (
        <ReviewPane book={book} />
      ) : waiting ? (
        <IdentifyPane items={items} key={book.id} />
      ) : (
        <div className="mt-6">
          <ul className="divide-y rounded-lg border">
            {included(book)
              .filter((f) => f.outcome)
              .map((f) => (
                <li className="flex items-center gap-2 px-3 py-2" key={f.id}>
                  <TypeBadge type={f.type} />
                  <span className="min-w-0 flex-1 truncate text-sm">
                    {f.name}
                  </span>
                  <span className={cn("text-xs", OUTCOMES[f.outcome!].tone)}>
                    {OUTCOMES[f.outcome!].text}
                  </span>
                </li>
              ))}
          </ul>
          <Button className="mt-4" variant="outline">
            Open the book
          </Button>
        </div>
      )}
    </div>
  );
};

export const VariantB = () => {
  const state = useUpload();
  const [picked, setPicked] = useState<string>();
  const [showPane, setShowPane] = useState(false);
  const t = totals(state);
  const groups = groupsOf(state);
  const order = groups.flatMap((g) => g.books);
  const book = order.find((b) => b.id === picked) ?? order[0];
  // Books with an open question wait for its answer; the rest can go.
  const ready = state.books.filter((b) => isReady(b) && !needsLook(b));
  const open = state.books.filter(
    (b) => b.status === "review" && !isLeftOut(b),
  );
  const metas = new Set(open.map((b) => b.meta));
  const waiting = identifyItems(state).filter(
    (i) => i.file.outcome === "waiting",
  );

  if (state.scene === "start") {
    return (
      <div className="mx-auto max-w-3xl">
        <h1 className="mb-6 text-2xl font-semibold">Add books</h1>
        <DropZone />
      </div>
    );
  }
  return (
    <div className="-mx-4 -my-4 flex h-[calc(100vh-6.75rem)] flex-col md:-mx-6 md:-my-8">
      <header className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b px-4 py-3">
        <h1 className="text-lg font-semibold">Add books</h1>
        <div className="flex min-w-40 flex-1 items-center gap-3 text-xs text-muted-foreground">
          {t.left > 0 ? (
            <>
              <Progress className="h-1.5 max-w-48" value={t.percent} />
              {size(t.mb - t.done)} left to upload
            </>
          ) : (
            "Everything is uploaded"
          )}
        </div>
        {open.length > 0 && (
          <span className="flex items-center gap-2 text-xs text-muted-foreground">
            All metadata
            <MetaToggle
              label="Metadata for every book"
              onChange={actions.metaAll}
              small
              value={metas.size === 1 ? [...metas][0] : null}
            />
          </span>
        )}
        <Button size="sm" variant="outline">
          <Plus /> More files
        </Button>
        {ready.length > 0 && (
          <Button onClick={() => actions.add(ready.map((b) => b.id))} size="sm">
            Add {formatCount(ready.length, "ready book")}
          </Button>
        )}
        {ready.length === 0 && waiting.length > 0 && (
          <Button onClick={actions.autoRest} size="sm">
            Fill in {waiting.length} automatically
          </Button>
        )}
        {open.length === 0 && waiting.length === 0 && (
          <Button onClick={() => actions.scene("start")} size="sm">
            Done
          </Button>
        )}
      </header>
      <div className="flex min-h-0 flex-1">
        <nav
          aria-label="Books in this upload"
          className={cn(
            "w-full shrink-0 overflow-y-auto border-r p-2 md:block md:w-80",
            showPane && "hidden",
          )}
        >
          {groups.map((g) => (
            <section className="mb-4" key={g.title}>
              <h2 className="flex justify-between px-2 pb-1 text-xs font-medium text-muted-foreground">
                {g.title} <span>{g.books.length}</span>
              </h2>
              {g.books.map((b) => (
                <Row
                  book={b}
                  key={b.id}
                  onSelect={() => {
                    setPicked(b.id);
                    setShowPane(true);
                  }}
                  selected={b.id === book?.id}
                />
              ))}
            </section>
          ))}
          {state.problems.length > 0 && (
            <section>
              <h2 className="flex justify-between px-2 pb-1 text-xs font-medium text-muted-foreground">
                Can't be added <span>{state.problems.length}</span>
              </h2>
              {state.problems.map((p) => (
                <div className="px-2 py-1.5 text-xs" key={p.id}>
                  <p className="truncate text-sm">{p.name}</p>
                  <p className="text-muted-foreground">{p.reason}</p>
                </div>
              ))}
            </section>
          )}
        </nav>
        <div
          className={cn(
            "min-w-0 flex-1 overflow-y-auto p-4 pb-0 md:block md:p-6 md:pb-0",
            !showPane && "hidden",
          )}
        >
          {book && (
            <Pane book={book}>
              <Button
                className="mb-4 md:hidden"
                onClick={() => setShowPane(false)}
                size="sm"
                variant="ghost"
              >
                <ArrowLeft /> All books
              </Button>
            </Pane>
          )}
        </div>
      </div>
    </div>
  );
};
