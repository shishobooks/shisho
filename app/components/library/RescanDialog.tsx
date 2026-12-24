import { Loader2, RefreshCw } from "lucide-react";
import { useState } from "react";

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
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
  ResyncModeRefresh,
  ResyncModeReset,
  ResyncModeScan,
  type ResyncMode,
} from "@/types";

interface RescanDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  entityType: "book" | "file";
  entityName: string;
  onConfirm: (mode: ResyncMode) => void;
  isPending: boolean;
}

const modes: { value: ResyncMode; label: string; description: string }[] = [
  {
    value: ResyncModeScan,
    label: "Scan for new metadata",
    description:
      "Pick up new metadata without overwriting manual edits or values a plugin already set, including ones applied in Identify. Use when file metadata has been updated externally.",
  },
  {
    value: ResyncModeRefresh,
    label: "Refresh all metadata",
    description:
      "Re-scan as if this were the first time. Wherever the files or the chosen plugin result have a value, it replaces manual edits and earlier plugin values. Use after changing plugins, their order, or their settings.",
  },
  {
    value: ResyncModeReset,
    label: "Reset to file metadata",
    description:
      "Clear all metadata and re-scan as if this were a brand new file, without plugins. Manual edits and plugin values will be removed.",
  },
];

export function RescanDialog({
  open,
  onOpenChange,
  entityType,
  entityName,
  onConfirm,
  isPending,
}: RescanDialogProps) {
  const [selectedMode, setSelectedMode] = useState<ResyncMode>(ResyncModeScan);

  return (
    <Dialog
      onOpenChange={(newOpen) => {
        if (!newOpen) setSelectedMode(ResyncModeScan);
        onOpenChange(newOpen);
      }}
      open={open}
    >
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <RefreshCw className="h-5 w-5 shrink-0" />
            <span>Rescan {entityType}</span>
          </DialogTitle>
          <DialogDescription className="break-words">
            Choose how to rescan &ldquo;{entityName}&rdquo;
          </DialogDescription>
        </DialogHeader>

        <DialogBody>
          <RadioGroup
            aria-label="Rescan mode"
            className="gap-3"
            onValueChange={(value) => setSelectedMode(value as ResyncMode)}
            value={selectedMode}
          >
            {modes.map((mode) => (
              <Label
                className="flex items-start gap-3 rounded-md border p-3 cursor-pointer has-[[data-state=checked]]:border-primary"
                htmlFor={`rescan-${entityType}-${mode.value}`}
                key={mode.value}
              >
                <RadioGroupItem
                  className="mt-0.5"
                  id={`rescan-${entityType}-${mode.value}`}
                  value={mode.value}
                />
                <div className="space-y-0.5">
                  <div className="text-sm font-medium leading-none">
                    {mode.label}
                  </div>
                  <div className="text-xs text-muted-foreground font-normal">
                    {mode.description}
                  </div>
                </div>
              </Label>
            ))}
          </RadioGroup>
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
            onClick={() => {
              onOpenChange(false);
              onConfirm(selectedMode);
            }}
            size="sm"
          >
            {isPending && <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />}
            Rescan
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
