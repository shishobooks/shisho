import { useIsMutating } from "@tanstack/react-query";
import {
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  CalendarDays,
  ChevronDown,
  CircleCheck,
  FileSpreadsheet,
  ListPlus,
  ListTodo,
  Loader2,
  Unlink,
  Upload,
} from "lucide-react";
import { useRef, useState, type ChangeEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { toast } from "sonner";

import { ChoiceGroup, type Choice } from "@/components/library/ChoiceGroup";
import { ImportTargetDialog } from "@/components/library/ImportTargetDialog";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { RatingValue } from "@/components/library/ReadingStatsSections";
import ReadThroughCover from "@/components/library/ReadThroughCover";
import TopNav from "@/components/library/TopNav";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Label } from "@/components/ui/label";
import { Progress } from "@/components/ui/progress";
import { ContentWidth } from "@/contexts/ContentWidth";
import {
  DRAFT_MUTATION_KEY,
  useApplyHistoryImport,
  useDiscardHistoryImport,
  useHistoryImportDraft,
  useUpdateHistoryImportRow,
  useUpdateHistoryImportRows,
  useUpdateHistoryImportShelf,
  useUploadHistoryImport,
} from "@/hooks/queries/historyImport";
import { useUserLibraries } from "@/hooks/queries/libraries";
import { useAuth } from "@/hooks/useAuth";
import { usePageTitle } from "@/hooks/usePageTitle";
import {
  DEMO_MODE_MESSAGE,
  isDemoModeError,
  requestErrorMessage,
  toastRequestError,
} from "@/libraries/api";
import { cn } from "@/libraries/utils";
import type {
  HistoryImportCombine,
  HistoryImportDuplicate,
  HistoryImportGroup,
  HistoryImportPass,
  HistoryImportResponse,
  HistoryImportRowPassChoice,
  HistoryImportRowResponse,
  HistoryImportService,
  HistoryImportShelf,
  HistoryImportToRead,
  KeepDays,
  PassDays,
  ReadThroughOutcome,
  ReferenceChoice,
} from "@/types";
import { formatCount } from "@/utils/format";
import {
  clipNames,
  SERVICE_NAMES,
  SERVICE_POSSESSIVES,
  SHELF_NOUNS,
} from "@/utils/historyImport";
import {
  readingStatusLabel,
  readThroughDatesLabel,
  readThroughOutcomeLabel,
} from "@/utils/readingStatus";

interface GroupCopy {
  title: string;
  description: string;
}

// The review lists rows by how sure their match is, the least sure first.
// Each row needing a choice is confirmed as its choice is made, so that
// group has no Confirm all.
const GROUPS: {
  key: HistoryImportGroup;
  copy: GroupCopy;
  confirmAll: boolean;
}[] = [
  {
    key: "needs_choice",
    confirmAll: false,
    copy: {
      title: "Needs a choice",
      description:
        "Choose a match or answer the question below each book to confirm it.",
    },
  },
  {
    key: "suggested",
    confirmAll: true,
    copy: {
      title: "Suggested matches",
      description: "Check the matches Shisho found by title and author.",
    },
  },
  {
    key: "confident",
    confirmAll: true,
    copy: {
      title: "Matched",
      description: "These matched a book by its ISBN or another identifier.",
    },
  },
  {
    key: "unlinked",
    confirmAll: true,
    copy: {
      title: "Staying unlinked",
      description:
        "Shisho found no match. You can link these Read-throughs to books later in Reading History.",
    },
  },
];

const passLabel = (pass: HistoryImportPass) =>
  `${readThroughOutcomeLabel(pass)}, ${readThroughDatesLabel({
    outcome: pass.outcome,
    begin_day: pass.begin_day ?? undefined,
    end_day: pass.end_day ?? undefined,
  })}`;

const daysLabel = (outcome: ReadThroughOutcome, days: PassDays) =>
  readThroughDatesLabel({
    outcome,
    begin_day: days.begin_day ?? undefined,
    end_day: days.end_day ?? undefined,
  });

const byLine = (authors: string[]) =>
  authors.length > 0 ? `by ${authors.join(", ")}` : "";

// What applying a row does, in a line.
const sameDays = (a: PassDays, b: HistoryImportPass) =>
  (a.begin_day ?? null) === (b.begin_day ?? null) &&
  (a.end_day ?? null) === (b.end_day ?? null);

// What the user chose for one of a row's passes, by its place in
// data.passes, with the defaults for a pass the row has no choice for.
const passChoice = (
  row: HistoryImportRowResponse,
  pass: number,
): HistoryImportRowPassChoice =>
  row.pass_choices[pass] ?? { keep_days: "book", duplicate: "separate" };

// What applying the row does to each Read-through the user has that one of
// its passes is the same as: the pass's day choice decides a conflict, and
// its duplicate choice a possible duplicate it says is the same.
const combineEffects = (row: HistoryImportRowResponse) => {
  const plan = row.plan;
  const effects = { theirs: 0, fills: 0, ours: 0, unchanged: 0 };
  if (!plan) return effects;
  const tally = (combine: HistoryImportCombine, keepImported: boolean) => {
    const days = keepImported ? combine.imported_days : combine.shisho_days;
    const changes = !sameDays(days, combine.existing);
    if (keepImported && changes) effects.theirs++;
    else if (changes) {
      effects.fills++;
      // Shisho's days won where the two differ, as well as filling gaps.
      if (combine.conflict) effects.ours++;
    } else if (combine.conflict) effects.ours++;
    else effects.unchanged++;
  };
  for (const combine of plan.combines) {
    tally(
      combine,
      combine.conflict &&
        passChoice(row, combine.pass).keep_days === "read_through",
    );
  }
  for (const combine of plan.duplicates) {
    const duplicate = passChoice(row, combine.pass).duplicate;
    if (duplicate !== "separate") {
      tally(combine, duplicate === "same_imported_days");
    }
  }
  return effects;
};

