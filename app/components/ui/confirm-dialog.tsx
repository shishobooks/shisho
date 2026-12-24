import { Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  type ReturnFocusRef,
} from "@/components/ui/dialog";

interface ConfirmDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  confirmLabel?: string;
  cancelLabel?: string;
  isPending?: boolean;
  onConfirm: () => void;
  variant?: "destructive" | "default";
  // children go under the description, as for an option on the action.
  children?: React.ReactNode;
  // Where focus goes when the dialog closes, for a dialog opened by
  // something other than a focused trigger (Radix returns focus to whatever
  // had it when the dialog opened, which can be the page itself).
  returnFocusRef?: ReturnFocusRef;
  // Keeps the dialog open while isPending, so a failure has a dialog to
  // show in. Only for an action that fails fast offline (networkMode
  // "always"): one paused until the connection returns would hold it.
  keepOpenWhilePending?: boolean;
}

export const ConfirmDialog = ({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel = "Confirm",
  cancelLabel = "Cancel",
  isPending = false,
  onConfirm,
  variant = "destructive",
  children,
  returnFocusRef,
  keepOpenWhilePending = false,
}: ConfirmDialogProps) => {
  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="max-w-md"
        closeDisabled={keepOpenWhilePending && isPending}
        returnFocusRef={returnFocusRef}
      >
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <DialogBody>
          <DialogDescription className="text-sm">
            {description}
          </DialogDescription>
          {children}
        </DialogBody>
        <DialogFooter>
          <Button
            disabled={isPending}
            onClick={() => onOpenChange(false)}
            size="sm"
            variant="outline"
          >
            {cancelLabel}
          </Button>
          <Button
            disabled={isPending}
            onClick={onConfirm}
            size="sm"
            variant={variant}
          >
            {isPending ? (
              <>
                <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />
                {confirmLabel}...
              </>
            ) : (
              confirmLabel
            )}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
};
