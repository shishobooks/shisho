// Which audiobook Files a user can Split or Combine (ADR 0035). The server
// decides too; these only choose which actions to offer.

import { FileRoleMain, type File } from "@/types";
import { isAudiobookFileType } from "@/utils/fileTypes";

const isMainAudiobook = (file: File): boolean =>
  file.file_role === FileRoleMain && isAudiobookFileType(file.file_type);

/** Whether a File can be split: a main audiobook File of several Tracks. */
export const canSplitFile = (file: File): boolean =>
  isMainAudiobook(file) && (file.tracks?.length ?? 0) >= 2;

/** Files of one File Type that can be combined. */
export interface CombinableFileGroup {
  fileType: string;
  files: File[];
}

/** A Book's main audiobook Files by File Type, for each type with two or
 *  more, in the order the Book lists them. */
export const combinableFileGroups = (
  files: File[] | undefined,
): CombinableFileGroup[] => {
  const groups: CombinableFileGroup[] = [];
  for (const file of files ?? []) {
    if (!isMainAudiobook(file)) continue;
    const group = groups.find((g) => g.fileType === file.file_type);
    if (group) {
      group.files.push(file);
    } else {
      groups.push({ fileType: file.file_type, files: [file] });
    }
  }
  return groups.filter((g) => g.files.length >= 2);
};
