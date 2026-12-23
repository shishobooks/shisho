// Throwaway prototype. Questions first, with review and Identify on the same page.
import { Check, Loader2, Paperclip, Upload } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Progress } from "@/components/ui/progress";
import { usePageTitle } from "@/hooks/usePageTitle";
import { cn } from "@/libraries/utils";
import { formatCount } from "@/utils/format";

import { Books } from "./c/Books";
import { Jacket } from "./c/Jacket";
import { Matches } from "./c/Matches";
import { PickBook } from "./c/PickBook";
import { Questions } from "./c/Questions";
import { OUTCOMES, size, TypeBadge } from "./shared";
import {
  actions,
  identifyItems,
  included,
  isLeftOut,
  isOpen,
  isReady,
  totals,
  useUpload,
  type Problem,
  type UBook,
} from "./store";

const scrollToSection = (id: string) =>
  requestAnimationFrame(() =>
    document.getElementById(id)?.scrollIntoView({
      behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches
        ? "auto"
        : "smooth",
      block: "start",
    }),
  );

const Start = () => {
  const [over, setOver] = useState(false);
  return (
    <div className="mx-auto max-w-5xl">
      <h1 className="mb-6 text-2xl font-semibold">Add books</h1>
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
          e.preventDefault();
          actions.start();
        }}
      >
        <Upload className="size-8 text-primary" />
        <h2 className="mt-4 text-lg font-semibold">
          Drop books or folders here
        </h2>
        <p className="mt-1 max-w-sm text-sm text-muted-foreground">
          Upload ebooks, comics or audiobooks. You can review the files before
          adding them to your library.
        </p>
        <div className="mt-5 flex flex-wrap justify-center gap-2">
          <Button onClick={actions.start}>Choose files</Button>
          <Button onClick={actions.start} variant="outline">
            Choose a folder
          </Button>
        </div>
      </div>
    </div>
  );
};

const Attach = ({
  problem,
  books,
  onAttach,
}: {
  problem: Problem;
  books: UBook[];
  onAttach: (bookId: string) => void;
}) => {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button onClick={() => setOpen(true)} size="sm" variant="outline">
        <Paperclip />
        Add as supplement
      </Button>
      <PickBook
        action="Add supplement"
        books={books}
        description={`Shisho can’t open ${problem.name}, but it can keep it with a book.`}
        onOpenChange={setOpen}
        onPick={(pick) => {
          const bookId = actions.attach(problem, pick);
          if (bookId) onAttach(bookId);
        }}
        open={open}
        title="Add as supplement"
      />
    </>
  );
};

const Discard = ({ added }: { added: boolean }) => {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button onClick={() => setOpen(true)} size="sm" variant="outline">
        Discard upload
      </Button>
      <ConfirmDialog
        confirmLabel="Discard upload"
        description={
          added
            ? "The files you haven’t added are deleted from the server. Books you’ve already added stay in your library."
            : "The files you’ve sent are deleted from the server. Nothing is added to your library."
        }
        onConfirm={() => {
          setOpen(false);
          actions.scene("start");
          window.scrollTo(0, 0);
        }}
        onOpenChange={setOpen}
        open={open}
        title="Discard this upload?"
      />
    </>
  );
};

const Finished = ({ books }: { books: UBook[] }) => (
  <section className="space-y-3">
    <h2 className="text-lg font-semibold">In your library</h2>
    <ul className="divide-y rounded-md border bg-card text-sm">
      {books.map((b) => (
        <li
          className="flex scroll-mt-44 flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5 md:px-4"
          id={b.id}
          key={b.id}
        >
          <Jacket book={b} className="w-7" />
          <div className="min-w-0 flex-1">
            <h3 className="font-medium">{b.title}</h3>
            <p className="text-xs text-muted-foreground">
              {b.target === "existing" ? b.existing?.library : b.library}
            </p>
          </div>
          <div className="grid basis-full gap-1 text-xs max-sm:pl-10 sm:w-56 sm:basis-auto">
            {included(b).map((f) => (
              <div
                className="grid grid-cols-[3rem_1fr] items-center gap-2"
                key={f.id}
              >
                <TypeBadge type={f.type} />
                {f.supplement ? (
                  <span className="text-muted-foreground">
                    {f.name} · Supplement
                  </span>
                ) : (
                  f.outcome && (
                    <span className={OUTCOMES[f.outcome].tone}>
                      {OUTCOMES[f.outcome].text}
                    </span>
                  )
                )}
              </div>
            ))}
          </div>
        </li>
      ))}
    </ul>
  </section>
);

