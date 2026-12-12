import {
  BookmarkCheck,
  Check,
  ChevronRight,
  Library,
  List,
  LogOut,
  Settings,
  UserCog,
  X,
} from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router-dom";
import { toast } from "sonner";

import UpdateNotice, { RELEASES_URL } from "@/components/layout/UpdateNotice";
import { useAvailableUpdate } from "@/components/layout/useAvailableUpdate";
import { useAdminNavItems } from "@/components/pages/useAdminNavItems";
import { Button } from "@/components/ui/button";
import { useMobileNav } from "@/contexts/MobileNav";
import { useBooks } from "@/hooks/queries/books";
import { useNavLibraries } from "@/hooks/queries/libraries";
import { useListLists } from "@/hooks/queries/lists";
import { useAuth } from "@/hooks/useAuth";
import { toastRequestError } from "@/libraries/api";
import { cn } from "@/libraries/utils";
import { ROUTE_PERMISSIONS } from "@/utils/permissions";

import { useLibraryNavItems } from "./useLibraryNavItems";

interface NavItemProps {
  to: string;
  icon: React.ReactNode;
  label: string;
  isActive: boolean;
  onClick: () => void;
}

const NavItem = ({ to, icon, label, isActive, onClick }: NavItemProps) => (
  <Link
    aria-current={isActive ? "page" : undefined}
    className={cn(
      "flex items-center gap-4 px-4 py-3.5 text-base font-medium transition-colors active:bg-muted/50",
      isActive
        ? "bg-primary/10 text-primary"
        : "text-foreground hover:bg-muted",
    )}
    onClick={onClick}
    to={to}
  >
    {icon}
    {label}
  </Link>
);

