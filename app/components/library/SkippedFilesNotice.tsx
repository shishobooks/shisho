import { FileWarning } from "lucide-react";
import { useState } from "react";

import LoadingSpinner from "@/components/library/LoadingSpinner";
import PaginationFooter from "@/components/library/PaginationFooter";
import QueryError from "@/components/library/QueryError";
import {
  SKIPPED_FILES_PER_PAGE,
  SkippedFilesList,
} from "@/components/plugins/SkippedFilesList";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { useLibrarySkippedFiles } from "@/hooks/queries/skippedFiles";
import { formatCount, formatShowingRange } from "@/utils/format";

interface SkippedFilesNoticeProps {
  libraryId: number;
}

/**
 * Says on the library page that plugins skipped some of the library's files,
 * which otherwise just don't show up, and opens the list with each plugin's
 * reason.
 */
export const SkippedFilesNotice = ({ libraryId }: SkippedFilesNoticeProps) => {
  const [open, setOpen] = useState(false);
  // Only the count is needed until the list opens.
  const countQuery = useLibrarySkippedFiles(libraryId, { limit: 1 });
  if (countQuery.error && !countQuery.data) {
    return (
      <div className="mb-6">
        <QueryError
          fallback="Failed to check for skipped files"
          query={countQuery}
        />
      </div>
    );
  }
  // Placeholder data is another library's count.
  const total = countQuery.isPlaceholderData
    ? 0
    : (countQuery.data?.total ?? 0);
  // The dialog stays open after its last file is tried again.
  if (total === 0 && !open) return null;

  const title =
    total === 1
      ? "1 file was skipped by a plugin"
      : `${formatCount(total, "file")} were skipped by plugins`;
  const detail =
    total === 1
      ? "See which plugin skipped it and any reason it gave."
      : "See which plugins skipped them and any reason they gave.";

  return (
    <>
      {total > 0 && (
        <section
          aria-label={title}
          className="mb-6 flex flex-col gap-3 rounded-md border border-border bg-muted/40 px-4 py-3 sm:flex-row sm:items-center"
        >
          <div className="flex min-w-0 flex-1 items-start gap-3 sm:items-center">
            <FileWarning
              aria-hidden="true"
              className="h-5 w-5 shrink-0 text-muted-foreground"
            />
            <div className="min-w-0">
              <p className="text-sm font-medium text-foreground">{title}</p>
              <p className="text-sm text-muted-foreground">{detail}</p>
            </div>
          </div>
          <Button
            className="shrink-0 self-start sm:self-auto"
            onClick={() => setOpen(true)}
            size="sm"
            variant="outline"
          >
            See why
          </Button>
        </section>
      )}
      <Dialog onOpenChange={setOpen} open={open}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>Skipped files</DialogTitle>
            <DialogDescription>
              Plugins that convert files skipped these. Scans skip each one
              until the file, the plugin, or its settings change.
            </DialogDescription>
          </DialogHeader>
          {open && <SkippedFilesDialogBody libraryId={libraryId} />}
        </DialogContent>
      </Dialog>
    </>
  );
};

const SkippedFilesDialogBody = ({ libraryId }: { libraryId: number }) => {
  const [page, setPage] = useState(1);
  const offset = (page - 1) * SKIPPED_FILES_PER_PAGE;
  const query = useLibrarySkippedFiles(libraryId, {
    limit: SKIPPED_FILES_PER_PAGE,
    offset,
  });
  const total = query.data?.total ?? 0;
  const showing = formatShowingRange(
    offset,
    SKIPPED_FILES_PER_PAGE,
    total,
    "file",
    "files",
  );

  return (
    <DialogBody className="space-y-3">
      {query.isLoading && <LoadingSpinner />}
      {query.error && !query.data && (
        <QueryError fallback="Failed to load skipped files" query={query} />
      )}
      {query.data && total === 0 && (
        <p className="py-8 text-center text-sm text-muted-foreground">
          No files are skipped now.
        </p>
      )}
      {query.data && total > 0 && (
        <>
          {showing && total > SKIPPED_FILES_PER_PAGE && (
            <p className="text-sm text-muted-foreground">{showing}</p>
          )}
          <SkippedFilesList files={query.data.items} show="plugin" />
          <PaginationFooter
            currentPage={page}
            onPageChange={setPage}
            totalIsCurrent={!query.isPlaceholderData}
            totalPages={Math.ceil(total / SKIPPED_FILES_PER_PAGE)}
          />
        </>
      )}
    </DialogBody>
  );
};
