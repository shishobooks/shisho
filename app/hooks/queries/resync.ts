import { useMutation, useQueryClient } from "@tanstack/react-query";

import { API } from "@/libraries/api";
import {
  Book,
  File,
  type ResyncBookResponse,
  type ResyncFileResponse,
  type ResyncPayload,
} from "@/types";

import { QueryKey } from "./books";
import { QueryKey as ChaptersQueryKey } from "./chapters";
import {
  invalidateReadingRecords,
  QueryKey as ReadingQueryKey,
} from "./reading";
import { QueryKey as ReflowableQueryKey } from "./reflowable";

export const useResyncFile = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async ({
      fileId,
      payload,
    }: {
      fileId: number;
      payload: ResyncPayload;
    }): Promise<File | ResyncFileResponse> => {
      return API.request<File | ResyncFileResponse>(
        "POST",
        `/books/files/${fileId}/resync`,
        payload,
      );
    },
    onSuccess: (result, { fileId }) => {
      // If not deleted, invalidate queries to refresh data
      if (!("file_deleted" in result && result.file_deleted)) {
        const file = result as File;
        queryClient.invalidateQueries({
          queryKey: [QueryKey.RetrieveBook, String(file.book_id)],
        });
      }
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.invalidateQueries({
        queryKey: [ChaptersQueryKey.FileChapters, fileId],
      });
      queryClient.invalidateQueries({
        queryKey: [ReflowableQueryKey.ReflowableBook, fileId],
      });
      // A resync can change a Book's title, authors, or identifiers, which
      // decide what Reading History suggests, or remove the Book, unlinking
      // its Read-throughs. It can also change a File's length, which its
      // sessions' pace comes from, on the book page too.
      invalidateReadingRecords(queryClient);
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.BookReading],
      });
    },
  });
};

export const useResyncBook = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async ({
      bookId,
      payload,
    }: {
      bookId: number;
      payload: ResyncPayload;
    }): Promise<Book | ResyncBookResponse> => {
      return API.request<Book | ResyncBookResponse>(
        "POST",
        `/books/${bookId}/resync`,
        payload,
      );
    },
    onSuccess: (_result, { bookId }) => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.RetrieveBook, String(bookId)],
      });
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.invalidateQueries({
        queryKey: [ChaptersQueryKey.FileChapters],
      });
      queryClient.invalidateQueries({
        queryKey: [ReflowableQueryKey.ReflowableBook],
      });
      // As for a File's resync.
      invalidateReadingRecords(queryClient);
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.BookReading],
      });
    },
  });
};
