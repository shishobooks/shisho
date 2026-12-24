import { Loader2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type RefObject } from "react";
import { toast } from "sonner";

import {
  TrackOrderList,
  type TrackOrderRow,
} from "@/components/library/TrackOrderList";
import { Button } from "@/components/ui/button";
import {
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormDialog } from "@/components/ui/form-dialog";
import { useReorderTracks } from "@/hooks/queries/books";
import { useFormDialogClose } from "@/hooks/useFormDialogClose";
import { toastRequestError } from "@/libraries/api";
import type { File } from "@/types";
import { canReorderTracks } from "@/utils/audioGrouping";
import { sortedTracks } from "@/utils/audioTracks";
import { formatCount } from "@/utils/format";

interface ReorderTracksDialogProps {
  /** The File as the page has it now, so the dialog can start over when a
   *  save is refused and close when the File can't be reordered any more.
   *  Undefined while the dialog is closed. */
  file: File | undefined;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Where focus goes on closing, such as the menu it was opened from. */
  returnFocusRef?: RefObject<HTMLElement | null>;
}

type Row = TrackOrderRow & { id: number };

// The order the rows are in, as a key that changes only when it does.
const orderKey = (rows: Row[]) => rows.map((r) => r.id).join(",");

/**
 * Sets the order an audiobook File's Tracks play in (ADR 0035). Bookmarks,
 * positions, Reading Sessions and edited chapters move with their Track,
 * and later scans keep the order. The save names the order the list was
 * loaded in, so the server refuses it when the Tracks changed since; the
 * list then starts over from the File's Tracks as they are now.
 */
export function ReorderTracksDialog({
  file,
  open,
  onOpenChange,
  returnFocusRef,
}: ReorderTracksDialogProps) {
  const reorderMutation = useReorderTracks();
  // A refetch that finds the same Tracks keeps their array, so the rows
  // change only when the Tracks do.
  const fileTracks = file?.tracks;
  const serverRows = useMemo<Row[]>(
    () =>
      sortedTracks(fileTracks).map((track) => ({
        id: track.id,
        key: String(track.id),
        path: track.relative_path,
        title: track.title,
        durationSeconds: track.duration_seconds,
      })),
    [fileTracks],
  );
  const [listed, setListed] = useState<Row[]>(serverRows);
  const [ordered, setOrdered] = useState<Row[]>(serverRows);
  const wasOpen = useRef(false);
  const loadedKey = useRef(orderKey(serverRows));
  // The File's Tracks as of the latest render, for a refused save to
  // compare with once it returns.
  const latestRows = useRef(serverRows);
  useEffect(() => {
    latestRows.current = serverRows;
  }, [serverRows]);
  // Set by a refused save: the next change to the File's Track order
  // replaces the list. Other changes while the dialog is open leave the
  // user's order alone, and the server refuses its save if they made it
  // stale.
  const reloadOnChange = useRef(false);

  useEffect(() => {
    const opening = open && !wasOpen.current;
    wasOpen.current = open;
    if (!open) return;
    const key = orderKey(serverRows);
    if (opening || (reloadOnChange.current && key !== loadedKey.current)) {
      reloadOnChange.current = false;
      loadedKey.current = key;
      setListed(serverRows);
      setOrdered(serverRows);
    }
  }, [open, serverRows]);

  // A Split, or a Scan that leaves one Track, ends what the dialog was for.
  useEffect(() => {
    if (open && (!file || !canReorderTracks(file))) onOpenChange(false);
  }, [open, file, onOpenChange]);

  const hasChanges = orderKey(ordered) !== orderKey(listed);
  const { requestClose } = useFormDialogClose(open, onOpenChange, hasChanges);
  const saving = reorderMutation.isPending;

  const handleSave = async () => {
    if (!file) return;
    try {
      await reorderMutation.mutateAsync({
        fileId: file.id,
        payload: {
          listed_track_ids: listed.map((r) => r.id),
          track_ids: ordered.map((r) => r.id),
        },
      });
      toast.success(`Reordered ${formatCount(ordered.length, "track")}`);
      setListed(ordered);
      requestClose();
    } catch (error) {
      toastRequestError(error, "Failed to reorder tracks");
      // Tracks that changed while the user was ordering them, and made the
      // save stale, are there already, so the list starts over now. Others
      // replace the list when the Book reloads.
      const rows = latestRows.current;
      if (orderKey(rows) !== loadedKey.current) {
        loadedKey.current = orderKey(rows);
        setListed(rows);
        setOrdered(rows);
      } else {
        reloadOnChange.current = true;
      }
    }
  };

  return (
    <FormDialog hasChanges={hasChanges} onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="max-w-lg"
        closeDisabled={saving}
        returnFocusRef={returnFocusRef}
      >
        <DialogHeader>
          <DialogTitle>Reorder Tracks</DialogTitle>
          <DialogDescription>
            The File plays its Tracks in this order. Bookmarks, positions and
            chapters stay with the audio they belong to, and later scans keep
            the order.
          </DialogDescription>
        </DialogHeader>
        <DialogBody>
          <TrackOrderList
            disabled={saving}
            onReorder={setOrdered}
            rows={ordered}
          />
        </DialogBody>
        <DialogFooter>
          <Button
            disabled={saving}
            onClick={() => onOpenChange(false)}
            size="sm"
            variant="outline"
          >
            Cancel
          </Button>
          <Button
            disabled={saving || !hasChanges}
            onClick={handleSave}
            size="sm"
          >
            {saving && <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />}
            Save order
          </Button>
        </DialogFooter>
      </DialogContent>
    </FormDialog>
  );
}
