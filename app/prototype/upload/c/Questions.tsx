import { Check, ChevronDown, ChevronRight, Paperclip } from "lucide-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { cn } from "@/libraries/utils";
import { formatCount } from "@/utils/format";

import { setJoin, TrackList, TypeBadge } from "../shared";
import { actions, type UBook } from "../store";
import { Jacket } from "./Jacket";

const Question = ({ book, inline }: { book: UBook; inline?: boolean }) => {
  const [showTracks, setShowTracks] = useState(false);
  const existing = book.existing;
  const file =
    book.files.find((f) => f.orderGuessed || f.duplicate) ??
    book.files.find((f) => !f.supplement);
  if (!file) return null;
  const answer = (label: string, patch: Partial<UBook> = {}) =>
    actions.book(book.id, { ...patch, answered: true, answer: label });
  const join = () =>
    answer(`Add to the book in ${existing?.library}`, { target: "existing" });
  const separate = () => answer("Create a new book", { target: "new" });
  const duplicate = (excluded: boolean) => {
    actions.file(file.id, { excluded });
    answer(excluded ? "Leave out the duplicate" : "Keep both copies");
  };

  let prompt: string;
  let choices: [string, () => void][];
  if (file.duplicate) {
    prompt = `This exact ${file.type} is already in ${existing?.library}. Keep another copy?`;
    choices = [
      ["Leave it out", () => duplicate(true)],
      ["Add it anyway", () => duplicate(false)],
    ];
  } else if (existing?.joinable && file.tracks) {
    prompt = `Do the ${formatCount(file.tracks.length, "MP3")} from CD3 belong to the audiobook narrated by ${file.narrator}?`;
    choices = [
      [
        "Add as Tracks",
        () => {
          setJoin(book, true);
          answer("Add CD3 to the audiobook", { target: "existing" });
        },
      ],
      [
        "New recording",
        () => answer("Add a separate recording", { target: "existing" }),
      ],
      ["New book", separate],
    ];
  } else if (existing && existing.library !== book.library) {
    prompt = `You have this book in ${existing.library}. Add the ${file.type} there or create a new book in ${book.library}?`;
    choices = [
      [`Add to ${existing.library}`, join],
      [`New book in ${book.library}`, separate],
    ];
  } else if (existing) {
    prompt = `You have an ${existing.files.join(" and an ")} in ${existing.library}. Add a second ${file.type} to that book?`;
    choices = [
      ["Add to existing book", join],
      ["New book", separate],
    ];
  } else {
    prompt = "No Track numbers found. Is the order by file name correct?";
    choices = [["Confirm order", () => answer("Track order confirmed")]];
  }

  if (book.answered) {
    return (
      <li
        className={cn(
          "flex items-center gap-3 px-3 py-2 text-sm md:px-4",
          inline && "rounded-md border",
        )}
      >
        <Check className="size-4 shrink-0 text-green-700 dark:text-green-400" />
        <div className="flex min-w-0 grow flex-col gap-x-2 sm:flex-row sm:flex-wrap sm:items-baseline">
          <span className="font-medium">{book.title}</span>
          <span className="text-xs text-muted-foreground">{book.answer}</span>
        </div>
        <Button
          onClick={() => {
            if (book.joinTracks) setJoin(book, false);
            actions.book(book.id, { answered: false, answer: undefined });
            requestAnimationFrame(() =>
              document
                .getElementById(book.id)
                ?.scrollIntoView({ block: "nearest" }),
            );
          }}
          size="sm"
          variant="ghost"
        >
          Change<span className="sr-only"> answer for {book.title}</span>
        </Button>
      </li>
    );
  }
  const tracks = !existing && file.tracks;
  return (
    <li
      className="grid scroll-mt-44 grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-3 rounded-md border bg-card p-3 text-sm md:gap-x-4 md:p-4"
      id={book.id}
    >
      <Jacket book={book} className="w-10 self-start sm:row-span-2 sm:w-12" />
      <div>
        <h3 className="flex flex-wrap items-center gap-x-2 gap-y-1 font-semibold">
          {book.title} <TypeBadge type={file.type} />
        </h3>
        <p className="mt-1 text-muted-foreground">{prompt}</p>
        {book.files
          .filter((f) => f.supplement)
          .map((f) => (
            <p className="mt-1 flex items-center gap-1 text-xs" key={f.id}>
              <Paperclip className="size-3" />
              {f.name}
            </p>
          ))}
      </div>
      <div className="col-span-2 flex flex-wrap items-center gap-2 sm:col-span-1">
        {tracks && (
          <Button
            aria-expanded={showTracks}
            onClick={() => setShowTracks(!showTracks)}
            size="sm"
            variant="outline"
          >
            <ChevronRight className={cn(showTracks && "rotate-90")} />
            {showTracks ? "Hide" : "Review"}{" "}
            {formatCount(tracks.length, "Track")}
          </Button>
        )}
        {choices.map(([label, run], i) => (
          <Button
            key={label}
            onClick={run}
            size="sm"
            variant={i === 0 ? "secondary" : "outline"}
          >
            {label}
          </Button>
        ))}
      </div>
      {tracks && showTracks && (
        <div className="col-span-2 space-y-2 sm:col-span-1 sm:col-start-2">
          <p className="text-xs text-muted-foreground">
            Drag Tracks or use the arrows to change the order.
          </p>
          <TrackList
            onReorder={(next) => actions.file(file.id, { tracks: next })}
            tracks={tracks}
          />
        </div>
      )}
    </li>
  );
};

export const Questions = ({ books }: { books: UBook[] }) => {
  const [review, setReview] = useState(false);
  const answered = books.filter((b) => b.answered);
  const pending = books.filter((b) => !b.answered);
  if (!books.length) return null;
  return (
    <section className="space-y-3">
      {pending.length > 0 && (
        <>
          <div>
            <h2 className="text-xl font-semibold">
              {formatCount(pending.length, "question")} for you
            </h2>
            <p className="mt-1 text-sm text-muted-foreground">
              Shisho needs your answers before it can add these books.
            </p>
          </div>
          <ul className="space-y-3">
            {books.map((b) => (
              <Question book={b} inline key={b.id} />
            ))}
          </ul>
        </>
      )}
      {!pending.length && (
        <div className="rounded-md border bg-card">
          <Button
            aria-expanded={review}
            className="flex w-full items-center gap-2 rounded-md px-3 py-3 text-sm font-medium hover:bg-muted md:px-4"
            onClick={() => setReview(!review)}
            variant="unstyled"
          >
            <Check className="size-4 text-green-700 dark:text-green-400" />
            {formatCount(answered.length, "question")} answered
            <span className="ml-auto text-xs text-muted-foreground">
              {review ? "Hide answers" : "Review answers"}
            </span>
            <ChevronDown className={cn("size-4", review && "rotate-180")} />
          </Button>
          {review && (
            <ul className="divide-y border-t">
              {answered.map((b) => (
                <Question book={b} key={b.id} />
              ))}
            </ul>
          )}
        </div>
      )}
    </section>
  );
};
