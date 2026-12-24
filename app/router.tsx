import {
  createBrowserRouter,
  Navigate,
  type RouteObject,
} from "react-router-dom";

import type { RouteHandle } from "@/components/layout/NewBuild";
import ProtectedRoute from "@/components/library/ProtectedRoute";
import AdminCache from "@/components/pages/AdminCache";
import AdminDevices from "@/components/pages/AdminDevices";
import AdminIndexRedirect from "@/components/pages/AdminIndexRedirect";
import AdminJobs from "@/components/pages/AdminJobs";
import AdminLayout from "@/components/pages/AdminLayout";
import AdminLibraries from "@/components/pages/AdminLibraries";
import AdminLogs from "@/components/pages/AdminLogs";
import AdminPlugins from "@/components/pages/AdminPlugins";
import AdminReviewCriteria from "@/components/pages/AdminReviewCriteria";
import AdminServerStats from "@/components/pages/AdminServerStats";
import AdminSettings from "@/components/pages/AdminSettings";
import AdminSharing from "@/components/pages/AdminSharing";
import AdminUsers from "@/components/pages/AdminUsers";
import BookDetail from "@/components/pages/BookDetail";
import CreateLibrary from "@/components/pages/CreateLibrary";
import CreateUser from "@/components/pages/CreateUser";
import DeviceDetail from "@/components/pages/DeviceDetail";
import Devices from "@/components/pages/Devices";
import FileDetail from "@/components/pages/FileDetail";
import FileReader from "@/components/pages/FileReader";
import GenreDetail from "@/components/pages/GenreDetail";
import GenresList from "@/components/pages/GenresList";
import HistoryImportPage from "@/components/pages/HistoryImportPage";
import Home from "@/components/pages/Home";
import { inviteRoutes } from "@/components/pages/inviteRoutes";
import JobDetail from "@/components/pages/JobDetail";
import LibraryRedirect from "@/components/pages/LibraryRedirect";
import LibrarySettings from "@/components/pages/LibrarySettings";
import ListDetail from "@/components/pages/ListDetail";
import ListsIndex from "@/components/pages/ListsIndex";
import Login from "@/components/pages/Login";
import NotFound, { NotFoundMessage } from "@/components/pages/NotFound";
import PersonDetail from "@/components/pages/PersonDetail";
import PersonList from "@/components/pages/PersonList";
import { PluginDetail } from "@/components/pages/PluginDetail";
import Preferences from "@/components/pages/Preferences";
import PreservingRedirect from "@/components/pages/PreservingRedirect";
import PublisherDetail from "@/components/pages/PublisherDetail";
import PublishersList from "@/components/pages/PublishersList";
import ReadingHistoryPage from "@/components/pages/ReadingHistoryPage";
import ReadingStatsPage from "@/components/pages/ReadingStatsPage";
import Root from "@/components/pages/Root";
import SeriesDetail from "@/components/pages/SeriesDetail";
import SeriesList from "@/components/pages/SeriesList";
import Setup from "@/components/pages/Setup";
import SetupFlow from "@/components/pages/SetupFlow";
import { shareRoutes } from "@/components/pages/shareRoutes";
import TagDetail from "@/components/pages/TagDetail";
import TagsList from "@/components/pages/TagsList";
import ToRead from "@/components/pages/ToRead";
import UploadPage from "@/components/pages/UploadPage";
import UserDetail from "@/components/pages/UserDetail";
import { PASSWORD_SECTION_ID } from "@/components/preferences/PasswordSection";
import { ROUTE_PERMISSIONS } from "@/utils/permissions";

