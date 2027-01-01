// What Shisho asks before it adds an Upload's Books: whether an exact copy
// of a library's file is added, whether a Book is one a library has, and
// for an audiobook, whether its Tracks join the library Book's audiobook
// and, when nothing numbers them, whether they're in the right order. An
// answered question shrinks to one line, which can be changed until its
// Book is added.
import { Check } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";

import {
  TrackOrderList,
  type TrackOrderRow,
} from "@/components/library/TrackOrderList";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { PickBookDialog } from "@/components/uploads/PickBookDialog";
import {
  addedType,
  audiobookFiles,
  audiobookOf,
  audiobookTitle,
  fileTrackRow,
  includedFiles,
  isLibraryTrackRow,
  joinRows,
  keepOwnOrder,
  keySlot,
  libraryBook,
  shownAsFile,
  trackName,
  trackNames,
  type Question,
} from "@/components/uploads/uploadReview";
import {
  useAnswerUploadAudiobook,
  useAnswerUploadBook,
  useAnswerUploadCopy,
  useOrderUploadAudiobook,
} from "@/hooks/queries/uploads";
import { useCan } from "@/hooks/useCan";
import { toastRequestError } from "@/libraries/api";
import type {
  AudiobookAnswer,
  UploadLibraryBook,
  UploadResponse,
} from "@/types";
import { fileTypeLabel, formatCount, formatList } from "@/utils/format";
import { ROUTE_PERMISSIONS } from "@/utils/permissions";

const BookLink = ({ book }: { book: UploadLibraryBook }) => {
  const canReadBooks = useCan(ROUTE_PERMISSIONS.libraryBooks);
  return canReadBooks ? (
    <Link
      className="font-medium text-foreground hover:underline"
      rel="noreferrer"
      target="_blank"
      to={`/libraries/${book.library_id}/books/${book.id}`}
    >
      {book.title}
    </Link>
  ) : (
    <span className="font-medium text-foreground">{book.title}</span>
  );
};

const QuestionRow = ({
  id,
  title,
  types,
  prompt,
  choices,
  answered,
  pending,
  children,
}: {
  id: string;
  title: string;
  types: (string | null)[];
  prompt: React.ReactNode;
  choices: { label: string; chosen: boolean; run: () => void }[];
  /** What the answer does, null while unanswered. */
  answered: string | null;
  pending: boolean;
  /** Shown between the prompt and the choices, such as Tracks to order. */
  children?: React.ReactNode;
}) => {
  const [changing, setChanging] = useState(false);
  if (answered !== null && !changing) {
    return (
      <li
        className="flex scroll-mt-44 items-center gap-3 px-3 py-2 text-sm md:px-4"
        id={id}
      >
        <Check
          aria-hidden="true"
          className="size-4 shrink-0 text-green-700 dark:text-green-400"
        />
        <div className="flex min-w-0 grow flex-col gap-x-2 sm:flex-row sm:flex-wrap sm:items-baseline">
          <span className="font-medium wrap-anywhere">{title}</span>
          <span className="text-xs text-muted-foreground">{answered}</span>
        </div>
        <Button
          aria-label={`Change answer for ${title}`}
          onClick={() => setChanging(true)}
          size="sm"
          variant="ghost"
        >
          Change
        </Button>
      </li>
    );
  }
  return (
    <li
      className="flex scroll-mt-44 flex-col gap-3 px-3 py-3 text-sm md:px-4"
      id={id}
    >
      <div>
        <h3 className="flex flex-wrap items-center gap-x-2 gap-y-1 font-semibold wrap-anywhere">
          {title}
          {types.map((type) => (
            <Badge
              className="font-mono text-[10px]"
              key={type ?? ""}
              variant="outline"
            >
              {type ? fileTypeLabel(type) : "?"}
            </Badge>
          ))}
        </h3>
        <p className="mt-1 text-muted-foreground">{prompt}</p>
      </div>
      {children}
      <div className="flex flex-wrap items-center gap-2">
        {choices.map((c, i) => (
          <Button
            aria-pressed={answered !== null ? c.chosen : undefined}
            disabled={pending}
            key={c.label}
            onClick={() => {
              setChanging(false);
              c.run();
            }}
            size="sm"
            variant={i === 0 ? "secondary" : "outline"}
          >
            {c.label}
          </Button>
        ))}
        {changing && (
          <Button onClick={() => setChanging(false)} size="sm" variant="ghost">
            Cancel
          </Button>
        )}
      </div>
    </li>
  );
};

