import { useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import type { AvailablePlugin } from "@/hooks/queries/plugins";

import { CapabilityRow } from "./CapabilityRow";
import {
  CAPABILITY_DEFS,
  capabilityRowProps,
  filterDefsByCapabilities,
} from "./capabilityRows";
import { DeleteOriginalsCheckbox } from "./DeleteOriginalsCheckbox";

export interface InstallOptions {
  /**
   * Turn on "Delete originals after converting" once it's installed. Only
   * ever true for a converter whose copies can replace their sources.
   */
  deleteOriginals: boolean;
}

interface CapabilitiesWarningProps {
  isPending: boolean;
  onConfirm: (options: InstallOptions) => void;
  onOpenChange: (open: boolean) => void;
  open: boolean;
  plugin: AvailablePlugin | null;
}

export const CapabilitiesWarning = ({
  isPending,
  onConfirm,
  onOpenChange,
  open,
  plugin,
}: CapabilitiesWarningProps) => {
  const [deleteOriginals, setDeleteOriginals] = useState(false);
  // Each time the dialog opens the choice starts unticked, as in Setup. Keyed
  // on the plugin's identity, so a refetched index doesn't untick it.
  const pluginKey = plugin ? `${plugin.scope}/${plugin.id}` : null;
  useEffect(() => {
    if (open) setDeleteOriginals(false);
  }, [open, pluginKey]);

  if (!plugin) return null;

  const latestVersion =
    plugin.versions.find((v) => v.compatible) ?? plugin.versions[0];
  const replacesSource = Boolean(
    latestVersion?.capabilities?.inputConverter?.replacesSource,
  );

  const rows = filterDefsByCapabilities(
    CAPABILITY_DEFS,
    latestVersion?.capabilities,
  );

  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent className="overflow-x-hidden">
        <DialogHeader>
          <DialogTitle>Install {plugin.name}?</DialogTitle>
          <DialogDescription>
            {rows.length > 0
              ? "This plugin will be granted the following capabilities on your system. Review them before proceeding."
              : "This plugin does not declare any specific capabilities."}
          </DialogDescription>
        </DialogHeader>

        <DialogBody className="space-y-6">
          {rows.length > 0 && (
            <div className="space-y-2">
              {rows.map((def) => (
                <CapabilityRow
                  {...capabilityRowProps(def, latestVersion?.capabilities)}
                  icon={def.icon}
                  key={def.key}
                  label={def.label}
                />
              ))}
            </div>
          )}

          {replacesSource && (
            <DeleteOriginalsCheckbox
              checked={deleteOriginals}
              onCheckedChange={setDeleteOriginals}
            />
          )}

          {latestVersion && (
            <div className="text-xs text-muted-foreground">
              Version: {latestVersion.version}
            </div>
          )}
        </DialogBody>

        <DialogFooter>
          <Button
            disabled={isPending}
            onClick={() => onOpenChange(false)}
            size="sm"
            variant="outline"
          >
            Cancel
          </Button>
          <Button
            disabled={isPending}
            onClick={() =>
              onConfirm({ deleteOriginals: replacesSource && deleteOriginals })
            }
            size="sm"
          >
            {isPending ? "Installing..." : "Install Plugin"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
};
