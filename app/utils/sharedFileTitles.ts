import type { File } from "@/types";
import { fileLabel, getFilename } from "@/utils/format";

/**
 * A file's name on disk: for an audiobook its first Track's, after its disc
 * folder when it has one, since CD1 and CD2 can each hold an "01.mp3".
 * Empty for a Share Link recipient, who gets no paths.
 */
export const diskFilename = (file: File): string =>
  file.tracks?.[0]?.relative_path || getFilename(file.filepath ?? "");

/**
 * The name on disk to show under a file's title when its title can't tell it
 * apart: another of the book's files has the same title and File Type, as
 * the parts of a split audiobook do. Null when the title is enough.
 */
export const distinguishingFilename = (
  file: File,
  files: File[] | undefined,
): string | null => {
  const label = fileLabel(file);
  const shared = files?.some(
    (other) =>
      other.id !== file.id &&
      other.file_type === file.file_type &&
      fileLabel(other) === label,
  );
  const filename = diskFilename(file);
  return shared && filename && filename !== label ? filename : null;
};
