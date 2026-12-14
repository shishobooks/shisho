import { BookOpen, Loader2, Search, Unlink } from "lucide-react";
import { useEffect, useRef, useState } from "react";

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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
  useHistoryImportUnlinked,
  useUpdateHistoryImportRow,
} from "@/hooks/queries/historyImport";
import { useUserLibraries } from "@/hooks/queries/libraries";
import { useDebounce } from "@/hooks/useDebounce";
import { useFormDialogClose } from "@/hooks/useFormDialogClose";
import { isDemoModeError, requestErrorMessage } from "@/libraries/api";
import { cn } from "@/libraries/utils";
import type { HistoryImportRowResponse, ReadThroughSuggestion } from "@/types";
import { formatCount, titleWithSubtitle } from "@/utils/format";

import { BookSelectionList } from "./BookSelectionList";

type Mode = "book" | "unlinked";

// The value of the unlinked choice that keeps the row's own identity.
const OWN = "own";

const byLine = (title: string, authors: string[]) =>
  authors.length > 0 ? `${title}, by ${authors.join(", ")}` : title;

// The library tells copies apart only when the user has more than one.
const candidateDetails = (
  candidate: ReadThroughSuggestion,
  showLibrary: boolean,
) =>
  [candidate.authors.join(", "), showLibrary ? candidate.library_name : ""]
    .filter(Boolean)
    .join(" · ");

