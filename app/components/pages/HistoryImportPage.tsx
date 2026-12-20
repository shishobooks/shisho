import { useIsMutating } from "@tanstack/react-query";
import {
  AlertTriangle,
  ArrowLeft,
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
import { Switch } from "@/components/ui/switch";
import { ContentWidth } from "@/contexts/ContentWidth";
import {
  DRAFT_MUTATION_KEY,
  useApplyHistoryImport,
  useDiscardHistoryImport,
  useHistoryImportDraft,
  useHistoryImportRowSessions,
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
  HistoryImportCard,
  HistoryImportCardParts,
  HistoryImportCombine,
  HistoryImportCombineKind,
  HistoryImportDuplicate,
  HistoryImportEnded,
  HistoryImportGroup,
  HistoryImportListeningPass,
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
  UpdateHistoryImportRowPayload,
} from "@/types";
import {
  formatCount,
  formatDate,
  formatDuration,
  titleWithSubtitle,
} from "@/utils/format";
import {
  afterEnd,
  clipNames,
  importCounts,
  listeningLines,
  SERVICE_NAMES,
  SERVICE_POSSESSIVES,
  SHELF_NOUNS,
  type ListeningLine,
} from "@/utils/historyImport";
import { sessionProgressLine } from "@/utils/readingStats";
import {
  readingStatusLabel,
  readThroughDatesLabel,
  readThroughOutcomeLabel,
} from "@/utils/readingStatus";

interface GroupCopy {
  title: string;
  description: string;
  // confirmAll names the group's Confirm all when "Confirm" says too
  // little about what it does.
  confirmAll?: string;
}

// The review lists rows by how sure their match is, the surest first, so
// it starts easy and the choices come later; the books staying unlinked
// come last. Each row needing a choice is confirmed as its choice is made, so that
// group has no Confirm all.
const GROUPS: {
  key: HistoryImportGroup;
  copy: GroupCopy;
  confirmAll: boolean;
}[] = [
  {
    key: "confident",
    confirmAll: true,
    copy: {
      title: "Matched",
      description: "These matched a book by its ISBN or another identifier.",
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
    key: "needs_choice",
    confirmAll: false,
    copy: {
      title: "Needs a choice",
      description:
        "Choose a match or answer the question below each book to confirm it.",
    },
  },
  {
    key: "unlinked",
    confirmAll: true,
    copy: {
      title: "Staying unlinked",
      description:
        "Shisho found no match. Keep a book unlinked to bring it in as Read-throughs you can link to a book later in Reading History. Skip it and none of it comes in.",
      // Skipping these leaves them out, so Confirm says it keeps them.
      confirmAll: "Keep all unlinked",
    },
  },
];

// A line of an Audible entry's listening, which opens the sessions it
// counts: when each ran and how far it went in the Audible title, so the
// reader can tell a start that went nowhere from the listening that counted.
const ListeningLineItem = ({
  row,
  line,
}: {
  row: HistoryImportRowResponse;
  line: ListeningLine;
}) => {
  const [open, setOpen] = useState(false);
  const query = useHistoryImportRowSessions(row.id, open);
  const id = `import-row-${row.id}-sessions-${line.pass}`;
  const sessions = query.data?.filter((s) => s.pass === line.pass);
  return (
    <li>
      <p>{line.text}</p>
      <Button
        aria-controls={open ? id : undefined}
        aria-expanded={open}
        className="mt-1 gap-1"
        onClick={() => setOpen(!open)}
        size="sm"
        variant="outline"
      >
        {open ? "Hide sessions" : "Show sessions"}
        <ChevronDown
          className={cn("h-3 w-3 transition-transform", open && "rotate-180")}
        />
      </Button>
      {open &&
        (query.error && !query.data ? (
          <QueryError
            fallback="Failed to load the listening sessions"
            query={query}
          />
        ) : !sessions ? (
          <LoadingSpinner className="py-2" />
        ) : (
          <ul
            aria-label="Listening sessions"
            className="mt-1 max-h-64 space-y-0.5 overflow-y-auto border-l pl-3 text-xs tabular-nums"
            id={id}
          >
            {sessions.map((session, i) => (
              <li key={i}>
                {[
                  formatDate(session.day),
                  formatDuration(session.seconds),
                  sessionProgressLine(session),
                ].join(" · ")}
              </li>
            ))}
          </ul>
        ))}
    </li>
  );
};

// A pass whose listening stopped partway has no outcome until the reader
// answers. Its days read like those of one underway: begun, not ended.
const passLabel = (pass: HistoryImportPass) =>
  `${
    pass.outcome === ""
      ? "Stopped partway"
      : readThroughOutcomeLabel({ outcome: pass.outcome, paused: pass.paused })
  }, ${daysLabel(pass.outcome, pass)}`;

const daysLabel = (outcome: ReadThroughOutcome | "", days: PassDays) =>
  readThroughDatesLabel({
    outcome: outcome === "" ? "underway" : outcome,
    begin_day: days.begin_day ?? undefined,
    end_day: days.end_day ?? undefined,
  });

const byLine = (authors: string[]) =>
  authors.length > 0 ? `by ${authors.join(", ")}` : "";

// An export's title and subtitle apart, as a book's page shows them: the
// export keeps both in one title, split at its first colon.
const splitTitle = (title: string): [string, string | null] => {
  const at = title.indexOf(": ");
  return at > 0 ? [title.slice(0, at), title.slice(at + 2)] : [title, null];
};

// A card's rows in the export's order, the entries it shows.
interface CardRows {
  card: HistoryImportCard;
  rows: HistoryImportRowResponse[];
}

// Whether a row is decided: skipped, or confirmed.
const decided = (row: HistoryImportRowResponse) =>
  row.target === "skip" || row.confirmed;

const skippedRow = (row: HistoryImportRowResponse) => row.target === "skip";

// The entries named by their numbers on the card: "entry 2", "entries 1
// and 2".
const entriesLabel = (numbers: number[]) => {
  if (numbers.length === 1) return `entry ${numbers[0]}`;
  const head = numbers.slice(0, -1).join(", ");
  return `entries ${head} and ${numbers[numbers.length - 1]}`;
};

// What the user chose for one of a row's passes, by its place in
// data.passes, with the defaults for a pass the row has no choice for.
const passChoice = (
  row: HistoryImportRowResponse,
  pass: number,
): HistoryImportRowPassChoice =>
  row.pass_choices[pass] ?? { keep_days: "book", duplicate: "" };

// Whether a possible duplicate is the same pass as the user has it: their
// choice, or else Shisho's call, which pairs a pass with no days with one
// that has them and keeps others separate.
const duplicateValue = (
  row: HistoryImportRowResponse,
  duplicate: HistoryImportCombine,
): HistoryImportDuplicate => {
  const chosen = passChoice(row, duplicate.pass).duplicate;
  if (chosen !== "") return chosen;
  return duplicate.undated ? "same_book_days" : "separate";
};

// A line of a card's summary, with the full text to show as a tooltip when
// it cuts long names short, a Rating to show after it, and the lines under
// it.
interface SummaryLine {
  text: string;
  title?: string;
  rating?: number;
  after?: string;
  items?: string[];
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

const SummaryItem = ({ line }: { line: SummaryLine }) => (
  <li title={line.title}>
    <ClippedText line={line} />
    {line.rating !== undefined && (
      <>
        {" "}
        <RatingValue starClassName="h-3 w-3" stars={line.rating / 4} />
      </>
    )}
    {line.after}
    {line.items && line.items.length > 0 && (
      <ul className="mt-0.5 mb-1 space-y-0.5 pl-3 text-muted-foreground">
        {line.items.map((item, i) => (
          <li key={i}>{item}</li>
        ))}
      </ul>
    )}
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

// What applying a row on the export's To Read does with To Read.
const TO_READ_LINES: Record<HistoryImportToRead, string> = {
  add: "Adds it to the end of your To Read",
  queued: "Already on your To Read, where it keeps its place",
  read: "Not added to To Read, since it has a Read-through",
  underway: "Not added to To Read, since you're reading it",
  reference: "Not added to To Read, since it's Reference",
  unlinked: "Leaves it off To Read, which needs a book in Shisho",
};

// The Lead of each kind of change to a Read-through the user has, for a
// count of them.
const combinedLead = (
  kind: HistoryImportCombineKind,
  count: number,
  possessive: string,
) => {
  const rts = formatCount(count, "Read-through");
  switch (kind) {
    case "updated":
      return `Updates ${rts} you have`;
    case "imported":
      return `Uses ${possessive} dates for ${rts} you have`;
    case "filled":
      return `Fills in missing dates on ${rts} you have`;
    case "kept":
      return `Keeps Shisho's dates for ${rts} you have`;
    case "matched":
      return count === 1
        ? `Matches ${rts} you have, which stays as it is`
        : `Matches ${rts} you have, which stay as they are`;
  }
};

const COMBINED_KINDS: HistoryImportCombineKind[] = [
  "updated",
  "imported",
  "filled",
  "kept",
  "matched",
];

// cardSummary is every change applying a card's rows makes, so the summary
// is the one place to check what an import does to a book.
const cardSummary = (
  { card, rows }: CardRows,
  serviceKey: HistoryImportService,
  includedShelves: Map<string, string>,
): SummaryLine[] => {
  const possessive = SERVICE_POSSESSIVES[serviceKey];
  const outcome = card.outcome;
  const live = rows.filter((row) => !skippedRow(row) && row.plan);
  if (!outcome || live.length === 0) return [];
  const multi = rows.length > 1;
  const numberOf = (id: number) => rows.findIndex((row) => row.id === id) + 1;
  const fromEntries = (ids: number[]) =>
    multi && ids.length > 0
      ? ` (${entriesLabel(ids.map(numberOf).sort((a, b) => a - b))})`
      : "";
  const unlinked = live.every((row) => row.target === "unlinked");
  const lines: SummaryLine[] = [];

  // A pass that stopped partway has no outcome until the user says how it
  // went, so what it brings in isn't known yet. Combined parts are asked
  // about once, for the card.
  const waiting = (passes: HistoryImportListeningPass[] | undefined) =>
    passes?.some((p) => p.asks && p.outcome === "") ?? false;
  if (
    card.parts?.combined
      ? waiting(card.parts.passes)
      : live.some((row) => waiting(row.listening?.passes))
  ) {
    lines.push({ text: "Waits for your answer below about how it ended" });
  }

  if (outcome.created.length > 0) {
    const noun = unlinked ? "unlinked Read-through" : "Read-through";
    // Unlinked ones only come in when confirmed, so say what they're for.
    const later = unlinked ? ", to link to a book later" : "";
    lines.push({
      text:
        outcome.joins > 0
          ? `Adds ${formatCount(outcome.created.length, noun)}, beside the ${outcome.joins.toLocaleString()} you have${later}`
          : `Adds ${formatCount(outcome.created.length, noun)}${later}`,
      items: outcome.created.map(
        (p) => passLabel(p.pass) + fromEntries(p.row_ids),
      ),
    });
  }

  if (!unlinked) {
    const before = outcome.status_before;
    const after = outcome.status_after;
    const joinsToRead = live.some((row) => row.plan?.to_read === "add");
    // Each entry underway on a Reference book makes its own choice, and
    // removing Reference wins over keeping it, whichever comes first.
    const choices = live
      .filter((row) => row.plan?.needs_reference_choice)
      .map((row) => row.reference);
    const decided = choices.length > 0 && choices.every((c) => c !== null);
    if (decided && choices.includes("remove_reference")) {
      lines.push({
        text:
          after && after !== "reference"
            ? `Removes Reference and marks it ${readingStatusLabel(after)}`
            : "Removes Reference",
      });
    } else if (decided && choices.every((c) => c === "finish")) {
      lines.push({ text: "Marks it finished today and keeps it Reference" });
    } else if (decided && choices.every((c) => c === "abandon")) {
      lines.push({
        text: "Marks it Did Not Finish today and keeps it Reference",
      });
    } else if (decided) {
      lines.push({
        text: "Marks it finished or Did Not Finish today and keeps it Reference",
      });
    } else if (
      // Until the Reference choice is made, the status it leaves isn't
      // known. Joining To Read says so in its own line.
      choices.length === 0 &&
      after &&
      after !== before &&
      !(joinsToRead && after === "to_read")
    ) {
      lines.push({ text: `Marks it ${readingStatusLabel(after)}` });
    }
  }

  for (const kind of COMBINED_KINDS) {
    const of = outcome.combined.filter((c) => c.kind === kind);
    if (of.length === 0) continue;
    lines.push({
      text: combinedLead(kind, of.length, possessive),
      items: of.map((c) => {
        const changed = kind === "imported" || kind === "filled";
        // A change of how it went says how it went before, too.
        const was =
          kind === "updated"
            ? `, was ${passLabel(c.before)}`
            : changed
              ? `, was ${daysLabel(c.before.outcome, c.before)}`
              : "";
        return passLabel(c.after) + was + fromEntries(c.row_ids);
      }),
    });
  }

  // A Read-through with no dates that nothing pairs with stays its own,
  // which may look like one of those the card adds.
  if (outcome.apart.length > 0) {
    lines.push({
      text: `Keeps ${formatCount(outcome.apart.length, "Read-through")} you have with no dates separate`,
      items: outcome.apart.map(passLabel),
    });
  }

  if (outcome.linked.length > 0) {
    lines.push({
      text: `Links ${formatCount(outcome.linked.length, "unlinked Read-through")} of it to the book`,
      items: outcome.linked.map(passLabel),
    });
  }

  // Listening comes in as sessions, whether or not it brings a Read-through
  // with it, as listening after a finish doesn't.
  const newSessions = live.reduce(
    (sum, row) => sum + (row.listening?.new_sessions ?? 0),
    0,
  );
  if (newSessions > 0) {
    lines.push({
      text: `Adds ${formatCount(newSessions, "listening session")}`,
    });
  }

  const rated = live.filter((row) => row.data.rating_units !== null);
  const before = outcome.rating_before;
  const after = outcome.rating_after;
  if (after !== null && after !== before) {
    const from = outcome.rating_row_id;
    lines.push(
      from === null
        ? {
            text: "Gives the book the Rating its unlinked Read-throughs have:",
            rating: after,
          }
        : {
            text: "Brings in its Rating:",
            rating: after,
            after: fromEntries([from]),
          },
    );
  } else if (rated.length > 0) {
    // An unlinked row's Rating rides on its Read-throughs, so with none
    // to hold it, it's left out.
    const nowhere =
      unlinked && outcome.created.length === 0 && outcome.joins === 0;
    lines.push(
      nowhere
        ? { text: "Leaves out its Rating, with no Read-through to keep it" }
        : after === null
          ? { text: "Keeps the Rating you have" }
          : { text: "Keeps the Rating you have:", rating: after },
    );
  }

  // What applying does with To Read, once each: any row joining it says
  // so for the book.
  const toRead = live.flatMap((row) =>
    row.plan?.to_read ? [row.plan.to_read] : [],
  );
  const reasons = toRead.includes("add") ? ["add" as const] : toRead;
  for (const reason of new Set(reasons)) {
    const position = live.find((row) => row.plan?.to_read === reason)?.plan
      ?.to_read_position;
    lines.push({
      text:
        position && reason === "add"
          ? `${TO_READ_LINES.add}, at #${position.toLocaleString()}`
          : position && reason === "queued"
            ? `Already on your To Read at #${position.toLocaleString()}, where it stays`
            : TO_READ_LINES[reason],
    });
  }

  // Lists hold Books, so rows staying unlinked have nothing to add to them.
  // Names differing only in case are one shelf, as on the server.
  const seen = new Set<string>();
  const names = (unlinked ? live : live.filter((row) => row.target === "book"))
    .flatMap((row) => row.data.shelves)
    .filter((name) => {
      const key = shelfKey(name);
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    });
  if (unlinked && names.length > 0) {
    const noun = SHELF_NOUNS[serviceKey];
    lines.push({
      text: `Leaves out its ${formatCount(names.length, noun.singular, noun.plural)}, since Lists need a book in Shisho`,
    });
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
  if (lines.length === 0) lines.push({ text: "Nothing new to bring in" });
  return lines;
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

type RowChange = Partial<{
  pass: number;
  keep_days: KeepDays;
  duplicate: HistoryImportDuplicate;
  reference: ReferenceChoice;
  outcome: ReadThroughOutcome | "";
  extra_pass: boolean;
}>;

// The answers to how an Audible pass that stopped partway ended, which its
// export can't say.
const STOPPED_CHOICES: Choice<ReadThroughOutcome>[] = [
  {
    value: "abandoned",
    label: "Did Not Finish",
    description: "You stopped listening to it.",
  },
  {
    value: "underway",
    label: "Still listening",
    description: "It stays in progress.",
  },
];

// Whether the pass at i can still be going. A book has one Read-through in
// progress at most, and only a finish ends a pass, so only the last can,
// and only while none before it, as one in Shisho, is.
const canStillGo = (passes: HistoryImportListeningPass[], i: number) =>
  i === passes.length - 1 &&
  !passes.slice(0, i).some((p) => p.outcome === "underway");

const stoppedChoices = (stillGo: boolean) =>
  stillGo ? STOPPED_CHOICES : STOPPED_CHOICES.slice(0, 1);

const stoppedQuestion = (stillGo: boolean) =>
  stillGo
    ? "Did you give up, or are you still listening?"
    : "Did you give up on it?";

// The ways a finish Shisho worked out can go instead.
const finishChoices = (stillGo: boolean): Choice<ReadThroughOutcome>[] => [
  {
    value: "finished",
    label: "Finished",
    description: "As Shisho worked it out.",
  },
  ...stoppedChoices(stillGo),
];

// How a pass with a finish Shisho worked out ended, folded behind a button
// until the user wants to change it, or has.
const FinishChoice = ({
  id,
  pass,
  stillGo,
  label,
  question,
  disabled,
  onChange,
}: {
  id: string;
  pass: HistoryImportListeningPass;
  stillGo: boolean;
  label: string;
  question: string;
  disabled: boolean;
  onChange: (outcome: ReadThroughOutcome | "") => void;
}) => {
  const [open, setOpen] = useState(false);
  if (!open && pass.outcome === "finished") {
    // In a block of its own, so the buttons of several passes stack.
    return (
      <div>
        <Button
          disabled={disabled}
          onClick={() => setOpen(true)}
          size="sm"
          variant="outline"
        >
          {label}
        </Button>
      </div>
    );
  }
  return (
    <ChoiceGroup
      choices={finishChoices(stillGo)}
      disabled={disabled}
      id={id}
      inline
      label={question}
      onChange={(value) => onChange(value === "finished" ? "" : value)}
      value={pass.outcome}
    />
  );
};

// The warning for a pass underway on a Book with a Read-through that
// ended after it began, naming that Read-through and what to do.
const EndedWarning = ({
  row,
  ended,
  service,
  numberOf,
}: {
  row: HistoryImportRowResponse;
  ended: HistoryImportEnded;
  service: string;
  numberOf: (id: number) => number;
}) => {
  const underway = row.data.passes.find((p) => p.outcome === "underway");
  const begin = underway?.begin_day ?? null;
  const verb = ended.pass.outcome === "abandoned" ? "stopping" : "finishing";
  const who =
    ended.row_id === null
      ? "Shisho has you"
      : `Entry ${numberOf(ended.row_id)} has you`;
  return (
    <div className="flex items-start gap-2 text-sm text-amber-700 dark:text-amber-400">
      <AlertTriangle aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0" />
      <p>
        {begin ? (
          <>
            {service} says you started this on {formatDate(begin)} and are still
            reading it, but {who} {verb} it after that:{" "}
            <span className="font-semibold">{passLabel(ended.pass)}</span>.
            Bringing it in adds a Read-through that's still going. Skip it if
            you finished it and {service} is out of date.
          </>
        ) : (
          <>
            {service} says you're reading this, with no start date, and {who}{" "}
            {verb} it:{" "}
            <span className="font-semibold">{passLabel(ended.pass)}</span>. Keep
            it if you started it again after that, and it comes in as a new
            Read-through that's still going. Skip it if {service} is out of
            date.
          </>
        )}
      </p>
    </div>
  );
};

// pairingsOf are the passes of row's plan that pair with a Read-through
// Shisho has: those whose days conflict, and possible duplicates.
const pairingsOf = (row: HistoryImportRowResponse) => ({
  conflicts: (row.plan?.combines ?? []).filter(
    (c) => c.conflict && c.existing_row_id === null,
  ),
  duplicates: (row.plan?.duplicates ?? []).filter(
    (c) => c.existing_row_id === null,
  ),
});

// The choices about how row's passes pair with Read-throughs Shisho has:
// whose days a conflict keeps, and whether a possible duplicate is the
// same pass.
const PairingChoices = ({
  row,
  serviceKey,
  disabled,
  onChange,
}: {
  row: HistoryImportRowResponse;
  serviceKey: HistoryImportService;
  disabled: boolean;
  onChange: (row: HistoryImportRowResponse, change: RowChange) => void;
}) => {
  const possessive = SERVICE_POSSESSIVES[serviceKey];
  const { conflicts, duplicates } = pairingsOf(row);
  const id = `import-row-${row.id}`;
  return (
    <>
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
            onChange(row, { pass: conflict.pass, keep_days: value })
          }
          value={passChoice(row, conflict.pass).keep_days}
        />
      ))}
      {duplicates.map((duplicate) => {
        const separate = {
          value: "separate" as const,
          label: "They're separate",
          description: `Adds another Read-through (${passLabel(duplicate.imported)}).`,
        };
        const keepShisho = daysLabel(
          duplicate.existing.outcome,
          duplicate.shisho_days,
        );
        const useImported = daysLabel(
          duplicate.existing.outcome,
          duplicate.imported_days,
        );
        const chosen = duplicateValue(row, duplicate);
        // Keeping Shisho's dates fills the ones it doesn't know from the
        // import, so when it knows none they come to the same dates, and
        // asking whose to keep would offer one result twice.
        const oneWay =
          duplicate.shisho_days.begin_day ===
            duplicate.imported_days.begin_day &&
          duplicate.shisho_days.end_day === duplicate.imported_days.end_day;
        return (
          <ChoiceGroup
            choices={
              oneWay
                ? [
                    separate,
                    {
                      value: "same_book_days",
                      label: "Same one",
                      description: keepShisho,
                    },
                  ]
                : [
                    separate,
                    {
                      value: "same_book_days",
                      label: "Same one, keep Shisho's dates",
                      description: keepShisho,
                    },
                    {
                      value: "same_imported_days",
                      label: `Same one, use ${possessive} dates`,
                      description: useImported,
                    },
                  ]
            }
            disabled={disabled}
            id={`${id}-duplicate-${duplicate.pass}`}
            inline
            key={`duplicate-${duplicate.pass}`}
            label={`Shisho already has a Read-through (${passLabel(duplicate.existing)}). Is it the same one?`}
            onChange={(value) =>
              onChange(row, { pass: duplicate.pass, duplicate: value })
            }
            value={
              oneWay && chosen === "same_imported_days"
                ? "same_book_days"
                : chosen
            }
          />
        );
      })}
    </>
  );
};

interface EntryChoicesProps {
  row: HistoryImportRowResponse;
  serviceKey: HistoryImportService;
  numberOf: (id: number) => number;
  // Whether the entry's passes combine with other titles' as parts, whose
  // card asks about them instead.
  combined: boolean;
  disabled: boolean;
  onChange: (row: HistoryImportRowResponse, change: RowChange) => void;
}

// The choices and warnings about one entry and the Read-throughs Shisho
// has: whose days a conflict keeps, whether a possible duplicate is the
// same pass, and what a pass underway on a Reference Book becomes. Each is
// saved as it's made.
const EntryChoices = ({
  row,
  serviceKey,
  numberOf,
  combined,
  disabled,
  onChange,
}: EntryChoicesProps) => {
  const service = SERVICE_NAMES[serviceKey];
  const plan = row.plan;
  if (!plan || skippedRow(row)) return null;
  // Combined parts are paired once for all of them, on the card.
  const { conflicts, duplicates } = combined
    ? { conflicts: [], duplicates: [] }
    : pairingsOf(row);
  const id = `import-row-${row.id}`;
  // Audible passes that stopped partway, which wait for the user to say how
  // they ended, and those with a finish Shisho worked out, which the user
  // can change. Combined parts are asked about on the card.
  const passes = combined ? [] : (row.listening?.passes ?? []);
  const stopped = passes.flatMap((pass, i) => (pass.asks ? [{ pass, i }] : []));
  const finishes = passes.flatMap((pass, i) =>
    pass.finish !== "none" && !pass.from_shisho ? [{ pass, i }] : [],
  );
  // Listening after a finish, which can be a Read-through of its own.
  const extraPass = row.listening?.passes.some((pass) => pass.extra) ?? false;
  const hasExtra = extraPass || (row.listening?.extra.sessions ?? 0) > 0;
  if (
    conflicts.length === 0 &&
    duplicates.length === 0 &&
    stopped.length === 0 &&
    finishes.length === 0 &&
    !hasExtra &&
    !plan.needs_reference_choice &&
    !plan.ended
  ) {
    return null;
  }
  const several = passes.length > 1;
  return (
    <div className="space-y-4 border-t p-3">
      {finishes.map(({ pass, i }) => (
        <FinishChoice
          disabled={disabled}
          id={`${id}-finish-${i}`}
          key={`finish-${i}`}
          label={
            several
              ? `Change how the Read-through (${passLabel({ ...pass, paused: false })}) ended`
              : "Change how it ended"
          }
          onChange={(outcome) => onChange(row, { pass: i, outcome })}
          pass={pass}
          question={
            several
              ? `How did the Read-through (${daysLabel("finished", pass)}) end?`
              : "How did it end?"
          }
          stillGo={canStillGo(passes, i)}
        />
      ))}
      {hasExtra && (
        <div className="flex items-center gap-2">
          <Switch
            checked={extraPass}
            disabled={disabled}
            id={`${id}-extra`}
            onCheckedChange={(checked) =>
              onChange(row, { extra_pass: checked })
            }
          />
          <Label htmlFor={`${id}-extra`}>
            Count the listening {afterEnd(passes)} as a Read-through of its own
          </Label>
        </div>
      )}
      {stopped.map(({ pass, i }) => (
        <ChoiceGroup
          choices={stoppedChoices(canStillGo(passes, i))}
          disabled={disabled}
          id={`${id}-outcome-${i}`}
          inline
          key={`outcome-${i}`}
          label={
            pass.extra
              ? `You stopped partway through listening again. ${stoppedQuestion(canStillGo(passes, i))}`
              : `${service} shows you stopped partway through. ${stoppedQuestion(canStillGo(passes, i))}`
          }
          onChange={(value) => onChange(row, { pass: i, outcome: value })}
          value={pass.outcome}
        />
      ))}
      {!combined && (
        <PairingChoices
          disabled={disabled}
          onChange={onChange}
          row={row}
          serviceKey={serviceKey}
        />
      )}
      {plan.needs_reference_choice && (
        <ChoiceGroup
          choices={REFERENCE_CHOICES}
          disabled={disabled}
          id={`${id}-reference`}
          inline
          label={`${service} says you're reading this book. It's marked Reference in Shisho, so it can't be in progress. What should change?`}
          onChange={(value) => onChange(row, { reference: value })}
          value={row.reference ?? ""}
        />
      )}
      {plan.ended && (
        <EndedWarning
          ended={plan.ended}
          numberOf={numberOf}
          row={row}
          service={service}
        />
      )}
    </div>
  );
};

interface SharedChoicesProps {
  rows: HistoryImportRowResponse[];
  numberOf: (id: number) => number;
  disabled: boolean;
  onChange: (row: HistoryImportRowResponse, change: RowChange) => void;
}

// The choices between two entries of a card: whose days a pass both have
// keeps, and whether two passes are the same one. Each belongs to the
// later entry, whose plan pairs with the earlier one's.
const SharedChoices = ({
  rows,
  numberOf,
  disabled,
  onChange,
}: SharedChoicesProps) => {
  const live = rows.filter((row) => !skippedRow(row) && row.plan);
  const conflicts = live.flatMap((row) =>
    (row.plan?.combines ?? [])
      .filter((c) => c.conflict && c.existing_row_id !== null)
      .map((c) => ({ row, c })),
  );
  const duplicates = live.flatMap((row) =>
    (row.plan?.duplicates ?? [])
      .filter((c) => c.existing_row_id !== null)
      .map((c) => ({ row, c })),
  );
  if (conflicts.length === 0 && duplicates.length === 0) return null;
  return (
    <div className="space-y-4 rounded-md border bg-card p-3">
      {conflicts.map(({ row, c }) => {
        const earlier = numberOf(c.existing_row_id ?? 0);
        const later = numberOf(row.id);
        return (
          <ChoiceGroup
            choices={[
              {
                value: "book",
                label: `Entry ${earlier}'s dates`,
                description: daysLabel(c.existing.outcome, c.shisho_days),
              },
              {
                value: "read_through",
                label: `Entry ${later}'s dates`,
                description: daysLabel(c.existing.outcome, c.imported_days),
              },
            ]}
            disabled={disabled}
            id={`import-row-${row.id}-days-${c.pass}`}
            inline
            key={`days-${row.id}-${c.pass}`}
            label={`Entries ${earlier} and ${later} are one Read-through with different dates. Which should Shisho keep?`}
            onChange={(value) =>
              onChange(row, { pass: c.pass, keep_days: value })
            }
            value={passChoice(row, c.pass).keep_days}
          />
        );
      })}
      {duplicates.map(({ row, c }) => {
        const earlier = numberOf(c.existing_row_id ?? 0);
        const later = numberOf(row.id);
        return (
          <ChoiceGroup
            choices={[
              {
                value: "separate",
                label: "They're separate",
                description: "Each is a Read-through of its own.",
              },
              {
                value: "same_book_days",
                label: `Same one, keep entry ${earlier}'s dates`,
                description: daysLabel(c.existing.outcome, c.shisho_days),
              },
              {
                value: "same_imported_days",
                label: `Same one, keep entry ${later}'s dates`,
                description: daysLabel(c.existing.outcome, c.imported_days),
              },
            ]}
            disabled={disabled}
            id={`import-row-${row.id}-duplicate-${c.pass}`}
            inline
            key={`duplicate-${row.id}-${c.pass}`}
            label={`Entry ${earlier} has a Read-through (${passLabel(c.existing)}), and entry ${later} has one (${passLabel(c.imported)}). Are they the same one?`}
            onChange={(value) =>
              onChange(row, { pass: c.pass, duplicate: value })
            }
            value={duplicateValue(row, c)}
          />
        );
      })}
    </div>
  );
};

interface EntryProps {
  row: HistoryImportRowResponse;
  number: number | null;
  combined: boolean;
  serviceKey: HistoryImportService;
  numberOf: (id: number) => number;
  onChoose: (row: HistoryImportRowResponse) => void;
  onChange: (row: HistoryImportRowResponse, change: RowChange) => void;
  update: (
    row: HistoryImportRowResponse,
    payload: UpdateRow,
    fallback: string,
  ) => void;
  pending: boolean;
}

type UpdateRow = Omit<UpdateHistoryImportRowPayload, "today">;

// One entry of the export on a card: what the export says, and its own
// Change and Skip.
const Entry = ({
  row,
  number,
  combined,
  serviceKey,
  numberOf,
  onChoose,
  onChange,
  update,
  pending,
}: EntryProps) => {
  const shelfNoun = SHELF_NOUNS[serviceKey];
  const skipped = skippedRow(row);
  const [title, subtitle] = splitTitle(row.data.title);
  // Entries of one card can share a title, so its buttons name the number.
  const name =
    number === null ? row.data.title : `entry ${number}, ${row.data.title}`;

  // Undoing a skip puts the row back where it went, or where it matched,
  // still to be confirmed; one that matched several Books asks which.
  const undoSkip = () => {
    const back =
      row.book ?? (row.candidates.length === 1 ? row.candidates[0] : null);
    if (row.group === "unlinked" && !row.book) {
      update(
        row,
        { target: "unlinked", confirmed: false },
        "Failed to undo the skip",
      );
    } else if (back) {
      update(
        row,
        { target: "book", book_id: back.book.id, confirmed: false },
        "Failed to undo the skip",
      );
    } else {
      onChoose(row);
    }
  };

  return (
    <li className="rounded-md border bg-card">
      <div className="flex flex-col gap-3 p-3 sm:flex-row sm:items-start">
        {number !== null && (
          <span
            aria-hidden="true"
            className="flex size-5 shrink-0 items-center justify-center rounded-full bg-secondary text-xs font-semibold text-secondary-foreground"
          >
            {number}
          </span>
        )}
        <div className={cn("min-w-0 grow", skipped && "opacity-60")}>
          <div className="flex flex-wrap items-center gap-x-2">
            <h4 className="font-semibold">
              {number !== null && (
                <span className="sr-only">Entry {number}: </span>
              )}
              {title}
            </h4>
            {row.data.rating_units !== null && (
              <RatingValue stars={row.data.rating_units / 4} />
            )}
            {skipped && <Badge variant="secondary">Skipped</Badge>}
          </div>
          {subtitle && <p className="text-muted-foreground">{subtitle}</p>}
          {row.data.authors.length > 0 && (
            <p className="text-muted-foreground">{byLine(row.data.authors)}</p>
          )}
          <ul className="mt-1 space-y-1 text-muted-foreground">
            {row.listening
              ? listeningLines(row).map((line) => (
                  <ListeningLineItem key={line.pass} line={line} row={row} />
                ))
              : row.data.passes.map((pass, i) => (
                  <li key={i}>{passLabel(pass)}</li>
                ))}
            {row.to_read_place !== null && (
              <li>To Read, #{row.to_read_place.toLocaleString()}</li>
            )}
            {row.data.shelves.length > 0 && (
              <ClippedLine line={shelvesLine(row.data.shelves, shelfNoun)} />
            )}
          </ul>
        </div>
        <div className="flex shrink-0 flex-wrap items-center justify-end gap-2">
          <Button onClick={() => onChoose(row)} size="sm" variant="outline">
            Change <span className="sr-only">where {name} goes</span>
          </Button>
          {skipped ? (
            <Button
              disabled={pending}
              onClick={undoSkip}
              size="sm"
              variant="ghost"
            >
              Undo skip <span className="sr-only">{name}</span>
            </Button>
          ) : (
            <Button
              disabled={pending}
              onClick={() =>
                update(row, { target: "skip" }, "Failed to skip the book")
              }
              size="sm"
              variant="ghost"
            >
              Skip <span className="sr-only">{name}</span>
            </Button>
          )}
          {row.data.listening?.left_out && (
            <Button
              disabled={pending}
              onClick={() =>
                update(row, { left_out: true }, "Failed to leave the title out")
              }
              size="sm"
              variant="ghost"
            >
              Leave out <span className="sr-only">{name}</span>
            </Button>
          )}
        </div>
      </div>
      <EntryChoices
        combined={combined}
        disabled={pending}
        numberOf={numberOf}
        onChange={onChange}
        row={row}
        serviceKey={serviceKey}
      />
    </li>
  );
};

// What the switch combining a Book's titles does as it stands, from what
// their titles say and whether the user turned it the other way.
const switchHint = ({ numbered, combined }: HistoryImportCardParts) => {
  if (numbered) {
    return combined
      ? "Their titles say they're parts of one book, so Shisho combines them. Turn this off if they're separate."
      : "Their titles say they're parts of one book, but you've kept them separate. Turn this on to combine them.";
  }
  return combined
    ? "Their titles don't say they're parts of one book, but you've combined them. Turn this off to keep them separate, as for two editions."
    : "Their titles don't say they're parts of one book, so Shisho keeps them separate, as for two editions. Turn this on if they're parts.";
};

// Whether a card's Audible titles combine into one Read-through as parts
// of one book, and how the combined listening ended when not every part
// was finished.
const PartsChoices = ({
  parts,
  rows,
  serviceKey,
  disabled,
  onCombine,
  onAnswer,
  onChange,
}: {
  parts: HistoryImportCardParts;
  rows: HistoryImportRowResponse[];
  serviceKey: HistoryImportService;
  disabled: boolean;
  onCombine: (combine: boolean) => void;
  onAnswer: (outcome: ReadThroughOutcome | "", pass: number) => void;
  onChange: (row: HistoryImportRowResponse, change: RowChange) => void;
}) => {
  const id = `import-card-${parts.row_id}-parts`;
  const titles = rows.filter((row) => row.listening && !skippedRow(row)).length;
  return (
    <div className="space-y-4 rounded-md border bg-card p-3">
      <div className="space-y-1">
        <div className="flex items-center gap-2">
          <Switch
            checked={parts.combined}
            disabled={disabled}
            id={id}
            onCheckedChange={onCombine}
          />
          <Label htmlFor={id}>
            Combine the {titles.toLocaleString()} titles into one Read-through
          </Label>
        </div>
        <p className="text-muted-foreground">{switchHint(parts)}</p>
      </div>
      {parts.combined &&
        parts.passes.map((pass, k) =>
          pass.asks ? (
            <ChoiceGroup
              choices={stoppedChoices(canStillGo(parts.passes, k))}
              disabled={disabled}
              id={`${id}-outcome-${k}`}
              inline
              key={`outcome-${k}`}
              label={
                parts.passes.length > 1
                  ? `Not every part of the combined Read-through (${daysLabel("finished", pass)}) was finished. ${stoppedQuestion(canStillGo(parts.passes, k))}`
                  : `Not every part was finished. ${stoppedQuestion(canStillGo(parts.passes, k))}`
              }
              onChange={(value) => onAnswer(value, k)}
              value={pass.outcome}
            />
          ) : pass.finish !== "none" && !pass.from_shisho ? (
            <FinishChoice
              disabled={disabled}
              id={`${id}-finish-${k}`}
              key={`finish-${k}`}
              label={
                parts.passes.length > 1
                  ? `Change how the combined Read-through (${passLabel({ ...pass, paused: false })}) ended`
                  : "Change how the combined Read-through ended"
              }
              onChange={(outcome) => onAnswer(outcome, k)}
              pass={pass}
              question={
                parts.passes.length > 1
                  ? `How did the combined Read-through (${daysLabel("finished", pass)}) end?`
                  : "How did it end?"
              }
              stillGo={canStillGo(parts.passes, k)}
            />
          ) : null,
        )}
      {parts.combined &&
        rows
          .filter((row) => !skippedRow(row))
          .map((row) => (
            <PairingChoices
              disabled={disabled}
              key={`pairing-${row.id}`}
              onChange={onChange}
              row={row}
              serviceKey={serviceKey}
            />
          ))}
    </div>
  );
};

interface ImportCardProps {
  draftId: number;
  cardRows: CardRows;
  serviceKey: HistoryImportService;
  includedShelves: Map<string, string>;
  onChoose: (row: HistoryImportRowResponse) => void;
  // Called on a choice in the card, so the section holding it stays open
  // even when that choice decides its last book.
  onAnswer: () => void;
}

// One card of the review: a Book, or where its rows go instead, with what
// applying them does, and the export's entries going there below.
const ImportCard = ({
  draftId,
  cardRows,
  serviceKey,
  includedShelves,
  onChoose,
  onAnswer,
}: ImportCardProps) => {
  const service = SERVICE_NAMES[serviceKey];
  const { card, rows } = cardRows;
  const updateMutation = useUpdateHistoryImportRow();
  const bulkMutation = useUpdateHistoryImportRows();
  // The library tells copies apart only when the user has more than one.
  const showLibrary = (useUserLibraries().data?.length ?? 0) > 1;
  const multi = rows.length > 1;
  const numberOf = (id: number) => rows.findIndex((row) => row.id === id) + 1;
  const live = rows.filter((row) => !skippedRow(row));
  const confirmed = live.length > 0 && live.every((row) => row.confirmed);
  const confirmable =
    live.some((row) => !row.confirmed) &&
    live.every((row) => row.confirmed || row.ready);
  const pending = updateMutation.isPending || bulkMutation.isPending;
  // A decided card folds to a line, out of the way, until opened again.
  // Opening or closing one by hand holds until it's confirmed or reopened
  // for review.
  const [openedByHand, setOpenedByHand] = useState<boolean | null>(null);
  const settled = rows.every(decided);
  const open = openedByHand ?? !settled;
  // The Book the card is of, which a skipped row keeps too.
  const book = rows.find((row) => row.book && row.target !== "unlinked")?.book;
  // The entry that says where the card goes: a skipped one goes nowhere.
  const first = live[0] ?? rows[0];
  // Confirming a card with no match is what keeps it to link later.
  const keepsUnlinked =
    live.length > 0 && live.every((row) => row.target === "unlinked");

  const update = async (
    row: HistoryImportRowResponse,
    payload: UpdateRow,
    fallback: string,
  ) => {
    try {
      await updateMutation.mutateAsync({ rowId: row.id, payload });
    } catch (error) {
      toastRequestError(error, fallback);
    }
  };

  const change = (row: HistoryImportRowResponse, payload: RowChange) => {
    // Answering how a pass ended confirms the card, which stays open so the
    // user sees what the answer brings in.
    if (payload.outcome !== undefined) setOpenedByHand(true);
    onAnswer();
    return update(row, payload, "Failed to save the choice");
  };

  const confirm = async () => {
    setOpenedByHand(null);
    try {
      await bulkMutation.mutateAsync({
        id: draftId,
        card: card.id,
        row_ids: card.row_ids,
        card_book_id: card.book_id ?? undefined,
        confirm: true,
      });
    } catch (error) {
      toastRequestError(error, "Failed to confirm the book");
    }
  };

  const combineParts = async (combine: boolean) => {
    onAnswer();
    try {
      await bulkMutation.mutateAsync({
        id: draftId,
        card: card.id,
        row_ids: card.row_ids,
        card_book_id: card.book_id ?? undefined,
        combine_parts: combine,
      });
    } catch (error) {
      toastRequestError(error, "Failed to save the choice");
    }
  };

  const unconfirm = async () => {
    setOpenedByHand(null);
    try {
      await bulkMutation.mutateAsync({
        id: draftId,
        card: card.id,
        row_ids: card.row_ids,
        card_book_id: card.book_id ?? undefined,
        unconfirm: true,
      });
    } catch (error) {
      toastRequestError(error, "Failed to undo the confirm");
    }
  };

  const renderTarget = () => {
    if (book) {
      return (
        <>
          <span className="flex flex-wrap items-center gap-x-2">
            <Link
              className="font-semibold hover:underline"
              to={`/libraries/${book.book.library_id}/books/${book.book.id}`}
            >
              {book.title}
            </Link>
            {card.rating !== null && <RatingValue stars={card.rating / 4} />}
          </span>
          {book.subtitle && (
            <span className="block text-muted-foreground">{book.subtitle}</span>
          )}
          {book.authors.length > 0 && (
            <span className="block text-muted-foreground">
              {byLine(book.authors)}
            </span>
          )}
        </>
      );
    }
    if (live.length === 0) {
      return <span className="text-muted-foreground">Skipped</span>;
    }
    if (first.target === "unlinked" && !first.plan) {
      // The Unlinked Read-through it joined was linked or deleted since.
      return (
        <span className="font-medium text-amber-700 dark:text-amber-400">
          The unlinked Read-throughs this was going with are gone. Choose where
          it goes.
        </span>
      );
    }
    if (first.target === "unlinked") {
      return (
        <span className="flex min-w-0 items-center gap-1 text-muted-foreground">
          <Unlink aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />
          {first.unlinked
            ? `Unlinked, with your Read-throughs of ${first.unlinked.title}`
            : "Unlinked"}
        </span>
      );
    }
    const ambiguous = first.candidates.length > 1;
    return (
      <span className="font-medium text-amber-700 dark:text-amber-400">
        {ambiguous
          ? `Matched ${formatCount(first.candidates.length, "book")}: choose one`
          : "Choose where this goes"}
      </span>
    );
  };

  const summary = cardSummary(cardRows, serviceKey, includedShelves);
  // Its name has the subtitle, which tells volumes of a series apart.
  const heading = book
    ? titleWithSubtitle(book.title, book.subtitle)
    : first.data.title;
  const placeholder = (
    <span
      aria-hidden="true"
      className={cn(
        "flex shrink-0 items-center justify-center rounded-sm border border-dashed text-muted-foreground",
        open ? "h-16 w-11" : "h-10 w-7",
      )}
    >
      {live.length > 0 && first.target === "unlinked" ? (
        <Unlink className="size-4" />
      ) : (
        "?"
      )}
    </span>
  );
  const badge = confirmed ? (
    <Badge variant="success">
      <CircleCheck aria-hidden="true" className="h-3.5 w-3.5" />
      {keepsUnlinked ? "Kept unlinked" : "Confirmed"}
    </Badge>
  ) : live.length === 0 ? (
    <Badge variant="secondary">Skipped</Badge>
  ) : null;
  const toggle = (
    <Button
      aria-expanded={open}
      onClick={() => setOpenedByHand(!open)}
      size="icon"
      variant="ghost"
    >
      <ChevronDown
        aria-hidden="true"
        className={cn("size-4 transition-transform", open && "rotate-180")}
      />
      <span className="sr-only">
        {open ? "Hide" : "Show"} {heading}
      </span>
    </Button>
  );

  if (!open) {
    return (
      <li
        aria-label={heading}
        className="flex items-center gap-3 rounded-md border bg-card p-2 pl-3 text-sm"
      >
        {book ? (
          <ReadThroughCover book={book.book} className="h-10 w-7" />
        ) : (
          placeholder
        )}
        <div className="min-w-0 grow">
          <p className="truncate font-medium">
            {book ? titleWithSubtitle(book.title, book.subtitle) : heading}
          </p>
          <p className="truncate text-muted-foreground">
            {summary.length > 0
              ? summary.map((line, i) => (
                  <span key={line.text}>
                    {i > 0 && " · "}
                    <ClippedText
                      line={{ ...line, text: line.text.replace(/:$/, "") }}
                    />
                    {line.rating !== undefined && (
                      <>
                        {" "}
                        <RatingValue
                          starClassName="h-3 w-3"
                          stars={line.rating / 4}
                        />
                      </>
                    )}
                  </span>
                ))
              : `Nothing from ${service} comes in`}
          </p>
        </div>
        {badge}
        {toggle}
      </li>
    );
  }

  return (
    <li
      aria-label={heading}
      className="rounded-md border bg-card text-sm wrap-anywhere"
    >
      <div className="grid gap-3 p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]">
        <div className="flex min-w-0 gap-3">
          {book ? <ReadThroughCover book={book.book} /> : placeholder}
          <div className="min-w-0">
            <p className="mb-1 text-xs font-medium text-primary">
              In Shisho
              {showLibrary && book?.library_name && (
                <span className="text-muted-foreground">
                  {" · "}
                  {book.library_name}
                </span>
              )}
            </p>
            <h3 className="min-w-0">{renderTarget()}</h3>
          </div>
        </div>
        {summary.length > 0 ? (
          <ul
            aria-label="What importing does"
            className="space-y-0.5 self-start border-l-2 border-primary/50 pl-2"
          >
            {summary.map((line) => (
              <SummaryItem key={line.text} line={line} />
            ))}
          </ul>
        ) : live.length === 0 ? (
          <p className="self-start text-muted-foreground">
            Skipped: nothing from {service} comes in for this book in this
            import, and what Shisho has stays as it is.
          </p>
        ) : (
          <span />
        )}
        <div className="flex items-center justify-end gap-2 self-start">
          {badge}
          {confirmed && (
            <Button
              disabled={pending}
              onClick={unconfirm}
              size="sm"
              variant="ghost"
            >
              {keepsUnlinked ? "Undo keep" : "Undo confirm"}{" "}
              <span className="sr-only">{heading}</span>
            </Button>
          )}
          {!confirmed && confirmable && (
            <Button
              disabled={pending}
              onClick={confirm}
              size="sm"
              variant="secondary"
            >
              {keepsUnlinked ? "Keep unlinked" : "Confirm"}{" "}
              <span className="sr-only">{heading}</span>
            </Button>
          )}
          {toggle}
        </div>
      </div>
      <div className="space-y-2 border-t bg-muted/40 p-3 md:px-4">
        <p className="text-xs font-medium text-muted-foreground">
          From {service}
          {multi && ` · ${formatCount(rows.length, "entry", "entries")}`}
        </p>
        <ul className="space-y-2">
          {rows.map((row, i) => (
            <Entry
              combined={card.parts?.combined ?? false}
              key={row.id}
              number={multi ? i + 1 : null}
              numberOf={numberOf}
              onChange={change}
              onChoose={onChoose}
              pending={pending}
              row={row}
              serviceKey={serviceKey}
              update={update}
            />
          ))}
        </ul>
        {card.parts && (
          <PartsChoices
            disabled={pending}
            onAnswer={(outcome, pass) => {
              const lead = rows.find((row) => row.id === card.parts?.row_id);
              if (lead) void change(lead, { pass, outcome });
            }}
            onChange={change}
            onCombine={combineParts}
            parts={card.parts}
            rows={rows}
            serviceKey={serviceKey}
          />
        )}
        <SharedChoices
          disabled={pending}
          numberOf={numberOf}
          onChange={change}
          rows={rows}
        />
      </div>
    </li>
  );
};

interface GroupSectionProps {
  draftId: number;
  group: (typeof GROUPS)[number];
  cards: CardRows[];
  serviceKey: HistoryImportService;
  includedShelves: Map<string, string>;
  onChoose: (row: HistoryImportRowResponse) => void;
}

const GroupSection = ({
  draftId,
  group,
  cards,
  serviceKey,
  includedShelves,
  onChoose,
}: GroupSectionProps) => {
  const bulkMutation = useUpdateHistoryImportRows();
  const [skipping, setSkipping] = useState(false);
  const headingId = `import-group-${group.key}`;
  const rows = cards.flatMap((c) => c.rows);
  // Audible's listening history alone names no authors, so its titles are
  // matched by title alone.
  const authorless = rows.filter((row) => row.data.authors.length === 0);
  const description =
    group.key !== "suggested" || authorless.length === 0
      ? group.copy.description
      : authorless.length === rows.length
        ? "Check the matches Shisho found by title alone, since the export names no authors."
        : "Check the matches Shisho found by title and author, or by title alone where the export names no author.";
  // Keeping the books staying unlinked leaves one the user pointed at a
  // book, as the server does.
  const confirmable = rows.filter(
    (row) =>
      !row.confirmed &&
      row.ready &&
      (group.key !== "unlinked" || row.target === "unlinked"),
  );
  const skippable = cards.filter((c) => c.rows.some((row) => !skippedRow(row)));
  // A section whose every book is decided starts closed, as a card does.
  const [openedByHand, setOpenedByHand] = useState<boolean | null>(null);
  const open = openedByHand ?? !rows.every(decided);
  const listId = `import-group-${group.key}-books`;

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
          <div className="flex items-center gap-1">
            <h2 className="text-xl font-semibold" id={headingId}>
              {group.copy.title}{" "}
              <Badge variant="secondary">
                {formatCount(cards.length, "book")}
              </Badge>
            </h2>
            <Button
              aria-controls={listId}
              aria-expanded={open}
              onClick={() => setOpenedByHand(!open)}
              size="icon"
              variant="ghost"
            >
              <ChevronDown
                aria-hidden="true"
                className={cn(
                  "size-4 transition-transform",
                  open && "rotate-180",
                )}
              />
              <span className="sr-only">
                {open ? "Hide" : "Show"} {group.copy.title}
              </span>
            </Button>
          </div>
          <p className="text-sm text-muted-foreground">{description}</p>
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
              {group.copy.confirmAll ?? (
                <>
                  Confirm all{" "}
                  <span className="sr-only">{group.copy.title}</span>
                </>
              )}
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
      {/* The list stays for the toggle to point at, with its cards only
          while it's open. */}
      <ul className="space-y-3" hidden={!open} id={listId}>
        {open &&
          cards.map((cardRows) => (
            <ImportCard
              cardRows={cardRows}
              draftId={draftId}
              includedShelves={includedShelves}
              key={cardRows.card.id}
              onAnswer={() => setOpenedByHand(true)}
              onChoose={onChoose}
              serviceKey={serviceKey}
            />
          ))}
      </ul>
    </section>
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
  const position = row.plan?.to_read_position;
  if (row.plan?.to_read === "add" && position) {
    return `${TO_READ_SHORT.add} at #${position.toLocaleString()}`;
  }
  if (row.plan?.to_read === "queued" && position) {
    return `${TO_READ_SHORT.queued}, at #${position.toLocaleString()}`;
  }
  if (row.plan?.to_read) return TO_READ_SHORT[row.plan.to_read];
  return "Choose a book first";
};

// Whether a row on the export's To Read has no book in Shisho to add:
// staying unlinked, or skipped with none.
const notInShisho = (row: HistoryImportRowResponse) =>
  row.target === "unlinked" || (row.target === "skip" && !row.book);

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
  // Most of an export's To Read is often books Shisho doesn't have, which
  // add nothing, so the order leaves them out until asked.
  const [showMissing, setShowMissing] = useState(false);
  const service = SERVICE_NAMES[draft.service];
  const possessive = SERVICE_POSSESSIVES[draft.service];
  const queued = draft.rows
    .filter((row) => row.to_read_place !== null)
    .sort((a, b) => (a.to_read_place ?? 0) - (b.to_read_place ?? 0));
  if (queued.length === 0) return null;
  const positions = queued.flatMap((row) =>
    row.target !== "skip" &&
    row.plan?.to_read === "add" &&
    row.plan.to_read_position
      ? [row.plan.to_read_position]
      : [],
  );
  const joining = positions.length;
  const shown = showMissing
    ? queued
    : queued.filter((row) => !notInShisho(row));
  const missing =
    queued.length - queued.filter((row) => !notInShisho(row)).length;
  const range =
    joining === 0
      ? ""
      : joining === 1
        ? `, at #${positions[0].toLocaleString()}`
        : `, at #${Math.min(...positions).toLocaleString()} to #${Math.max(...positions).toLocaleString()}`;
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
          : `Applying adds ${formatCount(joining, "book")} to the end of your To Read${range}, in ${possessive} order.`}
      </p>
      {open && missing > 0 && (
        <div className="mt-3 flex items-center gap-2">
          <Switch
            checked={showMissing}
            id="import-to-read-missing"
            onCheckedChange={setShowMissing}
          />
          <Label htmlFor="import-to-read-missing">
            Include the {formatCount(missing, "book")} not in Shisho
          </Label>
        </div>
      )}
      {/* The list stays for the toggle to point at, and its rows render only
          while it's open, since an export's To Read can run to hundreds. */}
      <ol
        aria-labelledby="import-to-read"
        className="mt-3 max-h-64 divide-y overflow-y-auto rounded-md border wrap-anywhere focus-visible:ring-1 focus-visible:ring-ring"
        hidden={!open}
        id={listId}
        tabIndex={0}
      >
        {open && shown.length === 0 && (
          <li className="px-3 py-2 text-muted-foreground">
            None of these books are in Shisho.
          </li>
        )}
        {open &&
          shown.map((row) => (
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

// The Audible titles with too little listening to count, which applying
// leaves out unless the user brings one in.
const LeftOutSection = ({ draft }: { draft: HistoryImportResponse }) => {
  const [open, setOpen] = useState(false);
  const updateMutation = useUpdateHistoryImportRow();
  const leftOut = draft.rows.filter((row) => row.left_out);
  if (leftOut.length === 0) return null;
  const listId = "import-left-out-titles";

  const bringIn = async (row: HistoryImportRowResponse) => {
    try {
      await updateMutation.mutateAsync({
        rowId: row.id,
        payload: { left_out: false },
      });
    } catch (error) {
      toastRequestError(error, "Failed to bring in the title");
    }
  };

  return (
    <section aria-labelledby="import-left-out" className="p-3 md:p-4">
      <div className="flex flex-wrap items-center justify-between gap-x-2">
        <h2 className="font-semibold" id="import-left-out">
          Left out
        </h2>
        <ReviewToggle
          controls={listId}
          label="the titles"
          onToggle={() => setOpen(!open)}
          open={open}
        />
      </div>
      <p className="text-muted-foreground">
        {formatCount(leftOut.length, "title")} with under 5 minutes of
        listening, which applying leaves out. Bring one in to review it like the
        others.
      </p>
      <ul
        aria-labelledby="import-left-out"
        className="mt-3 max-h-64 divide-y overflow-y-auto rounded-md border wrap-anywhere focus-visible:ring-1 focus-visible:ring-ring"
        hidden={!open}
        id={listId}
        tabIndex={0}
      >
        {open &&
          leftOut.map((row) => (
            <li className="flex items-center gap-2 px-3 py-2" key={row.id}>
              <span className="min-w-0 grow">
                <span className="font-medium">{row.data.title}</span>
                {row.listening && (
                  <span className="block text-muted-foreground">
                    {formatDuration(row.listening.seconds)} in{" "}
                    {formatCount(row.listening.sessions, "session")}
                  </span>
                )}
              </span>
              <Button
                disabled={updateMutation.isPending}
                onClick={() => bringIn(row)}
                size="sm"
                variant="outline"
              >
                Bring in <span className="sr-only">{row.data.title}</span>
              </Button>
            </li>
          ))}
      </ul>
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
  // The review counts books by card: the rows going to one place.
  const rowsById = new Map(draft.rows.map((row) => [row.id, row]));
  const cards: CardRows[] = draft.cards.map((card) => ({
    card,
    rows: card.row_ids.flatMap((id) => {
      const row = rowsById.get(id);
      return row ? [row] : [];
    }),
  }));
  const undecidedCards = cards.filter((c) =>
    c.rows.some((row) => !decided(row)),
  ).length;
  const reviewed = cards.length - undecidedCards;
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
      toast.success(`Imported from ${service}: ${importCounts(applied)}`);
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
              {undecidedCards === 0
                ? "Every book is decided."
                : `${formatCount(undecidedCards, "book")} left to confirm or skip.`}
            </p>
            <span className="text-xs text-muted-foreground">
              {reviewed.toLocaleString()} of {formatCount(cards.length, "book")}{" "}
              reviewed
            </span>
          </div>
          <Progress
            aria-label="Books reviewed"
            className="h-1.5"
            value={cards.length ? (100 * reviewed) / cards.length : 100}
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
      {/* Keyed by the draft, so one replaced from another tab starts with
          its sections closed. */}
      <div
        className="divide-y rounded-md border bg-card text-sm empty:hidden"
        key={draft.id}
      >
        <ToReadSection draft={draft} />
        <ShelvesSection draft={draft} />
        <LeftOutSection draft={draft} />
      </div>
      {GROUPS.map((group) => {
        const inGroup = cards.filter((c) => c.card.section === group.key);
        if (inGroup.length === 0) return null;
        return (
          // Keyed by the draft too, so a draft replaced from another tab
          // closes a Skip all dialog left open on the old one.
          <GroupSection
            cards={inGroup}
            draftId={draft.id}
            group={group}
            includedShelves={includedShelves}
            key={`${draft.id}-${group.key}`}
            onChoose={setChoosing}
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
              Upload a Goodreads or StoryGraph CSV, or your Audible.zip
            </h2>
            <p className="mt-1 max-w-prose text-sm text-muted-foreground">
              Review each book before adding Read-throughs, Ratings, To Read,
              shelves as Lists, and Audible listening to Shisho. You can keep
              history for books outside your libraries, too.
            </p>
          </div>
        </div>
        <div className="mt-5 flex flex-wrap items-center gap-3 sm:ml-12">
          <input
            accept=".csv,text/csv,.zip,application/zip"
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
        <h2 className="text-lg font-semibold">How to get your export</h2>
        <div className="mt-4 grid gap-6 sm:grid-cols-2 lg:grid-cols-3">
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
          <div>
            <h3 className="font-medium">Audible</h3>
            <ol className="mt-2 list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
              <li>
                Open Amazon's{" "}
                <a
                  className="underline underline-offset-2 hover:text-foreground"
                  href="https://www.amazon.com/hz/privacy-central/data-requests/preview.html"
                  rel="noreferrer"
                  target="_blank"
                >
                  data request page
                </a>{" "}
                and request your Audible data.
              </li>
              <li>Confirm the request from the email Amazon sends.</li>
              <li>
                Download Audible.zip when it arrives, which can take up to a
                month, and upload it as it is.
              </li>
            </ol>
            <p className="mt-3 text-sm text-muted-foreground">
              Shisho reads only the listening history and library files in it.
              Audible logs the day of each listening session but not the time.
              If Safari unzipped the download, zip the folder again or upload
              Listening History.csv from it.
            </p>
          </div>
        </div>
      </div>
    </div>
  );
};

// Imports Read-throughs and Ratings from a Goodreads or StoryGraph export,
// or Read-throughs and listening from Audible's:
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
