// Picks the Book a file of an Upload goes to: another of the Upload's, or
// one already in a library, listed by the picker Shisho's dialogs share.
import { Search } from "lucide-react";
import { useState, type RefObject } from "react";

import { BookSelectionList } from "@/components/library/BookSelectionList";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { ScrollArea } from "@/components/ui/scroll-area";
import { useCan } from "@/hooks/useCan";
import { cn } from "@/libraries/utils";
import type { UploadBookResponse } from "@/types";
import { ROUTE_PERMISSIONS } from "@/utils/permissions";

/** The Book picked: one of the Upload's, or one in a library. */
export type PickedBook = { uploadBookId: number } | { bookId: number };

const UploadBooks = ({
  books,
  value,
  onChange,
}: {
  books: UploadBookResponse[];
  value: string;
  onChange: (id: string) => void;
}) => {
  const [search, setSearch] = useState("");
  const query = search.trim().toLowerCase();
  const shown = books.filter((b) =>
    `${b.title} ${b.authors.join(" ")}`.toLowerCase().includes(query),
  );
  return (
    <div className="grid gap-2">
      <div className="relative">
        <Search className="absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          aria-label="Search books in this upload"
          className="pl-9"
          onChange={(e) => setSearch(e.target.value)}
          placeholder="Search books..."
          value={search}
        />
      </div>
      <RadioGroup
        aria-labelledby="pick-book-label"
        onValueChange={onChange}
        value={value}
      >
        <ScrollArea className="h-48 rounded-md border p-2">
          {shown.length === 0 && (
            <div className="py-4 text-center text-sm text-muted-foreground">
              {query ? "No books match your search" : "No other books"}
            </div>
          )}
          {shown.map((b) => (
            <Label
              className={cn(
                "flex cursor-pointer items-start gap-3 overflow-hidden rounded-md border p-2 transition-colors",
                String(b.id) === value
                  ? "border-primary bg-primary/5"
                  : "border-transparent hover:bg-muted/50",
              )}
              htmlFor={`pick-upload-book-${b.id}`}
              key={b.id}
              variant="unstyled"
            >
              <RadioGroupItem
                className="mt-0.5 shrink-0"
                id={`pick-upload-book-${b.id}`}
                value={String(b.id)}
              />
              <span className="min-w-0 flex-1">
                <span
                  className="block truncate text-sm font-medium"
                  title={b.title}
                >
                  {b.title}
                </span>
                <span className="block truncate text-xs text-muted-foreground">
                  {[
                    b.authors.join(", "),
                    b.status === "added" ? "Added" : undefined,
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </span>
              </span>
            </Label>
          ))}
        </ScrollArea>
      </RadioGroup>
    </div>
  );
};

export const PickBookDialog = ({
  open,
  onOpenChange,
  title,
  description,
  action,
  books,
  onPick,
  returnFocusRef,
  excludeBookId,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  action: string;
  /** The Upload's Books the file can go to. */
  books: UploadBookResponse[];
  onPick: (picked: PickedBook) => void;
  returnFocusRef?: RefObject<HTMLElement | null>;
  /** The library's Book the file goes to already, which isn't offered. */
  excludeBookId?: number;
}) => {
  // The library's Books are listed only to a user who can see them.
  const canReadBooks = useCan(ROUTE_PERMISSIONS.libraryBooks);
  const [mode, setMode] = useState<"upload" | "library">(
    books.length > 0 || !canReadBooks ? "upload" : "library",
  );
  const [uploadBookId, setUploadBookId] = useState("");
  const [bookId, setBookId] = useState("");
  const picked: PickedBook | undefined =
    mode === "upload"
      ? uploadBookId
        ? { uploadBookId: Number(uploadBookId) }
        : undefined
      : bookId
        ? { bookId: Number(bookId) }
        : undefined;
  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent className="max-w-lg" returnFocusRef={returnFocusRef}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription className="wrap-anywhere">
            {description}
          </DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-4">
          <span className="sr-only" id="pick-book-label">
            Book
          </span>
          {books.length > 0 && canReadBooks && (
            <div
              aria-label="Where the book is"
              className="flex gap-1"
              role="group"
            >
              {(
                [
                  ["upload", "In this upload"],
                  ["library", "In your libraries"],
                ] as const
              ).map(([value, label]) => (
                <Button
                  aria-pressed={mode === value}
                  className={cn(
                    mode === value && "border-primary text-primary",
                  )}
                  key={value}
                  onClick={() => setMode(value)}
                  size="sm"
                  variant="outline"
                >
                  {label}
                </Button>
              ))}
            </div>
          )}
          {mode === "upload" ? (
            <UploadBooks
              books={books}
              onChange={setUploadBookId}
              value={uploadBookId}
            />
          ) : (
            <BookSelectionList
              enabled={open}
              excludeBookId={excludeBookId}
              labelId="pick-book-label"
              onSelectBook={setBookId}
              selectedBookId={bookId}
            />
          )}
        </DialogBody>
        <DialogFooter>
          <Button onClick={() => onOpenChange(false)} variant="outline">
            Cancel
          </Button>
          <Button
            disabled={!picked}
            onClick={() => {
              if (!picked) return;
              onOpenChange(false);
              onPick(picked);
            }}
          >
            {action}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
};