// A line of a row's summary, with the full text to show as a tooltip when
// it cuts long names short.
interface SummaryLine {
  text: string;
  title?: string;
}

// A line that may cut long names short: the full text shows as a tooltip,
// and screen readers read it instead of the cut one.
const ClippedText = ({ line }: { line: SummaryLine }) =>
  line.title ? (
    <>
      <span aria-hidden="true">{line.text}</span>
      <span className="sr-only">{line.title}</span>
    </>
  ) : (
    line.text
  );

const ClippedLine = ({ line }: { line: SummaryLine }) => (
  <li title={line.title}>
    <ClippedText line={line} />
  </li>
);

// The row's shelves or tags, as the export has them.
const shelvesLine = (
  shelves: string[],
  noun: { title: string; titlePlural: string },
): SummaryLine => {
  const lead = `${shelves.length === 1 ? noun.title : noun.titlePlural}: `;
  const { text, title } = clipNames(shelves);
  return { text: lead + text, title: title && lead + title };
};

// planSummary is every change applying the row makes, one per line, so the
// summary is the one place to check what an import does.
const planSummary = (
  row: HistoryImportRowResponse,
  serviceKey: HistoryImportService,
  includedShelves: Map<string, string>,
): SummaryLine[] => {
  const possessive = SERVICE_POSSESSIVES[serviceKey];
  const plan = row.plan;
  if (!plan) return [];
  const unlinked = row.target === "unlinked";
  const joinsToRead = plan.to_read === "add";
  const lines: (string | SummaryLine)[] = [];
  if (plan.creates.length > 0) {
    const noun = unlinked ? "unlinked Read-through" : "Read-through";
    lines.push(
      plan.joins > 0
        ? `Adds ${formatCount(plan.creates.length, noun)}, beside the ${plan.joins.toLocaleString()} you have`
        : `Adds ${formatCount(plan.creates.length, noun)}`,
    );
  }
  if (!unlinked) {
    const after = plan.status_after ?? null;
    if (plan.needs_reference_choice && row.reference === "remove_reference") {
      lines.push(
        after && after !== "reference"
          ? `Removes Reference and marks it ${readingStatusLabel(after)}`
          : "Removes Reference",
      );
    } else if (plan.needs_reference_choice && row.reference === "finish") {
      lines.push("Marks it finished today and keeps it Reference");
    } else if (plan.needs_reference_choice && row.reference === "abandon") {
      lines.push("Marks it Did Not Finish today and keeps it Reference");
    } else if (
      // Until the Reference choice is made, the status it leaves isn't
      // known. Joining To Read says so in its own line.
      !plan.needs_reference_choice &&
      after &&
      after !== (plan.status ?? null) &&
      !(joinsToRead && after === "to_read")
    ) {
      lines.push(`Marks it ${readingStatusLabel(after)}`);
    }
  }
  const effects = combineEffects(row);
  if (effects.theirs > 0) {
    lines.push(
      `Uses ${possessive} dates for ${formatCount(effects.theirs, "Read-through")} you have`,
    );
  }
  if (effects.fills > 0) {
    lines.push(
      `Fills in missing dates on ${formatCount(effects.fills, "Read-through")} you have`,
    );
  }
  if (effects.ours > 0) {
    lines.push(
      `Keeps Shisho's dates for ${formatCount(effects.ours, "Read-through")} you have`,
    );
  }
  if (effects.unchanged > 0) {
    lines.push(
      `Matches ${formatCount(effects.unchanged, "Read-through")} you have, which stays as it is`,
    );
  }
  if (plan.links > 0) {
    lines.push(
      `Links ${formatCount(plan.links, "unlinked Read-through")} of it to the book`,
    );
  }
  if (plan.links_rating) {
    lines.push("Gives the book the Rating its unlinked Read-throughs have");
  } else if (row.data.rating_units !== null) {
    // An unlinked row's Rating rides on its Read-throughs, so with none
    // to hold it, it's left out.
    const nowhere = unlinked && plan.creates.length === 0 && plan.joins === 0;
    lines.push(
      nowhere
        ? "Leaves out its Rating, with no Read-through to keep it"
        : plan.rating_applies
          ? "Brings in its Rating"
          : "Keeps the Rating you have",
    );
  }
  if (plan.to_read) lines.push(TO_READ_LINES[plan.to_read]);
  // Lists hold Books, so a row staying unlinked has nothing to add to them.
  // Names differing only in case are one shelf, as on the server.
  const seen = new Set<string>();
  const names = row.data.shelves.filter((name) => {
    const key = shelfKey(name);
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
  const shelves = names.length;
  if (unlinked && shelves > 0) {
    const noun = SHELF_NOUNS[serviceKey];
    lines.push(
      `Leaves out its ${formatCount(shelves, noun.singular, noun.plural)}, since Lists need a book in Shisho`,
    );
  } else if (!unlinked) {
    // Each ticked shelf by the name of the List it goes on.
    const ticked = names.flatMap((name) => {
      const list = includedShelves.get(shelfKey(name));
      return list === undefined ? [] : [list];
    });
    if (ticked.length > 0) {
      const { text, title } = clipNames(ticked);
      const lead = `Goes on ${formatCount(ticked.length, "List")}: `;
      lines.push({ text: lead + text, title: title && lead + title });
    }
  }
  if (lines.length === 0) lines.push("Nothing new to bring in");
  return lines.map((line) =>
    typeof line === "string" ? { text: line } : line,
  );
};

// What applying a row on the export's To Read does with To Read.
const TO_READ_LINES: Record<HistoryImportToRead, string> = {
  add: "Adds it to the end of your To Read",
  queued: "Already on your To Read, where it keeps its place",
  read: "Not added to To Read, since it has a Read-through",
  underway: "Not added to To Read, since you're reading it",
  reference: "Not added to To Read, since it's Reference",
  unlinked: "Leaves it off To Read, which needs a book in Shisho",
};

const REFERENCE_CHOICES: Choice<ReferenceChoice>[] = [
  {
    value: "finish",
    label: "Mark it finished",
    description: "It ends today. The book stays Reference.",
  },
  {
    value: "abandon",
    label: "Mark it Did Not Finish",
    description: "It ends today. The book stays Reference.",
  },
  {
    value: "remove_reference",
    label: "Remove Reference",
    description: "The book shows as Currently Reading.",
  },
];

interface RowChoicesProps {
  row: HistoryImportRowResponse;
  serviceKey: HistoryImportService;
  disabled: boolean;
  onChange: (
    payload: Partial<{
      pass: number;
      keep_days: KeepDays;
      duplicate: HistoryImportDuplicate;
      reference: ReferenceChoice;
    }>,
  ) => void;
}

// The choices a row's plan asks for: whose days a conflict keeps, whether
// a possible duplicate is the same pass, and what a pass underway on a
// Reference Book becomes. Each is saved as it's made.
const RowChoices = ({
  row,
  serviceKey,
  disabled,
  onChange,
}: RowChoicesProps) => {
  const service = SERVICE_NAMES[serviceKey];
  const possessive = SERVICE_POSSESSIVES[serviceKey];
  const plan = row.plan;
  if (!plan) return null;
  const conflicts = plan.combines.filter((c) => c.conflict);
  const duplicates = plan.duplicates;
  const id = `import-row-${row.id}`;
  return (
    <div className="space-y-4 border-t bg-muted/40 p-4 empty:hidden">
      {conflicts.map((conflict) => (
        <ChoiceGroup
          choices={[
            {
              value: "book",
              label: "Keep Shisho's dates",
              description: daysLabel(
                conflict.existing.outcome,
                conflict.shisho_days,
              ),
            },
            {
              value: "read_through",
              label: `Use ${possessive} dates`,
              description: daysLabel(
                conflict.existing.outcome,
                conflict.imported_days,
              ),
            },
          ]}
          disabled={disabled}
          id={`${id}-days-${conflict.pass}`}
          inline
          key={`days-${conflict.pass}`}
          label={
            conflicts.length > 1
              ? `Which dates should Shisho keep for the Read-through (${passLabel(conflict.existing)})?`
              : "Which dates should Shisho keep?"
          }
          onChange={(value) =>
            onChange({ pass: conflict.pass, keep_days: value })
          }
          value={passChoice(row, conflict.pass).keep_days}
        />
      ))}
      {duplicates.map((duplicate) => (
        <ChoiceGroup
          choices={[
            {
              value: "separate",
              label: "They're separate",
              description: `Adds another Read-through (${passLabel(duplicate.imported)}).`,
            },
            {
              value: "same_book_days",
              label: "Same one, keep Shisho's dates",
              description: daysLabel(
                duplicate.existing.outcome,
                duplicate.shisho_days,
              ),
            },
            {
              value: "same_imported_days",
              label: `Same one, use ${possessive} dates`,
              description: daysLabel(
                duplicate.existing.outcome,
                duplicate.imported_days,
              ),
            },
          ]}
          disabled={disabled}
          id={`${id}-duplicate-${duplicate.pass}`}
          inline
          key={`duplicate-${duplicate.pass}`}
          label={`Shisho already has a Read-through (${passLabel(duplicate.existing)}). Is it the same one?`}
          onChange={(value) =>
            onChange({ pass: duplicate.pass, duplicate: value })
          }
          value={passChoice(row, duplicate.pass).duplicate}
        />
      ))}
      {plan.needs_reference_choice && (
        <ChoiceGroup
          choices={REFERENCE_CHOICES}
          disabled={disabled}
          id={`${id}-reference`}
          inline
          label={`${service} says you're reading this book. It's marked Reference in Shisho, so it can't be in progress. What should change?`}
          onChange={(value) => onChange({ reference: value })}
          value={row.reference ?? ""}
        />
      )}
      {plan.underway_after_ended && (
        <p className="flex items-start gap-2 text-sm text-amber-700 dark:text-amber-400">
          <AlertTriangle
            aria-hidden="true"
            className="mt-0.5 h-4 w-4 shrink-0"
          />
          {service} says you're reading this, but Shisho has you finishing or
          stopping it since. Bringing it in starts it again. Skip it if{" "}
          {service} is out of date.
        </p>
      )}
    </div>
  );
};

interface ImportRowProps {
  row: HistoryImportRowResponse;
  serviceKey: HistoryImportService;
  includedShelves: Map<string, string>;
  onChoose: (row: HistoryImportRowResponse) => void;
}

const ImportRow = ({
  row,
  serviceKey,
  includedShelves,
  onChoose,
}: ImportRowProps) => {
  const service = SERVICE_NAMES[serviceKey];
  const shelfNoun = SHELF_NOUNS[serviceKey];
  const updateMutation = useUpdateHistoryImportRow();
  // The library tells copies apart only when the user has more than one.
  const showLibrary = (useUserLibraries().data?.length ?? 0) > 1;
  const skipped = row.target === "skip";

  const update = async (
    payload: Parameters<typeof updateMutation.mutateAsync>[0]["payload"],
    fallback: string,
  ) => {
    try {
      await updateMutation.mutateAsync({ rowId: row.id, payload });
    } catch (error) {
      toastRequestError(error, fallback);
    }
  };

  // Undoing a skip puts the row back where it matched, still to be
  // confirmed; one that matched several Books asks which.
  const undoSkip = () => {
    if (row.group === "unlinked") {
      update(
        { target: "unlinked", confirmed: false },
        "Failed to undo the skip",
      );
    } else if (row.candidates.length === 1) {
      update(
        {
          target: "book",
          book_id: row.candidates[0].book.id,
          confirmed: false,
        },
        "Failed to undo the skip",
      );
    } else {
      onChoose(row);
    }
  };

  const renderTarget = () => {
    if (skipped) {
      // Skipping only leaves the book out of this import; nothing in
      // Shisho is deleted, and importing again asks about it again.
      return (
        <span className="text-muted-foreground">
          Skipped: nothing from {service} comes in for this book in this import,
          and what Shisho has stays as it is.
        </span>
      );
    }
    if (row.target === "book" && row.book) {
      const book = row.book;
      return (
        <span className="min-w-0">
          <Link
            className="font-semibold hover:underline"
            to={`/libraries/${book.book.library_id}/books/${book.book.id}`}
          >
            {book.title}
          </Link>
          {showLibrary && book.library_name && (
            <span className="block text-muted-foreground">
              {book.library_name}
            </span>
          )}
        </span>
      );
    }
    if (row.target === "unlinked" && !row.plan) {
      // The Unlinked Read-through it joined was linked or deleted since.
      return (
        <span className="font-medium text-amber-700 dark:text-amber-400">
          The unlinked Read-throughs this was going with are gone. Choose where
          it goes.
        </span>
      );
    }
    if (row.target === "unlinked") {
      return (
        <span className="flex min-w-0 items-center gap-1 text-muted-foreground">
          <Unlink aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />
          {row.unlinked
            ? `Unlinked, with your Read-throughs of ${row.unlinked.title}`
            : "Unlinked"}
        </span>
      );
    }
    const ambiguous = row.candidates.length > 1;
    return (
      <span className="font-medium text-amber-700 dark:text-amber-400">
        {ambiguous
          ? `Matched ${formatCount(row.candidates.length, "book")}: choose one`
          : "Choose where this goes"}
      </span>
    );
  };

  return (
    <li className="rounded-md border bg-card text-sm wrap-anywhere">
      <div className="grid gap-4 p-4 md:grid-cols-[1fr_auto_1fr] lg:grid-cols-[1fr_auto_1fr_15rem]">
        <div className="min-w-0">
          <p className="mb-1 text-xs font-medium text-muted-foreground">
            From {service}
          </p>
          <h3 className="font-semibold">{row.data.title}</h3>
          {row.data.authors.length > 0 && (
            <p className="text-muted-foreground">{byLine(row.data.authors)}</p>
          )}
          <ul className="mt-1 space-y-1 text-muted-foreground">
            {row.data.passes.map((pass, i) => (
              <li key={i}>{passLabel(pass)}</li>
            ))}
            {row.data.rating_units !== null && (
              <li>
                <RatingValue
                  starClassName="h-3 w-3"
                  stars={row.data.rating_units / 4}
                />
              </li>
            )}
            {row.to_read_place !== null && (
              <li>To Read, #{row.to_read_place.toLocaleString()}</li>
            )}
            {row.data.shelves.length > 0 && (
              <ClippedLine line={shelvesLine(row.data.shelves, shelfNoun)} />
            )}
          </ul>
        </div>
        <ArrowRight
          aria-hidden="true"
          className="mt-6 hidden size-5 text-muted-foreground md:block"
        />
        <div className="border-t pt-3 md:border-0 md:pt-0">
          <p className="mb-1 text-xs font-medium text-primary">In Shisho</p>
          <div className="flex gap-3">
            {row.target === "book" && row.book && (
              <ReadThroughCover book={row.book.book} />
            )}
            <div className="min-w-0">
              {renderTarget()}
              {!skipped && row.plan && (
                <ul className="mt-2 space-y-0.5 border-l-2 border-primary/50 pl-2 text-sm">
                  {planSummary(row, serviceKey, includedShelves).map((line) => (
                    <ClippedLine key={line.text} line={line} />
                  ))}
                </ul>
              )}
            </div>
          </div>
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2 self-start md:col-span-full lg:col-span-1">
          {row.confirmed && !skipped && (
            <Badge variant="success">
              <CircleCheck aria-hidden="true" className="h-3.5 w-3.5" />
              Confirmed
            </Badge>
          )}
          {!row.confirmed && row.ready && (
            <Button
              disabled={updateMutation.isPending}
              onClick={() =>
                update({ confirmed: true }, "Failed to confirm the book")
              }
              size="sm"
              variant="secondary"
            >
              Confirm <span className="sr-only">{row.data.title}</span>
            </Button>
          )}
          <Button onClick={() => onChoose(row)} size="sm" variant="outline">
            Change <span className="sr-only">where {row.data.title} goes</span>
          </Button>
          {skipped ? (
            <Button
              disabled={updateMutation.isPending}
              onClick={undoSkip}
              size="sm"
              variant="ghost"
            >
              Undo skip <span className="sr-only">{row.data.title}</span>
            </Button>
          ) : (
            <Button
              disabled={updateMutation.isPending}
              onClick={() =>
                update({ target: "skip" }, "Failed to skip the book")
              }
              size="sm"
              variant="ghost"
            >
              Skip <span className="sr-only">{row.data.title}</span>
            </Button>
          )}
        </div>
      </div>
      {!skipped && (
        <RowChoices
          disabled={updateMutation.isPending}
          onChange={(payload) => update(payload, "Failed to save the choice")}
          row={row}
          serviceKey={serviceKey}
        />
      )}
    </li>
  );
};

interface GroupSectionProps {
  draftId: number;
  group: (typeof GROUPS)[number];
  rows: HistoryImportRowResponse[];
  serviceKey: HistoryImportService;
  includedShelves: Map<string, string>;
  onChoose: (row: HistoryImportRowResponse) => void;
}

const GroupSection = ({
  draftId,
  group,
  rows,
  serviceKey,
  includedShelves,
  onChoose,
}: GroupSectionProps) => {
  const bulkMutation = useUpdateHistoryImportRows();
  const [skipping, setSkipping] = useState(false);
  const headingId = `import-group-${group.key}`;
  const confirmable = rows.filter((row) => !row.confirmed && row.ready);
  const skippable = rows.filter((row) => row.target !== "skip");

  const undoSkipAll = async () => {
    try {
      await bulkMutation.mutateAsync({
        id: draftId,
        group: group.key,
        unskip: true,
      });
    } catch (error) {
      toastRequestError(error, "Failed to undo the skips");
    }
  };

  const skipAll = async () => {
    try {
      await bulkMutation.mutateAsync({
        id: draftId,
        group: group.key,
        skip: true,
      });
      setSkipping(false);
    } catch (error) {
      toastRequestError(error, "Failed to skip the books");
    }
  };

  const confirmAll = async () => {
    try {
      await bulkMutation.mutateAsync({
        id: draftId,
        group: group.key,
        confirm: true,
      });
    } catch (error) {
      toastRequestError(error, "Failed to confirm the books");
    }
  };

  return (
    <section aria-labelledby={headingId} className="mt-4 space-y-3">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0">
          <h2 className="text-xl font-semibold" id={headingId}>
            {group.copy.title}{" "}
            <Badge variant="secondary">
              {formatCount(rows.length, "book")}
            </Badge>
          </h2>
          <p className="text-sm text-muted-foreground">
            {group.copy.description}
          </p>
        </div>
        <div className="flex shrink-0 gap-2">
          {group.confirmAll && (
            <Button
              className="shrink-0"
              disabled={confirmable.length === 0 || bulkMutation.isPending}
              onClick={confirmAll}
              size="sm"
              variant="outline"
            >
              {bulkMutation.isPending && (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              )}
              Confirm all <span className="sr-only">{group.copy.title}</span>
            </Button>
          )}
          {skippable.length === 0 ? (
            <Button
              className="shrink-0"
              disabled={bulkMutation.isPending}
              onClick={undoSkipAll}
              size="sm"
              variant="ghost"
            >
              Undo skip all <span className="sr-only">{group.copy.title}</span>
            </Button>
          ) : (
            <Button
              className="shrink-0"
              disabled={bulkMutation.isPending}
              onClick={() => setSkipping(true)}
              size="sm"
              variant="ghost"
            >
              Skip all <span className="sr-only">{group.copy.title}</span>
            </Button>
          )}
        </div>
      </div>
      <ConfirmDialog
        confirmLabel="Skip all"
        description={`Nothing from the ${formatCount(skippable.length, "book")} in ${group.copy.title} comes in with this import. You can undo the skips.`}
        isPending={bulkMutation.isPending}
        onConfirm={skipAll}
        onOpenChange={setSkipping}
        open={skipping}
        title={`Skip ${formatCount(skippable.length, "book")}?`}
        variant="default"
      />
      <ul className="space-y-3">
        {rows.map((row) => (
          <ImportRow
            includedShelves={includedShelves}
            key={row.id}
            onChoose={onChoose}
            row={row}
            serviceKey={serviceKey}
          />
        ))}
      </ul>
    </section>
  );
};

const DayConflicts = ({ draft }: { draft: HistoryImportResponse }) => {
  const bulkMutation = useUpdateHistoryImportRows();
  const possessive = SERVICE_POSSESSIVES[draft.service];
  const conflicted = draft.rows.filter(
    (row) =>
      row.target !== "skip" && row.plan?.combines.some((c) => c.conflict),
  );
  if (conflicted.length === 0) return null;
  // Each conflict has its own choice, so a book can keep both dates.
  const usesImported = (row: HistoryImportRowResponse) =>
    (row.plan?.combines ?? [])
      .filter((c) => c.conflict)
      .map((c) => passChoice(row, c.pass).keep_days === "read_through");
  const imported = conflicted.filter((row) =>
    usesImported(row).some(Boolean),
  ).length;
  const allImported = conflicted.every((row) =>
    usesImported(row).every(Boolean),
  );

  const setAll = async (keepDays: KeepDays) => {
    try {
      await bulkMutation.mutateAsync({ id: draft.id, keep_days: keepDays });
    } catch (error) {
      toastRequestError(error, "Failed to save the choice");
    }
  };

  return (
    <div className="flex flex-col gap-3 border-b pb-4 text-sm lg:flex-row lg:items-center lg:justify-between">
      <div className="flex items-start gap-2">
        <CalendarDays
          aria-hidden="true"
          className="mt-0.5 size-4 shrink-0 text-muted-foreground"
        />
        <div>
          <p className="font-medium">
            Dates differ for {formatCount(conflicted.length, "book")}
          </p>
          <p className="text-muted-foreground">
            Shisho keeps its dates by default. Change them below or for all
            books here
            {imported > 0 &&
              ` (${possessive} dates for ${formatCount(imported, "book")})`}
            .
          </p>
        </div>
      </div>
      <div className="flex shrink-0 flex-wrap gap-2">
        <Button
          disabled={bulkMutation.isPending || allImported}
          onClick={() => setAll("read_through")}
          size="sm"
          variant="outline"
        >
          Use {possessive} dates for all
        </Button>
        <Button
          disabled={bulkMutation.isPending || imported === 0}
          onClick={() => setAll("book")}
          size="sm"
          variant="ghost"
        >
          Keep Shisho's dates for all
        </Button>
      </div>
    </div>
  );
};

// A short reason for each To Read plan, beside the book in the order.
const TO_READ_SHORT: Record<HistoryImportToRead, string> = {
  add: "Joins your To Read",
  queued: "On your To Read already",
  read: "Not added: has a Read-through",
  underway: "Not added: you're reading it",
  reference: "Not added: Reference",
  unlinked: "Not added: no book in Shisho",
};

const toReadOutcome = (row: HistoryImportRowResponse): string => {
  if (row.target === "skip") return "Not added: skipped";
  if (row.plan?.to_read) return TO_READ_SHORT[row.plan.to_read];
  return "Choose a book first";
};

const ReviewToggle = ({
  controls,
  label,
  open,
  onToggle,
}: {
  controls: string;
  label: string;
  open: boolean;
  onToggle: () => void;
}) => (
  <Button
    aria-controls={controls}
    aria-expanded={open}
    onClick={onToggle}
    size="sm"
    variant="ghost"
  >
    {open ? "Hide" : "Show"} {label}
    <ChevronDown
      aria-hidden="true"
      className={cn("size-4 transition-transform", open && "rotate-180")}
    />
  </Button>
);

// The rows on the export's To Read, in the order applying adds their
// Books to the end of the user's To Read, with what each does.
const ToReadSection = ({ draft }: { draft: HistoryImportResponse }) => {
  const [open, setOpen] = useState(false);
  const service = SERVICE_NAMES[draft.service];
  const possessive = SERVICE_POSSESSIVES[draft.service];
  const queued = draft.rows
    .filter((row) => row.to_read_place !== null)
    .sort((a, b) => (a.to_read_place ?? 0) - (b.to_read_place ?? 0));
  if (queued.length === 0) return null;
  const joining = queued.filter(
    (row) => row.target !== "skip" && row.plan?.to_read === "add",
  ).length;
  const listId = "import-to-read-order";

  return (
    <section aria-labelledby="import-to-read" className="p-3 md:p-4">
      <div className="flex flex-wrap items-center justify-between gap-x-2">
        <h2
          className="flex items-center gap-2 font-semibold"
          id="import-to-read"
        >
          <ListTodo
            aria-hidden="true"
            className="size-4 text-muted-foreground"
          />
          To Read
        </h2>
        <ReviewToggle
          controls={listId}
          label="the order"
          onToggle={() => setOpen(!open)}
          open={open}
        />
      </div>
      <p className="text-muted-foreground">
        {formatCount(queued.length, "book")} on your {service} To Read.{" "}
        {joining === 0
          ? "None join your To Read."
          : `Applying adds ${formatCount(joining, "book")} to the end of your To Read, in ${possessive} order.`}
      </p>
      {/* The list stays for the toggle to point at, and its rows render only
          while it's open, since an export's To Read can run to hundreds. */}
      <ol
        aria-labelledby="import-to-read"
        className="mt-3 max-h-64 divide-y overflow-y-auto rounded-md border wrap-anywhere focus-visible:ring-1 focus-visible:ring-ring"
        hidden={!open}
        id={listId}
        tabIndex={0}
      >
        {open &&
          queued.map((row) => (
            <li className="flex gap-2 py-2 pr-3" key={row.id}>
              <span className="w-8 shrink-0 text-right text-muted-foreground tabular-nums">
                {row.to_read_place}.
              </span>
              <span className="min-w-0 grow md:grid md:grid-cols-2 md:gap-4">
                <span className="font-medium">{row.data.title}</span>
                <span className="block text-muted-foreground">
                  {toReadOutcome(row)}
                </span>
              </span>
            </li>
          ))}
      </ol>
    </section>
  );
};

// What applying a shelf does with Lists, in a line.
const shelfOutcome = (shelf: HistoryImportShelf): SummaryLine => {
  if (!shelf.included) return { text: "Left out" };
  const books = formatCount(shelf.books, "book");
  if (!shelf.list) {
    return {
      text:
        shelf.books === 0
          ? "No matched books, so no List"
          : `Creates a List with ${books}`,
    };
  }
  const lead =
    shelf.books === 0
      ? "Nothing to add to your List "
      : `Adds ${books} to your List `;
  const { text, title } = clipNames([shelf.list.name]);
  return { text: lead + text, title: title && lead + title };
};

// The export's shelves or tags, each a checkbox for whether applying
// brings it in as a List. Each choice is saved as it's made.
const ShelvesSection = ({ draft }: { draft: HistoryImportResponse }) => {
  const [open, setOpen] = useState(false);
  const shelfMutation = useUpdateHistoryImportShelf();
  const noun = SHELF_NOUNS[draft.service];
  if (draft.shelves.length === 0) return null;

  const ticked = draft.shelves.filter((shelf) => shelf.included).length;

  const toggle = async (shelf: HistoryImportShelf, included: boolean) => {
    try {
      await shelfMutation.mutateAsync({
        id: draft.id,
        name: shelf.name,
        included,
      });
    } catch (error) {
      toastRequestError(error, `Failed to save the ${noun.singular}`);
    }
  };

  return (
    <section aria-labelledby="import-shelves" className="p-3 md:p-4">
      <div className="flex flex-wrap items-center justify-between gap-x-2">
        <h2
          className="flex items-center gap-2 font-semibold"
          id="import-shelves"
        >
          <ListPlus
            aria-hidden="true"
            className="size-4 text-muted-foreground"
          />
          {noun.titlePlural} as Lists
        </h2>
        <ReviewToggle
          controls="import-shelf-choices"
          label={noun.plural}
          onToggle={() => setOpen(!open)}
          open={open}
        />
      </div>
      <p className="text-muted-foreground">
        <span className="font-medium text-foreground">
          {ticked.toLocaleString()} of {draft.shelves.length.toLocaleString()}{" "}
          ticked
        </span>
        . Each ticked {noun.singular} becomes a List of its matched books, or
        adds them to your List of the same name.
      </p>
      {/* The list stays for the toggle to point at, and its choices render
          only while it's open. */}
      <ul
        aria-labelledby="import-shelves"
        className="mt-3 grid grid-cols-1 gap-x-6 gap-y-3 wrap-anywhere md:grid-cols-2"
        hidden={!open}
        id="import-shelf-choices"
        role="group"
      >
        {open &&
          draft.shelves.map((shelf, i) => {
            const id = `import-shelf-${i}`;
            return (
              <li className="flex items-start gap-2" key={shelf.name}>
                <Checkbox
                  checked={shelf.included}
                  className="mt-0.5"
                  disabled={shelfMutation.isPending}
                  id={id}
                  onCheckedChange={(checked) => toggle(shelf, checked === true)}
                />
                <Label
                  className="min-w-0 flex-1 cursor-pointer"
                  htmlFor={id}
                  title={shelf.name}
                  variant="unstyled"
                >
                  <span className="block truncate font-medium">
                    {shelf.name}
                  </span>
                  {/* An empty title keeps the shelf's own from showing over
                      a line that names no List. */}
                  <span
                    className="block text-muted-foreground"
                    title={shelfOutcome(shelf).title ?? ""}
                  >
                    <ClippedText line={shelfOutcome(shelf)} /> ·{" "}
                    {formatCount(shelf.rows, "book")} in{" "}
                    {SERVICE_NAMES[draft.service]}
                  </span>
                </Label>
              </li>
            );
          })}
      </ul>
    </section>
  );
};

// The name the server gives a shelf's new List: trimmed and cut to the
// longest List name.
const MAX_LIST_NAME = 200;
const listNameOf = (name: string) =>
  Array.from(name.trim()).slice(0, MAX_LIST_NAME).join("").trim();

// A shelf's name as the server tells shelves apart, ignoring case.
const shelfKey = (name: string) => listNameOf(name).toLowerCase();

const Review = ({ draft }: { draft: HistoryImportResponse }) => {
  const navigate = useNavigate();
  const applyMutation = useApplyHistoryImport();
  const discardMutation = useDiscardHistoryImport();
  const [choosing, setChoosing] = useState<HistoryImportRowResponse | null>(
    null,
  );
  const [discarding, setDiscarding] = useState(false);
  // A change to the draft still saving may yet fail, and Apply would then
  // run on the draft without it, so Apply waits for every change.
  const saving = useIsMutating({ mutationKey: DRAFT_MUTATION_KEY }) > 0;
  const service = SERVICE_NAMES[draft.service];
  const reviewed = draft.rows.length - draft.undecided;
  // Each ticked shelf, by its key, with the name of the List it goes on.
  const includedShelves = new Map(
    draft.shelves
      .filter((shelf) => shelf.included)
      .map((shelf) => [
        shelfKey(shelf.name),
        shelf.list?.name ?? listNameOf(shelf.name),
      ]),
  );
  // The dialog follows the row as the draft changes under it.
  const choosingRow = choosing
    ? (draft.rows.find((row) => row.id === choosing.id) ?? choosing)
    : null;

  const handleApply = async () => {
    try {
      const applied = await applyMutation.mutateAsync(draft.id);
      toast.success(
        `Imported ${formatCount(applied.read_throughs_created, "Read-through")} from ${service}`,
      );
      navigate("/reading-history");
    } catch (error) {
      toastRequestError(error, "Failed to apply the import");
    }
  };

  const handleDiscard = async () => {
    try {
      await discardMutation.mutateAsync();
      toast.success("Import discarded");
      setDiscarding(false);
    } catch (error) {
      toastRequestError(error, "Failed to discard the import");
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-muted-foreground">
        Check each match before you apply the import. Shisho saves your choices
        so you can return later.
      </p>
      <div className="sticky top-[calc(var(--banner-height,0px)+3.5rem+1px)] z-20 flex items-center justify-between gap-3 rounded-md border bg-card p-3 shadow-sm md:top-[calc(var(--banner-height,0px)+4rem+1px)] md:p-4">
        <div className="min-w-0 grow space-y-2">
          <div className="flex flex-wrap items-baseline justify-between gap-x-3 text-sm">
            <p aria-live="polite" className="font-semibold">
              {draft.undecided === 0
                ? "Every book is decided."
                : `${formatCount(draft.undecided, "book")} left to confirm or skip.`}
            </p>
            <span className="text-xs text-muted-foreground">
              {reviewed.toLocaleString()} of{" "}
              {formatCount(draft.rows.length, "book")} reviewed
            </span>
          </div>
          <Progress
            aria-label="Books reviewed"
            className="h-1.5"
            value={
              draft.rows.length ? (100 * reviewed) / draft.rows.length : 100
            }
          />
        </div>
        <div className="flex shrink-0 gap-1 sm:ml-4">
          <Button onClick={() => setDiscarding(true)} size="sm" variant="ghost">
            Discard
          </Button>
          {/* The primary button's disabled look reads as enabled on the
              dark theme, so it's the primary only once it can apply. */}
          <Button
            disabled={draft.undecided > 0 || saving || applyMutation.isPending}
            onClick={handleApply}
            size="sm"
            variant={draft.undecided > 0 ? "outline" : "default"}
          >
            {applyMutation.isPending && (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            )}
            Apply
          </Button>
        </div>
      </div>
      <DayConflicts draft={draft} />
      {/* Keyed by the draft, so one replaced from another tab starts with
          its sections closed. */}
      <div
        className="divide-y rounded-md border bg-card text-sm empty:hidden"
        key={draft.id}
      >
        <ToReadSection draft={draft} />
        <ShelvesSection draft={draft} />
      </div>
      {GROUPS.map((group) => {
        const rows = draft.rows.filter((row) => row.group === group.key);
        if (rows.length === 0) return null;
        return (
          // Keyed by the draft too, so a draft replaced from another tab
          // closes a Skip all dialog left open on the old one.
          <GroupSection
            draftId={draft.id}
            group={group}
            includedShelves={includedShelves}
            key={`${draft.id}-${group.key}`}
            onChoose={setChoosing}
            rows={rows}
            serviceKey={draft.service}
          />
        );
      })}
      {choosingRow && (
        <ImportTargetDialog
          onOpenChange={(open) => !open && setChoosing(null)}
          open
          row={choosingRow}
        />
      )}
      <ConfirmDialog
        confirmLabel="Discard"
        description="This deletes your saved choices. Your reading history will stay unchanged."
        isPending={discardMutation.isPending}
        onConfirm={handleDiscard}
        onOpenChange={setDiscarding}
        open={discarding}
        title="Discard this import?"
        variant="destructive"
      />
    </div>
  );
};

const UploadPanel = () => {
  const uploadMutation = useUploadHistoryImport();
  const fileInputRef = useRef<HTMLInputElement>(null);
  const [error, setError] = useState<string | null>(null);

  const handleFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file) return;
    setError(null);
    try {
      await uploadMutation.mutateAsync(file);
    } catch (err) {
      // checkStatus has already toasted a Demo Mode rejection.
      if (isDemoModeError(err)) return;
      setError(requestErrorMessage(err, "Failed to upload the export"));
    }
  };

  return (
    <div className="space-y-8">
      <div className="rounded-md border bg-card p-5 md:p-6">
        <div className="flex items-start gap-4">
          <FileSpreadsheet
            aria-hidden="true"
            className="size-8 shrink-0 text-primary"
          />
          <div>
            <h2 className="text-lg font-semibold">
              Upload a Goodreads or StoryGraph CSV
            </h2>
            <p className="mt-1 max-w-prose text-sm text-muted-foreground">
              Review each book before adding Read-throughs, Ratings, To Read,
              and shelves as Lists to Shisho. You can keep history for books
              outside your libraries, too.
            </p>
          </div>
        </div>
        <div className="mt-5 flex flex-wrap items-center gap-3 sm:ml-12">
          <input
            accept=".csv,text/csv"
            aria-label="Export file"
            className="hidden"
            onChange={handleFile}
            ref={fileInputRef}
            type="file"
          />
          <Button
            disabled={uploadMutation.isPending}
            onClick={() => fileInputRef.current?.click()}
          >
            {uploadMutation.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Upload className="h-4 w-4" />
            )}
            Upload export
          </Button>
          <span className="text-xs text-muted-foreground">
            Shisho doesn't keep the file.
          </span>
        </div>
        {error && (
          <p className="mt-2 text-sm text-destructive" role="alert">
            {error}
          </p>
        )}
      </div>
      <div>
        <h2 className="text-lg font-semibold">How to get your CSV</h2>
        <div className="mt-4 grid gap-6 sm:grid-cols-2">
          <div>
            <h3 className="font-medium">Goodreads</h3>
            <ol className="mt-2 list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
              <li>Open My Books and choose Import and export.</li>
              <li>Choose Export Library.</li>
              <li>Download the CSV when it's ready.</li>
            </ol>
            <p className="mt-3 text-sm text-muted-foreground">
              Goodreads includes finish dates only.
            </p>
          </div>
          <div>
            <h3 className="font-medium">StoryGraph</h3>
            <ol className="mt-2 list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
              <li>Open Manage Account.</li>
              <li>Choose Export StoryGraph Library, then Generate export.</li>
              <li>Download the CSV when it's ready.</li>
            </ol>
          </div>
        </div>
      </div>
    </div>
  );
};

