import type { ReactNode } from "react";
import { Link, useSearchParams } from "react-router-dom";

import WordCount from "@/components/common/WordCount";
import FileCoverThumbnail from "@/components/library/FileCoverThumbnail";
import FileScanErrorBadge from "@/components/library/FileScanErrorBadge";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import PaginationFooter, {
  type PageChangeHandler,
} from "@/components/library/PaginationFooter";
import QueryError, {
  type RetryableQuery,
} from "@/components/library/QueryError";
import { Badge } from "@/components/ui/badge";
import { SECTION_CLASS, useSectionPaging } from "@/hooks/useSectionPaging";
import { parsePageParam } from "@/libraries/pagination";
import type { File, ResourceListResponse } from "@/types";
import { isAudiobookFileType } from "@/utils/fileTypes";
import {
  fileLabel,
  fileTypeLabel,
  formatDuration,
  formatPageCount,
  formatShowingRange,
} from "@/utils/format";

export const FILE_LIST_ITEMS_PER_PAGE = 50;

interface FileListQuery extends RetryableQuery {
  data: ResourceListResponse<File> | undefined;
  isLoading: boolean;
  isSuccess: boolean;
  isPlaceholderData: boolean;
}

interface FileListSectionProps {
  libraryId: string;
  query: FileListQuery;
  title: string;
  /** An `EmptyState` with `headingLevel={3}`, under the section heading. */
  emptyState: ReactNode;
  /** URL search param name for pagination (defaults to "page") */
  pageParam?: string;
}

function fileSubtitle(file: File): string {
  const authors = file.book?.authors
    ?.map((a) => a.person?.name)
    .filter(Boolean);
  if (authors && authors.length > 0) return authors.join(", ");
  return file.book?.title ?? "Unknown Book";
}

function FileMetaInfo({ file }: { file: File }) {
  if (
    isAudiobookFileType(file.file_type) &&
    file.audiobook_duration_seconds != null &&
    file.audiobook_duration_seconds > 0
  ) {
    return (
      <span className="text-xs text-muted-foreground">
        {formatDuration(file.audiobook_duration_seconds)}
      </span>
    );
  }

  if (
    (file.file_type === "cbz" || file.file_type === "pdf") &&
    file.page_count != null &&
    file.page_count > 0
  ) {
    return (
      <span className="text-xs text-muted-foreground">
        {formatPageCount(file.page_count)}
      </span>
    );
  }

  if (file.word_count != null && file.word_count > 0) {
    return (
      <span className="text-xs text-muted-foreground">
        <WordCount count={file.word_count} />
      </span>
    );
  }

  return null;
}

export function FileListSection({
  libraryId,
  query,
  title,
  emptyState,
  pageParam = "page",
}: FileListSectionProps) {
  const [searchParams, setSearchParams] = useSearchParams();

  const currentPage = parsePageParam(searchParams.get(pageParam));
  const offset = (currentPage - 1) * FILE_LIST_ITEMS_PER_PAGE;
  const total = query.data?.total ?? 0;
  const totalPages = Math.ceil(total / FILE_LIST_ITEMS_PER_PAGE);
  const showing = formatShowingRange(
    offset,
    FILE_LIST_ITEMS_PER_PAGE,
    total,
    "file",
    "files",
  );

  const handlePageChange: PageChangeHandler = (page, options) => {
    setSearchParams((prev) => {
      const params = new URLSearchParams(prev);
      if (page === 1) {
        params.delete(pageParam);
      } else {
        params.set(pageParam, page.toString());
      }
      return params;
    }, options);
  };
  const { sectionRef, sectionPageChange } =
    useSectionPaging<HTMLElement>(handlePageChange);

  if (query.isLoading) {
    return (
      <section className={SECTION_CLASS} ref={sectionRef}>
        <h2 className="text-xl font-semibold mb-4">{title}</h2>
        <LoadingSpinner />
      </section>
    );
  }

  if (query.error && !query.data) {
    return (
      <section className={SECTION_CLASS} ref={sectionRef}>
        <h2 className="text-xl font-semibold mb-4">{title}</h2>
        <QueryError fallback="Failed to load files" query={query} />
      </section>
    );
  }

  if (total === 0) {
    return (
      <section className={SECTION_CLASS} ref={sectionRef}>
        <h2 className="text-xl font-semibold mb-4">{title}</h2>
        {emptyState}
      </section>
    );
  }

  return (
    <section className={SECTION_CLASS} ref={sectionRef}>
      <h2 className="text-xl font-semibold mb-4">{title}</h2>

      {showing && (
        <div className="mb-4 text-sm text-muted-foreground">{showing}</div>
      )}

      <div className="space-y-2 mb-6 md:mb-8">
        {query.data?.items.map((file) => (
          <Link
            className="flex items-center gap-3 rounded-md border p-2 hover:bg-muted/50 transition-colors"
            key={file.id}
            to={`/libraries/${libraryId}/books/${file.book_id}`}
          >
            <div className="w-12 shrink-0">
              <FileCoverThumbnail
                className="w-full"
                file={file}
                interactive={false}
              />
            </div>
            <div className="min-w-0 flex-1">
              <p className="text-sm font-medium truncate">{fileLabel(file)}</p>
              <p className="text-xs text-muted-foreground truncate">
                {fileSubtitle(file)}
              </p>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              <FileMetaInfo file={file} />
              <FileScanErrorBadge file={file} interactive={false} />
              <Badge variant="outline">{fileTypeLabel(file.file_type)}</Badge>
            </div>
          </Link>
        ))}
      </div>

      <PaginationFooter
        className="mb-8"
        currentPage={currentPage}
        onPageChange={sectionPageChange}
        totalIsCurrent={!query.isPlaceholderData}
        totalPages={totalPages}
      />
    </section>
  );
}
