// PROTOTYPE, throwaway. Picks the Book a file belongs to: one in this upload,
// or one already in a library, listed by the picker Shisho's dialogs share.
import { Search } from "lucide-react";
import { useState } from "react";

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
import { useBook } from "@/hooks/queries/books";
import { useUserLibraries } from "@/hooks/queries/libraries";
import { cn } from "@/libraries/utils";

import { included, type Pick, type UBook } from "../store";

const types = (b: UBook) =>
  [...new Set(included(b).map((f) => f.type))].join(", ");

const UploadBooks = ({
  books,
  value,
  onChange,
}: {
  books: UBook[];
  value: string;
  onChange: (id: string) => void;
}) => {
  const [search, setSearch] = useState("");
  const shown = books.filter((b) =>
    `${b.title} ${b.author}`.toLowerCase().includes(search.toLowerCase()),
  );
  return (
    <div className="grid gap-2">
      <div className="relative">
        <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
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
              No books match your search
            </div>
          )}
          {shown.map((b) => (
            <Label
              className={cn(
                "flex cursor-pointer items-start gap-3 overflow-hidden rounded-md border p-2 transition-colors",
                b.id === value
                  ? "border-primary bg-primary/5"
                  : "border-transparent hover:bg-muted/50",
              )}
              htmlFor={`pick-${b.id}`}
              key={b.id}
              variant="unstyled"
            >
              <RadioGroupItem
                className="mt-0.5 shrink-0"
                id={`pick-${b.id}`}
                value={b.id}
              />
              <span className="min-w-0 flex-1">
                <span
                  className="block truncate text-sm font-medium"
                  title={b.title}
                >
                  {b.title}
                </span>
                <span className="block truncate text-xs text-muted-foreground">
                  {types(b)} · {b.author}
                </span>
              </span>
            </Label>
          ))}
        </ScrollArea>
      </RadioGroup>
    </div>
  );
};

export const PickBook = ({
  open,
  onOpenChange,
  title,
  description,
  action,
  books,
  onPick,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  action: string;
  books: UBook[];
  onPick: (pick: Pick) => void;
}) => {
  const [mode, setMode] = useState<Pick["in"]>(
    books.length ? "upload" : "library",
  );
  const [uploadId, setUploadId] = useState("");
  const [libraryBookId, setLibraryBookId] = useState("");
  const book = useBook(libraryBookId, { enabled: !!libraryBookId }).data;
  const libraries = useUserLibraries({ enabled: open }).data;
  const pick: Pick | undefined =
    mode === "upload"
      ? uploadId
        ? { in: "upload", bookId: uploadId }
        : undefined
      : book && {
          in: "library",
          title: book.title,
          author:
            book.authors?.map((a) => a.person?.name).join(", ") ||
            "Unknown author",
          library: libraries?.find((l) => l.id === book.library_id)?.name ?? "",
          types: book.files?.map((f) => f.file_type.toUpperCase()) ?? [],
        };
  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent className="max-w-lg">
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
          {books.length > 0 && (
            <div
              aria-label="Where the book is"
              className="flex gap-1"
              role="group"
            >
              {(
                [
                  ["upload", "In this upload"],
                  ["library", "In your library"],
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
              onChange={setUploadId}
              value={uploadId}
            />
          ) : (
            <BookSelectionList
              enabled={open}
              labelId="pick-book-label"
              onSelectBook={setLibraryBookId}
              selectedBookId={libraryBookId}
            />
          )}
        </DialogBody>
        <DialogFooter>
          <Button
            onClick={() => onOpenChange(false)}
            size="sm"
            variant="outline"
          >
            Cancel
          </Button>
          <Button
            disabled={!pick}
            onClick={() => {
              if (!pick) return;
              onOpenChange(false);
              onPick(pick);
            }}
            size="sm"
          >
            {action}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
};
