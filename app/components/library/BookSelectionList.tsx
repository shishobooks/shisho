import { Loader2, Plus, Search } from "lucide-react";
import { useState, type ReactNode } from "react";

import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { ScrollArea } from "@/components/ui/scroll-area";
import { useBooks } from "@/hooks/queries/books";
import { useUserLibraries } from "@/hooks/queries/libraries";
import { useDebounce } from "@/hooks/useDebounce";
import { cn } from "@/libraries/utils";
import type { Book } from "@/types";
import { formatCount } from "@/utils/format";

interface BookSelectionListProps {
  /** Library ID to fetch books from; every library the user can reach when omitted */
  libraryId?: number;
  /** Book ID to exclude from the list (e.g., source book) */
  excludeBookId?: number;
  /** Currently selected book ID, or "new" for create new book option */
  selectedBookId: string;
  /** Callback when a book is selected */
  onSelectBook: (bookId: string) => void;
  /** Whether to show the "Create new book" option */
  showCreateNew?: boolean;
  /** An option other than a book, listed first, such as "Unlinked" */
  extraOption?: { value: string; label: string; icon: ReactNode };
  /** Whether the parent dialog is open (controls query enabled state) */
  enabled?: boolean;
  /** Id of the visible label that names the radio group */
  labelId: string;
}

export function BookSelectionList({
  libraryId,
  excludeBookId,
  selectedBookId,
  onSelectBook,
  showCreateNew = false,
  extraOption,
  enabled = true,
  labelId,
}: BookSelectionListProps) {
  const [searchInput, setSearchInput] = useState("");
  const debouncedSearch = useDebounce(searchInput, 300);

  const booksQuery = useBooks(
    {
      library_id: libraryId,
      limit: 50,
      search: debouncedSearch || undefined,
    },
    { enabled },
  );

  const availableBooks =
    booksQuery.data?.items?.filter((book) => book.id !== excludeBookId) ?? [];

  // Listing every library, a row names its book's library, so copies of one
  // title in two libraries can be told apart. One library needs no names.
  const librariesQuery = useUserLibraries({
    enabled: enabled && libraryId === undefined,
  });
  const libraries = librariesQuery.data ?? [];
  const libraryName = (book: Book) =>
    libraryId === undefined && libraries.length > 1
      ? libraries.find((library) => library.id === book.library_id)?.name
      : undefined;

  // The search input sits outside the radio group, so arrow keys in the
  // group move between books and the group holds only its options.
  return (
    <div className="grid gap-2">
      {!booksQuery.isLoading && (
        <div className="relative">
          <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
          <Input
            aria-label="Search books"
            className="pl-9"
            onChange={(e) => setSearchInput(e.target.value)}
            placeholder="Search books..."
            value={searchInput}
          />
          {booksQuery.isFetching && (
            <Loader2 className="absolute right-3 top-1/2 -translate-y-1/2 h-4 w-4 animate-spin text-muted-foreground" />
          )}
        </div>
      )}

      <RadioGroup
        aria-labelledby={labelId}
        onValueChange={onSelectBook}
        value={selectedBookId}
      >
        {showCreateNew && (
          <Label
            className="flex items-center space-x-2 p-2 rounded-md hover:bg-muted/50 cursor-pointer"
            htmlFor="new"
            variant="unstyled"
          >
            <RadioGroupItem className="shrink-0" id="new" value="new" />
            <Plus className="h-4 w-4 shrink-0" />
            <span className="text-sm">Create new book</span>
          </Label>
        )}

        {extraOption && (
          <Label
            className="flex items-center space-x-2 p-2 rounded-md hover:bg-muted/50 cursor-pointer"
            htmlFor={`book-option-${extraOption.value}`}
            variant="unstyled"
          >
            <RadioGroupItem
              className="shrink-0"
              id={`book-option-${extraOption.value}`}
              value={extraOption.value}
            />
            {extraOption.icon}
            <span className="text-sm">{extraOption.label}</span>
          </Label>
        )}

        {booksQuery.isLoading && <LoadingSpinner />}

        {!booksQuery.isLoading &&
          (booksQuery.error && !booksQuery.data ? (
            <QueryError fallback="Failed to load books" query={booksQuery} />
          ) : (
            <ScrollArea className="h-48 border rounded-md p-2">
              {availableBooks.length === 0 ? (
                <div className="text-sm text-muted-foreground text-center py-4">
                  {debouncedSearch
                    ? "No books match your search"
                    : libraryId === undefined
                      ? "No other books"
                      : "No other books in this library"}
                </div>
              ) : (
                availableBooks.map((book) => (
                  <BookSelectionItem
                    book={book}
                    isSelected={String(book.id) === selectedBookId}
                    key={book.id}
                    libraryName={libraryName(book)}
                  />
                ))
              )}
            </ScrollArea>
          ))}
      </RadioGroup>
    </div>
  );
}

interface BookSelectionItemProps {
  book: Book;
  isSelected: boolean;
  libraryName?: string;
}

function BookSelectionItem({
  book,
  isSelected,
  libraryName,
}: BookSelectionItemProps) {
  const authorsText = [
    ...new Set(book.authors?.map((a) => a.person?.name).filter(Boolean)),
  ].join(", ");

  return (
    <Label
      className={cn(
        "flex items-start gap-3 p-2 rounded-md border cursor-pointer transition-colors overflow-hidden",
        isSelected
          ? "border-primary bg-primary/5"
          : "border-transparent hover:bg-muted/50",
      )}
      htmlFor={`book-${book.id}`}
      variant="unstyled"
    >
      <RadioGroupItem
        className="mt-0.5 shrink-0"
        id={`book-${book.id}`}
        value={String(book.id)}
      />
      <div className="min-w-0 flex-1 overflow-hidden">
        <div className="text-sm font-medium truncate" title={book.title}>
          {book.title}
        </div>
        <div className="flex items-center gap-1 text-xs text-muted-foreground">
          {libraryName && (
            <>
              <span className="max-w-[40%] truncate" title={libraryName}>
                {libraryName}
              </span>
              <span className="shrink-0 text-muted-foreground/50">·</span>
            </>
          )}
          <span className="shrink-0">
            {formatCount(book.files?.length ?? 0, "file")}
          </span>
          {authorsText && (
            <>
              <span className="shrink-0 text-muted-foreground/50">·</span>
              <span className="truncate" title={authorsText}>
                {authorsText}
              </span>
            </>
          )}
        </div>
      </div>
    </Label>
  );
}
