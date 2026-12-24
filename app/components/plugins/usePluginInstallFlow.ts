import { useCallback, useState } from "react";

import {
  toastDeleteOriginalsFailed,
  type InstallOptions,
} from "@/components/plugins/deleteOriginals";
import {
  addsFileTypes,
  isMetadataEnricher,
} from "@/components/plugins/pluginCapabilities";
import {
  useInstallPlugin,
  useUpdatePlugin,
  type AvailablePlugin,
} from "@/hooks/queries/plugins";
import { toastRequestError } from "@/libraries/api";
import { PluginStatusActive, type Plugin } from "@/types";

/** What to offer once a plugin is installed. */
export interface InstallFollowUpState {
  /**
   * "scan" for a plugin that opens new file types, "enrich" for a metadata
   * enricher.
   */
  kind: "scan" | "enrich";
  plugin: Pick<Plugin, "scope" | "id" | "name">;
  /** Whether "Delete originals after converting" was turned on with it. */
  deletesOriginals: boolean;
}

/**
 * Installs a plugin from a repository's index the way the install dialog
 * describes: installs it, turns on "Delete originals after converting" when
 * ticked, then says what to offer next. Setup installs its own way, since
 * the library it creates scans right after.
 */
export const usePluginInstallFlow = () => {
  const installPlugin = useInstallPlugin();
  const updatePlugin = useUpdatePlugin();
  const [followUp, setFollowUp] = useState<InstallFollowUpState | null>(null);
  const closeFollowUp = useCallback(() => setFollowUp(null), []);

  /**
   * A failed install is reported and calls nothing, so the dialog stays
   * open. A failed save is reported and the rest carries on, since the
   * plugin is installed and the setting can be turned on from its page.
   */
  const install = async (
    plugin: AvailablePlugin,
    options: InstallOptions,
    onInstalled: () => void,
  ) => {
    const version = plugin.versions.find((v) => v.compatible);
    if (!version) return;
    const { name } = plugin;
    let installed;
    try {
      installed = await installPlugin.mutateAsync({
        id: plugin.id,
        name,
        scope: plugin.scope,
        version: version.version,
      });
    } catch (error) {
      toastRequestError(error, "Failed to install plugin");
      return;
    }
    // Saved before the scan is offered, so the scan already deletes.
    let deletesOriginals = false;
    if (options.deleteOriginals) {
      try {
        await updatePlugin.mutateAsync({
          id: plugin.id,
          payload: { delete_originals: true },
          scope: plugin.scope,
        });
        deletesOriginals = true;
      } catch (error) {
        toastDeleteOriginalsFailed(name, error);
      }
    }
    onInstalled();
    if (installed.status !== PluginStatusActive) return;
    // Goes by what the installed plugin declares, not the index, so the
    // offer names it as the job log does. A scan brings in the new files,
    // which an enricher then runs on, so it wins.
    const installedPlugin = {
      scope: plugin.scope,
      id: plugin.id,
      name: installed.name || name,
    };
    if (addsFileTypes(installed.capabilities)) {
      setFollowUp({ kind: "scan", plugin: installedPlugin, deletesOriginals });
    } else if (isMetadataEnricher(installed.capabilities)) {
      setFollowUp({
        kind: "enrich",
        plugin: installedPlugin,
        deletesOriginals,
      });
    }
  };

  return {
    install,
    isPending: installPlugin.isPending || updatePlugin.isPending,
    followUp,
    closeFollowUp,
  };
};
