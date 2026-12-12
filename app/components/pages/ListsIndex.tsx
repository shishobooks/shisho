import { BookmarkCheck, List, Plus } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import { CreateListDialog } from "@/components/library/CreateListDialog";
import EmptyState from "@/components/library/EmptyState";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import TopNav from "@/components/library/TopNav";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ContentWidth } from "@/contexts/ContentWidth";
import { useBooks } from "@/hooks/queries/books";
import {
  useCreateList,
  useCreateListFromTemplate,
  useListLists,
  useListTemplates,
} from "@/hooks/queries/lists";
import { useCan } from "@/hooks/useCan";
import { usePageTitle } from "@/hooks/usePageTitle";
import { toastRequestError } from "@/libraries/api";
import type { CreateListPayload, ListResponse, ListTemplate } from "@/types";
import { formatCount } from "@/utils/format";
import { ROUTE_PERMISSIONS } from "@/utils/permissions";

const ListsIndex = () => {
  usePageTitle("Lists");

  const [createDialogOpen, setCreateDialogOpen] = useState(false);

  const listsQuery = useListLists();
  const templatesQuery = useListTemplates();
  const createListMutation = useCreateList();
  const createFromTemplateMutation = useCreateListFromTemplate();

  // To Read is pinned above the lists: it's every user's own queue, opened
  // like a list, but not one (it can't be shared, renamed, or deleted).
  // It shows when the role passes the To Read page's route guard.
  const canReadBooks = useCan(ROUTE_PERMISSIONS.toRead);
  const toReadCountQuery = useBooks({ to_read: true, limit: 1 });
  const toReadCount = toReadCountQuery.data?.total;

  const lists = listsQuery.data?.items ?? [];
  const templates = templatesQuery.data ?? [];
  const hasLists = lists.length > 0;

  const handleCreate = async (payload: CreateListPayload) => {
    try {
      await createListMutation.mutateAsync(payload);
      toast.success(`Created "${payload.name}" list`);
    } catch (error) {
      toastRequestError(error, "Failed to create list");
      throw error; // Let CreateListDialog preserve the draft on failure.
    }
  };

  const handleCreateFromTemplate = async (template: ListTemplate) => {
    try {
      await createFromTemplateMutation.mutateAsync({
        templateName: template.name,
      });
      toast.success(`Created "${template.display_name}" list`);
    } catch (error) {
      toastRequestError(error, "Failed to create list");
    }
  };

  const renderListCard = (list: ListResponse) => {
    const bookCount = list.book_count ?? 0;

    return (
      <Link
        className="flex flex-col sm:flex-row sm:items-center justify-between gap-2 sm:gap-4 p-3 md:p-4 rounded-md border bg-card hover:bg-muted/50 transition-colors"
        key={list.id}
        to={`/lists/${list.id}`}
      >
        <div className="flex flex-col gap-1 min-w-0">
          <span
            className="truncate font-medium text-sm md:text-base"
            title={list.name}
          >
            {list.name}
          </span>
          {list.description && (
            <span className="text-xs md:text-sm text-muted-foreground line-clamp-1">
              {list.description}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2 shrink-0">
          {list.permission !== "owner" && (
            <Badge variant="outline">{list.permission}</Badge>
          )}
          <Badge variant="secondary">{formatCount(bookCount, "book")}</Badge>
        </div>
      </Link>
    );
  };

  const renderTemplateCard = (template: ListTemplate) => {
    return (
      <Button
        className="flex flex-col items-start gap-2 p-4 rounded-md border bg-card hover:bg-muted/50 transition-colors text-left"
        disabled={createFromTemplateMutation.isPending}
        key={template.name}
        onClick={() => handleCreateFromTemplate(template)}
        variant="unstyled"
      >
        <span className="font-medium">{template.display_name}</span>
        <span className="text-sm text-muted-foreground">
          {template.description}
        </span>
      </Button>
    );
  };

  return (
    <div>
      <TopNav />
      <ContentWidth className="px-4 py-4 md:px-6 md:py-8">
        <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4 mb-6 md:mb-8">
          <div>
            <h1 className="text-2xl font-semibold mb-1 md:mb-2">Lists</h1>
            <p className="text-sm md:text-base text-muted-foreground">
              Organize your books into custom collections
            </p>
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <Button
              aria-label="Create List"
              onClick={() => setCreateDialogOpen(true)}
              size="sm"
            >
              <Plus className="h-4 w-4 sm:mr-2" />
              <span className="hidden sm:inline">Create List</span>
            </Button>
          </div>
        </div>

        {canReadBooks && (
          <Link
            className="mb-6 flex flex-col sm:flex-row sm:items-center justify-between gap-2 sm:gap-4 p-3 md:p-4 rounded-md border bg-card hover:bg-muted/50 transition-colors"
            to="/to-read"
          >
            <div className="flex items-center gap-3 min-w-0">
              <BookmarkCheck
                aria-hidden
                className="h-5 w-5 shrink-0 text-sky-500"
              />
              <div className="flex flex-col gap-1 min-w-0">
                <span className="font-medium text-sm md:text-base">
                  To Read
                </span>
                <span className="text-xs md:text-sm text-muted-foreground line-clamp-1">
                  What you plan to read next
                </span>
              </div>
            </div>
            {toReadCount !== undefined && (
              <Badge className="self-start sm:self-auto" variant="secondary">
                {formatCount(toReadCount, "book")}
              </Badge>
            )}
          </Link>
        )}

        {listsQuery.isLoading && <LoadingSpinner />}

        {listsQuery.error && !listsQuery.data && (
          <QueryError fallback="Failed to load lists" query={listsQuery} />
        )}

        {listsQuery.data && !hasLists && (
          <div className="space-y-6">
            {/* To Read reads as a list, so the headline counts only the
                user's own lists, not the card pinned above. */}
            <EmptyState
              action={
                <Button onClick={() => setCreateDialogOpen(true)} size="sm">
                  <Plus aria-hidden="true" className="h-4 w-4" />
                  Create List
                </Button>
              }
              description={
                templatesQuery.isSuccess && templates.length > 0
                  ? "Lists collect books from any library, for yourself or to share with others. Start from a template below or create your own."
                  : "Lists collect books from any library, for yourself or to share with others."
              }
              icon={List}
              title="No lists of your own yet"
            />

            {templatesQuery.isSuccess && templates.length > 0 && (
              <div>
                <h2 className="text-lg font-medium mb-4">Quick Start</h2>
                <div className="grid gap-3 sm:grid-cols-2">
                  {templates.map(renderTemplateCard)}
                </div>
              </div>
            )}
          </div>
        )}

        {listsQuery.data && hasLists && (
          <div className="space-y-2">{lists.map(renderListCard)}</div>
        )}
      </ContentWidth>

      <CreateListDialog
        isPending={createListMutation.isPending}
        onCreate={handleCreate}
        onOpenChange={setCreateDialogOpen}
        open={createDialogOpen}
      />
    </div>
  );
};

export default ListsIndex;