const CopyQuestion = ({
  question,
  upload,
}: {
  question: Extract<Question, { kind: "copy" }>;
  upload: UploadResponse;
}) => {
  const answer = useAnswerUploadCopy();
  const { file } = question;
  const copyOf = libraryBook(upload, file.copy_of_book_id);
  // Asked once for an audiobook, every Track of which is a copy.
  const audiobook = audiobookOf(upload, file.id);
  const tracks = audiobook ? audiobook.file_ids.length : 1;
  const wholeAudiobook = tracks > 1;
  const run = (value: "leave_out" | "add") => () =>
    answer.mutate(
      { fileId: file.id, answer: value },
      { onError: (err) => toastRequestError(err, "Failed to save the answer") },
    );
  return (
    <QuestionRow
      answered={
        file.copy_answer === "leave_out"
          ? "Leaving it out"
          : file.copy_answer === "add"
            ? "Adding it anyway"
            : null
      }
      choices={[
        {
          label: "Leave it out",
          chosen: file.copy_answer === "leave_out",
          run: run("leave_out"),
        },
        {
          label: "Add it anyway",
          chosen: file.copy_answer === "add",
          run: run("add"),
        },
      ]}
      id={question.id}
      pending={answer.isPending}
      prompt={
        <>
          {file.converted_name
            ? // A name it keeps says nothing, as a .cbz that was a RAR.
              file.converted_name === file.name
              ? `The ${fileTypeLabel(file.converted_from ?? file.file_type ?? "")} file it was converted from is`
              : `${file.name}, which it was converted from, is`
            : wholeAudiobook
              ? "Every Track of this audiobook is"
              : audiobook && !shownAsFile(audiobook, tracks)
                ? "This Track is"
                : "This exact file is"}{" "}
          {copyOf ? (
            <>
              already in {copyOf.library_name}, in <BookLink book={copyOf} />.
            </>
          ) : (
            "already in one of your libraries."
          )}{" "}
          Add another copy?
        </>
      }
      // Named by the Track it's asked of, which a Leave it out keeps.
      title={
        audiobook
          ? audiobookTitle(trackName(upload, file), tracks)
          : (file.converted_name ?? file.name)
      }
      types={[addedType(file)]}
    />
  );
};

// " with 2 EPUBs and PDF": each type once, with how many there are.
const typesText = (book: UploadLibraryBook) => {
  const counts = new Map<string, number>();
  for (const type of book.file_types) {
    counts.set(type, (counts.get(type) ?? 0) + 1);
  }
  const parts = [...counts].map(([type, n]) =>
    n > 1 ? formatCount(n, fileTypeLabel(type)) : fileTypeLabel(type),
  );
  return parts.length > 0 ? ` with ${formatList(parts)}` : "";
};

