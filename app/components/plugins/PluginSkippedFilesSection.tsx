import { useSearchParams } from "react-router-dom";

import PaginationFooter, {
  type PageChangeHandler,
} from "@/components/library/PaginationFooter";
import QueryError from "@/components/library/QueryError";
import {
  SKIPPED_FILES_PER_PAGE,
  SkippedFilesList,
} from "@/components/plugins/SkippedFilesList";
import { usePluginSkippedFiles } from "@/hooks/queries/skippedFiles";
import {
  SCROLL_CLEAR_OF_NAV,
  useSectionPaging,
} from "@/hooks/useSectionPaging";
import { parsePageParam } from "@/libraries/pagination";
import { cn } from "@/libraries/utils";
import type { PluginResponse } from "@/types";
import { formatShowingRange } from "@/utils/format";

const PAGE_PARAM = "skippedPage";

interface PluginSkippedFilesSectionProps {
  installed: PluginResponse;
}

/**
 * The files an input converter skipped, in the libraries the user can access,
 * with its reason for each. Hidden while it has skipped none.
 */
export const PluginSkippedFilesSection = ({
  installed,
}: PluginSkippedFilesSectionProps) => {
  if (!installed.capabilities?.inputConverter) return null;
  return <SkippedFilesSection installed={installed} />;
};

const SkippedFilesSection = ({ installed }: PluginSkippedFilesSectionProps) => {
  const [searchParams, setSearchParams] = useSearchParams();
  const page = parsePageParam(searchParams.get(PAGE_PARAM));
  const offset = (page - 1) * SKIPPED_FILES_PER_PAGE;
  const query = usePluginSkippedFiles(installed.scope, installed.id, {
    limit: SKIPPED_FILES_PER_PAGE,
    offset,
  });

  const handlePageChange: PageChangeHandler = (next, options) => {
    setSearchParams((prev) => {
      const params = new URLSearchParams(prev);
      if (next === 1) {
        params.delete(PAGE_PARAM);
      } else {
        params.set(PAGE_PARAM, next.toString());
      }
      return params;
    }, options);
  };
  const { sectionRef, sectionPageChange } =
    useSectionPaging<HTMLElement>(handlePageChange);

  const total = query.data?.total ?? 0;
  const failed = Boolean(query.error && !query.data);
  // Hidden until the plugin has skipped something, so a converter's page
  // doesn't flash an empty section. A page past the end still has a total,
  // so the footer moves back to the last page.
  if (!failed && total === 0) return null;

  const showing = formatShowingRange(
    offset,
    SKIPPED_FILES_PER_PAGE,
    total,
    "file",
    "files",
  );

  return (
    <section
      aria-labelledby="plugin-skipped-files"
      className={cn(
        "space-y-3 rounded-md border border-border p-4 md:p-6",
        SCROLL_CLEAR_OF_NAV,
      )}
      ref={sectionRef}
    >
      <div className="space-y-1">
        <h2 className="text-lg font-semibold" id="plugin-skipped-files">
          Skipped files
        </h2>
        <p className="text-sm text-muted-foreground">
          Files this plugin declined or ran out of time on. Scans skip each one
          until the file, the plugin, or its settings change.
        </p>
      </div>
      {failed && (
        <QueryError fallback="Failed to load skipped files" query={query} />
      )}
      {query.data && total > 0 && (
        <>
          {showing && total > SKIPPED_FILES_PER_PAGE && (
            <p className="text-sm text-muted-foreground">{showing}</p>
          )}
          <SkippedFilesList files={query.data.items} show="library" />
        </>
      )}
      <PaginationFooter
        currentPage={page}
        onPageChange={sectionPageChange}
        totalIsCurrent={!query.isPlaceholderData}
        totalPages={Math.ceil(total / SKIPPED_FILES_PER_PAGE)}
      />
    </section>
  );
};
