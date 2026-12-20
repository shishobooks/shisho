import { toast } from "sonner";

import { isDemoModeError, requestErrorMessage } from "@/libraries/api";

/** What the install dialog asks for besides installing. */
export interface InstallOptions {
  /**
   * Turn on "Delete originals after converting" once it's installed. Only
   * ever true for a converter whose copies can replace their sources.
   */
  deleteOriginals: boolean;
}

/**
 * Reports a failed save of "Delete originals after converting" after the
 * plugin installed, in Setup and from the install dialog. The title says
 * what failed, which the server's message alone doesn't, so the message
 * goes in the description.
 */
export const toastDeleteOriginalsFailed = (
  pluginName: string,
  error: unknown,
) => {
  // A Demo Mode rejection is already reported.
  if (isDemoModeError(error)) return;
  toast.error(
    `Couldn't turn on "Delete originals after converting" for ${pluginName}`,
    {
      description: `${requestErrorMessage(error, "Shisho couldn't save the setting.")} Turn it on from ${pluginName}'s page under Administration > Plugins.`,
    },
  );
};
