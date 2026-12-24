import { useEffect } from "react";
import { toast } from "sonner";

import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { useBooks } from "@/hooks/queries/books";
import { enrichWithPluginPayload, useCreateJob } from "@/hooks/queries/jobs";
import { toastRequestError } from "@/libraries/api";
import type { Plugin } from "@/types";
import { formatCount } from "@/utils/format";

interface EnrichExistingBooksPromptProps {
  /**
   * The metadata enricher just installed, or null when there is nothing to
   * offer.
   */
  plugin: Pick<Plugin, "scope" | "id" | "name"> | null;
  onClose: () => void;
}

/**
 * After a metadata enricher is installed, offers the Scan for new metadata
 * over every library with only that plugin, since a normal scan skips Books
 * whose files haven't changed and the enricher would never reach them. The
 * plugins that already had their turn don't run again. It shows only when
 * Books exist. Parents mount it only for a user who can start the scan: Jobs
 * Read and Jobs Write, as the resync button needs, and access to every
 * library, since the scan covers all of them.
 */
export const EnrichExistingBooksPrompt = ({
  plugin,
  onClose,
}: EnrichExistingBooksPromptProps) => {
  const pluginName = plugin?.name ?? null;
  const name = pluginName ?? "the plugin";
  // Counted afresh for each install, so the number is current.
  const countQuery = useBooks(
    { limit: 1 },
    { enabled: pluginName !== null, staleTime: 0 },
  );
  const createJob = useCreateJob();

  const counted = countQuery.isSuccess && !countQuery.isFetching;
  const bookCount = countQuery.data?.total ?? 0;
  const open = pluginName !== null && counted && bookCount > 0;

  // With no Books to enrich, the offer lapses, so Books a later scan brings
  // in while the page is open don't raise it.
  useEffect(() => {
    if (pluginName !== null && counted && bookCount === 0) onClose();
  }, [pluginName, counted, bookCount, onClose]);

  const startScan = () => {
    if (!plugin) return;
    createJob.mutate(
      { payload: enrichWithPluginPayload(plugin) },
      {
        onError: (error) => toastRequestError(error, "Failed to start scan"),
        onSuccess: () => {
          toast.success("Scanning your libraries for new metadata");
          onClose();
        },
      },
    );
  };

  return (
    <ConfirmDialog
      cancelLabel="Not now"
      confirmLabel="Enrich books"
      description={`Scans skip books whose files haven't changed, so ${name} hasn't run on the books you already have. Enriching runs only this plugin on them.`}
      isPending={createJob.isPending}
      onConfirm={startScan}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
      open={open}
      title={`Enrich your ${formatCount(bookCount, "existing book")}?`}
      variant="default"
    >
      <ul
        aria-label="What enriching does"
        className="mt-3 list-disc space-y-1 pl-5 text-sm text-muted-foreground"
      >
        <li>
          Fills in empty details and replaces ones that came from the files.
        </li>
        <li>
          Keeps manual edits and what your other plugins set, including in
          Identify.
        </li>
        <li>
          Skips libraries where it&apos;s set to run when manually identifying,
          or never.
        </li>
        <li>
          Takes a while, and calls the plugin&apos;s service for each book it
          works with.
        </li>
      </ul>
    </ConfirmDialog>
  );
};
