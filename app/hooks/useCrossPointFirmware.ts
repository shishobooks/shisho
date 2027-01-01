import { useCallback, useSyncExternalStore } from "react";

// Which firmware a CrossPoint/CrossInk Device's reader runs. The two have
// different menus, so the setup shows one's steps at a time. The server
// doesn't know it, so the browser remembers the choice for each Device.
export type CrossPointFirmware = "crosspoint" | "crossink";

const storageKey = (deviceId: string) =>
  `shisho-crosspoint-firmware-${deviceId}`;

// Every picker and setup on the page follows one choice, and a browser
// without storage still keeps it until the page reloads.
const listeners = new Set<() => void>();
const memory = new Map<string, CrossPointFirmware>();

const subscribe = (listener: () => void) => {
  listeners.add(listener);
  window.addEventListener("storage", listener);
  return () => {
    listeners.delete(listener);
    window.removeEventListener("storage", listener);
  };
};

const read = (deviceId: string): CrossPointFirmware | undefined => {
  let stored: string | null;
  try {
    stored = localStorage.getItem(storageKey(deviceId));
  } catch {
    // Storage can be off, as in a private window.
    return memory.get(deviceId);
  }
  return stored === "crosspoint" || stored === "crossink" ? stored : undefined;
};

export const useCrossPointFirmware = (
  deviceId: string,
): [CrossPointFirmware | undefined, (firmware: CrossPointFirmware) => void] => {
  const firmware = useSyncExternalStore(
    subscribe,
    () => read(deviceId),
    () => undefined,
  );
  const setFirmware = useCallback(
    (next: CrossPointFirmware) => {
      try {
        localStorage.setItem(storageKey(deviceId), next);
      } catch {
        memory.set(deviceId, next);
      }
      listeners.forEach((listener) => listener());
    },
    [deviceId],
  );
  return [firmware, setFirmware];
};
