import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
  type Query,
  type QueryClient,
  type UseQueryOptions,
} from "@tanstack/react-query";

import { API, ShishoAPIError } from "@/libraries/api";
import type {
  Book,
  BookDevice,
  DeliveryPreviewQuery,
  DeliveryPreviewResponse,
  Rule,
} from "@/types";
import type {
  AdminDeviceResponse,
  CreateDevicePayload,
  DeliveryRulesMode,
  DeviceResponse,
  DeviceShortURL,
  UpdateDevicePayload,
} from "@/types/generated/devices";
import type {
  DismissAllPayload,
  DismissResponse,
  LinkCandidate,
  LinkCandidatesQuery,
  LinkPayload,
  UnrecognizedBook,
} from "@/types/generated/koreaderplugin";

import { QueryKey as BooksQueryKey } from "./books";
import { invalidateGettingStarted } from "./gettingStarted";
import { useRequires } from "./permissions";
import {
  invalidateReadingRecords,
  QueryKey as ReadingQueryKey,
} from "./reading";
import { QueryKey as ServerStatsQueryKey } from "./serverStats";

export enum QueryKey {
  ListDevices = "ListDevices",
  RetrieveDevice = "RetrieveDevice",
  ListAllDevices = "ListAllDevices",
  DeliveryPreview = "DeliveryPreview",
  BookDevices = "BookDevices",
  KOReaderUnrecognizedBooks = "KOReaderUnrecognizedBooks",
  KOReaderLinkCandidates = "KOReaderLinkCandidates",
}

// The caller's own Devices. Any signed-in user manages their own, so the
// routes need no permission.
export const useDevices = () => {
  return useQuery<DeviceResponse[], ShishoAPIError>({
    queryKey: [QueryKey.ListDevices],
    queryFn: ({ signal }) =>
      API.request("GET", "/user/devices", null, null, signal),
  });
};

// Fetches the caller's Devices outside a component, such as when a save
// needs them, from the cache when they are loaded.
export const fetchDevices = (queryClient: QueryClient) =>
  queryClient.fetchQuery<DeviceResponse[], ShishoAPIError>({
    queryKey: [QueryKey.ListDevices],
    queryFn: ({ signal }) =>
      API.request("GET", "/user/devices", null, null, signal),
  });

export const useDevice = (
  id?: string,
  options: Pick<
    UseQueryOptions<DeviceResponse, ShishoAPIError>,
    "refetchInterval"
  > = {},
) => {
  return useQuery<DeviceResponse, ShishoAPIError>({
    ...options,
    enabled: Boolean(id),
    queryKey: [QueryKey.RetrieveDevice, id],
    queryFn: ({ signal }) =>
      API.request("GET", `/user/devices/${id}`, null, null, signal),
  });
};

// Every user's Devices, for admins. Never carries a credential.
export const useAllDevices = () => {
  return useQuery<AdminDeviceResponse[], ShishoAPIError>({
    enabled: useRequires("users:read", true),
    queryKey: [QueryKey.ListAllDevices],
    queryFn: ({ signal }) => API.request("GET", "/devices", null, null, signal),
  });
};

// invalidateConnectedDevice refreshes what a device.connected event changes:
// the Device's last use, which the Connect a device flow waits on.
export const invalidateConnectedDevice = (
  queryClient: QueryClient,
  deviceId: string,
) => {
  queryClient.invalidateQueries({ queryKey: [QueryKey.ListDevices] });
  queryClient.invalidateQueries({
    queryKey: [QueryKey.RetrieveDevice, deviceId],
  });
  queryClient.invalidateQueries({ queryKey: [QueryKey.ListAllDevices] });
};

// useInvalidateDevices refreshes everything that shows Devices. Given a
// deleted Device's id, it leaves that Device's own queries alone: its page
// is still open until it navigates away, and fetching it again would only
// get a 404.
const useInvalidateDevices = () => {
  const queryClient = useQueryClient();
  return (deletedId?: string) => {
    const notDeleted = (query: Query) =>
      deletedId === undefined || query.queryKey[1] !== deletedId;
    queryClient.invalidateQueries({ queryKey: [QueryKey.ListDevices] });
    queryClient.invalidateQueries({
      queryKey: [QueryKey.RetrieveDevice],
      predicate: notDeleted,
    });
    queryClient.invalidateQueries({ queryKey: [QueryKey.ListAllDevices] });
    queryClient.invalidateQueries({
      queryKey: [QueryKey.DeliveryPreview],
      predicate: notDeleted,
    });
    queryClient.invalidateQueries({ queryKey: [QueryKey.BookDevices] });
    // Reading Stats names each Device the user read on.
    queryClient.invalidateQueries({ queryKey: [ReadingQueryKey.ReadingStats] });
    invalidateGettingStarted(queryClient);
  };
};

