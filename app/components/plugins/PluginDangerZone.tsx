import { useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";

import { STAY_ON_INSTALLED } from "@/components/plugins/installedTabState";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { useUninstallPlugin } from "@/hooks/queries/plugins";
import { toastRequestError } from "@/libraries/api";
import type { Plugin } from "@/types/generated/models";

export interface PluginDangerZoneProps {
  canWrite: boolean;
  plugin: Plugin;
}

export const PluginDangerZone = ({
  canWrite,
  plugin,
}: PluginDangerZoneProps) => {
  const [confirmOpen, setConfirmOpen] = useState(false);
  const uninstallRef = useRef<HTMLButtonElement>(null);
  const navigate = useNavigate();
  const uninstall = useUninstallPlugin();

  if (!canWrite) return null;

  const handleUninstall = () => {
    uninstall.mutate(
      { id: plugin.id, scope: plugin.scope },
      {
        onError: (err) => {
          toastRequestError(err, "Failed to uninstall plugin");
        },
        onSuccess: () => {
          toast.success(`${plugin.name} uninstalled`);
          setConfirmOpen(false);
          // The Installed list, even when empty, confirms the removal.
          navigate("/admin/plugins", { state: STAY_ON_INSTALLED });
        },
      },
    );
  };

  return (
    <section className="space-y-3 rounded-md border border-destructive/40 p-4 md:p-6">
      <h2 className="text-lg font-semibold text-destructive">Danger zone</h2>
      <div className="flex items-center justify-between gap-4">
        <div>
          <div className="text-sm font-medium">Uninstall plugin</div>
          <div className="text-xs text-muted-foreground">
            Removes the plugin and its files. Plugin configuration will be
            discarded.
          </div>
        </div>
        <Button
          onClick={() => setConfirmOpen(true)}
          ref={uninstallRef}
          variant="destructive"
        >
          Uninstall
        </Button>
      </div>
      <ConfirmDialog
        confirmLabel="Uninstall"
        description={`Are you sure you want to uninstall "${plugin.name}"? This cannot be undone.`}
        isPending={uninstall.isPending}
        onConfirm={handleUninstall}
        onOpenChange={setConfirmOpen}
        open={confirmOpen}
        returnFocusRef={uninstallRef}
        title="Uninstall plugin"
        variant="destructive"
      />
    </section>
  );
};
