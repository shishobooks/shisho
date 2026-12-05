import type {
  AvailablePlugin,
  PluginCapabilities,
} from "@/hooks/queries/plugins";
import type { PluginResponse } from "@/types";

import { CapabilityRow } from "./CapabilityRow";
import { CAPABILITY_DEFS, filterDefsByCapabilities } from "./capabilityRows";

interface PluginCapabilitiesSectionProps {
  available?: AvailablePlugin;
  installed?: PluginResponse;
}

/**
 * The capabilities an installed plugin's own manifest declares, or for a
 * plugin that isn't installed, those of the repository's newest version.
 */
export const PluginCapabilitiesSection = ({
  available,
  installed,
}: PluginCapabilitiesSectionProps) => {
  const caps: PluginCapabilities | undefined = installed
    ? installed.capabilities
    : available?.versions[0]?.capabilities;

  const rows = filterDefsByCapabilities(CAPABILITY_DEFS, caps);
  if (!caps || rows.length === 0) return null;

  return (
    <section className="space-y-3 rounded-md border border-border p-4 md:p-6">
      <h2 className="text-lg font-semibold">Capabilities</h2>
      <div className="divide-y divide-border">
        {rows.map((def) => (
          <CapabilityRow
            description={def.description}
            detail={def.detail(caps)}
            flat
            icon={def.icon}
            key={def.key}
            label={def.label}
          />
        ))}
      </div>
    </section>
  );
};