const BookQuestion = ({
  question,
  upload,
  libraryName,
}: {
  question: Extract<Question, { kind: "book" }>;
  upload: UploadResponse;
  libraryName: (id: number | null) => string | undefined;
}) => {
  const answer = useAnswerUploadBook();
  const canReadBooks = useCan(ROUTE_PERMISSIONS.libraryBooks);
  const [picking, setPicking] = useState(false);
  const { book } = question;
  const match = libraryBook(upload, book.match_book_id);
  // Another Book than the one asked about, when the user chose one.
  const other =
    book.answer === "existing" &&
    book.target_book_id !== null &&
    book.target_book_id !== book.match_book_id
      ? libraryBook(upload, book.target_book_id)
      : undefined;
  const here = libraryName(book.library_id) ?? "this library";
  // Not a copy still to be answered, which may yet be left out, nor the
  // rest of an audiobook it asks for, unless every file is one.
  const included = includedFiles(upload, book.id);
  const asked = new Set(
    upload.files
      .filter((f) => f.asking_copy)
      .flatMap((f) => audiobookOf(upload, f.id)?.file_ids ?? [f.id]),
  );
  const decided = included.filter((f) => !asked.has(f.id));
  const files = decided.length > 0 ? decided : included;
  const types = [...new Set(files.map(addedType))];
  const save = (value: "existing" | "new", otherBookId?: number) =>
    answer.mutate(
      {
        bookId: book.id,
        answer: value,
        // A book question is always about a match.
        matchBookId: book.match_book_id ?? 0,
        otherBookId,
      },
      { onError: (err) => toastRequestError(err, "Failed to save the answer") },
    );
  const run = (value: "existing" | "new") => () => save(value);
  const elsewhere = book.question === "other_library";
  const there = match?.library_name ?? "a library";
  const answered = other
    ? `Adding to ${other.title} in ${other.library_name}`
    : book.answer === "existing"
      ? `Adding to the book in ${there}`
      : book.answer === "new"
        ? elsewhere
          ? `Making a new book in ${here}`
          : "Making a new book"
        : null;
  const theseFiles =
    files.length === 1
      ? "this file"
      : `these ${formatCount(files.length, "file")}`;
  return (
    <>
      <QuestionRow
        answered={book.asking ? null : answered}
        choices={[
          {
            label: elsewhere ? "Add to it there" : "Add to that book",
            chosen: book.answer === "existing" && !other,
            run: run("existing"),
          },
          {
            label: elsewhere ? "Make a new book here" : "Make a new book",
            chosen: book.answer === "new",
            run: run("new"),
          },
          // Only a user who can see the library's Books can pick one.
          ...(canReadBooks
            ? [
                {
                  label: "Another book…",
                  chosen: !!other,
                  run: () => setPicking(true),
                },
              ]
            : []),
        ]}
        id={question.id}
        pending={answer.isPending}
        prompt={
          match ? (
            elsewhere ? (
              <>
                You have <BookLink book={match} /> in {there}
                {typesText(match)}. Add {theseFiles} to it there, or make a new
                book in {here}?
              </>
            ) : (
              <>
                {there} has <BookLink book={match} />
                {typesText(match)}. Add {theseFiles} to that book?
              </>
            )
          ) : (
            "A library has this book. Add these files to it?"
          )
        }
        title={book.title}
        types={types}
      />
      {picking && (
        <PickBookDialog
          action="Add to this book"
          books={[]}
          description={`Choose the book in your libraries to add ${theseFiles} to.`}
          excludeBookId={book.match_book_id ?? undefined}
          onOpenChange={setPicking}
          onPick={(picked) => {
            if ("bookId" in picked) save("existing", picked.bookId);
          }}
          open={picking}
          title="Add to another book"
        />
      )}
    </>
  );
};

// The rows as the server has them now, in the order the user put them
// until the server's order changes, as when a Track arrives or another
// answer saves.
const useRows = (rows: TrackOrderRow[]) => {
  const key = rows.map((r) => r.key).join(",");
  const [state, setState] = useState({ key, order: rows.map((r) => r.key) });
  if (state.key !== key) setState({ key, order: rows.map((r) => r.key) });
  const byKey = new Map(rows.map((r) => [r.key, r]));
  const ordered =
    state.key === key ? state.order.flatMap((k) => byKey.get(k) ?? []) : rows;
  const setOrdered = (next: TrackOrderRow[]) =>
    setState({ key, order: next.map((r) => r.key) });
  return [ordered, setOrdered] as const;
};

const OrderQuestion = ({
  question,
  upload,
}: {
  question: Extract<Question, { kind: "order" }>;
  upload: UploadResponse;
}) => {
  const order = useOrderUploadAudiobook();
  const { audiobook, book } = question;
  const files = audiobookFiles(upload, audiobook);
  const names = trackNames(upload, files);
  const [rows, setRows] = useRows(
    files.map((f, i) => fileTrackRow(f, names[i])),
  );
  return (
    <QuestionRow
      answered={audiobook.asking_order ? null : "Order checked"}
      choices={[
        {
          label: "This order is right",
          chosen: !audiobook.asking_order,
          run: () =>
            order.mutate(
              {
                audiobookId: audiobook.id,
                fileIds: rows.map((r) => Number(r.key.slice("file:".length))),
              },
              {
                onError: (err) =>
                  toastRequestError(err, "Failed to save the order"),
              },
            ),
        },
      ]}
      id={question.id}
      pending={order.isPending}
      prompt={`Neither the tags nor the names of these ${formatCount(files.length, "file")} say what order they play in. Put them in order.`}
      title={book.title}
      types={[audiobook.file_type]}
    >
      <TrackOrderList
        disabled={order.isPending}
        onReorder={setRows}
        rows={rows}
      />
    </QuestionRow>
  );
};

