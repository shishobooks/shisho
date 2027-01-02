import { TabletSmartphone } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import EmptyState from "@/components/library/EmptyState";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { useAllDevices, useRevokeDevice } from "@/hooks/queries/devices";
import { useCan } from "@/hooks/useCan";
import { usePageTitle } from "@/hooks/usePageTitle";
import { isDemoModeError, toastRequestError } from "@/libraries/api";
import type { AdminDeviceResponse } from "@/types/generated/devices";
import { connectionLabel, deviceTypeLabel, isShishoApp } from "@/utils/devices";
import { formatDateTime } from "@/utils/format";

// What revoking device does. A Shisho app Device comes back by signing in
// from the app, and one already signed out only goes from the list.
const revokeDescription = (device: AdminDeviceResponse | null) => {
  const named = `"${device?.name ?? ""}" (${device?.owner.username ?? ""})`;
  if (device && isShishoApp(device)) {
    return device.signed_out_at
      ? `${named} is already signed out of the Shisho app. Revoking deletes it. Its reading history stays, and moves to a new Device if the app on it signs in again.`
      : `${named} is signed out of the Shisho app right away and deleted. Its owner can sign in from the app again to keep using it.`;
  }
  return `${named} stops reaching the library right away and is deleted. To use that device again, its owner must add a new Device and set it up again.`;
};

const AdminDevices = () => {
  usePageTitle("Devices");

  const devicesQuery = useAllDevices();
  const { data: devices, isLoading } = devicesQuery;
  const canRevoke = useCan("users:write");
  const revokeDevice = useRevokeDevice();
  const [revoking, setRevoking] = useState<AdminDeviceResponse | null>(null);

  const handleRevoke = async () => {
    if (!revoking) return;
    try {
      await revokeDevice.mutateAsync(revoking.id);
      toast.success("Device revoked");
      setRevoking(null);
    } catch (error) {
      if (isDemoModeError(error)) setRevoking(null);
      toastRequestError(error, "Failed to revoke device");
    }
  };

  return (
    <div>
      <div className="mb-6 md:mb-8">
        <h1 className="mb-1 text-2xl font-semibold md:mb-2">Devices</h1>
        <p className="text-sm text-muted-foreground md:text-base">
          Every user's Devices.
          {canRevoke && " Revoke a lost or stolen one to cut it off."}
        </p>
      </div>

      {isLoading ? (
        <LoadingSpinner />
      ) : devicesQuery.error && !devices ? (
        <QueryError fallback="Failed to load devices" query={devicesQuery} />
      ) : !devices?.length ? (
        <EmptyState
          description="Every user's Devices show up here once they add them from their own Devices page, to sync a Kobo, connect KOReader, or browse from an e-reader."
          icon={TabletSmartphone}
          title="No devices yet"
        />
      ) : (
        <div className="divide-y divide-border rounded-md border border-border">
          {devices.map((device) => (
            <div
              className="flex items-center justify-between gap-3 px-4 py-3 md:px-6 md:py-4"
              key={device.id}
            >
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2 md:gap-3">
                  <span
                    className="truncate text-sm font-medium text-foreground md:text-base"
                    title={device.name}
                  >
                    {device.name}
                  </span>
                  <Badge variant="secondary">{deviceTypeLabel(device)}</Badge>
                  {device.signed_out_at && (
                    <Badge variant="outline">Signed out</Badge>
                  )}
                </div>
                <p className="mt-1 text-xs text-muted-foreground md:text-sm">
                  {device.owner.username}
                  {isShishoApp(device)
                    ? device.app_version && ` · App ${device.app_version}`
                    : device.connections.length > 0 &&
                      ` · ${device.connections.map((c) => connectionLabel(c, device.device_type)).join(", ")}`}
                  {device.last_accessed_at &&
                    ` · Last used ${formatDateTime(device.last_accessed_at)}`}
                </p>
              </div>
              {canRevoke && (
                <Button
                  aria-label={`Revoke ${device.name}`}
                  onClick={() => setRevoking(device)}
                  size="sm"
                  variant="outline"
                >
                  Revoke
                </Button>
              )}
            </div>
          ))}
        </div>
      )}

      {canRevoke && (
        <ConfirmDialog
          confirmLabel="Revoke"
          description={revokeDescription(revoking)}
          isPending={revokeDevice.isPending}
          onConfirm={handleRevoke}
          onOpenChange={(open) => !open && setRevoking(null)}
          open={revoking !== null}
          title="Revoke Device"
        />
      )}
    </div>
  );
};

export default AdminDevices;
