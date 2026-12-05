import { ChevronsLeft, ChevronsRight, CircleArrowUp } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { Link } from "react-router-dom";

import UpdateNotice, { RELEASES_URL } from "@/components/layout/UpdateNotice";
import {
  updateLabel,
  useAvailableUpdate,
} from "@/components/layout/useAvailableUpdate";
import { Button } from "@/components/ui/button";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { useAuth } from "@/hooks/useAuth";
import { cn } from "@/libraries/utils";

const SIDEBAR_COLLAPSED_KEY = "shisho-sidebar-collapsed";

export type SidebarItem = {
  to: string;
  icon: ReactNode;
  label: string;
  isActive: boolean;
  show?: boolean;
};

interface NavItemProps {
  item: SidebarItem;
  collapsed: boolean;
}

const NavItem = ({ item, collapsed }: NavItemProps) => {
  // Collapsed, the link shows only its icon, so the label names it.
  const linkContent = (
    <Link
      aria-current={item.isActive ? "page" : undefined}
      aria-label={item.label}
      className={cn(
        "flex items-center gap-3 rounded-md px-3 py-2 text-sm font-medium transition-colors",
        collapsed && "justify-center px-2",
        item.isActive
          ? "bg-primary/10 text-primary"
          : "text-muted-foreground hover:bg-muted hover:text-foreground",
      )}
      to={item.to}
    >
      {item.icon}
      {!collapsed && item.label}
    </Link>
  );

  if (collapsed) {
    return (
      <Tooltip delayDuration={0}>
        <TooltipTrigger asChild>{linkContent}</TooltipTrigger>
        <TooltipContent side="right">{item.label}</TooltipContent>
      </Tooltip>
    );
  }

  return linkContent;
};

interface SidebarProps {
  items: SidebarItem[];
}

const Sidebar = ({ items }: SidebarProps) => {
  const [collapsed, setCollapsed] = useState(() => {
    const stored = localStorage.getItem(SIDEBAR_COLLAPSED_KEY);
    return stored === "true";
  });

  useEffect(() => {
    localStorage.setItem(SIDEBAR_COLLAPSED_KEY, String(collapsed));
  }, [collapsed]);

  const visibleItems = items.filter((item) => item.show !== false);
  const update = useAvailableUpdate();
  // The server's version, not this page's build: they differ in development,
  // and a tab can outlive an upgrade. Plugins' minimum versions are checked
  // against the server's.
  const { user } = useAuth();

  // Offsets below the top banners (TopBanners) and the top nav (TOP_NAV_ROW height
  // plus TOP_NAV_WRAPPER's 1px border); update with topNavClasses.ts.
  return (
    <aside
      className={cn(
        "sticky top-[calc(var(--banner-height,0px)+3.5rem+1px)] flex h-[calc(100vh-var(--banner-height,0px)-3.5rem-1px)] shrink-0 flex-col border-r border-border bg-muted/30 transition-all duration-200 md:top-[calc(var(--banner-height,0px)+4rem+1px)] md:h-[calc(100vh-var(--banner-height,0px)-4rem-1px)]",
        collapsed ? "w-14" : "w-52",
      )}
    >
      <div className="flex-1">
        <nav className={cn("space-y-1 p-4", collapsed && "px-2")}>
          {visibleItems.map((item) => (
            <NavItem collapsed={collapsed} item={item} key={item.to} />
          ))}
        </nav>
        <div className={cn("px-4 pt-2", collapsed && "px-2")}>
          <div className="border-t border-border/50 pt-3">
            <Tooltip delayDuration={0}>
              <TooltipTrigger asChild>
                <Button
                  aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
                  className={cn(
                    "h-auto w-full justify-start gap-3 px-3 py-2 text-sm font-medium text-muted-foreground/60 hover:bg-muted/50 hover:text-muted-foreground",
                    collapsed && "justify-center px-2",
                  )}
                  onClick={() => setCollapsed(!collapsed)}
                  variant="ghost"
                >
                  {collapsed ? (
                    <ChevronsRight className="h-4 w-4" />
                  ) : (
                    <>
                      <ChevronsLeft className="h-4 w-4" />
                      <span className="text-xs">Collapse</span>
                    </>
                  )}
                </Button>
              </TooltipTrigger>
              {collapsed && (
                <TooltipContent side="right">Expand sidebar</TooltipContent>
              )}
            </Tooltip>
          </div>
        </div>
      </div>
      {collapsed && update && (
        <div className="flex justify-center p-2 pt-0">
          <Tooltip delayDuration={0}>
            <TooltipTrigger asChild>
              <a
                aria-label={`Update available: ${update.latest_version}, ${updateLabel(update)}`}
                className="flex h-9 w-9 items-center justify-center rounded-md text-primary transition-colors hover:bg-primary/10"
                href={RELEASES_URL}
                rel="noopener noreferrer"
                target="_blank"
              >
                <CircleArrowUp aria-hidden="true" className="h-4 w-4" />
              </a>
            </TooltipTrigger>
            <TooltipContent side="right">
              Update available: {update.current_version} →{" "}
              {update.latest_version}, {updateLabel(update)}
            </TooltipContent>
          </Tooltip>
        </div>
      )}
      {!collapsed && (
        <div className="p-4 pt-0">
          {update ? (
            <UpdateNotice update={update} />
          ) : (
            <a
              className="group flex items-center justify-center gap-1.5 rounded border border-transparent py-1.5 transition-all duration-200 hover:border-border/40 hover:bg-muted/30"
              href={RELEASES_URL}
              rel="noopener noreferrer"
              target="_blank"
            >
              <span className="text-[10px] text-muted-foreground/40 transition-colors group-hover:text-muted-foreground/70">
                shisho
              </span>
              <span className="font-mono text-[10px] text-muted-foreground/50 transition-colors group-hover:text-muted-foreground">
                {user?.server_version}
              </span>
            </a>
          )}
        </div>
      )}
    </aside>
  );
};

export default Sidebar;
