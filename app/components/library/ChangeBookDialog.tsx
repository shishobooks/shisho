import { useQueryClient } from "@tanstack/react-query";
import { Info, Loader2, Sparkles, Unlink } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";

import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { Button } from "@/components/ui/button";
import {
  DialogBody,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormDialog } from "@/components/ui/form-dialog";
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
  QueryKey as ReadingQueryKey,
  useChangeReadThroughBook,
  useLinkReadThroughPreview,
} from "@/hooks/queries/reading";
import { useFormDialogClose } from "@/hooks/useFormDialogClose";
import { isDemoModeError, requestErrorMessage } from "@/libraries/api";
import type {
  KeepDays,
  PassDays,
  ReadingHistoryEntry,
  ReadThroughOutcome,
  ReadThroughSuggestion,
  ReferenceChoice,
} from "@/types";
import { readThroughDatesLabel } from "@/utils/readingStatus";

import { BookSelectionList } from "./BookSelectionList";

const UNLINKED = "unlinked";

interface Choice<T extends string> {
  value: T;
  label: string;
  description: string;
}

// ChoiceGroup is one question the link needs answered, as radio cards.
const ChoiceGroup = <T extends string>({
  id,
  label,
  choices,
  value,
  onChange,
}: {
  id: string;
  label: string;
  choices: Choice<T>[];
  value: T | "";
  onChange: (value: T) => void;
}) => (
  <div className="space-y-2">
    <p className="text-sm font-medium" id={`${id}-label`}>
      {label}
    </p>
    <RadioGroup
      aria-labelledby={`${id}-label`}
      className="gap-2"
      onValueChange={(next) => onChange(next as T)}
      value={value}
    >
      {choices.map((choice) => (
        <Label
          className="flex cursor-pointer items-start gap-3 rounded-md border p-3 has-[[data-state=checked]]:border-primary"
          htmlFor={`${id}-${choice.value}`}
          key={choice.value}
        >
          <RadioGroupItem
            className="mt-0.5"
            id={`${id}-${choice.value}`}
            value={choice.value}
          />
          <div className="space-y-0.5">
            <div className="text-sm font-medium leading-none">
              {choice.label}
            </div>
            <div className="text-xs font-normal text-muted-foreground">
              {choice.description}
            </div>
          </div>
        </Label>
      ))}
    </RadioGroup>
  </div>
);

const daysLabel = (outcome: ReadThroughOutcome, days: PassDays | null) =>
  days
    ? readThroughDatesLabel({
        outcome,
        begin_day: days.begin_day ?? undefined,
        end_day: days.end_day ?? undefined,
      })
    : "";

const suggestionLabel = (suggestion: ReadThroughSuggestion) =>
  suggestion.authors.length > 0
    ? `Suggested: ${suggestion.title}, by ${suggestion.authors.join(", ")}`
    : `Suggested: ${suggestion.title}`;