export const useCreateDevice = () => {
  const queryClient = useQueryClient();
  const invalidate = useInvalidateDevices();
  return useMutation<DeviceResponse, ShishoAPIError, CreateDevicePayload>({
    mutationFn: (payload) => API.request("POST", "/user/devices", payload),
    // The new Device shows at once, with no request to wait on.
    onSuccess: (device) => {
      queryClient.setQueryData([QueryKey.RetrieveDevice, device.id], device);
      invalidate();
    },
  });
};

export const useUpdateDevice = () => {
  const queryClient = useQueryClient();
  const invalidate = useInvalidateDevices();
  return useMutation<
    DeviceResponse,
    ShishoAPIError,
    { id: string; payload: UpdateDevicePayload }
  >({
    mutationFn: ({ id, payload }) =>
      API.request("PATCH", `/user/devices/${id}`, payload),
    // The saved Device shows at once, so an editor reset to it never reads
    // the stale one while the refetch runs.
    onSuccess: (device) => {
      queryClient.setQueryData([QueryKey.RetrieveDevice, device.id], device);
      invalidate();
    },
  });
};

export const useRegenerateDeviceCredential = () => {
  const invalidate = useInvalidateDevices();
  return useMutation<DeviceResponse, ShishoAPIError, string>({
    mutationFn: (id) => API.request("POST", `/user/devices/${id}/credential`),
    onSuccess: () => invalidate(),
  });
};

export const useDeleteDevice = () => {
  const invalidate = useInvalidateDevices();
  return useMutation<void, ShishoAPIError, string>({
    mutationFn: (id) => API.request("DELETE", `/user/devices/${id}`),
    onSuccess: (_data, id) => invalidate(id),
  });
};

export const useRevokeDevice = () => {
  const invalidate = useInvalidateDevices();
  return useMutation<void, ShishoAPIError, string>({
    mutationFn: (id) => API.request("DELETE", `/devices/${id}`),
    onSuccess: (_data, id) => invalidate(id),
  });
};

export const useGenerateDeviceShortUrl = () => {
  return useMutation<DeviceShortURL, ShishoAPIError, string>({
    mutationFn: (id) => API.request("POST", `/user/devices/${id}/short-url`),
  });
};

/**
 * Downloads the KOReader plugin for a KOReader Device. The zip carries this
 * server's URL and a fresh pairing code, which replaces the Device's earlier
 * one, so the plugin signs itself in if it's installed within 30 minutes.
 */
export interface KOReaderPluginDownload {
  blob: Blob;
  // When the download stops signing itself in, from the server, or null
  // when it didn't say.
  signsInUntil: Date | null;
}

export const useDownloadKOReaderPlugin = () => {
  return useMutation<KOReaderPluginDownload, ShishoAPIError, string>({
    mutationFn: async (id) => {
      const response = await fetch(`/api/user/devices/${id}/koreader-plugin`, {
        method: "POST",
      });
      if (!response.ok) {
        // Throws the server's error.
        await API.checkStatus(response);
      }
      // HeaderSignInExpires in pkg/koreaderplugin.
      const expires = response.headers.get("X-Shisho-Sign-In-Expires");
      const signsInUntil = expires ? new Date(expires) : null;
      return {
        blob: await response.blob(),
        signsInUntil:
          signsInUntil && !Number.isNaN(signsInUntil.getTime())
            ? signsInUntil
            : null,
      };
    },
  });
};

export const useClearKoboSync = () => {
  return useMutation<void, ShishoAPIError, string>({
    mutationFn: (id) => API.request("DELETE", `/user/devices/${id}/kobo-sync`),
  });
};

/**
 * A change to a Device's Delivery Rules to preview before saving it: a mode
 * to follow, with the custom list when the mode is custom.
 */
export interface RulesProposal {
  mode: DeliveryRulesMode;
  rules?: Rule[];
}

