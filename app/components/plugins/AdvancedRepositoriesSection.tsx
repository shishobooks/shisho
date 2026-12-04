import { BadgeCheck, Package, Plus, RefreshCw, Trash2 } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  useAddRepository,
  usePluginRepositories,
  useRemoveRepository,
  useSyncRepository,
} from "@/hooks/queries/plugins";
import { useCan } from "@/hooks/useCan";
import { toastRequestError } from "@/libraries/api";
import { formatCount } from "@/utils/format";

// The skipped-versions warning stays up long enough to read, and lists only
// the first few; the server log has the rest.
const SKIPPED_TOAST_MS = 15_000;
const SKIPPED_TOAST_LIMIT = 5;

export const AdvancedRepositoriesSection = () => {
  const canWrite = useCan("config:write");
  const reposQuery = usePluginRepositories();
  const { data: repos, isLoading } = reposQuery;
  const addRepository = useAddRepository();
  const removeRepository = useRemoveRepository();
  const syncRepository = useSyncRepository();

  const [newUrl, setNewUrl] = useState("");
  const [newScope, setNewScope] = useState("");
  const [removeTarget, setRemoveTarget] = useState<string | null>(null);

  if (isLoading) return <LoadingSpinner />;
  if (reposQuery.error && !repos) {
    return (
      <QueryError fallback="Failed to load repositories" query={reposQuery} />
    );
  }

  const handleAdd = (e: React.FormEvent) => {
    e.preventDefault();
    if (!newUrl.trim() || !newScope.trim()) return;
    addRepository.mutate(
      { url: newUrl.trim(), scope: newScope.trim() },
      {
        onError: (err) => toastRequestError(err, "Failed to add repository"),
        onSuccess: () => {
          setNewUrl("");
          setNewScope("");
        },
      },
    );
  };

  return (
    <>
      <div className="space-y-3">
        {repos && repos.length > 0 ? (
          repos.map((repo) => (
            <div
              className="flex items-start justify-between gap-4 rounded-md border border-border p-4"
              key={repo.scope}
            >
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  {repo.is_official && (
                    <BadgeCheck
                      aria-label="Official repository"
                      className="h-4 w-4 shrink-0 text-primary"
                    />
                  )}
                  <h3 className="min-w-0 break-words text-sm font-medium">
                    {repo.name ?? repo.scope}
                  </h3>
                  <Badge
                    className="max-w-full whitespace-normal break-all"
                    variant="secondary"
                  >
                    {repo.scope}
                  </Badge>
                </div>
                <p
                  className="mt-1 truncate text-xs text-muted-foreground"
                  title={repo.url}
                >
                  {repo.url}
                </p>
                {repo.last_fetched_at && (
                  <p className="mt-0.5 text-xs text-muted-foreground">
                    Last synced:{" "}
                    {new Date(repo.last_fetched_at).toLocaleString()}
                  </p>
                )}
                {repo.fetch_error && (
                  <p className="mt-1 break-words text-xs text-destructive">
                    Sync error: {repo.fetch_error}
                  </p>
                )}
              </div>

              <div className="flex shrink-0 items-center gap-2">
                {canWrite && (
                  <>
                    <Button
                      aria-label="Sync repository"
                      disabled={syncRepository.isPending}
                      onClick={() =>
                        syncRepository.mutate(
                          { scope: repo.scope },
                          {
                            onError: (err) =>
                              toastRequestError(
                                err,
                                "Failed to sync repository",
                              ),
                            onSuccess: (res) => {
                              const skipped = res.skipped_versions ?? [];
                              if (skipped.length > 0) {
                                toast.warning(
                                  `Synced ${res.name ?? res.scope}, but skipped ${formatCount(skipped.length, "version")} it can't install.`,
                                  {
                                    description: (
                                      <ul className="mt-1 space-y-1 break-words">
                                        {skipped
                                          .slice(0, SKIPPED_TOAST_LIMIT)
                                          .map((s) => (
                                            <li key={s}>{s}</li>
                                          ))}
                                        {skipped.length >
                                          SKIPPED_TOAST_LIMIT && (
                                          <li>
                                            And{" "}
                                            {skipped.length -
                                              SKIPPED_TOAST_LIMIT}{" "}
                                            more, listed in the server log.
                                          </li>
                                        )}
                                      </ul>
                                    ),
                                    duration: SKIPPED_TOAST_MS,
                                  },
                                );
                              }
                              if (res.update_refresh_error) {
                                toast.warning(
                                  `Synced ${res.name ?? res.scope}, but update indicators may be stale: ${res.update_refresh_error}`,
                                );
                              }
                            },
                          },
                        )
                      }
                      size="sm"
                      variant="outline"
                    >
                      <RefreshCw aria-hidden="true" className="h-4 w-4" />
                    </Button>
                    {!repo.is_official && (
                      <Button
                        aria-label="Remove repository"
                        onClick={() => setRemoveTarget(repo.scope)}
                        size="sm"
                        variant="ghost"
                      >
                        <Trash2
                          aria-hidden="true"
                          className="h-4 w-4 text-destructive"
                        />
                      </Button>
                    )}
                  </>
                )}
              </div>
            </div>
          ))
        ) : (
          <div className="py-8 text-center">
            <Package
              aria-hidden="true"
              className="mx-auto mb-3 h-8 w-8 text-muted-foreground"
            />
            <p className="text-sm text-muted-foreground">
              No repositories configured.
            </p>
          </div>
        )}
      </div>

      {canWrite && (
        <form
          className="mt-6 space-y-2 rounded-md border border-border p-4"
          onSubmit={handleAdd}
        >
          <div className="flex flex-col gap-3 sm:flex-row sm:items-end">
            <div className="min-w-0 flex-1 space-y-1">
              <Label className="text-xs" htmlFor="repo-url">
                Repository URL
              </Label>
              <Input
                aria-describedby="repo-url-help"
                id="repo-url"
                onChange={(e) => setNewUrl(e.target.value)}
                placeholder="https://example.com/plugins/index.json"
                value={newUrl}
              />
            </div>
            <div className="space-y-1 sm:w-40">
              <Label className="text-xs" htmlFor="repo-scope">
                Scope
              </Label>
              <Input
                id="repo-scope"
                onChange={(e) => setNewScope(e.target.value)}
                placeholder="my-scope"
                value={newScope}
              />
            </div>
            <Button
              disabled={
                addRepository.isPending || !newUrl.trim() || !newScope.trim()
              }
              size="sm"
              type="submit"
            >
              <Plus aria-hidden="true" className="mr-1 h-4 w-4" />
              Add
            </Button>
          </div>
          <p className="text-xs text-muted-foreground" id="repo-url-help">
            Any https:// URL. The plugin downloads it lists must be on the same
            host.
          </p>
        </form>
      )}

      <ConfirmDialog
        confirmLabel="Remove"
        description={`Are you sure you want to remove the "${removeTarget}" repository? Plugins from this repository will no longer receive updates.`}
        isPending={removeRepository.isPending}
        onConfirm={() => {
          if (removeTarget) {
            removeRepository.mutate(
              { scope: removeTarget },
              {
                onError: (err) =>
                  toastRequestError(err, "Failed to remove repository"),
                onSuccess: () => setRemoveTarget(null),
              },
            );
          }
        }}
        onOpenChange={(open) => {
          if (!open) setRemoveTarget(null);
        }}
        open={!!removeTarget}
        title="Remove Repository"
      />
    </>
  );
};