const JoinQuestion = ({
  question,
  upload,
}: {
  question: Extract<Question, { kind: "join" }>;
  upload: UploadResponse;
}) => {
  const answer = useAnswerUploadAudiobook();
  const { audiobook, book } = question;
  const join = audiobook.join;
  const [rows, setRows] = useRows(joinRows(upload, audiobook));
  if (!join) return null;
  // The File's own Tracks, in the order they play.
  const own = joinRows(upload, audiobook).filter(isLibraryTrackRow);
  const match = libraryBook(upload, join.book_id);
  const files = audiobookFiles(upload, audiobook);
  const type = fileTypeLabel(join.file_type);
  const save = (value: AudiobookAnswer) => () =>
    answer.mutate(
      {
        audiobookId: audiobook.id,
        answer: value,
        joinFileId: join.id,
        ...(value === "tracks"
          ? { order: rows.map((r) => keySlot(r.key)) }
          : {}),
      },
      { onError: (err) => toastRequestError(err, "Failed to save the answer") },
    );
  const chosen = book.answer === "new" ? "new" : audiobook.answer;
  const narrated =
    join.narrators.length > 0
      ? `, narrated by ${formatList(join.narrators)}`
      : "";
  return (
    <QuestionRow
      answered={
        audiobook.asking_join
          ? null
          : chosen === "tracks"
            ? "Adding them as Tracks"
            : chosen === "separate"
              ? "Adding them as another recording"
              : chosen === "new"
                ? "Making a new book"
                : null
      }
      choices={[
        {
          label: "Add as Tracks",
          chosen: chosen === "tracks",
          run: save("tracks"),
        },
        {
          label: "Add as another recording",
          chosen: chosen === "separate",
          run: save("separate"),
        },
        {
          label: "Make a new book",
          chosen: chosen === "new",
          run: save("new"),
        },
      ]}
      id={question.id}
      pending={answer.isPending}
      prompt={
        <>
          {match ? (
            <>
              {match.library_name} has <BookLink book={match} />
            </>
          ) : (
            "A library has this book"
          )}{" "}
          with its {type} audiobook of{" "}
          {formatCount(join.tracks.length, "Track")}
          {narrated}.{" "}
          {files.length === 1
            ? "Add this file to it as a Track, where you put it below,"
            : `Add these ${formatCount(files.length, "file")} to it as Tracks, where you put them below,`}{" "}
          or as another recording of the book? The audiobook's own Tracks keep
          their order.
        </>
      }
      title={book.title}
      types={[audiobook.file_type]}
    >
      <TrackOrderList
        disabled={answer.isPending}
        isLocked={isLibraryTrackRow}
        onReorder={(next) => setRows(keepOwnOrder(next, own))}
        rows={rows}
      />
    </QuestionRow>
  );
};

/** The questions Shisho asks before adding the Upload's Books. */
export const UploadQuestions = ({
  upload,
  questions,
  libraryName,
}: {
  upload: UploadResponse;
  questions: Question[];
  libraryName: (id: number | null) => string | undefined;
}) => {
  if (questions.length === 0) return null;
  const left = questions.filter((q) => q.asking).length;
  return (
    <section
      aria-labelledby="upload-questions-title"
      className="space-y-3"
      id="upload-questions"
    >
      <div>
        <h2 className="text-xl font-semibold" id="upload-questions-title">
          {left > 0
            ? `${formatCount(left, "question")} for you`
            : `${formatCount(questions.length, "question")} answered`}
        </h2>
        {left > 0 && (
          <p className="mt-1 text-sm text-muted-foreground">
            Books can be added once you've answered.
          </p>
        )}
      </div>
      <ul className="divide-y rounded-md border bg-card">
        {questions.map((q) =>
          q.kind === "copy" ? (
            <CopyQuestion key={q.id} question={q} upload={upload} />
          ) : q.kind === "order" ? (
            <OrderQuestion key={q.id} question={q} upload={upload} />
          ) : q.kind === "join" ? (
            <JoinQuestion key={q.id} question={q} upload={upload} />
          ) : (
            <BookQuestion
              key={q.id}
              libraryName={libraryName}
              question={q}
              upload={upload}
            />
          ),
        )}
      </ul>
    </section>
  );
};
