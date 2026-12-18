import { useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { toast } from "sonner";

import ReadOnlyNotice from "@/components/library/ReadOnlyNotice";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Switch } from "@/components/ui/switch";
import {
  fetchDeletableOriginals,
  useUpdatePlugin,
} from "@/hooks/queries/plugins";
import { toastRequestError } from "@/libraries/api";
import type { PluginResponse } from "@/types";
import { formatCount } from "@/utils/format";

interface PluginDeleteOriginalsSectionProps {
  canWrite: boolean;
  installed: PluginResponse;
}

/**
 * "Delete originals after converting", for an input converter whose
 * manifest says its output can replace the source (ADR 0038). Turning it on
 * first asks the server how many originals converted earlier the next Scan
 * would delete, and asks the admin to confirm that number.
 *
 * A setting left on by a version that declared the field stays visible after
 * an update drops it, so the admin can turn it off before a later version
 * declares it again.
 */
export const PluginDeleteOriginalsSection = ({
  canWrite,
  installed,
}: PluginDeleteOriginalsSectionProps) => {
  if (
    !installed.capabilities?.inputConverter?.replacesSource &&
    !installed.delete_originals
  ) {
    return null;
  }
  return <DeleteOriginalsSetting canWrite={canWrite} installed={installed} />;
};

const DeleteOriginalsSetting = ({
  canWrite,
  installed,
}: PluginDeleteOriginalsSectionProps) => {
  const queryClient = useQueryClient();
  const updatePlugin = useUpdatePlugin();
  const [counting, setCounting] = useState(false);
  // How many originals turning it on deletes, while the admin confirms.
  const [pendingCount, setPendingCount] = useState<number | null>(null);
  // The switch is disabled while the count loads, so it has lost focus by
  // the time the dialog opens.
  const switchRef = useRef<HTMLButtonElement>(null);
  const { scope, id } = installed;
  const on = installed.delete_originals;
  const declared = Boolean(
    installed.capabilities?.inputConverter?.replacesSource,
  );

  const save = async (deleteOriginals: boolean) => {
    try {
      await updatePlugin.mutateAsync({
        id,
        payload: { delete_originals: deleteOriginals },
        scope,
      });
      setPendingCount(null);
      toast.success(
        deleteOriginals
          ? "Originals will be deleted, including ones converted earlier, once their copies are imported"
          : "Originals will be kept",
      );
    } catch (err) {
      toastRequestError(err, "Failed to change the setting");
    }
  };

  const handleCheckedChange = async (checked: boolean) => {
    if (!checked) {
      await save(false);
      return;
    }
    setCounting(true);
    let count: number;
    try {
      ({ count } = await fetchDeletableOriginals(queryClient, scope, id));
    } catch (err) {
      toastRequestError(err, "Failed to count the originals to delete");
      return;
    } finally {
      setCounting(false);
    }
    if (count === 0) {
      await save(true);
    } else {
      setPendingCount(count);
    }
  };

  const busy = counting || updatePlugin.isPending;

  return (
    <section
      aria-labelledby="plugin-delete-originals"
      className="space-y-3 rounded-md border border-border p-4 md:p-6"
    >
      <h2 className="text-lg font-semibold" id="plugin-delete-originals">
        Originals
      </h2>
      {!canWrite && <ReadOnlyNotice />}
      <div className="flex items-start justify-between gap-4">
        <div>
          <div
            className="text-sm font-medium"
            id="plugin-delete-originals-label"
          >
            Delete originals after converting
          </div>
          <p
            className="text-xs text-muted-foreground"
            id="plugin-delete-originals-description"
          >
            Once a copy this plugin made is imported, Shisho deletes the
            original it was made from. Turning this on also deletes originals
            converted earlier. Deleted originals can't be recovered.
          </p>
          {!declared && (
            <p className="mt-1 text-xs text-muted-foreground">
              This version of the plugin doesn't say its copies can replace the
              originals, so nothing is deleted while it's installed.
            </p>
          )}
        </div>
        {/* Only off is allowed while the plugin doesn't declare it. */}
        <Switch
          aria-describedby="plugin-delete-originals-description"
          aria-labelledby="plugin-delete-originals-label"
          checked={on}
          disabled={!canWrite || busy || (!declared && !on)}
          onCheckedChange={handleCheckedChange}
          ref={switchRef}
        />
      </div>
      <ConfirmDialog
        confirmLabel="Delete originals"
        description={`The next scan permanently deletes ${
          pendingCount === 1
            ? "1 original this plugin converted earlier, whose copy is already in your library"
            : `${formatCount(pendingCount ?? 0, "original")} this plugin converted earlier, each with its copy already in your library`
        }. After that, each original is deleted once its copy is imported.`}
        isPending={updatePlugin.isPending}
        onConfirm={() => save(true)}
        onOpenChange={(open) => {
          // Not while saving: the switch is disabled until the save ends, so
          // focus would have nowhere to go.
          if (!open && !updatePlugin.isPending) setPendingCount(null);
        }}
        open={pendingCount !== null}
        returnFocusRef={switchRef}
        title="Delete originals after converting?"
      />
    </section>
  );
};
