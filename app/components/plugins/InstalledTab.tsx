import { Compass, Download, FolderSearch, Loader2, Puzzle } from "lucide-react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import EmptyState from "@/components/library/EmptyState";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import {
  PluginStatusActive,
  usePluginRepositories,
  usePluginsAvailable,
  usePluginsInstalled,
  useScanPlugins,
  useUpdatePluginVersion,
} from "@/hooks/queries/plugins";
import { useCan } from "@/hooks/useCan";
import { toastRequestError } from "@/libraries/api";
import type { Plugin } from "@/types/generated/models";
import { formatCount } from "@/utils/format";

import {
  deriveCapabilityLabels,
  resolveInstalledPluginCapabilities,
} from "./pluginCapabilities";
import { PluginRow } from "./PluginRow";

// Long enough to read a few skip reasons before the toast closes.
const SKIPPED_TOAST_MS = 15_000;
// The toast lists this many skipped directories, so it fits on a phone
// without a scroll area, which would fight the toast's swipe to dismiss.
const SKIPPED_TOAST_LIMIT = 5;

export const InstalledTab = () => {
  const canWrite = useCan("config:write");
  const pluginsQuery = usePluginsInstalled();
  const { data: plugins, isLoading } = pluginsQuery;
  const { data: available = [] } = usePluginsAvailable();
  const { data: repos = [] } = usePluginRepositories();
  const updatePluginVersion = useUpdatePluginVersion();
  const scanPlugins = useScanPlugins();

  const repoNameByScope = new Map(
    repos.map((r) => [r.scope, r.name || r.scope]),
  );

  const handleScan = () => {
    scanPlugins.mutate(undefined, {
      onError: (err) => {
        toastRequestError(err, "Failed to scan for local plugins");
      },
      onSuccess: ({ discovered, skipped }) => {
        if (discovered.length > 0) {
          toast.success(
            `Discovered ${formatCount(discovered.length, "new local plugin")}.`,
          );
        }
        if (skipped.length > 0) {
          toast.warning(
            `Couldn't add ${formatCount(skipped.length, "local plugin")}.`,
            {
              description: (
                <ul className="mt-1 space-y-1 break-words">
                  {skipped.slice(0, SKIPPED_TOAST_LIMIT).map((s) => (
                    <li key={s.directory}>
                      {s.directory}: {s.reason}
                    </li>
                  ))}
                  {skipped.length > SKIPPED_TOAST_LIMIT && (
                    <li>
                      And {skipped.length - SKIPPED_TOAST_LIMIT} more, listed in
                      the server log.
                    </li>
                  )}
                </ul>
              ),
              duration: SKIPPED_TOAST_MS,
            },
          );
        }
        if (discovered.length === 0 && skipped.length === 0) {
          toast.info("No new local plugins found.");
        }
      },
    });
  };

  const renderRow = (plugin: Plugin) => {
    const availableEntry = available.find(
      (a) => a.scope === plugin.scope && a.id === plugin.id,
    );
    const caps = resolveInstalledPluginCapabilities(plugin, availableEntry);
    const capabilityLabels = deriveCapabilityLabels(caps);
    const imageUrl = availableEntry?.imageUrl || undefined;
    const isOfficial = availableEntry?.is_official ?? false;
    const isThisUpdating =
      updatePluginVersion.isPending &&
      updatePluginVersion.variables?.scope === plugin.scope &&
      updatePluginVersion.variables?.id === plugin.id;

    return (
      <PluginRow
        actions={
          canWrite && plugin.update_available_version ? (
            <Button
              disabled={updatePluginVersion.isPending}
              onClick={() =>
                updatePluginVersion.mutate(
                  { id: plugin.id, scope: plugin.scope },
                  {
                    onError: (err) =>
                      toastRequestError(err, "Failed to update plugin"),
                    onSuccess: (updated) =>
                      toast.success(
                        `Updated ${updated.name} to v${updated.version}`,
                      ),
                  },
                )
              }
              size="sm"
              variant="outline"
            >
              {isThisUpdating ? (
                <Loader2 aria-hidden="true" className="h-3 w-3 animate-spin" />
              ) : (
                <Download aria-hidden="true" className="mr-1 h-3 w-3" />
              )}
              Update
            </Button>
          ) : undefined
        }
        capabilities={capabilityLabels}
        description={plugin.description}
        href={`/admin/plugins/${plugin.scope}/${plugin.id}`}
        id={plugin.id}
        imageUrl={imageUrl}
        isOfficial={isOfficial}
        key={`${plugin.scope}/${plugin.id}`}
        loadError={plugin.load_error}
        name={plugin.name}
        repoName={repoNameByScope.get(plugin.scope)}
        scope={plugin.scope}
        status={plugin.status}
        updateAvailable={plugin.update_available_version ?? undefined}
        version={plugin.version}
      />
    );
  };

  if (isLoading) return <LoadingSpinner />;
  if (pluginsQuery.error && !plugins) {
    return (
      <QueryError fallback="Failed to load plugins" query={pluginsQuery} />
    );
  }

  if (!plugins || plugins.length === 0) {
    return (
      <EmptyState
        action={
          <>
            <Button asChild size="sm" variant="outline">
              <Link to="/admin/plugins/discover">
                <Compass aria-hidden="true" className="h-4 w-4" />
                Discover Plugins
              </Link>
            </Button>
            {canWrite && (
              <Button
                disabled={scanPlugins.isPending}
                onClick={handleScan}
                size="sm"
                variant="outline"
              >
                {scanPlugins.isPending ? (
                  <Loader2
                    aria-hidden="true"
                    className="h-4 w-4 animate-spin"
                  />
                ) : (
                  <FolderSearch aria-hidden="true" className="h-4 w-4" />
                )}
                Scan for Local Plugins
              </Button>
            )}
          </>
        }
        description="Plugins fetch metadata from online sources, convert files, and read new formats. Installed plugins show up here; find them on the Discover tab."
        icon={Puzzle}
        title="No plugins installed"
      />
    );
  }

  // Sort: enabled-first alphabetical, then disabled alphabetical
  const enabled = plugins
    .filter((p) => p.status === PluginStatusActive)
    .sort((a, b) => a.name.localeCompare(b.name));
  const disabled = plugins
    .filter((p) => p.status !== PluginStatusActive)
    .sort((a, b) => a.name.localeCompare(b.name));

  return (
    <>
      {canWrite && (
        <div className="mb-4 flex justify-end">
          <Button
            disabled={scanPlugins.isPending}
            onClick={handleScan}
            size="sm"
            variant="outline"
          >
            {scanPlugins.isPending ? (
              <Loader2
                aria-hidden="true"
                className="mr-2 h-4 w-4 animate-spin"
              />
            ) : (
              <FolderSearch aria-hidden="true" className="mr-2 h-4 w-4" />
            )}
            Scan for Local Plugins
          </Button>
        </div>
      )}
      <div className="space-y-3">
        {enabled.map(renderRow)}

        {enabled.length > 0 && disabled.length > 0 && <Separator />}

        {disabled.map(renderRow)}
      </div>
    </>
  );
};
