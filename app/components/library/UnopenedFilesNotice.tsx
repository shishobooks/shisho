import { FilePlus, X } from "lucide-react";
import { useMemo } from "react";
import { Link } from "react-router-dom";

import QueryError from "@/components/library/QueryError";
import {
  describeFoundFiles,
  pluginsForUnopenedFiles,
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
import { formatCount, formatList } from "@/utils/format";

interface UnopenedFilesNoticeProps {
  libraryId: number;
}

/**
 * Tells a user who can install plugins how many of the library's files
 * Shisho can't open, in one notice for each official plugin that opens some,
 * naming each file type with a link to the plugin. It shows nothing once the
 * plugin is installed, when the plugin index can't be reached, and for a
 * type the user dismissed. Dismissing a notice dismisses each of its types.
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
    // One notice per plugin, for the file types it opens. A type two
    // plugins open goes to the one that opens the most files.
    const claimed = new Set<string>();
    return matches.flatMap((match) => {
      const found = match.found.filter(({ extension }) => {
        if (claimed.has(extension)) return false;
        claimed.add(extension);
        return true;
      });
      return found.length > 0 ? [{ plugin: match.plugin, found }] : [];
    });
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
      {notices.map(({ plugin, found }) => {
        const [first] = found;
        const ext = first.extension.toUpperCase();
        const total = found.reduce((sum, f) => sum + f.count, 0);
        const title =
          found.length === 1
            ? `${formatCount(first.count, `${ext} file needs`, `${ext} files need`)} a plugin to read`
            : `${describeFoundFiles(found)} need a plugin to read`;
        const extensions = found.map((f) => f.extension);
        const key = pluginKey(plugin);
        return (
          <section
            aria-label={title}
            className="mb-6 flex flex-col gap-3 rounded-md border border-border bg-muted/40 px-4 py-3 sm:flex-row sm:items-center"
            key={key}
          >
            <div className="flex min-w-0 flex-1 items-start gap-3 sm:items-center">
              <FilePlus
                aria-hidden="true"
                className="h-5 w-5 shrink-0 text-muted-foreground"
              />
              <div className="min-w-0">
                <p className="text-sm font-medium text-foreground">{title}</p>
                <p className="text-sm text-muted-foreground">
                  {plugin.name} can open {total === 1 ? "it" : "them"}.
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
                aria-label={`Dismiss the notice about ${formatList(extensions.map((e) => e.toUpperCase()))} files`}
                disabled={dismiss.isPending}
                onClick={() =>
                  dismiss.mutate(
                    { libraryId, extensions },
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
