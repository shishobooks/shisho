// What the upload page reads from an Upload, kept beside it so the parts
// of the page agree with each other and with the server's review.
import type {
  UploadBookResponse,
  UploadFileResponse,
  UploadLibraryBook,
  UploadResponse,
} from "@/types";
import { formatCount, formatList } from "@/utils/format";

/**
 * Whether a file is a copy the user chose to leave out. A copy of a library
 * file since deleted isn't one anymore.
 */
export const isLeftOut = (f: UploadFileResponse) =>
  f.copy_answer === "leave_out" &&
  (f.copy_of_file_id != null || f.copy_of_upload_file_id != null);

/**
 * The files a Book adds: arrived, being converted, or added, and not left
 * out as copies.
 */
export const includedFiles = (upload: UploadResponse, bookId: number) =>
  upload.files.filter(
    (f) =>
      f.upload_book_id === bookId &&
      (f.status === "ready" ||
        f.status === "converting" ||
        f.status === "added") &&
      !isLeftOut(f),
  );

/** The library's Book with id, as the Upload knows it. */
export const libraryBook = (
  upload: UploadResponse,
  id: number | null,
): UploadLibraryBook | undefined =>
  id === null ? undefined : upload.library_books.find((b) => b.id === id);

/** A file's type as it'll be added: what it was converted to, if it was. */
export const addedType = (f: UploadFileResponse) =>
  f.converted_file_type ?? f.file_type;

/**
 * Whether a file asks about an exact copy, answered or not, while its Book
 * can still change.
 */
export const hasCopyQuestion = (
  upload: UploadResponse,
  f: UploadFileResponse,
) =>
  // Not a copy in a library the user lost, which the server doesn't name.
  f.copy_of_book_id !== null &&
  // Still asked while it converts again for another library.
  (f.status === "ready" || f.status === "converting") &&
  upload.books.some((b) => b.id === f.upload_book_id && b.status === "review");

/**
 * The library's Book a Book's files are in or join, null for a new Book not
 * yet added, as when the one chosen is in a library the user lost.
 */
export const libraryBookId = (book: UploadBookResponse): number | null =>
  book.target_lost ? null : (book.book_id ?? book.target_book_id);

/**
 * Whether a Book's files join a Book already in a library, rather than
 * making a new one.
 */
export const joinsLibraryBook = (book: UploadBookResponse) =>
  !book.target_lost && book.target_book_id !== null;

/**
 * What adding Books makes, as "2 books and 1 file": the new Books, and the
 * files that join Books already in a library. Empty when it's nothing.
 */
export const describeAdding = (
  upload: UploadResponse,
  books: UploadBookResponse[],
): string => {
  const joining = books.filter(joinsLibraryBook);
  const files = joining.reduce(
    (n, b) => n + includedFiles(upload, b.id).length,
    0,
  );
  const made = books.length - joining.length;
  return formatList([
    ...(made > 0 ? [formatCount(made, "book")] : []),
    ...(files > 0 ? [formatCount(files, "file")] : []),
  ]);
};

export type Question =
  | { kind: "copy"; id: string; file: UploadFileResponse; asking: boolean }
  | { kind: "book"; id: string; book: UploadBookResponse; asking: boolean };

/**
 * The Upload's questions in the order shown: each Book's copies, then the
 * Book itself.
 */
export const questionsOf = (upload: UploadResponse): Question[] => {
  const out: Question[] = [];
  for (const book of upload.books) {
    if (book.status !== "review") continue;
    for (const file of upload.files) {
      if (file.upload_book_id === book.id && hasCopyQuestion(upload, file)) {
        out.push({
          kind: "copy",
          id: `upload-question-file-${file.id}`,
          file,
          asking: file.asking_copy,
        });
      }
    }
    if (book.question !== null) {
      out.push({
        kind: "book",
        id: `upload-question-book-${book.id}`,
        book,
        asking: book.asking,
      });
    }
  }
  return out;
};