const previewQuery = (
  proposal: RulesProposal | undefined,
): DeliveryPreviewQuery => {
  if (!proposal) return {};
  return {
    mode: proposal.mode,
    rules: proposal.rules
      ?.map((r) => `${r.source_file_type}:${r.delivered_file_type}`)
      .join(","),
  };
};

const deliveryPreviewOptions = (
  id: string,
  proposal: RulesProposal | undefined,
) => {
  const query = previewQuery(proposal);
  return {
    queryKey: [QueryKey.DeliveryPreview, id, query],
    queryFn: ({ signal }: { signal: AbortSignal }) =>
      API.request<DeliveryPreviewResponse>(
        "GET",
        `/user/devices/${id}/delivery-preview`,
        null,
        query,
        signal,
      ),
  };
};

// What a Device receives under the rules it follows, or under a proposed
// change. It depends on the library and on what a Kobo last synced, which
// change without any mutation here, so it is always refetched when shown.
export const useDeliveryPreview = (id: string, proposal?: RulesProposal) => {
  return useQuery<DeliveryPreviewResponse, ShishoAPIError>({
    ...deliveryPreviewOptions(id, proposal),
    staleTime: 0,
    // Editing a custom list changes the key on every move; keep showing the
    // last counts until the new ones arrive.
    placeholderData: keepPreviousData,
  });
};

// Fetches the preview of a proposed change, for a warning before saving it.
export const fetchDeliveryPreview = (
  queryClient: QueryClient,
  id: string,
  proposal: RulesProposal,
) =>
  queryClient.fetchQuery<DeliveryPreviewResponse, ShishoAPIError>({
    ...deliveryPreviewOptions(id, proposal),
    staleTime: 0,
  });

// What each of the caller's Devices gets of a book. Like the preview, it
// depends on what a Kobo last synced, so it is refetched when shown. What a
// Device gets follows the book's Files, so the key describes them: a File
// added, removed, or moved, from the book page or a scan, refetches it.
export const useBookDevices = (
  book: Pick<Book, "id" | "files">,
  options: { enabled?: boolean } = {},
) => {
  const filesKey = (book.files ?? [])
    .map((f) => `${f.id}:${f.file_type}:${f.file_role}`)
    .join(",");
  return useQuery<BookDevice[], ShishoAPIError>({
    enabled: useRequires("books:read", options.enabled ?? true),
    staleTime: 0,
    queryKey: [QueryKey.BookDevices, book.id, filesKey],
    queryFn: ({ signal }) =>
      API.request("GET", `/books/${book.id}/devices`, null, null, signal),
  });
};

// A KOReader Device's unrecognized books. The KOReader plugin adds to them on
// any sync, which changes nothing here, so they are refetched when shown.
// They name the library's Books, so the routes need permission to read them.
export const useKOReaderUnrecognizedBooks = (
  deviceId: string,
  options: { enabled?: boolean } = {},
) => {
  return useQuery<UnrecognizedBook[], ShishoAPIError>({
    enabled: useRequires("books:read", options.enabled ?? true),
    staleTime: 0,
    queryKey: [QueryKey.KOReaderUnrecognizedBooks, deviceId],
    queryFn: ({ signal }) =>
      API.request(
        "GET",
        `/user/devices/${deviceId}/koreader-unrecognized`,
        null,
        null,
        signal,
      ),
  });
};

// Files the Device reaches that an unrecognized book could be linked to,
// for when none of its suggestions fits.
export const useKOReaderLinkCandidates = (
  deviceId: string,
  q: string,
  options: { enabled?: boolean } = {},
) => {
  return useQuery<LinkCandidate[], ShishoAPIError>({
    enabled: useRequires(
      "books:read",
      (options.enabled ?? true) && q.trim() !== "",
    ),
    queryKey: [QueryKey.KOReaderLinkCandidates, deviceId, q],
    queryFn: ({ signal }) =>
      API.request<LinkCandidate[], null, LinkCandidatesQuery>(
        "GET",
        `/user/devices/${deviceId}/koreader-unrecognized/candidates`,
        null,
        { q },
        signal,
      ),
    placeholderData: keepPreviousData,
  });
};

interface LinkUnrecognizedVariables {
  deviceId: string;
  document: string;
  fileId: number;
}

