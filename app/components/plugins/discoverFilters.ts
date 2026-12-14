import { pluginKey } from "@/components/setup/pluginRecommendations";
import type {
  AvailablePlugin,
  PluginCapabilities,
  PluginResponse,
} from "@/hooks/queries/plugins";

/**
 * The capabilities a Discover row shows and is filtered by: an installed
 * plugin's own, which go with the installed version number on the row, or
 * the repository's newest version's for a plugin that isn't installed.
 */
export const discoverRowCapabilities = (
  plugin: AvailablePlugin,
  installed: Pick<PluginResponse, "capabilities"> | undefined,
): PluginCapabilities | undefined =>
  installed ? installed.capabilities : plugin.versions[0]?.capabilities;

/**
 * The Discover tab's order: the official repository's plugins first, then
 * every other repository's together, each by name, so a plugin keeps its
 * place whatever order the repositories list them in.
 */
export const sortDiscoverPlugins = (
  plugins: AvailablePlugin[],
): AvailablePlugin[] =>
  [...plugins].sort((a, b) => {
    if (a.is_official !== b.is_official) return a.is_official ? -1 : 1;
    return (
      a.name.localeCompare(b.name, undefined, { sensitivity: "base" }) ||
      a.scope.localeCompare(b.scope) ||
      a.id.localeCompare(b.id)
    );
  });

/** Pure filter function for the Discover tab. */
export const filterPlugins = (
  plugins: AvailablePlugin[],
  search: string,
  capability: string,
  source: string,
  installedByKey: ReadonlyMap<
    string,
    Pick<PluginResponse, "capabilities">
  > = new Map(),
): AvailablePlugin[] => {
  return plugins.filter((p) => {
    if (search) {
      const q = search.toLowerCase();
      const nameMatch = p.name.toLowerCase().includes(q);
      const descMatch = (p.description ?? "").toLowerCase().includes(q);
      if (!nameMatch && !descMatch) return false;
    }
    if (capability !== "all") {
      const caps = discoverRowCapabilities(p, installedByKey.get(pluginKey(p)));
      if (!caps) return false;
      const capKey = capability as keyof typeof caps;
      if (!caps[capKey]) return false;
    }
    if (source !== "all" && p.scope !== source) return false;
    return true;
  });
};
