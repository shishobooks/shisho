import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import PageAreaSelect from "./PageAreaSelect";

const renderSelect = (area = null) => {
  const onAreaChange = vi.fn();
  render(
    <PageAreaSelect
      alt="Page 3"
      area={area}
      onAreaChange={onAreaChange}
      src="/page.png"
    />,
  );
  const frame = screen.getByTestId("toc-area-select");
  // jsdom lays nothing out, so the frame is given a 200 by 400 box.
  frame.getBoundingClientRect = () =>
    ({ left: 0, top: 0, width: 200, height: 400 }) as DOMRect;
  return { frame, onAreaChange };
};

describe("PageAreaSelect", () => {
  it("picks the area dragged over, as fractions of the page", () => {
    const { frame, onAreaChange } = renderSelect();
    fireEvent.pointerDown(frame, { button: 0, clientX: 150, clientY: 300 });
    fireEvent.pointerMove(frame, { clientX: 50, clientY: 100 });
    expect(screen.getByTestId("toc-area")).toBeInTheDocument();
    fireEvent.pointerUp(frame);
    expect(onAreaChange).toHaveBeenCalledWith({
      left: 0.25,
      top: 0.25,
      right: 0.75,
      bottom: 0.75,
    });
  });

  it("clears the area on a click", () => {
    const { frame, onAreaChange } = renderSelect();
    fireEvent.pointerDown(frame, { button: 0, clientX: 100, clientY: 100 });
    fireEvent.pointerUp(frame);
    expect(onAreaChange).toHaveBeenCalledWith(null);
  });
});
