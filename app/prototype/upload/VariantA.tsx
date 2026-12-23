// PROTOTYPE, throwaway. A: guided steps. One step on screen at a time, a card
// for each Book, and Identify one File at a time.
import { ArrowRight, ChevronDown, FastForward, Info, Plus } from "lucide-react";
import { useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { cn } from "@/libraries/utils";
import { formatCount } from "@/utils/format";

import {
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
  isAudio,
  isLeftOut,
  isReady,
  isTransferring,
  sameType,
  totals,
  useUpload,
  type Scene,
  type UBook,
  type UFile,
} from "./store";

const STEPS: [Scene, string][] = [
  ["start", "Choose files"],
  ["review", "Review"],
  ["metadata", "Metadata"],
  ["done", "Done"],
];

const Steps = ({ scene }: { scene: Scene }) => {
  const at = STEPS.findIndex(([s]) => s === scene);
  return (
    <ol className="mt-3 flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
      {STEPS.map(([key, label], i) => (
        <li
          aria-current={i === at ? "step" : undefined}
          className={cn(
            "flex items-center gap-2",
            i === at ? "font-medium" : "text-muted-foreground",
          )}
          key={key}
        >
          {i > 0 && <span className="h-px w-6 bg-border" />}
          <span
            className={cn(
              "flex size-5 items-center justify-center rounded-full text-xs",
              i <= at ? "bg-primary text-primary-foreground" : "bg-muted",
            )}
          >
            {i + 1}
          </span>
          {label}
        </li>
      ))}
    </ol>
  );
};

const Note = ({ children }: { children: React.ReactNode }) => (
  <div className="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-md bg-muted px-3 py-2 text-xs">
    <Info className="size-3.5 shrink-0 text-muted-foreground" />
    {children}
  </div>
);

const FileRow = ({ book, file }: { book: UBook; file: UFile }) => {
  const [open, setOpen] = useState(false);
  const multi = included(book).filter((f) => !f.supplement).length > 1;
  return (
    <li className={cn("py-2", file.excluded && "opacity-60")}>
      <div className="flex items-center gap-2">
        <TypeBadge type={file.type} />
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm">{file.name}</p>
          <p className="text-xs text-muted-foreground">
            {[
              size(file.mb),
              trackSummary(file),
              file.narrator && `Read by ${file.narrator}`,
              file.supplement && "Supplement",
              file.convertedFrom && `Converted from ${file.convertedFrom}`,
            ]
              .filter(Boolean)
              .join(" · ")}
          </p>
        </div>
        {file.progress < 1 && (
          <div className="flex w-32 items-center gap-2 text-xs tabular-nums text-muted-foreground">
            <Progress className="h-1.5" value={file.progress * 100} />
            {Math.floor(file.progress * 100)}%
          </div>
        )}
        {multi && !file.supplement && (
          <span className="hidden sm:block">
            <MetaToggle
              label={`Metadata for ${file.name}`}
              onChange={(meta) => actions.file(file.id, { meta })}
              small
              value={fileMeta(book, file)}
            />
          </span>
        )}
        {file.tracks && (
          <Button
            aria-expanded={open}
            onClick={() => setOpen(!open)}
            size="sm"
            variant="ghost"
          >
            Tracks
            <ChevronDown className={cn(open && "rotate-180")} />
          </Button>
        )}
        <FileMenu book={book} file={file} />
      </div>
      {file.orderGuessed && !open && (
        <p className="mt-1 text-xs text-amber-600 dark:text-amber-400">
          These Tracks have no track numbers, so they're in file name order.
          Check it before adding.
        </p>
      )}
      {open && file.tracks && (
        <div className="mt-2">
          <TrackList
            onReorder={(next) => actions.reorder(file.id, next)}
            tracks={file.tracks}
          />
        </div>
      )}
    </li>
  );
};

const BookCard = ({ book }: { book: UBook }) => {
  const ex = book.existing;
  const dup = book.files.find((f) => f.duplicate);
  const audio = book.files.find(isAudio);
  const same = book.files.find((f) => sameType(book, f));
  return (
    <li className="rounded-lg border bg-card">
      <div className="flex gap-4 p-4">
        <Cover book={book} className="w-14 self-start" />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div className="min-w-0">
              <h3 className="font-medium leading-tight">{book.title}</h3>
              <p className="text-sm text-muted-foreground">{book.author}</p>
            </div>
            {book.status === "adding" ? (
              <Badge variant="secondary">Adding</Badge>
            ) : (
              <div className="flex flex-wrap items-center gap-2">
                {book.target === "new" ? (
                  <DestSelect
                    label={`Library for ${book.title}`}
                    library={book.library}
                    onChange={(library, path) =>
                      actions.book(book.id, { library, path })
                    }
                    path={book.path}
                  />
                ) : (
                  <Badge variant="secondary">
                    Added to the book in {ex?.library}
                  </Badge>
                )}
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
            )}
          </div>
          <div className="mt-3 space-y-2">
            {dup ? (
              <Note>
                <span className="flex-1">
                  This exact file is already in {ex?.library}, so it's left out.
                </span>
                <Button
                  onClick={() =>
                    actions.file(dup.id, { excluded: !dup.excluded })
                  }
                  size="sm"
                  variant="link"
                >
                  {dup.excluded ? "Add it anyway" : "Leave it out"}
                </Button>
              </Note>
            ) : (
              ex && (
                <Note>
                  <span className="flex-1">
                    {book.target === "existing"
                      ? `Joins the book you already have in ${ex.library} (${ex.files.join(", ")}).`
                      : `You have this book in ${ex.library} (${ex.files.join(", ")}).`}{" "}
                    {same &&
                      !ex.joinable &&
                      `It already has an ${same.type}. Choose Identify myself to name this one.`}
                  </span>
                  <Button
                    onClick={() =>
                      actions.book(book.id, {
                        target: book.target === "existing" ? "new" : "existing",
                      })
                    }
                    size="sm"
                    variant="link"
                  >
                    {book.target === "existing"
                      ? "Make a new book"
                      : "Add it there"}
                  </Button>
                </Note>
              )
            )}
            {ex?.joinable && audio && book.target === "existing" && (
              <Note>
                <span className="flex-1">
                  {book.joinTracks
                    ? "Joins the audiobook you have. Open Tracks to check the order."
                    : `Becomes a separate audiobook beside the ${ex.joinable.label}.`}
                </span>
                <Button
                  onClick={() => setJoin(book, !book.joinTracks)}
                  size="sm"
                  variant="link"
                >
                  {book.joinTracks
                    ? "Keep it separate"
                    : "Add as Tracks to that audiobook"}
                </Button>
              </Note>
            )}
          </div>
          <ul className="mt-2 divide-y">
            {book.files.map((f) => (
              <FileRow book={book} file={f} key={f.id} />
            ))}
          </ul>
        </div>
      </div>
    </li>
  );
};

const Review = () => {
  const state = useUpload();
  const t = totals(state);
  const review = state.books.filter((b) => b.status !== "added");
  const ready = review.filter(isReady);
  const metas = new Set(review.map((b) => b.meta));
  const dests = new Set(
    review.filter((b) => b.target === "new").map((b) => b.library + b.path),
  );
  const first = review.find((b) => b.target === "new");
  const added = state.books.length - review.length;
  return (
    <>
      <div className="mt-6 flex flex-wrap items-center gap-x-6 gap-y-3 rounded-lg border p-4">
        <span className="text-sm font-medium">For every book</span>
        <span className="flex items-center gap-2 text-xs text-muted-foreground">
          Add to
          <DestSelect
            label="Library for every new book"
            library={dests.size === 1 ? (first?.library ?? "") : ""}
            onChange={actions.destAll}
            path={dests.size === 1 ? (first?.path ?? "") : ""}
          />
        </span>
        <span className="flex items-center gap-2 text-xs text-muted-foreground">
          Metadata
          <MetaToggle
            label="Metadata for every book"
            onChange={actions.metaAll}
            value={metas.size === 1 ? [...metas][0] : null}
          />
        </span>
      </div>
      <ul className="mt-4 space-y-3">
        {review.map((b) => (
          <BookCard book={b} key={b.id} />
        ))}
      </ul>
      {state.problems.length > 0 && (
        <section className="mt-8">
          <h2 className="text-lg font-semibold">Can't be added</h2>
          <ul className="mt-2 divide-y rounded-lg border">
            {state.problems.map((p) => (
              <li className="px-4 py-3 text-sm" key={p.id}>
                {p.name}
                <p className="text-xs text-muted-foreground">{p.reason}</p>
              </li>
            ))}
          </ul>
        </section>
      )}
      <div className="sticky bottom-11 z-10 mt-6 flex flex-wrap items-center gap-3 border-t bg-background py-3">
        <div className="min-w-48 flex-1">
          <p className="text-sm">
            {formatCount(ready.length, "book")} ready
            {t.left > 0 &&
              `, ${formatCount(t.left, "file")} still uploading (${size(t.mb - t.done)} left)`}
            {added > 0 && `, ${added} added`}
          </p>
          {t.left > 0 && (
            <Progress className="mt-1.5 h-1.5 max-w-sm" value={t.percent} />
          )}
        </div>
        <Button variant="outline">
          <Plus /> More files
        </Button>
        {added > 0 && (
          <Button
            onClick={() => actions.setScene("metadata")}
            variant="outline"
          >
            Go to metadata
          </Button>
        )}
        <Button
          disabled={ready.length === 0}
          onClick={() => {
            const waits = review.some(isTransferring);
            actions.add(ready.map((b) => b.id));
            if (!waits)
              setTimeout(
                () => actions.setScene("metadata"),
                900 + ready.length * 180,
              );
          }}
        >
          Add {formatCount(ready.length, "book")}
        </Button>
      </div>
    </>
  );
};

const Metadata = () => {
  const state = useUpload();
  const items = identifyItems(state);
  const at = items.findIndex((i) => i.file.outcome === "waiting");
  const item = items[at];
  const [picks, setPicks] = useState<Record<string, number>>({});
  if (!item) {
    return (
      <div className="mt-10 text-center">
        <h2 className="text-lg font-semibold">That's every file</h2>
        <Button className="mt-4" onClick={() => actions.setScene("done")}>
          See what was added
        </Button>
      </div>
    );
  }
  const { book, file, bookSet } = item;
  const found = candidates(book, file);
  const pick = picks[file.id] ?? 0;
  return (
    <div className="mt-6">
      <div className="flex flex-wrap items-center gap-4">
        <Cover book={book} className="w-12" />
        <div className="min-w-0 flex-1">
          <p className="text-xs text-muted-foreground">
            File {at + 1} of {items.length}
          </p>
          <h2 className="text-xl font-semibold">{book.title}</h2>
          <p className="flex items-center gap-2 text-sm text-muted-foreground">
            <TypeBadge type={file.type} /> {file.name}
          </p>
        </div>
        <Button onClick={actions.autoRest} size="sm" variant="ghost">
          <FastForward /> Fill in the rest automatically
        </Button>
      </div>
      <Progress className="mt-4 h-1" value={(at / items.length) * 100} />
      {found.length === 0 ? (
        <div className="mt-6 rounded-lg border px-6 py-12 text-center">
          <h3 className="font-medium">No plugin found a match</h3>
          <p className="mt-1 text-sm text-muted-foreground">
            Searched for "{book.title}". Try another title, or edit it by hand.
          </p>
          <div className="mt-4 flex justify-center gap-2">
            <Button size="sm" variant="outline">
              Change the search
            </Button>
            <EditByHand item={item} onDone={() => undefined}>
              Edit by hand
            </EditByHand>
          </div>
        </div>
      ) : (
        <div className="mt-6 grid gap-8 lg:grid-cols-2">
          <section>
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-medium">Which one is it?</h3>
              <Button size="sm" variant="link">
                Change the search
              </Button>
            </div>
            <div className="mt-2 space-y-2">
              {found.map((c, i) => (
                <Button
                  aria-pressed={pick === i}
                  className={cn(
                    "flex w-full gap-3 rounded-lg border-2 p-3 text-left hover:bg-muted/50",
                    pick === i
                      ? "border-primary bg-primary/5"
                      : "border-border",
                  )}
                  key={`${c.plugin}-${c.date}`}
                  onClick={() => setPicks({ ...picks, [file.id]: i })}
                  variant="unstyled"
                >
                  <Cover book={book} className="w-10" square={isAudio(file)} />
                  <span className="min-w-0 flex-1 text-sm">
                    <span className="block font-medium">{c.title}</span>
                    <span className="block text-xs text-muted-foreground">
                      {[c.authors, c.narrator && `Read by ${c.narrator}`]
                        .filter(Boolean)
                        .join(" · ")}
                    </span>
                    <span className="block text-xs text-muted-foreground">
                      {c.publisher} · {c.date} · {c.plugin}
                    </span>
                  </span>
                  <ConfidenceBadge value={c.confidence} />
                </Button>
              ))}
            </div>
          </section>
          <section>
            <h3 className="mb-2 text-sm font-medium">What will change</h3>
            <CompareFields
              item={{ book, file, bookSet }}
              key={`${file.id}-${pick}`}
              match={found[pick]}
            />
          </section>
        </div>
      )}
      <div className="sticky bottom-11 z-10 mt-6 flex flex-wrap items-center gap-2 border-t bg-background py-3">
        <Button
          onClick={() => actions.resolve(file.id, "skipped")}
          size="sm"
          variant="ghost"
        >
          Skip
        </Button>
        <Button
          onClick={() =>
            actions.resolve(file.id, file.noMatch ? "nomatch" : "auto")
          }
          size="sm"
          variant="outline"
        >
          Fill in automatically
        </Button>
        <EditByHand item={item} onDone={() => undefined}>
          Edit by hand
        </EditByHand>
        <div className="flex-1" />
        <Button
          disabled={found.length === 0}
          onClick={() => actions.resolve(file.id, "identified")}
        >
          Save and continue <ArrowRight />
        </Button>
      </div>
    </div>
  );
};

const Done = () => {
  const { books } = useUpload();
  const added = books.filter((b) => b.status === "added");
  const left = books.filter(isLeftOut);
  const later = books.filter((b) => b.status !== "added" && !isLeftOut(b));
  return (
    <div className="mt-6">
      <h2 className="text-xl font-semibold">
        {formatCount(added.length, "book")} added
      </h2>
      {left.length > 0 && (
        <p className="mt-1 text-sm text-muted-foreground">
          {formatCount(left.length, "book")} you left out:{" "}
          {left.map((b) => b.title).join(", ")}.
        </p>
      )}
      {later.length > 0 && (
        <p className="mt-1 flex items-center gap-2 text-sm text-muted-foreground">
          {formatCount(later.length, "book")} still in review.
          <Button onClick={() => actions.setScene("review")} variant="link">
            Go back to them
          </Button>
        </p>
      )}
      <ul className="mt-4 grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {added.map((b) => (
          <li className="flex gap-3 rounded-lg border p-3" key={b.id}>
            <Cover book={b} className="w-12 self-start" />
            <div className="min-w-0 text-sm">
              <Button className="whitespace-normal text-left" variant="link">
                {b.title}
              </Button>
              <p className="text-xs text-muted-foreground">
                {b.existing && b.target === "existing"
                  ? "Added to a book you had"
                  : `New in ${b.library}`}
              </p>
              {included(b)
                .filter((f) => f.outcome)
                .map((f) => (
                  <p
                    className="mt-1 flex items-center gap-1.5 text-xs"
                    key={f.id}
                  >
                    <TypeBadge type={f.type} />
                    <span className={OUTCOMES[f.outcome!].tone}>
                      {OUTCOMES[f.outcome!].text}
                    </span>
                    {f.outcome === "nomatch" && (
                      <Button className="text-xs" variant="link">
                        Edit
                      </Button>
                    )}
                  </p>
                ))}
            </div>
          </li>
        ))}
      </ul>
      <div className="mt-6 flex gap-2">
        <Button onClick={() => actions.scene("start")}>Done</Button>
        <Button onClick={() => actions.scene("start")} variant="outline">
          Add more books
        </Button>
      </div>
    </div>
  );
};

export const VariantA = () => {
  const { scene } = useUpload();
  return (
    <div className="mx-auto max-w-5xl">
      <h1 className="text-2xl font-semibold">Add books</h1>
      <Steps scene={scene} />
      {scene === "start" && (
        <div className="mt-6">
          <DropZone />
        </div>
      )}
      {scene === "review" && <Review />}
      {scene === "metadata" && <Metadata />}
      {scene === "done" && <Done />}
    </div>
  );
};
