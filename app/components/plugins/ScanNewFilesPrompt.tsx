import { useEffect } from "react";
import { toast } from "sonner";

import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { useCreateJob } from "@/hooks/queries/jobs";
import { useLibraries } from "@/hooks/queries/libraries";
import { toastRequestError } from "@/libraries/api";
import { JobTypeScan } from "@/types";

interface ScanNewFilesPromptProps {
  /**
   * The name of the converter or file parser just installed, or null when
   * there is nothing to offer.
   */
  pluginName: string | null;
  onClose: () => void;
}

/**
 * After a plugin that opens new file types is installed, offers a scan of
 * every library, since files of those types sit unread until the next one.
 * It shows only when a library exists. Parents mount it only for a user who
 * can start the scan: Jobs Read and Jobs Write, as the resync button needs,
 * and access to every library, since the scan covers all of them.
 */
export const ScanNewFilesPrompt = ({
  pluginName,
  onClose,
}: ScanNewFilesPromptProps) => {
  const librariesQuery = useLibraries({
    enabled: pluginName !== null,
    staleTime: 0,
  });
  const createJob = useCreateJob();

  // A role that can't list libraries is offered the scan without the check.
  const counted =
    !librariesQuery.isEnabled ||
    (librariesQuery.isSuccess && !librariesQuery.isFetching);
  const noLibraries =
    librariesQuery.isEnabled && (librariesQuery.data?.total ?? 0) === 0;
  const open = pluginName !== null && counted && !noLibraries;

  // With no library to scan, the offer lapses.
  useEffect(() => {
    if (pluginName !== null && counted && noLibraries) onClose();
  }, [pluginName, counted, noLibraries, onClose]);

  const startScan = () => {
    createJob.mutate(
      { payload: { type: JobTypeScan, data: {} } },
      {
        onError: (error) => toastRequestError(error, "Failed to start scan"),
        onSuccess: () => {
          toast.success("Scanning your libraries");
          onClose();
        },
      },
    );
  };

  return (
    <ConfirmDialog
      cancelLabel="Not now"
      confirmLabel="Scan now"
      description={`${pluginName ?? "The plugin"} opens files Shisho couldn't. Scanning your libraries now brings them in as books. Otherwise they come in with the next scan.`}
      isPending={createJob.isPending}
      onConfirm={startScan}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
      open={open}
      title="Scan your libraries now?"
      variant="default"
    />
  );
};