// Imports Read-throughs and Ratings from a Goodreads or StoryGraph export:
// the upload, then the review of the user's draft, which they can leave and
// come back to until they apply or discard it.
const HistoryImportPage = () => {
  usePageTitle("Import Reading History");
  const { demoMode } = useAuth();
  const draftQuery = useHistoryImportDraft();
  const draft = draftQuery.data;

  const renderBody = () => {
    if (draftQuery.error && draft === undefined) {
      return (
        <QueryError fallback="Failed to load the import" query={draftQuery} />
      );
    }
    if (draft === undefined) return <LoadingSpinner />;
    if (draft === null) return <UploadPanel />;
    return <Review draft={draft} />;
  };

  return (
    <div>
      <TopNav />
      <ContentWidth
        className={cn(
          "mx-auto px-4 py-4 md:px-6 md:py-8",
          draft ? "max-w-6xl" : "max-w-4xl",
        )}
      >
        <div className="mb-3">
          <Button asChild className="mb-2 -ml-2" size="sm" variant="ghost">
            <Link to="/reading-history">
              <ArrowLeft className="h-4 w-4" />
              Reading History
            </Link>
          </Button>
          <h1 className="text-2xl font-semibold">
            {draft
              ? `Import from ${SERVICE_NAMES[draft.service]}`
              : "Import reading history"}
          </h1>
          {demoMode && (
            <p className="mt-2 text-xs text-muted-foreground">
              {DEMO_MODE_MESSAGE}
            </p>
          )}
        </div>
        {renderBody()}
      </ContentWidth>
    </div>
  );
};

export default HistoryImportPage;
