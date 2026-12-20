import { formatDistanceToNow } from "date-fns";
import { Loader2, RotateCcw } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
  useRetrySkippedFile,
  type SkippedFile,
} from "@/hooks/queries/skippedFiles";
import { useCan } from "@/hooks/useCan";
import { toastRequestError } from "@/libraries/api";

// How many skipped files a page of the list shows.
export const SKIPPED_FILES_PER_PAGE = 25;

export const NO_REASON = "The plugin skipped this file without saying why.";

const fileName = (path: string) => path.split(/[\\/]/).pop() || path;

const fileKey = (file: SkippedFile) => `${file.library_id}-${file.id}`;

interface SkippedFilesListProps {
  files: SkippedFile[];
  /**
   * What each row names besides the file: the plugin that skipped it, on a
   * library's list, or the library it's in, on a plugin's.
   */
  show: "plugin" | "library";
}

/**
 * Files input converters skipped, each with the plugin's reason and, for a
 * role that can change libraries, a way to have the next scan offer it to
 * the plugin again.
 */
export const SkippedFilesList = ({ files, show }: SkippedFilesListProps) => {
  const canRetry = useCan("libraries:write");
  const retry = useRetrySkippedFile();
  // Several files can be tried again at once, so each keeps its own pending
  // state rather than the mutation's latest.
  const [pending, setPending] = useState<ReadonlySet<string>>(new Set());

  const setFilePending = (key: string, on: boolean) =>
    setPending((current) => {
      const next = new Set(current);
      if (on) {
        next.add(key);
      } else {
        next.delete(key);
      }
      return next;
    });

  const handleRetry = async (file: SkippedFile) => {
    const key = fileKey(file);
    setFilePending(key, true);
    try {
      await retry.mutateAsync(file);
      toast.success(
        `${fileName(file.path)} will be offered to ${file.plugin_name} the next time a scan runs it.`,
      );
    } catch (err) {
      toastRequestError(err, "Failed to try the file again");
    } finally {
      setFilePending(key, false);
    }
  };

  return (
    <ul className="divide-y divide-border">
      {files.map((file) => {
        const isPending = pending.has(fileKey(file));
        return (
          <li
            className="flex flex-col gap-2 py-3 sm:flex-row sm:items-start sm:justify-between sm:gap-4"
            key={fileKey(file)}
          >
            <div className="min-w-0 space-y-1">
              <p className="break-all text-sm font-medium">{file.path}</p>
              <p className="break-words text-xs text-muted-foreground">
                {show === "plugin"
                  ? `Skipped by ${file.plugin_name}`
                  : `In ${file.library_name}`}{" "}
                ·{" "}
                {formatDistanceToNow(new Date(file.attempted_at), {
                  addSuffix: true,
                })}
              </p>
              <p className="break-words text-sm text-muted-foreground">
                {file.reason || NO_REASON}
              </p>
            </div>
            {canRetry && (
              <Button
                aria-label={`Try ${file.path} again`}
                className="shrink-0 self-start"
                disabled={isPending}
                onClick={() => void handleRetry(file)}
                size="sm"
                variant="outline"
              >
                {isPending ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <RotateCcw className="h-4 w-4" />
                )}
                Try again
              </Button>
            )}
          </li>
        );
      })}
    </ul>
  );
};
