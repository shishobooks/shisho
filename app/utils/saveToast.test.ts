import { toast } from "sonner";
import { afterEach, describe, expect, it, vi } from "vitest";

import { startSaveConfirmation } from "./saveToast";

describe("startSaveConfirmation", () => {
  afterEach(() => vi.restoreAllMocks());

  it("confirms a save", () => {
    const success = vi.spyOn(toast, "success");
    startSaveConfirmation("a")("Saved");
    expect(success).toHaveBeenCalledWith("Saved", { id: "a" });
  });

  it("drops an older save's confirmation once a newer one has started", () => {
    const success = vi.spyOn(toast, "success");
    const older = startSaveConfirmation("b");
    const newer = startSaveConfirmation("b");
    newer("Rated 4 stars");
    older("Rated 3 stars");
    expect(success).toHaveBeenCalledTimes(1);
    expect(success).toHaveBeenCalledWith("Rated 4 stars", { id: "b" });
  });

  it("orders saves only against others sharing their toast", () => {
    const success = vi.spyOn(toast, "success");
    const rating = startSaveConfirmation("c");
    startSaveConfirmation("d");
    rating("Rated 4 stars");
    expect(success).toHaveBeenCalledWith("Rated 4 stars", { id: "c" });
  });
});