export const VariantC = () => {
  usePageTitle("Add books");
  const state = useUpload();
  const [expanded, setExpanded] = useState("");
  const started = state.scene !== "start";
  useEffect(() => {
    if (!started) return;
    const over = (e: DragEvent) => e.preventDefault();
    const drop = (e: DragEvent) => {
      e.preventDefault();
      if (isOpen(state)) toast.info("Finish this upload before adding more.");
      else actions.start();
    };
    window.addEventListener("dragover", over);
    window.addEventListener("drop", drop);
    return () => {
      window.removeEventListener("dragover", over);
      window.removeEventListener("drop", drop);
    };
  }, [started, state]);
  if (!started) return <Start />;
  const t = totals(state);
  const pending = state.books.filter((b) => b.status === "review");
  const questions = pending.filter(
    (b) =>
      b.answer ||
      (!b.answered && (b.existing || b.files.some((f) => f.orderGuessed))),
  );
  const unanswered = questions.filter((b) => !b.answered);
  const leftOut = pending.filter(
    (b) => !unanswered.includes(b) && isLeftOut(b),
  );
  const books = state.books.filter(
    (b) => b.status !== "added" && !unanswered.includes(b) && !isLeftOut(b),
  );
  const ready = books.filter(isReady);
  const waiting = identifyItems(state).filter(
    (i) => i.file.outcome === "waiting",
  );
  const finished = state.books.filter(
    (b) => b.status === "added" && !waiting.some((i) => i.book === b),
  );
  const targets = state.books.filter(
    (b) => b.status !== "adding" && !isLeftOut(b),
  );
  const reviewing = books.length + unanswered.length > 0;
  const done = !reviewing && waiting.length === 0;
  const adding = books.filter((b) => b.status === "adding").length;

  return (
    <div className="mx-auto max-w-5xl space-y-6 wrap-anywhere [&_button]:scroll-mt-44 [&_button]:scroll-mb-14">
      <div className="flex items-start justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold">
            {done ? "Upload complete" : "Add books"}
          </h1>
          {done && (
            <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
              <span>{formatCount(finished.length, "book")} added</span>
              {leftOut.length > 0 && (
                <Button
                  onClick={() => scrollToSection("left-out")}
                  variant="link"
                >
                  {leftOut.length} left out
                </Button>
              )}
              {state.problems.length > 0 && (
                <Button
                  onClick={() => scrollToSection("problems")}
                  variant="link"
                >
                  {state.problems.length} couldn’t be added
                </Button>
              )}
            </div>
          )}
        </div>
        {done ? (
          <Button
            onClick={() => {
              actions.scene("start");
              window.scrollTo(0, 0);
            }}
          >
            Done
          </Button>
        ) : (
          reviewing &&
          !adding && <Discard added={finished.length + waiting.length > 0} />
        )}
      </div>

      {reviewing && (
        <div className="sticky top-[calc(var(--banner-height,0px)+3.5rem+1px)] z-20 flex items-center gap-3 rounded-md border bg-card p-3 shadow-sm md:top-[calc(var(--banner-height,0px)+4rem+1px)] md:p-4">
          <div className="min-w-0 grow space-y-2">
            {t.left > 0 ? (
              <>
                <div className="flex flex-wrap items-baseline justify-between gap-x-3">
                  <p className="text-sm font-medium">
                    Uploading {formatCount(t.left, "file")}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {size(t.mb - t.done)} left
                  </p>
                </div>
                <Progress
                  aria-label="Upload progress"
                  className="h-1.5"
                  value={t.percent}
                />
              </>
            ) : (
              <div className="flex flex-wrap items-center gap-2 text-sm font-medium">
                {adding > 0 ? (
                  <>
                    <Loader2 className="size-4 animate-spin" />
                    Adding {formatCount(adding, "book")}
                  </>
                ) : (
                  <>
                    <Check className="size-4 text-green-700 dark:text-green-400" />
                    All files uploaded
                  </>
                )}
              </div>
            )}
          </div>
          {!adding && (unanswered.length > 0 || ready.length > 0) && (
            <div className="flex shrink-0 flex-col-reverse items-center gap-1 sm:flex-row sm:gap-3">
              {unanswered.length > 0 ? (
                <Button
                  onClick={() => scrollToSection(unanswered[0].id)}
                  size="sm"
                  variant="ghost"
                >
                  {formatCount(unanswered.length, "question")} left
                </Button>
              ) : (
                waiting.length > 0 && (
                  <Button
                    onClick={() => scrollToSection("upload-matches")}
                    size="sm"
                    variant="ghost"
                  >
                    Review {formatCount(waiting.length, "file")}
                  </Button>
                )
              )}
              <Button
                disabled={unanswered.length > 0}
                onClick={() => {
                  actions.add(ready.map((b) => b.id));
                  window.scrollTo(0, 0);
                }}
              >
                {unanswered.length > 0
                  ? "Add books"
                  : `Add ${formatCount(ready.length, "book")}`}
              </Button>
            </div>
          )}
        </div>
      )}

      {reviewing && <Questions books={questions} />}
      {books.length > 0 && <Books books={books} expanded={expanded} />}
      {waiting.length > 0 && <Matches waiting={waiting} />}
      {finished.length > 0 && <Finished books={finished} />}
      {leftOut.length > 0 && (
        <section className="scroll-mt-44 space-y-3" id="left-out">
          <h2 className="font-semibold">Left out</h2>
          <ul className="divide-y rounded-md border bg-card text-sm">
            {leftOut.map((b) => (
              <li
                className="flex flex-wrap items-center gap-3 p-3 md:px-4"
                key={b.id}
              >
                <div className="min-w-0 grow">
                  <p className="font-medium">{b.title}</p>
                  <p className="text-xs text-muted-foreground">
                    Already in {b.existing?.library}
                  </p>
                </div>
                <Button
                  onClick={() => {
                    actions.book(b.id, {
                      answered: true,
                      answer: "Keep both copies",
                      files: b.files.map((f) => ({ ...f, excluded: false })),
                    });
                    scrollToSection(b.id);
                  }}
                  size="sm"
                  variant="outline"
                >
                  Add it anyway
                </Button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {state.problems.length > 0 && (
        <section className="scroll-mt-44 space-y-3" id="problems">
          <h2 className="font-semibold">Can’t be added</h2>
          <ul className="divide-y rounded-md border bg-card text-sm">
            {state.problems.map((p) => (
              <li
                className="flex flex-wrap items-center justify-between gap-3 p-3 md:px-4"
                key={p.id}
              >
                <div>
                  <p className="font-medium">{p.name}</p>
                  <p className="mt-0.5 text-xs text-muted-foreground">
                    {p.reason}
                  </p>
                </div>
                {p.unsupportedType && (
                  <Attach
                    books={targets}
                    onAttach={(bookId) => {
                      setExpanded(bookId);
                      const match = waiting.find((i) => i.book.id === bookId);
                      scrollToSection(
                        match ? match.file.id + "-match" : bookId,
                      );
                    }}
                    problem={p}
                  />
                )}
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
};