const MobileDrawer = () => {
  const { libraryId } = useParams();
  const location = useLocation();
  const navigate = useNavigate();
  const { can, demoMode, user, logout } = useAuth();
  const { isOpen, close } = useMobileNav();
  const update = useAvailableUpdate();
  const [showLibraryPicker, setShowLibraryPicker] = useState(false);

  // Empty for a role without Books Read, which every library page needs.
  // Lists stay in the picker for every role.
  const libraries = useNavLibraries().data ?? [];
  const currentLibrary = libraries.find((lib) => lib.id === Number(libraryId));

  const listsQuery = useListLists();
  const lists = listsQuery.data?.items || [];

  // Check if we're currently viewing a list
  const listMatch = location.pathname.match(/^\/lists\/(\d+)/);
  const currentListId = listMatch ? Number(listMatch[1]) : null;
  const currentList = lists.find((list) => list.id === currentListId);
  // To Read leads the Lists section: it spans libraries and opens like a
  // list, though it isn't one. It shows when the role passes the To Read
  // page's route guard. The count loads only while the drawer is open.
  const canReadBooks = can(ROUTE_PERMISSIONS.toRead);
  const isViewingToRead = location.pathname === "/to-read";
  const toReadCount = useBooks({ to_read: true, limit: 1 }, { enabled: isOpen })
    .data?.total;
  const isViewingList = currentListId !== null || isViewingToRead;

  // Determine if we're in a library context
  const isLibraryContext = Boolean(libraryId);

  // Close drawer on route change
  useEffect(() => {
    close();
    setShowLibraryPicker(false);
  }, [location.pathname, close]);

  // Prevent body scroll when drawer is open
  useEffect(() => {
    if (isOpen) {
      document.body.style.overflow = "hidden";
    } else {
      document.body.style.overflow = "";
    }
    return () => {
      document.body.style.overflow = "";
    };
  }, [isOpen]);

  // Handle escape key
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && isOpen) {
        if (showLibraryPicker) {
          setShowLibraryPicker(false);
        } else {
          close();
        }
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [isOpen, close, showLibraryPicker]);

  const handleLogout = useCallback(async () => {
    close();
    try {
      await logout();
      toast.success("Signed out successfully");
      // Signing out already sent the page to /login?redirect=... in place;
      // replacing that entry leaves one plain /login, so the next person to
      // sign in is not sent to the page the last one was on.
      navigate("/login", { replace: true });
    } catch (error) {
      toastRequestError(error, "Failed to sign out");
    }
  }, [close, logout, navigate]);

  const handleLibrarySwitch = useCallback(
    (newLibraryId: number) => {
      close();
      navigate(`/libraries/${newLibraryId}`);
    },
    [close, navigate],
  );

  // Library navigation items (when in library context)
  const libraryNavDefs = useLibraryNavItems();
  const visibleLibraryItems = (libraryNavDefs ?? []).filter(
    (item) => item.show,
  );

  const isAdminContext = location.pathname.startsWith("/admin");
  const visibleAdminItems = useAdminNavItems().filter((item) => item.show);

  // Administration opens the first administration page the role may see.
  const canAccessAdmin = visibleAdminItems.length > 0;

  return (
    <>
      {/* Backdrop */}
      <div
        aria-hidden="true"
        className={cn(
          "fixed inset-x-0 bottom-0 top-[var(--banner-height,0px)] z-40 bg-black/60 backdrop-blur-sm transition-opacity duration-300 md:hidden",
          isOpen ? "opacity-100" : "opacity-0 pointer-events-none",
        )}
        onClick={close}
      />

      {/* Main Drawer */}
      <aside
        aria-label="Mobile navigation"
        className={cn(
          "fixed bottom-0 left-0 top-[var(--banner-height,0px)] z-50 w-72 bg-background transition-[translate,box-shadow] duration-300 ease-out md:hidden flex flex-col",
          // The shadow only applies while open: translating the closed
          // drawer off screen leaves its shadow along the left edge. It
          // transitions with the slide so closing does not snap it off.
          isOpen ? "translate-x-0 shadow-2xl" : "-translate-x-full",
        )}
      >
        {/* Header */}
        <div className="flex items-center justify-between h-14 px-4 border-b border-border shrink-0">
          <span className="text-lg font-semibold text-foreground">Menu</span>
          <Button
            aria-label="Close navigation"
            className="-mr-2 text-muted-foreground [&_svg]:size-5"
            onClick={close}
            size="icon"
            variant="ghost"
          >
            <X />
          </Button>
        </div>

        {/* Scrollable content */}
        <div className="flex-1 overflow-y-auto">
          {/* Library/List Picker */}
          {(libraries.length > 0 || lists.length > 0 || canReadBooks) && (
            <div className="border-b border-border">
              <Button
                aria-expanded={showLibraryPicker}
                className="flex items-center justify-between w-full px-4 py-3.5 text-left hover:bg-muted transition-colors"
                onClick={() => setShowLibraryPicker(!showLibraryPicker)}
                variant="unstyled"
              >
                <div className="flex min-w-0 items-center gap-3">
                  {isViewingToRead ? (
                    <BookmarkCheck className="h-5 w-5 text-muted-foreground" />
                  ) : isViewingList ? (
                    <List className="h-5 w-5 text-muted-foreground" />
                  ) : (
                    <Library className="h-5 w-5 text-muted-foreground" />
                  )}
                  <div className="min-w-0">
                    <div className="text-sm text-muted-foreground">
                      {isViewingToRead
                        ? "Queue"
                        : isViewingList
                          ? "List"
                          : "Library"}
                    </div>
                    <div
                      className="truncate font-medium"
                      title={
                        isViewingToRead
                          ? undefined
                          : isViewingList
                            ? currentList?.name
                            : currentLibrary?.name
                      }
                    >
                      {isViewingToRead
                        ? "To Read"
                        : isViewingList
                          ? currentList?.name || "List"
                          : currentLibrary?.name || "Select Library"}
                    </div>
                  </div>
                </div>
                <ChevronRight
                  className={cn(
                    "h-5 w-5 text-muted-foreground transition-transform",
                    showLibraryPicker && "rotate-90",
                  )}
                />
              </Button>

              {/* Library and List picker - expandable */}
              <div
                className={cn(
                  "overflow-hidden transition-all duration-200",
                  showLibraryPicker ? "max-h-96" : "max-h-0",
                )}
              >
                {/* Libraries section */}
                {libraries.length > 0 && (
                  <div className="bg-muted/30 py-1">
                    <div className="px-6 py-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground/70">
                      Libraries
                    </div>
                    {libraries.map((library) => {
                      const isActive =
                        !isViewingList && library.id === Number(libraryId);
                      return (
                        <Button
                          aria-current={isActive ? "true" : undefined}
                          className={cn(
                            "flex items-center gap-3 w-full px-6 py-2.5 text-left transition-colors",
                            isActive
                              ? "bg-primary/10 text-primary"
                              : "hover:bg-muted",
                          )}
                          key={library.id}
                          onClick={() => handleLibrarySwitch(library.id)}
                          variant="unstyled"
                        >
                          <span className="flex-1 truncate">
                            {library.name}
                          </span>
                          {isActive && <Check className="h-4 w-4 shrink-0" />}
                        </Button>
                      );
                    })}
                  </div>
                )}

                {/* Lists section, led by To Read */}
                {(lists.length > 0 || canReadBooks) && (
                  <div className="bg-muted/50 py-1 border-t border-border/50">
                    <div className="px-6 py-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground/70">
                      Lists
                    </div>
                    {canReadBooks && (
                      <Link
                        aria-current={isViewingToRead ? "page" : undefined}
                        className={cn(
                          "flex items-center gap-3 w-full px-6 py-2.5 text-left transition-colors",
                          isViewingToRead
                            ? "bg-primary/10 text-primary"
                            : "hover:bg-muted",
                        )}
                        onClick={close}
                        to="/to-read"
                      >
                        <span className="flex-1 truncate">To Read</span>
                        {toReadCount !== undefined && (
                          <span
                            className={cn(
                              "shrink-0 tabular-nums text-xs",
                              isViewingToRead
                                ? "text-primary/70"
                                : "text-muted-foreground",
                            )}
                          >
                            {toReadCount.toLocaleString()}
                          </span>
                        )}
                        {isViewingToRead && (
                          <Check className="h-4 w-4 shrink-0" />
                        )}
                      </Link>
                    )}
                    {lists.slice(0, 5).map((list) => {
                      const isActive = currentListId === list.id;
                      return (
                        <Link
                          aria-current={isActive ? "page" : undefined}
                          className={cn(
                            "flex items-center gap-3 w-full px-6 py-2.5 text-left transition-colors",
                            isActive
                              ? "bg-primary/10 text-primary"
                              : "hover:bg-muted",
                          )}
                          key={list.id}
                          onClick={close}
                          to={`/lists/${list.id}`}
                        >
                          <span className="flex-1 truncate" title={list.name}>
                            {list.name}
                          </span>
                          <span
                            className={cn(
                              "shrink-0 tabular-nums text-xs",
                              isActive
                                ? "text-primary/70"
                                : "text-muted-foreground",
                            )}
                          >
                            {list.book_count.toLocaleString()}
                          </span>
                          {isActive && <Check className="h-4 w-4 shrink-0" />}
                        </Link>
                      );
                    })}
                    {lists.length > 5 && (
                      <Link
                        className="flex w-full items-center justify-center px-6 py-2 text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                        onClick={close}
                        to="/lists"
                      >
                        View all {lists.length} lists →
                      </Link>
                    )}
                  </div>
                )}
              </div>
            </div>
          )}

          {/* Library Navigation (when in library context) */}
          {isLibraryContext && visibleLibraryItems.length > 0 && (
            <nav className="py-2 border-b border-border">
              {visibleLibraryItems.map((item) => (
                <NavItem
                  icon={<item.Icon className="h-5 w-5" />}
                  isActive={item.isActive}
                  key={item.to}
                  label={item.drawerLabel ?? item.label}
                  onClick={close}
                  to={item.to}
                />
              ))}
            </nav>
          )}

          {/* Admin Navigation (when on /admin routes) */}
          {isAdminContext && !demoMode && visibleAdminItems.length > 0 && (
            <nav className="py-2 border-b border-border">
              {visibleAdminItems.map((item) => (
                <NavItem
                  icon={<item.Icon className="h-5 w-5" />}
                  isActive={item.isActive}
                  key={item.to}
                  label={item.label}
                  onClick={close}
                  to={item.to}
                />
              ))}
            </nav>
          )}

          {/* General Navigation */}
          <nav className="py-2 border-b border-border">
            <NavItem
              icon={<List className="h-5 w-5" />}
              isActive={location.pathname.startsWith("/lists")}
              label="Lists"
              onClick={close}
              to="/lists"
            />
            {canAccessAdmin && !demoMode && (
              <NavItem
                icon={<Settings className="h-5 w-5" />}
                // Only highlight when no admin item above matches the page,
                // so administration pages highlight exactly one item.
                isActive={
                  isAdminContext &&
                  !visibleAdminItems.some((item) => item.isActive)
                }
                label="Administration"
                onClick={close}
                to="/admin"
              />
            )}
          </nav>

          {/* User section */}
          <div className="py-2">
            <div className="px-4 py-2">
              <div className="text-sm font-medium text-foreground">
                {user?.username}
              </div>
              <div className="text-xs text-muted-foreground">
                {user?.role_name}
              </div>
            </div>
            <NavItem
              icon={<UserCog className="h-5 w-5" />}
              isActive={location.pathname === "/user/preferences"}
              label="Preferences"
              onClick={close}
              to="/user/preferences"
            />
            <Button
              className="flex items-center gap-4 w-full px-4 py-3.5 text-base font-medium text-muted-foreground hover:bg-muted hover:text-foreground transition-colors"
              onClick={handleLogout}
              variant="unstyled"
            >
              <LogOut className="h-5 w-5" />
              Sign out
            </Button>
            <div className="px-4 py-3">
              {update ? (
                <UpdateNotice update={update} />
              ) : (
                <a
                  className="flex items-center justify-center gap-1.5 py-2 rounded-md text-muted-foreground/60 hover:text-muted-foreground transition-colors"
                  href={RELEASES_URL}
                  rel="noopener noreferrer"
                  target="_blank"
                >
                  <span className="text-xs">shisho</span>
                  {/* The server's version, as the sidebar shows it. */}
                  <span className="text-xs font-mono">
                    {user?.server_version}
                  </span>
                </a>
              )}
            </div>
          </div>
        </div>
      </aside>
    </>
  );
};

export default MobileDrawer;
