import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import CoverViewer from "./CoverViewer";

const images = [
  { label: "Current", src: "/current.jpg", alt: "Dune current cover" },
  { label: "New", src: "/new.jpg", alt: "Dune new cover" },
];

describe("CoverViewer", () => {
  afterEach(cleanup);

  it("shows two covers side by side, and zooms into the one clicked", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    render(
      <CoverViewer images={images} onOpenChange={() => {}} title="Dune" />,
    );
    expect(screen.getByAltText("Dune current cover")).toBeInTheDocument();
    expect(screen.getByAltText("Dune new cover")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Zoom into new" }));
    expect(screen.queryByAltText("Dune current cover")).toBeNull();
    expect(screen.getByText("Fit")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Zoom out" })).toBeDisabled();

    await user.click(screen.getAllByRole("button", { name: "Zoom in" })[0]);
    expect(screen.getByText("2×")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /Side by side/ }));
    expect(screen.getByAltText("Dune current cover")).toBeInTheDocument();
  });

  it("keeps an image's size when zoomed into it from side by side", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    render(
      <CoverViewer images={images} onOpenChange={() => {}} title="Dune" />,
    );
    const loaded = (alt: string, w: number, h: number) => {
      const img = screen.getByAltText(alt);
      Object.defineProperty(img, "naturalWidth", { value: w });
      Object.defineProperty(img, "naturalHeight", { value: h });
      fireEvent.load(img);
    };
    loaded("Dune new cover", 1600, 2400);
    expect(screen.getByText("1600 × 2400")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Zoom into new" }));
    expect(screen.getByText("1600 × 2400")).toBeInTheDocument();
  });

  it("opens straight into a single cover", () => {
    render(
      <CoverViewer images={[images[0]]} onOpenChange={() => {}} title="Dune" />,
    );
    expect(screen.getByText("Fit")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Side by side/ })).toBeNull();
  });

  it("gives no size for a page, which is drawn at whatever size is asked", async () => {
    render(
      <CoverViewer
        images={[{ ...images[0], page: true }, images[1]]}
        onOpenChange={() => {}}
        title="Dune"
      />,
    );
    for (const alt of ["Dune current cover", "Dune new cover"]) {
      const img = screen.getByAltText(alt);
      Object.defineProperty(img, "naturalWidth", { value: 792 });
      Object.defineProperty(img, "naturalHeight", { value: 1024 });
      fireEvent.load(img);
    }
    expect(screen.getAllByText("792 × 1024")).toHaveLength(1);
  });

  it("zooms toward the point clicked", () => {
    render(
      <CoverViewer images={[images[0]]} onOpenChange={() => {}} title="Dune" />,
    );
    const img = screen.getByAltText("Dune current cover");
    const box = img.closest("[data-zoom-box]") as HTMLElement;
    expect(box).not.toBeNull();
    // The box is 400 × 600 at the window's corner. The image fits its
    // height, centered, until zoomed to twice that.
    box.getBoundingClientRect = () => new DOMRect(0, 0, 400, 600);
    img.getBoundingClientRect = () => {
      const zoomed = img.style.height !== "";
      return zoomed
        ? new DOMRect(-box.scrollLeft, -box.scrollTop, 800, 1200)
        : new DOMRect(100, 0, 200, 600);
    };
    // A quarter of the way across the image and halfway down.
    fireEvent.click(img, { clientX: 150, clientY: 300, detail: 1 });
    expect(screen.getByText("2×")).toBeInTheDocument();
    // That point, now 200 across and 600 down the image, stays under the
    // pointer.
    expect(box.scrollLeft).toBe(50);
    expect(box.scrollTop).toBe(300);
  });
});