export const routes: RouteObject[] = [
  // Public routes (no authentication required)
  {
    path: "/login",
    Component: Login,
  },
  {
    path: "/setup",
    Component: Setup,
  },
  ...shareRoutes,
  ...inviteRoutes,
  // Protected routes (require authentication)
  {
    path: "/",
    Component: Root,
    children: [
      // Administration pages lived under /settings before.
      {
        path: "settings/*",
        element: <PreservingRedirect to="/admin" />,
      },
      // Administration routes with dedicated layout
      {
        path: "admin",
        element: (
          <ProtectedRoute>
            <AdminLayout />
          </ProtectedRoute>
        ),
        children: [
          {
            index: true,
            element: <AdminIndexRedirect />,
          },
          {
            path: "server",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminConfig}
              >
                <AdminSettings />
              </ProtectedRoute>
            ),
          },
          {
            path: "server-stats",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminConfig}
              >
                <AdminServerStats />
              </ProtectedRoute>
            ),
          },
          {
            path: "libraries",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminLibraries}
              >
                <AdminLibraries />
              </ProtectedRoute>
            ),
          },
          {
            path: "users",
            element: (
              <ProtectedRoute requiredPermission={ROUTE_PERMISSIONS.adminUsers}>
                <AdminUsers />
              </ProtectedRoute>
            ),
          },
          {
            path: "users/roles",
            element: (
              <ProtectedRoute requiredPermission={ROUTE_PERMISSIONS.adminUsers}>
                <AdminUsers />
              </ProtectedRoute>
            ),
          },
          {
            path: "users/create",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminCreateUser}
              >
                <CreateUser />
              </ProtectedRoute>
            ),
          },
          {
            path: "users/:id",
            element: (
              <ProtectedRoute requiredPermission={ROUTE_PERMISSIONS.adminUsers}>
                <UserDetail />
              </ProtectedRoute>
            ),
          },
          {
            path: "devices",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminDevices}
              >
                <AdminDevices />
              </ProtectedRoute>
            ),
          },
          {
            path: "jobs",
            element: (
              <ProtectedRoute requiredPermission={ROUTE_PERMISSIONS.adminJobs}>
                <AdminJobs />
              </ProtectedRoute>
            ),
          },
          {
            path: "jobs/:id",
            element: (
              <ProtectedRoute requiredPermission={ROUTE_PERMISSIONS.adminJobs}>
                <JobDetail />
              </ProtectedRoute>
            ),
          },
          {
            path: "plugins",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminConfig}
              >
                <AdminPlugins />
              </ProtectedRoute>
            ),
          },
          {
            path: "plugins/installed",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminConfig}
              >
                <AdminPlugins />
              </ProtectedRoute>
            ),
          },
          // Same element as "plugins": React Router reuses it across the
          // tabs, so the Advanced dialog keeps a draft through the redirect
          // from an empty Installed tab.
          {
            path: "plugins/discover",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminConfig}
              >
                <AdminPlugins />
              </ProtectedRoute>
            ),
          },
          {
            path: "plugins/browse",
            element: <Navigate replace to="/admin/plugins/discover" />,
          },
          {
            path: "plugins/order",
            element: <Navigate replace to="/admin/plugins?advanced=order" />,
          },
          {
            path: "plugins/repositories",
            element: (
              <Navigate replace to="/admin/plugins?advanced=repositories" />
            ),
          },
          {
            path: "plugins/:scope/:id",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminConfig}
              >
                <PluginDetail />
              </ProtectedRoute>
            ),
          },
          {
            path: "cache",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminConfig}
              >
                <AdminCache />
              </ProtectedRoute>
            ),
          },
          {
            path: "logs",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminConfig}
              >
                <AdminLogs />
              </ProtectedRoute>
            ),
          },
          {
            path: "review-criteria",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminConfig}
              >
                <AdminReviewCriteria />
              </ProtectedRoute>
            ),
          },
          {
            path: "sharing",
            element: (
              <ProtectedRoute
                requiredPermission={ROUTE_PERMISSIONS.adminConfig}
              >
                <AdminSharing />
              </ProtectedRoute>
            ),
          },
          {
            path: "*",
            element: <NotFoundMessage />,
          },
        ],
      },
      {
        path: "",
        element: (
          <ProtectedRoute>
            <LibraryRedirect />
          </ProtectedRoute>
        ),
      },
      {
        path: "lists",
        element: (
          <ProtectedRoute>
            <ListsIndex />
          </ProtectedRoute>
        ),
      },
      {
        path: "lists/:id",
        element: (
          <ProtectedRoute>
            <ListDetail />
          </ProtectedRoute>
        ),
      },
      {
        path: "to-read",
        element: (
          <ProtectedRoute requiredPermission={ROUTE_PERMISSIONS.toRead}>
            <ToRead />
          </ProtectedRoute>
        ),
      },
      {
        path: "reading-stats/:tab?",
        element: (
          <ProtectedRoute requiredPermission={ROUTE_PERMISSIONS.readingStats}>
            <ReadingStatsPage />
          </ProtectedRoute>
        ),
      },
      {
        path: "reading-history",
        element: (
          <ProtectedRoute requiredPermission={ROUTE_PERMISSIONS.readingHistory}>
            <ReadingHistoryPage />
          </ProtectedRoute>
        ),
      },
      {
        path: "reading-history/import",
        element: (
          <ProtectedRoute requiredPermission={ROUTE_PERMISSIONS.historyImport}>
            <HistoryImportPage />
          </ProtectedRoute>
        ),
      },
      {
        path: "user/preferences",
        element: (
          <ProtectedRoute>
            <Preferences />
          </ProtectedRoute>
        ),
      },
      // Preferences replaced User Settings and took in the Security page.
      {
        path: "user/settings",
        element: <PreservingRedirect to="/user/preferences" />,
      },
      {
        path: "user/security",
        element: (
          <PreservingRedirect
            hash={`#${PASSWORD_SECTION_ID}`}
            to="/user/preferences"
          />
        ),
      },
      {
        path: "user/devices",
        element: (
          <ProtectedRoute>
            <Devices />
          </ProtectedRoute>
        ),
      },
      {
        path: "user/devices/:id",
        element: (
          <ProtectedRoute>
            <DeviceDetail />
          </ProtectedRoute>
        ),
      },
      // Setup after the account: inside Root, so it shares the Getting
      // Started state the page it lands on reads, but with no nav of its own.
      {
        path: "setup/:step",
        element: (
          <ProtectedRoute requiredPermission={ROUTE_PERMISSIONS.setup}>
            <SetupFlow />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/create",
        element: (
          <ProtectedRoute requiredPermission={ROUTE_PERMISSIONS.createLibrary}>
            <CreateLibrary />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryBooks}
          >
            <Home />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/currently-reading",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryCurrentlyReading}
          >
            <Home currentlyReading key="currently-reading" />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/upload",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.upload}
          >
            <UploadPage />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/settings",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.librarySettings}
          >
            <LibrarySettings />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/books/:id",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryBooks}
          >
            <BookDetail />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/books/:bookId/files/:fileId/:tab?",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryBooks}
          >
            <FileDetail />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/books/:bookId/files/:fileId/read",
        handle: { reader: true } satisfies RouteHandle,
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryBooks}
          >
            <FileReader />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/series",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.librarySeries}
          >
            <SeriesList />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/series/:id",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.librarySeries}
          >
            <SeriesDetail />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/people",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryPeople}
          >
            <PersonList />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/people/:id",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryPeople}
          >
            <PersonDetail />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/genres",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryBooks}
          >
            <GenresList />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/genres/:id",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryBooks}
          >
            <GenreDetail />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/tags",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryBooks}
          >
            <TagsList />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/tags/:id",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryBooks}
          >
            <TagDetail />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/publishers",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryBooks}
          >
            <PublishersList />
          </ProtectedRoute>
        ),
      },
      {
        path: "libraries/:libraryId/publishers/:id",
        element: (
          <ProtectedRoute
            checkLibraryAccess
            requiredPermission={ROUTE_PERMISSIONS.libraryBooks}
          >
            <PublisherDetail />
          </ProtectedRoute>
        ),
      },
      // Any other URL, in place of the router's own error page.
      {
        path: "*",
        element: (
          <ProtectedRoute>
            <NotFound />
          </ProtectedRoute>
        ),
      },
    ],
  },
];

export const router = createBrowserRouter(routes);
