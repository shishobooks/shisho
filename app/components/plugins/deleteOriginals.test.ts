import { toast } from "sonner";
import { describe, expect, it, vi } from "vitest";

import { ShishoAPIError } from "@/libraries/api";

import { toastDeleteOriginalsFailed } from "./deleteOriginals";

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

describe("toastDeleteOriginalsFailed", () => {
  it("names the plugin and where to turn the setting on", () => {
    toastDeleteOriginalsFailed(
      "CBR Converter",
      new ShishoAPIError("The database is locked.", "conflict", 409),
    );
    expect(toast.error).toHaveBeenCalledWith(
      'Couldn\'t turn on "Delete originals after converting" for CBR Converter',
      {
        description:
          "The database is locked. Turn it on from CBR Converter's page under Administration > Plugins.",
      },
    );
  });

  it("stays silent on a Demo Mode rejection, which is already reported", () => {
    vi.mocked(toast.error).mockClear();
    toastDeleteOriginalsFailed(
      "CBR Converter",
      new ShishoAPIError("Unavailable in the demo.", "demo_mode", 403),
    );
    expect(toast.error).not.toHaveBeenCalled();
  });
});