// Links an unrecognized book to a File. The server applies the reading data it
// held for it at once: Reading Sessions, Read-throughs, status, Rating, and a
// position. Those show on the Book's page, book cards, Reading History and
// Stats, and Server Stats, and a finish can move every Book on To Read.
export const useLinkKOReaderUnrecognized = () => {
  const queryClient = useQueryClient();
  return useMutation<void, ShishoAPIError, LinkUnrecognizedVariables>({
    mutationFn: ({ deviceId, document, fileId }) =>
      API.request<void, LinkPayload>(
        "POST",
        `/user/devices/${deviceId}/koreader-unrecognized/${document}/link`,
        { file_id: fileId },
      ),
    onSuccess: (_data, { deviceId }) => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.KOReaderUnrecognizedBooks, deviceId],
      });
      // Devices count the books waiting to be linked.
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListDevices] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveDevice] });
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.BookReading],
      });
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.FilePosition],
      });
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
      invalidateReadingRecords(queryClient);
      queryClient.invalidateQueries({
        queryKey: [ServerStatsQueryKey.ServerStats],
      });
    },
  });
};

interface UnrecognizedCopyVariables {
  deviceId: string;
  document: string;
}

// A change to one unrecognized book. Dismissing puts its Read-throughs on
// Reading History, and deleting its history deletes them, so what counts
// them refetches: Reading History and Reading Stats, the server's stats,
// and Getting Started's Read-through step.
const invalidateCopyReading = (queryClient: QueryClient) => {
  invalidateReadingRecords(queryClient);
  queryClient.invalidateQueries({
    queryKey: [ServerStatsQueryKey.ServerStats],
  });
  invalidateGettingStarted(queryClient);
};

// A change to one unrecognized book: dismissing, restoring, or deleting its
// history. Dismissing answers what it made of the book's reading.
const useUnrecognizedCopyAction = <TData = void>(action: string) => {
  const queryClient = useQueryClient();
  return useMutation<TData, ShishoAPIError, UnrecognizedCopyVariables>({
    mutationFn: ({ deviceId, document }) =>
      API.request<TData>(
        "POST",
        `/user/devices/${deviceId}/koreader-unrecognized/${document}/${action}`,
      ),
    onSuccess: (_data, { deviceId }) => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.KOReaderUnrecognizedBooks, deviceId],
      });
      // Devices count the books waiting to be linked.
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListDevices] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveDevice] });
      invalidateCopyReading(queryClient);
    },
  });
};

// Dismisses an unrecognized book: it's set aside, and its reading becomes
// Unlinked Read-throughs on Reading History, to link later.
export const useDismissKOReaderUnrecognized = () =>
  useUnrecognizedCopyAction<DismissResponse>("dismiss");

// Puts a dismissed book back on the list to link.
export const useRestoreKOReaderUnrecognized = () =>
  useUnrecognizedCopyAction("restore");

// Deletes the reading history of a dismissed book, its Unlinked
// Read-throughs included, and drops what KOReader sends for it until it's
// restored.
export const useDeleteKOReaderUnrecognizedReading = () =>
  useUnrecognizedCopyAction("delete-reading");

interface UnlinkUnrecognizedVariables {
  deviceId: string;
  document: string;
}

// Undoes a link, so the copy is listed to link again. The link is the
// user's, so the copy goes back on every one of their Devices' lists. What
// the link added to reading stays.
export const useUnlinkKOReaderUnrecognized = () => {
  const queryClient = useQueryClient();
  return useMutation<void, ShishoAPIError, UnlinkUnrecognizedVariables>({
    mutationFn: ({ deviceId, document }) =>
      API.request(
        "POST",
        `/user/devices/${deviceId}/koreader-unrecognized/${document}/unlink`,
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.KOReaderUnrecognizedBooks],
      });
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListDevices] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveDevice] });
    },
  });
};

// Dismisses the books on a Device still to link that its page listed. Their
// reading becomes Unlinked Read-throughs. Linked books stay linked.
export const useDismissAllKOReaderUnrecognized = () => {
  const queryClient = useQueryClient();
  return useMutation<
    DismissResponse,
    ShishoAPIError,
    { deviceId: string; documents: string[] }
  >({
    mutationFn: ({ deviceId, documents }) =>
      API.request<DismissResponse, DismissAllPayload>(
        "POST",
        `/user/devices/${deviceId}/koreader-unrecognized/dismiss-all`,
        { documents },
      ),
    onSuccess: (_data, { deviceId }) => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.KOReaderUnrecognizedBooks, deviceId],
      });
      // Devices count the books waiting to be linked.
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListDevices] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveDevice] });
      invalidateCopyReading(queryClient);
    },
  });
};