interface ImportTargetDialogProps {
  row: HistoryImportRowResponse;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

// Chooses where one row of a History Import goes: one of the Books it
// matched, any other Book the user can reach, or unlinked, on its own or
// with an Unlinked Read-through the user already has. Saving confirms it.
export const ImportTargetDialog = ({
  row,
  open,
  onOpenChange,
}: ImportTargetDialogProps) => {
  const updateMutation = useUpdateHistoryImportRow();
  const showLibrary = (useUserLibraries().data?.length ?? 0) > 1;
  const initialMode: Mode = row.target === "unlinked" ? "unlinked" : "book";
  const initialBook =
    row.target === "book" && row.book ? String(row.book.book.id) : "";
  const initialUnlinked =
    row.target === "unlinked"
      ? row.unlinked
        ? String(row.unlinked.read_through_id)
        : OWN
      : OWN;
  const [mode, setMode] = useState<Mode>(initialMode);
  const [bookId, setBookId] = useState(initialBook);
  const [unlinked, setUnlinked] = useState(initialUnlinked);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const debouncedSearch = useDebounce(search, 300);

  const prevOpenRef = useRef(false);
  useEffect(() => {
    const justOpened = open && !prevOpenRef.current;
    prevOpenRef.current = open;
    if (!justOpened) return;
    setMode(initialMode);
    setBookId(initialBook);
    setUnlinked(initialUnlinked);
    setSaved(false);
    setError(null);
    setSearch("");
  }, [open, initialMode, initialBook, initialUnlinked]);

  const unlinkedQuery = useHistoryImportUnlinked(
    debouncedSearch,
    open && mode === "unlinked",
  );

  const hasChanges =
    !saved &&
    (mode !== initialMode ||
      (mode === "book" && bookId !== initialBook) ||
      (mode === "unlinked" &&
        (unlinked !== initialUnlinked || row.target !== "unlinked")));
  const { requestClose } = useFormDialogClose(open, onOpenChange, hasChanges);

  const ready = mode === "unlinked" || bookId !== "";

  const handleSave = async () => {
    setError(null);
    try {
      await updateMutation.mutateAsync({
        rowId: row.id,
        payload:
          mode === "book"
            ? { target: "book", book_id: Number(bookId) }
            : {
                target: "unlinked",
                ...(unlinked !== OWN
                  ? { read_through_id: Number(unlinked) }
                  : {}),
              },
      });
      setSaved(true);
      requestClose();
    } catch (err) {
      // checkStatus has already toasted a Demo Mode rejection.
      if (isDemoModeError(err)) return;
      setError(requestErrorMessage(err, "Failed to save the choice"));
    }
  };

  const candidates = row.candidates;
  const identities = unlinkedQuery.data ?? [];

  const renderBook = () => (
    <div className="space-y-4">
      {candidates.length > 0 && (
        <div className="space-y-2">
          <Label id="import-target-matches-label">Books it matched</Label>
          <RadioGroup
            aria-labelledby="import-target-matches-label"
            className="gap-1"
            onValueChange={setBookId}
            value={bookId}
          >
            {candidates.map((candidate) => {
              const id = `import-target-match-${candidate.book.id}`;
              return (
                <Label
                  className="flex cursor-pointer items-center gap-3 rounded-md border p-2 has-[[data-state=checked]]:border-primary"
                  htmlFor={id}
                  key={candidate.book.id}
                >
                  <RadioGroupItem id={id} value={String(candidate.book.id)} />
                  <div className="min-w-0">
                    <div className="truncate text-sm font-medium">
                      {titleWithSubtitle(candidate.title, candidate.subtitle)}
                    </div>
                    <div className="truncate text-xs font-normal text-muted-foreground">
                      {candidateDetails(candidate, showLibrary)}
                    </div>
                  </div>
                </Label>
              );
            })}
          </RadioGroup>
        </div>
      )}
      <div className="space-y-2">
        <Label id="import-target-book-label">
          {candidates.length > 0 ? "Or another book" : "Book"}
        </Label>
        <BookSelectionList
          enabled={open && mode === "book"}
          key={open ? "open" : "closed"}
          labelId="import-target-book-label"
          onSelectBook={setBookId}
          selectedBookId={bookId}
        />
      </div>
    </div>
  );

  const renderUnlinked = () => {
    const ownLabel = `On its own: ${byLine(row.data.title, row.data.authors)}`;
    return (
      <div className="space-y-2">
        <p className="text-sm text-muted-foreground">
          An unlinked Read-through isn't on any book. You can link it to one
          later from Reading History, when the book turns up.
        </p>
        <div className="relative">
          <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            aria-label="Search your unlinked Read-throughs"
            className="pl-9"
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search your unlinked Read-throughs..."
            value={search}
          />
          {unlinkedQuery.isFetching && (
            <Loader2 className="absolute right-3 top-1/2 h-4 w-4 -translate-y-1/2 animate-spin text-muted-foreground" />
          )}
        </div>
        <p className="text-sm font-medium" id="import-target-unlinked-label">
          Unlinked Read-through
        </p>
        <RadioGroup
          aria-labelledby="import-target-unlinked-label"
          className="gap-1"
          onValueChange={setUnlinked}
          value={unlinked}
        >
          <Label
            className="flex cursor-pointer items-center gap-3 rounded-md border p-2 has-[[data-state=checked]]:border-primary"
            htmlFor="import-target-unlinked-own"
          >
            <RadioGroupItem id="import-target-unlinked-own" value={OWN} />
            <span className="min-w-0 text-sm">{ownLabel}</span>
          </Label>
          {identities.map((identity) => {
            const id = `import-target-unlinked-${identity.read_through_id}`;
            return (
              <Label
                className="flex cursor-pointer items-center gap-3 rounded-md border p-2 has-[[data-state=checked]]:border-primary"
                htmlFor={id}
                key={identity.read_through_id}
              >
                <RadioGroupItem
                  id={id}
                  value={String(identity.read_through_id)}
                />
                <div className="min-w-0">
                  <div className="truncate text-sm font-medium">
                    With {byLine(identity.title, identity.authors)}
                  </div>
                  <div className="text-xs font-normal text-muted-foreground">
                    {formatCount(identity.count, "Read-through")} already
                  </div>
                </div>
              </Label>
            );
          })}
        </RadioGroup>
        {unlinkedQuery.error && !unlinkedQuery.data && (
          <QueryError
            fallback="Failed to load your unlinked Read-throughs"
            query={unlinkedQuery}
          />
        )}
        {!unlinkedQuery.data && !unlinkedQuery.error && <LoadingSpinner />}
      </div>
    );
  };

  return (
    <FormDialog hasChanges={hasChanges} onOpenChange={onOpenChange} open={open}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>Where does this go?</DialogTitle>
          <DialogDescription>
            Choose where your history of{" "}
            {byLine(row.data.title, row.data.authors)} goes.
          </DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-4">
          <div
            aria-labelledby="import-target-mode-label"
            className="flex flex-wrap gap-1"
            role="group"
          >
            <span className="sr-only" id="import-target-mode-label">
              Goes to
            </span>
            {(
              [
                { value: "book", label: "A book", icon: BookOpen },
                { value: "unlinked", label: "Unlinked", icon: Unlink },
              ] as const
            ).map((option) => {
              const active = mode === option.value;
              return (
                <Button
                  aria-pressed={active}
                  className={cn(active && "border-primary text-primary")}
                  key={option.value}
                  onClick={() => {
                    setMode(option.value);
                    setError(null);
                  }}
                  size="sm"
                  variant="outline"
                >
                  <option.icon className="h-4 w-4" />
                  {option.label}
                </Button>
              );
            })}
          </div>
          {mode === "book" ? renderBook() : renderUnlinked()}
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
            disabled={updateMutation.isPending || !ready}
            onClick={handleSave}
            size="sm"
          >
            {updateMutation.isPending && (
              <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />
            )}
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </FormDialog>
  );
};
