import {
  FileTypeAZW3,
  FileTypeCBZ,
  FileTypeEPUB,
  FileTypeKePub,
  FileTypeM4B,
  FileTypeMOBI,
  FileTypeMP3,
  FileTypePDF,
} from "@/types";

/** The ebook cover category, as opposed to audiobooks. Mirrors
 *  models.EbookFileTypes. Preferred Cover is exclusive within a category. */
const EBOOK_FILE_TYPES: readonly string[] = [
  FileTypeEPUB,
  FileTypeKePub,
  FileTypeAZW3,
  FileTypeMOBI,
  FileTypeCBZ,
  FileTypePDF,
];

/** The audio File Types, the category opposite the ebooks. Mirrors
 *  models.AudiobookFileTypes. */
const AUDIOBOOK_FILE_TYPES: readonly string[] = [FileTypeM4B, FileTypeMP3];

/** The types Shisho parses itself, each eligible to be a main file. Mirrors
 *  models.BuiltInFileTypes. */
const MAIN_ELIGIBLE_FILE_TYPES: readonly string[] = [
  ...EBOOK_FILE_TYPES,
  ...AUDIOBOOK_FILE_TYPES,
];

export const isEbookFileType = (fileType: string): boolean =>
  EBOOK_FILE_TYPES.includes(fileType);

/** Whether the type is an audiobook (M4B or MP3). Check this rather than
 *  comparing with one audio File Type, so every one is treated alike.
 *  Mirrors models.IsAudiobookFileType. */
export const isAudiobookFileType = (fileType: string): boolean =>
  AUDIOBOOK_FILE_TYPES.includes(fileType);

/** Reflowable ebooks: text that reflows to the screen, as opposed to the
 *  fixed pages of CBZ and PDF. Their chapters come from a nested table of
 *  contents, which Shisho can rename and delete entries of but not add to or
 *  reorder. */
const REFLOWABLE_FILE_TYPES: readonly string[] = [
  FileTypeEPUB,
  FileTypeKePub,
  FileTypeAZW3,
  FileTypeMOBI,
];

export const isReflowableFileType = (fileType: string): boolean =>
  REFLOWABLE_FILE_TYPES.includes(fileType);

export const isMainEligibleFileType = (fileType: string): boolean =>
  MAIN_ELIGIBLE_FILE_TYPES.includes(fileType);

/** Whether chapters can be added to the type: pages and audio positions can
 *  be chosen, while a reflowable ebook's chapters can only be renamed or
 *  removed. */
export const canAddChapters = (fileType: string): boolean =>
  fileType === FileTypeCBZ ||
  fileType === FileTypePDF ||
  isAudiobookFileType(fileType);

/** Orders a Book's files when none is the Preferred Cover: ebooks go EPUB,
 *  KePub, AZW3, MOBI, CBZ, then PDF, and audiobooks go M4B, then MP3. Types
 *  without a rank of their own share the last, and the pick breaks every tie
 *  by file id. Mirrors models.CoverRank. */
export const coverRank = (fileType: string): number => {
  switch (fileType) {
    case FileTypeEPUB:
      return 0;
    case FileTypeKePub:
      return 1;
    case FileTypeAZW3:
      return 2;
    case FileTypeMOBI:
      return 3;
    case FileTypeCBZ:
      return 4;
    case FileTypePDF:
      return 5;
    case FileTypeM4B:
      return 6;
    case FileTypeMP3:
      return 7;
    default:
      return 8;
  }
};
