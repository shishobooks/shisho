import { Settings } from "lucide-react";
import { useMemo } from "react";
import {
  Navigate,
  useLocation,
  useNavigate,
  useSearchParams,
} from "react-router-dom";

import LoadingSpinner from "@/components/library/LoadingSpinner";
import { AdvancedPluginsDialog } from "@/components/plugins/AdvancedPluginsDialog";
import {
  ADVANCED_SECTIONS,
  isAdvancedSection,
  type AdvancedSection,
} from "@/components/plugins/advancedSections";
import { DiscoverTab } from "@/components/plugins/DiscoverTab";
import { InstalledTab } from "@/components/plugins/InstalledTab";
import {
  STAY_ON_INSTALLED,
  staysOnInstalled,
} from "@/components/plugins/installedTabState";
import { TabUpdatePill } from "@/components/plugins/TabUpdatePill";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { usePluginsInstalled } from "@/hooks/queries/plugins";
import { useCan } from "@/hooks/useCan";
import { usePageTitle } from "@/hooks/usePageTitle";

const AdminPlugins = () => {
  usePageTitle("Plugins");

  const canWrite = useCan("config:write");

  const location = useLocation();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();

  const activeTab: "installed" | "discover" = location.pathname.endsWith(
    "/discover",
  )
    ? "discover"
    : "installed";

  const installedQuery = usePluginsInstalled();
  const { data: plugins = [] } = installedQuery;
  const updateCount = useMemo(
    () => plugins.filter((p) => !!p.update_available_version).length,
    [plugins],
  );

  // ?advanced=<section> is the dialog's state: present means open, and an
  // unknown section falls back to the first tab.
  const advancedParam = searchParams.get("advanced");
  const advancedOpen = advancedParam !== null;
  const advancedSection: AdvancedSection =
    advancedParam !== null && isAdvancedSection(advancedParam)
      ? advancedParam
      : ADVANCED_SECTIONS[0];

  // Opening pushes a history entry; switching tabs and closing replace it,
  // so Back after closing never reopens the dialog.
  const setAdvanced = (section: AdvancedSection | null) => {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        if (section === null) {
          next.delete("advanced");
        } else {
          next.set("advanced", section);
        }
        return next;
      },
      {
        replace: section === null || advancedOpen,
        // Keeps a chosen empty Installed tab from moving on to Discover.
        state: location.state,
      },
    );
  };

  const handleTabChange = (value: string) => {
    if (value === "discover") {
      navigate("/admin/plugins/discover");
    } else {
      navigate("/admin/plugins", { state: STAY_ON_INSTALLED });
    }
  };

  // With nothing installed, the Installed tab is an empty list, so a visit
  // to it goes on to Discover, unless the admin picked the tab themselves.
  // It waits out a refetch, or one paused offline, since an empty list
  // cached earlier may be stale, showing a spinner rather than the empty
  // state it may leave (a first load has the tab's own spinner). The page
  // stays mounted, so an open Advanced dialog keeps its draft.
  const mayLeaveInstalled =
    activeTab === "installed" &&
    plugins.length === 0 &&
    !staysOnInstalled(location.state) &&
    installedQuery.isSuccess;
  const leaveInstalled =
    mayLeaveInstalled && !installedQuery.isFetching && !installedQuery.isPaused;

  return (
    <div>
      {leaveInstalled && (
        <Navigate
          replace
          to={{ pathname: "/admin/plugins/discover", search: location.search }}
        />
      )}
      <div className="mb-6 flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between md:mb-8">
        <div>
          <h1 className="mb-1 text-xl font-semibold md:mb-2 md:text-2xl">
            Plugins
          </h1>
          <p className="text-sm text-muted-foreground md:text-base">
            Manage installed plugins, discover available plugins, configure
            execution order, and manage repositories.
          </p>
        </div>
        <div className="shrink-0">
          <Button
            aria-label="Advanced plugin settings"
            onClick={() => setAdvanced(ADVANCED_SECTIONS[0])}
            size="icon"
            variant="ghost"
          >
            <Settings aria-hidden="true" className="h-4 w-4" />
          </Button>
        </div>
      </div>

      <Tabs onValueChange={handleTabChange} value={activeTab}>
        <TabsList className="w-full justify-start overflow-x-auto">
          <TabsTrigger className="text-xs sm:text-sm" value="installed">
            Installed <TabUpdatePill count={updateCount} />
          </TabsTrigger>
          <TabsTrigger className="text-xs sm:text-sm" value="discover">
            Discover
          </TabsTrigger>
        </TabsList>

        <TabsContent value="installed">
          {mayLeaveInstalled ? <LoadingSpinner /> : <InstalledTab />}
        </TabsContent>

        <TabsContent value="discover">
          <DiscoverTab canWrite={canWrite} />
        </TabsContent>
      </Tabs>

      <AdvancedPluginsDialog
        onOpenChange={(open) => setAdvanced(open ? advancedSection : null)}
        onSectionChange={setAdvanced}
        open={advancedOpen}
        section={advancedSection}
      />
    </div>
  );
};

export default AdminPlugins;
