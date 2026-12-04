import { renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { useValueWhileOpen } from "./useValueWhileOpen";

describe("useValueWhileOpen", () => {
  it("follows the value while open and keeps its last one once closed", () => {
    const { result, rerender } = renderHook(
      ({ open, value }) => useValueWhileOpen(open, value),
      { initialProps: { open: false, value: "before" } },
    );

    rerender({ open: true, value: "opened" });
    expect(result.current).toBe("opened");

    // A parent can fill in its state a render after the dialog opens.
    rerender({ open: true, value: "filled in" });
    expect(result.current).toBe("filled in");

    // Applying changes the value in the same render that closes the dialog.
    rerender({ open: false, value: "applied" });
    expect(result.current).toBe("filled in");

    rerender({ open: false, value: "changed later" });
    expect(result.current).toBe("filled in");

    rerender({ open: true, value: "reopened" });
    expect(result.current).toBe("reopened");
  });
});
