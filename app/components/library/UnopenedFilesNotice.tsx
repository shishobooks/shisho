import { FilePlus, X } from "lucide-react";
import { useMemo } from "react";
import { Link } from "react-router-dom";

import QueryError from "@/components/library/QueryError";
import {
  pluginsForUnopenedFiles,
  type UnopenedFilePlugin,
} from "@/components/plugins/unopenedFilePlugins";
import { pluginKey } from "@/components/setup/pluginRecommendations";
import { Button } from "@/components/ui/button";
import {
  usePluginsAvailable,
  usePluginsInstalled,
} from "@/hooks/queries/plugins";
import {
  useDismissUnopenedFiles,
  useLibraryUnopenedFiles,
} from "@/hooks/queries/unopenedFiles";
import { useCan } from "@/hooks/useCan";
import { toastRequestError } from "@/libraries/api";
import { formatCount } from "@/utils/format";

interface UnopenedFilesNoticeProps {
  libraryId: number;
}

/**
 * Tells a user who can install plugins how many of the library's files
 * Shisho can't open, for each file type an official plugin opens, with a
 * link to the plugin. It shows nothing once the plugin is installed, when
 * the plugin index can't be reached, and for a type the user dismissed.
 */
export const UnopenedFilesNotice = ({
  libraryId,
}: UnopenedFilesNoticeProps) => {
  // Installing takes Config Write, and the plugin index Config Read.
  const canInstall = useCan(["config:read", "config:write"]);
  if (!canInstall) return null;
  return <Notices libraryId={libraryId} />;
};

const Notices = ({ libraryId }: UnopenedFilesNoticeProps) => {
  const countsQuery = useLibraryUnopenedFiles(libraryId);
  // Another library's counts stand in while this one's load, and they say
  // nothing about this library.
  const counts = countsQuery.isPlaceholderData ? undefined : countsQuery.data;
  // The index comes from the plugin repositories, so it's only asked for
  // when the library has files Shisho can't open, and once a session.
  const availableQuery = usePluginsAvailable({
    retry: false,
    cached: true,
    enabled: (counts?.length ?? 0) > 0,
  });
  const installedQuery = usePluginsInstalled();
  const dismiss = useDismissUnopenedFiles();

  const notices = useMemo(() => {
    if (!counts?.length || !availableQuery.data || !installedQuery.data) {
      return [];
    }
    const installed = new Set(installedQuery.data.map(pluginKey));
    const matches = pluginsForUnopenedFiles(
      counts,
      availableQuery.data,
      installed,
    );
    // One notice per file type, naming the plugin that opens the most, with
    // the number of files it opens.
    const byExtension = new Map<
      string,
      { count: number; match: UnopenedFilePlugin }
    >();
    for (const match of matches) {
      for (const { extension, count } of match.found) {
        if (!byExtension.has(extension)) {
          byExtension.set(extension, { count, match });
        }
      }
    }
    return [...byExtension]
      .map(([extension, { count, match }]) => ({ extension, count, match }))
      .sort((a, b) => a.extension.localeCompare(b.extension));
  }, [counts, availableQuery.data, installedQuery.data]);

  if (countsQuery.error && !counts) {
    return (
      <div className="mb-6">
        <QueryError
          fallback="Failed to check for files that need a plugin"
          query={countsQuery}
        />
      </div>
    );
  }

  return (
    <>
      {notices.map(({ extension, count, match }) => {
        const ext = extension.toUpperCase();
        const title = `${formatCount(count, `${ext} file needs`, `${ext} files need`)} a plugin to read`;
        const { plugin } = match;
        return (
          <section
            aria-label={title}
            className="mb-6 flex flex-col gap-3 rounded-md border border-border bg-muted/40 px-4 py-3 sm:flex-row sm:items-center"
            key={extension}
          >
            <div className="flex min-w-0 flex-1 items-start gap-3 sm:items-center">
              <FilePlus
                aria-hidden="true"
                className="h-5 w-5 shrink-0 text-muted-foreground"
              />
              <div className="min-w-0">
                <p className="text-sm font-medium text-foreground">{title}</p>
                <p className="text-sm text-muted-foreground">
                  {plugin.name} can open {count === 1 ? "it" : "them"}.
                </p>
              </div>
            </div>
            <div className="flex shrink-0 items-center gap-2 self-start sm:self-auto">
              <Button asChild size="sm" variant="outline">
                <Link to={`/admin/plugins/${plugin.scope}/${plugin.id}`}>
                  View {plugin.name}
                </Link>
              </Button>
              <Button
                aria-label={`Dismiss the notice about ${ext} files`}
                disabled={dismiss.isPending}
                onClick={() =>
                  dismiss.mutate(
                    { libraryId, extension },
                    {
                      onError: (error) =>
                        toastRequestError(
                          error,
                          "Failed to dismiss the notice",
                        ),
                    },
                  )
                }
                size="icon-sm"
                variant="ghost"
              >
                <X aria-hidden="true" className="h-4 w-4" />
              </Button>
            </div>
          </section>
        );
      })}
    </>
  );
};
