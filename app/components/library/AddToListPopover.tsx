import { List, Loader2, MoreHorizontal, Plus } from "lucide-react";
import { useId, useState } from "react";
import { toast } from "sonner";

import { AddToListDialog } from "@/components/library/AddToListDialog";
import { CreateListDialog } from "@/components/library/CreateListDialog";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import {
  useAddBooksToList,
  useBookLists,
  useCreateList,
  useListLists,
  useRemoveBooksFromList,
} from "@/hooks/queries/lists";
import { useBookReading, useSetOnToRead } from "@/hooks/queries/reading";
import { useAuth } from "@/hooks/useAuth";
import {
  DEMO_MODE_MESSAGE,
  firstFailedQuery,
  toastRequestError,
} from "@/libraries/api";
import { cn } from "@/libraries/utils";
import type { CreateListPayload, ListResponse } from "@/types";
import { canQueueToRead } from "@/utils/readingStatus";

interface AddToListPopoverProps {
  bookId: number;
  trigger?: React.ReactNode;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}

const AddToListPopover = ({
  bookId,
  trigger,
  open: controlledOpen,
  onOpenChange: controlledOnOpenChange,
}: AddToListPopoverProps) => {
  const [internalOpen, setInternalOpen] = useState(false);
  const isControlled = controlledOpen !== undefined;
  const open = isControlled ? controlledOpen : internalOpen;
  const setOpen = (value: boolean) => {
    if (!isControlled) setInternalOpen(value);
    controlledOnOpenChange?.(value);
  };
  const [createDialogOpen, setCreateDialogOpen] = useState(false);
  const [manageDialogOpen, setManageDialogOpen] = useState(false);
  const [mutatingListId, setMutatingListId] = useState<number | null>(null);

  const listsQuery = useListLists({}, { enabled: open });
  const bookListsQuery = useBookLists(bookId, { enabled: open });
  const addMutation = useAddBooksToList();
  const removeMutation = useRemoveBooksFromList();
  const createListMutation = useCreateList();

  // To Read sits above the lists, as the one queue every user has. It isn't
  // a List: it's the user's own, and a Book being read can't join it.
  const { demoMode } = useAuth();
  const toReadHintId = useId();
  const readingQuery = useBookReading(bookId, { enabled: open });
  const toReadMutation = useSetOnToRead();
  const reading = readingQuery.data;
  const onToRead = Boolean(reading?.on_to_read);
  const toReadHint = demoMode
    ? DEMO_MODE_MESSAGE
    : reading && !canQueueToRead(reading.status)
      ? "You're reading this book."
      : null;
  const toReadDisabled = toReadHint !== null || toReadMutation.isPending;

  const handleToReadToggle = async () => {
    if (toReadDisabled) return;
    try {
      await toReadMutation.mutateAsync({ bookId, onToRead: !onToRead });
      toast.success(onToRead ? "Removed from To Read" : "Added to To Read");
    } catch (error) {
      toastRequestError(
        error,
        onToRead ? "Failed to remove from To Read" : "Failed to add to To Read",
      );
    }
  };

  // A viewer cannot change a list, so the popover leaves it out rather than
  // offer a toggle the server rejects.
  const allLists = listsQuery.data?.items ?? [];
  const lists = allLists.filter((list) => list.permission !== "viewer");
  const bookListIds = new Set(
    (bookListsQuery.data ?? []).map((list) => list.id),
  );

  const isLoading =
    listsQuery.isLoading || bookListsQuery.isLoading || readingQuery.isLoading;
  // A failed To Read lookup reports itself in To Read's place, leaving the
  // lists usable.
  const toReadFailed =
    readingQuery.error && !readingQuery.data ? readingQuery : undefined;
  // Without either list the checkmarks would be wrong, so a failure of
  // either replaces the menu.
  const failedQuery = firstFailedQuery(listsQuery, bookListsQuery);
  const hasLists = lists.length > 0;
  // To Read reads as a list, so "No lists yet" beneath it would contradict
  // the row above. Without lists, To Read is the whole menu.
  const onlyToRead = reading && !failedQuery && allLists.length === 0;

  const handleToggle = async (list: ListResponse) => {
    const isInList = bookListIds.has(list.id);
    setMutatingListId(list.id);

    try {
      if (isInList) {
        await removeMutation.mutateAsync({
          listId: list.id,
          payload: { book_ids: [bookId] },
        });
        toast.success(`Removed from "${list.name}"`);
      } else {
        await addMutation.mutateAsync({
          listId: list.id,
          payload: { book_ids: [bookId] },
        });
        toast.success(`Added to "${list.name}"`);
      }
    } catch (error) {
      toastRequestError(error, "Failed to update list");
    } finally {
      setMutatingListId(null);
    }
  };

  const handleCreateList = () => {
    setOpen(false);
    setCreateDialogOpen(true);
  };

  const handleCreate = async (payload: CreateListPayload) => {
    try {
      const newList = await createListMutation.mutateAsync(payload);
      toast.success(`Created "${payload.name}" list`);
      setCreateDialogOpen(false);
      // Automatically add the book to the newly created list
      await addMutation.mutateAsync({
        listId: newList.id,
        payload: { book_ids: [bookId] },
      });
      toast.success(`Added to "${payload.name}"`);
    } catch (error) {
      toastRequestError(error, "Failed to create list");
      throw error; // Let CreateListDialog preserve the draft if creation failed.
    }
  };

  return (
    <Popover onOpenChange={setOpen} open={open}>
      <PopoverTrigger asChild>
        {trigger ?? (
          <Button
            aria-label="Add to list"
            size="sm"
            title="Add to list"
            variant="ghost"
          >
            <List className="h-4 w-4" />
          </Button>
        )}
      </PopoverTrigger>
      <PopoverContent
        align="end"
        className="w-56 p-0"
        // When opened from a closing dropdown menu, Radix's onItemLeave fires a
        // focus event the popover would otherwise read as outside-focus and
        // dismiss on. Suppress that only in the controlled (dropdown handoff)
        // case so the standalone trigger keeps its normal focus semantics.
        onFocusOutside={isControlled ? (e) => e.preventDefault() : undefined}
        onOpenAutoFocus={isControlled ? (e) => e.preventDefault() : undefined}
      >
        <p className="text-xs font-medium text-muted-foreground px-3 py-2">
          Add to List
        </p>

        {!isLoading && toReadFailed && (
          <QueryError
            className="mx-1 mb-1"
            fallback="Failed to load To Read"
            query={toReadFailed}
          />
        )}

        {!isLoading && reading && (
          <div className={cn("px-1 pb-1", !onlyToRead && "border-b mb-1")}>
            <div
              aria-checked={onToRead}
              aria-describedby={toReadHint ? toReadHintId : undefined}
              aria-disabled={toReadDisabled}
              className="flex items-center gap-2 px-2 py-1.5 rounded-md hover:bg-accent text-left w-full text-sm cursor-pointer aria-disabled:opacity-50 aria-disabled:cursor-not-allowed"
              onClick={handleToReadToggle}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  handleToReadToggle();
                }
              }}
              role="menuitemcheckbox"
              tabIndex={0}
            >
              {toReadMutation.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin shrink-0" />
              ) : (
                <Checkbox
                  checked={onToRead}
                  className="pointer-events-none"
                  tabIndex={-1}
                />
              )}
              <span className="truncate">To Read</span>
            </div>
            {toReadHint && (
              <p
                className="px-2 pb-1 text-xs text-muted-foreground"
                id={toReadHintId}
              >
                {toReadHint}
              </p>
            )}
          </div>
        )}

        {isLoading && <LoadingSpinner className="py-3" />}

        {!isLoading && failedQuery && (
          <QueryError
            className="mx-1 mb-1"
            fallback="Failed to load lists"
            query={failedQuery}
          />
        )}

        {!isLoading && !failedQuery && !hasLists && !onlyToRead && (
          <p className="text-sm text-muted-foreground px-3 py-3 text-center">
            {allLists.length > 0 ? "No lists you can edit" : "No lists yet"}
          </p>
        )}

        {!isLoading && !failedQuery && hasLists && (
          <div className="flex flex-col gap-0.5 px-1 pb-1">
            {lists.map((list) => {
              const isInList = bookListIds.has(list.id);
              const isMutating = mutatingListId === list.id;

              return (
                <div
                  aria-checked={isInList}
                  aria-disabled={isMutating}
                  className="flex items-center gap-2 px-2 py-1.5 rounded-md hover:bg-accent text-left w-full text-sm cursor-pointer aria-disabled:opacity-50 aria-disabled:cursor-not-allowed"
                  key={list.id}
                  onClick={() => !isMutating && handleToggle(list)}
                  onKeyDown={(e) => {
                    if (!isMutating && (e.key === "Enter" || e.key === " ")) {
                      e.preventDefault();
                      handleToggle(list);
                    }
                  }}
                  role="menuitemcheckbox"
                  tabIndex={0}
                >
                  {isMutating ? (
                    <Loader2 className="h-4 w-4 animate-spin shrink-0" />
                  ) : (
                    <Checkbox
                      checked={isInList}
                      className="pointer-events-none"
                      tabIndex={-1}
                    />
                  )}
                  <span className="truncate" title={list.name}>
                    {list.name}
                  </span>
                </div>
              );
            })}
          </div>
        )}

        {!isLoading && (
          <div className="border-t px-1 py-1 flex flex-col gap-0.5">
            <Button
              className="w-full justify-start"
              onClick={handleCreateList}
              size="sm"
              variant="ghost"
            >
              <Plus className="h-4 w-4" />
              Create New List
            </Button>
            {lists.length > 5 && (
              <Button
                className="w-full justify-start text-muted-foreground"
                onClick={() => {
                  setOpen(false);
                  setManageDialogOpen(true);
                }}
                size="sm"
                variant="ghost"
              >
                <MoreHorizontal className="h-4 w-4" />
                Manage Lists...
              </Button>
            )}
          </div>
        )}
      </PopoverContent>

      <CreateListDialog
        isPending={createListMutation.isPending}
        onCreate={handleCreate}
        onOpenChange={setCreateDialogOpen}
        open={createDialogOpen}
      />

      <AddToListDialog
        bookId={bookId}
        onOpenChange={setManageDialogOpen}
        open={manageDialogOpen}
      />
    </Popover>
  );
};

export default AddToListPopover;
