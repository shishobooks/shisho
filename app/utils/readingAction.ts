import {
  FileTypeAZW3,
  FileTypeCBZ,
  FileTypeEPUB,
  FileTypeKePub,
  FileTypeMOBI,
  FileTypePDF,
} from "@/types";
import { isAudiobookFileType } from "@/utils/fileTypes";

/**
 * The in-app reading action a file type supports, surfaced as a button on the
 * File and Book detail views. Audiobooks (M4B and MP3) get a "Listen" action that opens
 * the audio player; ebooks/comics get a "Read" action that opens their reader.
 * Both route through the same `/read` route. Returns null for file types with
 * no in-app reader.
 */
export type ReadingAction = "read" | "listen";

export function getReadingAction(fileType: string): ReadingAction | null {
  if (isAudiobookFileType(fileType)) return "listen";
  switch (fileType) {
    case FileTypeAZW3:
    case FileTypeCBZ:
    case FileTypeEPUB:
    case FileTypeKePub:
    case FileTypeMOBI:
    case FileTypePDF:
      return "read";
    default:
      return null;
  }
}