interface ChangeBookDialogProps {
  entry: ReadingHistoryEntry;
  // suggestion is a Book suggested for an Unlinked Read-through, which the
  // dialog opens with chosen and lists first.
  suggestion?: ReadThroughSuggestion;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

// Links a Read-through on Reading History to a Book in any library the user
// can reach, moves it to another, or unlinks it. Before linking it asks what
// the server says the link needs: whose dates to keep when the Book already
// has the same Read-through with other dates, and what to do with one
// underway when the Book is Reference. Opened from a suggestion, it starts
// with the suggested Book chosen.
export const ChangeBookDialog = ({
  entry,
  suggestion,
  open,
  onOpenChange,
}: ChangeBookDialogProps) => {
  const rt = entry.read_through;
  const linked = rt.book_id !== null;
  const suggested = !linked && suggestion ? String(suggestion.book.id) : "";
  const queryClient = useQueryClient();
  const changeMutation = useChangeReadThroughBook();
  const [target, setTarget] = useState("");
  const [reference, setReference] = useState<ReferenceChoice | "">("");
  const [keepDays, setKeepDays] = useState<KeepDays>("book");
  const [changesSaved, setChangesSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const prevOpenRef = useRef(false);
  useEffect(() => {
    const justOpened = open && !prevOpenRef.current;
    prevOpenRef.current = open;
    if (!justOpened) return;
    setTarget(suggested);
    setReference("");
    setKeepDays("book");
    setChangesSaved(false);
    setError(null);
  }, [open, suggested]);

  const bookId = target && target !== UNLINKED ? Number(target) : null;
  // Saving refreshes reading queries, this one included, but once saved the
  // Read-through is on its book and a preview of linking it again would be
  // refused. So it's off from the save on, and back if the save fails.
  const previewQuery = useLinkReadThroughPreview(
    rt.id,
    open && !changeMutation.isPending && !changesSaved && bookId !== null
      ? { book_id: bookId, ...(reference ? { reference } : {}) }
      : null,
  );
  const preview = previewQuery.data;
  // A choice the book no longer offers, such as keeping the sessions of a
  // Read-through whose last session was deleted since, isn't one.
  const chosenReference =
    reference === "sessions_only" && preview && !preview.can_keep_sessions_only
      ? ""
      : reference;

  const hasChanges =
    !changesSaved &&
    (target !== suggested || reference !== "" || keepDays !== "book");
  const { requestClose } = useFormDialogClose(open, onOpenChange, hasChanges);

  const selectTarget = (value: string) => {
    setTarget(value);
    setReference("");
    setKeepDays("book");
    setError(null);
  };

  const ready =
    target === UNLINKED ||
    (bookId !== null &&
      !!preview &&
      !previewQuery.isFetching &&
      (!preview.needs_reference_choice || chosenReference !== ""));

  const handleSave = async () => {
    setError(null);
    const referenceChoice =
      preview?.needs_reference_choice && chosenReference
        ? chosenReference
        : undefined;
    try {
      const result = await changeMutation.mutateAsync({
        id: rt.id,
        payload: {
          book_id: bookId,
          ...(referenceChoice ? { reference: referenceChoice } : {}),
          ...(preview?.days_conflict ? { keep_days: keepDays } : {}),
        },
      });
      if (bookId === null) {
        toast.success("Read-through unlinked");
      } else if (referenceChoice === "sessions_only") {
        toast.success("Read-through deleted, and its reading sessions kept");
      } else if (result.read_through.id !== rt.id) {
        toast.success("Combined with the book's Read-through");
      } else {
        toast.success(linked ? "Read-through moved" : "Read-through linked");
      }
      setChangesSaved(true);
      requestClose();
    } catch (err) {
      // checkStatus has already toasted a Demo Mode rejection.
      if (isDemoModeError(err)) return;
      setError(requestErrorMessage(err, "Failed to change the book"));
      // The book's Read-throughs or Reference may have changed since the
      // preview, so ask again for what the link needs now.
      void queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.ReadingHistory, "book-preview", rt.id],
      });
    }
  };

  const referenceChoices: Choice<ReferenceChoice>[] = [
    {
      value: "finish",
      label: "Mark it finished",
      description: "The book stays Reference.",
    },
    {
      value: "abandon",
      label: "Mark it Did Not Finish",
      description: "The book stays Reference.",
    },
    {
      value: "remove_reference",
      label: "Remove Reference",
      description: "The book shows as Currently Reading.",
    },
  ];
  if (preview?.can_keep_sessions_only) {
    referenceChoices.push({
      value: "sessions_only",
      label: "Keep only its reading sessions",
      description:
        "The Read-through is deleted, and its reading time still counts.",
    });
  }

  const renderPreview = () => {
    if (bookId === null) return null;
    if (previewQuery.error && !preview) {
      return (
        <QueryError fallback="Failed to check that book" query={previewQuery} />
      );
    }
    if (!preview) {
      return <LoadingSpinner />;
    }
    const combined = preview.combines_with;
    return (
      <div className="space-y-4">
        {preview.needs_reference_choice && (
          <ChoiceGroup
            choices={referenceChoices}
            id="change-book-reference"
            label="That book is Reference, so it can't have a Read-through underway. What should happen to this one?"
            onChange={setReference}
            value={chosenReference}
          />
        )}
        {combined && preview.days_conflict && (
          <ChoiceGroup
            choices={[
              {
                value: "book",
                label: "Keep the book's dates",
                description: daysLabel(combined.outcome, preview.book_days),
              },
              {
                value: "read_through",
                label: "Use this Read-through's dates",
                description: daysLabel(
                  combined.outcome,
                  preview.read_through_days,
                ),
              },
            ]}
            id="change-book-days"
            label="That book already has this Read-through with different dates. They'll be combined into one. Which dates should it keep?"
            onChange={setKeepDays}
            value={keepDays}
          />
        )}
        {combined && !preview.days_conflict && (
          <p className="flex items-start gap-2 text-sm text-muted-foreground">
            <Info className="mt-0.5 h-4 w-4 shrink-0" />
            That book already has this Read-through (
            {readThroughDatesLabel(combined)}). They'll be combined into one,
            with any missing dates filled in.
          </p>
        )}
      </div>
    );
  };

  return (
    <FormDialog hasChanges={hasChanges} onOpenChange={onOpenChange} open={open}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>Change book</DialogTitle>
          <DialogDescription>
            {linked
              ? `Move this Read-through of ${entry.title} to another book, or unlink it.`
              : `Link this Read-through of ${entry.title} to a book in your libraries.`}
          </DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-4">
          <div className="space-y-2">
            <Label id="change-book-target-label">Book</Label>
            <BookSelectionList
              enabled={open}
              excludeBookId={
                rt.book_id ?? (suggestion ? suggestion.book.id : undefined)
              }
              extraOption={
                linked
                  ? {
                      value: UNLINKED,
                      label: "Unlinked, with no book",
                      icon: <Unlink className="h-4 w-4 shrink-0" />,
                    }
                  : suggestion
                    ? {
                        value: suggested,
                        label: suggestionLabel(suggestion),
                        icon: <Sparkles className="h-4 w-4 shrink-0" />,
                      }
                    : undefined
              }
              key={open ? "open" : "closed"}
              labelId="change-book-target-label"
              onSelectBook={selectTarget}
              selectedBookId={target}
            />
          </div>
          {renderPreview()}
          {error && (
            <p className="text-sm text-destructive" role="alert">
              {error}
            </p>
          )}
        </DialogBody>
        <DialogFooter>
          <DialogClose asChild>
            <Button size="sm" variant="outline">
              Cancel
            </Button>
          </DialogClose>
          <Button
            disabled={changeMutation.isPending || !ready}
            onClick={handleSave}
            size="sm"
          >
            {changeMutation.isPending && (
              <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />
            )}
            {target === UNLINKED ? "Unlink" : linked ? "Move" : "Link"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </FormDialog>
  );
};
