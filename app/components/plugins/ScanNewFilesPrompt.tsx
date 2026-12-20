import { useEffect, useState } from "react";
import { toast } from "sonner";

import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { useCreateJob } from "@/hooks/queries/jobs";
import { useUserLibraries } from "@/hooks/queries/libraries";
import { toastRequestError } from "@/libraries/api";
import { JobTypeScan } from "@/types";

interface ScanNewFilesPromptProps {
  /**
   * The name of the converter or file parser just installed, or null when
   * there is nothing to offer.
   */
  pluginName: string | null;
  /** Whether the scan deletes each original the plugin converts. */
  deletesOriginals: boolean;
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
  deletesOriginals,
  onClose,
}: ScanNewFilesPromptProps) => {
  // Any role may list its own libraries, and with access to every library
  // that's all of them.
  const librariesQuery = useUserLibraries({
    enabled: pluginName !== null,
    staleTime: 0,
  });
  const createJob = useCreateJob();

  // Decided once per install, from a count that has finished: a cached
  // result or error from before doesn't count, and a later refetch doesn't
  // take back an offer already open. When the count fails, the scan is
  // offered anyway: with no library it does nothing.
  const [offeredFor, setOfferedFor] = useState<string | null>(null);
  const settled =
    librariesQuery.fetchStatus === "idle" &&
    (librariesQuery.isSuccess || librariesQuery.isError);
  const noLibraries =
    librariesQuery.isSuccess && librariesQuery.data.length === 0;
  useEffect(() => {
    if (pluginName === null) {
      setOfferedFor(null);
      return;
    }
    if (offeredFor === pluginName || !settled) return;
    // With no library to scan, the offer lapses.
    if (noLibraries) onClose();
    else setOfferedFor(pluginName);
  }, [pluginName, offeredFor, settled, noLibraries, onClose]);
  const open = pluginName !== null && offeredFor === pluginName;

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
      description={`${pluginName ?? "The plugin"} opens files Shisho can't open on its own. Scanning your libraries now brings them in as books. Otherwise they come in with the next scan.${deletesOriginals ? " Either way, each original is deleted once its copy is imported." : ""}`}
      isPending={createJob.isPending}
      onConfirm={startScan}
      onOpenChange={(next) => {
        // Stays open while the scan starts, so its result closes this offer
        // and not one made after it.
        if (!next && !createJob.isPending) onClose();
      }}
      open={open}
      title="Scan your libraries now?"
      variant="default"
    />
  );
};
