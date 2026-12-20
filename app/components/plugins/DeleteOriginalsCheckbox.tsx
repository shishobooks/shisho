import { useId } from "react";

import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { cn } from "@/libraries/utils";

interface DeleteOriginalsCheckboxProps {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  className?: string;
  disabled?: boolean;
}

/**
 * The "Delete originals after converting" choice offered while installing a
 * converter whose copies can replace their sources, in Setup and in the
 * install dialog. It starts unticked: deleted originals are gone for good.
 */
export const DeleteOriginalsCheckbox = ({
  checked,
  onCheckedChange,
  className,
  disabled,
}: DeleteOriginalsCheckboxProps) => {
  const id = useId();
  return (
    <div className={cn("flex items-start gap-2", className)}>
      <Checkbox
        aria-describedby={`${id}-description`}
        checked={checked}
        className="mt-0.5"
        disabled={disabled}
        id={id}
        onCheckedChange={(value) => onCheckedChange(value === true)}
      />
      <div className="space-y-0.5">
        <Label className="cursor-pointer text-sm font-normal" htmlFor={id}>
          Delete originals after converting
        </Label>
        <p className="text-xs text-muted-foreground" id={`${id}-description`}>
          Once a copy this plugin made is imported, Shisho deletes the original
          it was made from. Deleted originals can't be recovered. You can change
          this later on the plugin's page.
        </p>
      </div>
    </div>
  );
};
