import { useState } from "react";
import { toast } from "sonner";

import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { useDeleteReadingSession } from "@/hooks/queries/reading";
import { isDemoModeError, toastRequestError } from "@/libraries/api";
import type { ReadingSource } from "@/types";

/**
 * Deleting a Reading Session, behind a confirmation. Call `requestDelete`
 * with the session's id, a line naming it ("Dune, 7:00 AM to 8:00 AM"), and
 * its source, and render `dialog`. Listening imported from Audible comes
 * back when the user imports their Audible history again; nothing else
 * does. Demo Mode refuses the delete; its toast says so, and the dialog
 * closes, as retrying won't help.
 */
export const useSessionDelete = () => {
  const mutation = useDeleteReadingSession();
  const [pending, setPending] = useState<{
    id: number;
    description: string;
    source?: ReadingSource;
  } | null>(null);

  const handleDelete = async () => {
    if (!pending) return;
    try {
      await mutation.mutateAsync(pending.id);
      toast.success("Reading session deleted");
      setPending(null);
    } catch (error) {
      if (isDemoModeError(error)) setPending(null);
      toastRequestError(error, "Failed to delete reading session");
    }
  };

  return {
    requestDelete: (id: number, description: string, source?: ReadingSource) =>
      setPending({ id, description, source }),
    dialog: (
      <ConfirmDialog
        confirmLabel="Delete"
        description={
          pending
            ? pending.source === "audible"
              ? `${pending.description}. Its time stops counting toward your Reading Stats until you import your Audible history again, which brings it back.`
              : `${pending.description}. Its time stops counting toward your Reading Stats, and it can't be brought back.`
            : ""
        }
        isPending={mutation.isPending}
        onConfirm={handleDelete}
        onOpenChange={(open) => !open && setPending(null)}
        open={!!pending}
        title="Delete this reading session?"
        variant="destructive"
      />
    ),
  };
};
