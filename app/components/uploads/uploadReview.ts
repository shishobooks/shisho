// What the upload page reads from an Upload, kept beside it so the parts
// of the page agree with each other and with the server's review.
import type {
  UploadBookResponse,
  UploadFileResponse,
  UploadLibraryBook,
  UploadResponse,
} from "@/types";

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
  f.copy_of_file_id !== null &&
  f.status === "ready" &&
  upload.books.some((b) => b.id === f.upload_book_id && b.status === "review");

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
