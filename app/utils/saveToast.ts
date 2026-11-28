import { toast } from "sonner";

// The latest save started for each toast id.
const latestSave = new Map<string, number>();

/**
 * Starts a save that confirms itself with a success toast under `id`, and
 * returns the function that shows it once the save succeeds. Saves sharing an
 * id share one toast, so a run of quick changes shows one confirmation, and
 * only the newest save started under that id may show it: an older save that
 * finishes last, even one from a page since left, would otherwise replace the
 * newer confirmation with a stale one.
 * @example
 * const confirm = startSaveConfirmation("preference-saved");
 * await save();
 * confirm("Time zone set to UTC");
 */
export const startSaveConfirmation = (id: string) => {
  const save = (latestSave.get(id) ?? 0) + 1;
  latestSave.set(id, save);
  return (message: string) => {
    if (latestSave.get(id) === save) toast.success(message, { id });
  };
};
