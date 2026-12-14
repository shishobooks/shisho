// Navigation state that keeps the Plugins page on the Installed tab when
// nothing is installed. Without it, landing on Installed with an empty list
// moves on to Discover; with it (the admin picked the tab, or just
// uninstalled the last plugin), the empty state stays.
export const STAY_ON_INSTALLED = { stayOnInstalled: true } as const;

export const staysOnInstalled = (state: unknown): boolean =>
  typeof state === "object" &&
  state !== null &&
  (state as { stayOnInstalled?: unknown }).stayOnInstalled === true;
