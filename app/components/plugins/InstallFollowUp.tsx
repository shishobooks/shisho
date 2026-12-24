import { EnrichExistingBooksPrompt } from "@/components/plugins/EnrichExistingBooksPrompt";
import { ScanNewFilesPrompt } from "@/components/plugins/ScanNewFilesPrompt";
import type { InstallFollowUpState } from "@/components/plugins/usePluginInstallFlow";
import { useCan, useHasAllLibraryAccess } from "@/hooks/useCan";

interface InstallFollowUpProps {
  followUp: InstallFollowUpState | null;
  onClose: () => void;
}

/**
 * The offer made after installing a plugin: a scan for one that opens new
 * file types, enriching existing books for a metadata enricher. Only for a
 * user who can start the scan: the resync button's permissions, and access
 * to every library, since the scan covers all of them.
 */
export const InstallFollowUp = ({
  followUp,
  onClose,
}: InstallFollowUpProps) => {
  const canStartJobs = useCan(["jobs:read", "jobs:write"]);
  const hasAllLibraryAccess = useHasAllLibraryAccess();
  if (!canStartJobs || !hasAllLibraryAccess) return null;
  return (
    <>
      <ScanNewFilesPrompt
        deletesOriginals={followUp?.deletesOriginals ?? false}
        onClose={onClose}
        pluginName={followUp?.kind === "scan" ? followUp.pluginName : null}
      />
      <EnrichExistingBooksPrompt
        onClose={onClose}
        plugin={
          followUp?.kind === "enrich"
            ? {
                id: followUp.pluginId,
                name: followUp.pluginName,
                scope: followUp.pluginScope,
              }
            : null
        }
      />
    </>
  );
};
