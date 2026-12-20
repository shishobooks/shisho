import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { formatDate, formatDateTime } from "@/utils/format";

import LastRead from "./LastRead";

const hoverFor = async (text: string) => {
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
  await user.hover(screen.getByText(text));
  act(() => vi.advanceTimersByTime(800));
  return screen.findByRole("tooltip");
};

describe("LastRead", () => {
  beforeEach(() => vi.setSystemTime(new Date(2026, 10, 20, 12)));

  it("shows the full time in a tooltip within the first day", async () => {
    const instant = new Date(2026, 10, 20, 8).toISOString();
    render(<LastRead lastReadAt={instant} />);

    expect(await hoverFor("Last read 4 hours ago")).toHaveTextContent(
      formatDateTime(instant),
    );
  });

  it("shows the full time in a tooltip after that", async () => {
    const instant = new Date(2026, 10, 15, 12).toISOString();
    render(<LastRead lastReadAt={instant} />);

    expect(await hoverFor("Last read 5 days ago")).toHaveTextContent(
      formatDateTime(instant),
    );
  });

  it("gives the full time to screen readers and machines too", () => {
    const instant = new Date(2026, 10, 15, 12).toISOString();
    render(<LastRead lastReadAt={instant} />);

    expect(
      screen.getByText("Last read 5 days ago").closest("time"),
    ).toHaveAttribute("datetime", instant);
    expect(screen.getByText(formatDateTime(instant))).toHaveClass("sr-only");
  });

  it("uses the app's tooltip, not the browser's", () => {
    render(<LastRead lastReadAt={new Date(2026, 10, 15, 12).toISOString()} />);

    expect(screen.getByText("Last read 5 days ago")).not.toHaveAttribute(
      "title",
    );
  });

  describe("for listening that knows only its day", () => {
    // A placeholder from noon, which no one should see as a time.
    const placeholder = new Date(2026, 10, 15, 12, 30).toISOString();

    it("shows the day in a tooltip, with no time", async () => {
      render(<LastRead lastReadAt={placeholder} lastReadDay="2026-11-15" />);

      const tooltip = await hoverFor("Last read 5 days ago");
      expect(tooltip).toHaveTextContent(formatDate("2026-11-15"));
      expect(tooltip).not.toHaveTextContent(formatDateTime(placeholder));
    });

    it("says today rather than hours ago", () => {
      render(
        <LastRead
          lastReadAt={new Date(2026, 10, 20, 12).toISOString()}
          lastReadDay="2026-11-20"
        />,
      );

      expect(screen.getByText("Last read today")).toBeInTheDocument();
    });

    it("gives the day to screen readers and machines", () => {
      render(<LastRead lastReadAt={placeholder} lastReadDay="2026-11-15" />);

      expect(
        screen.getByText("Last read 5 days ago").closest("time"),
      ).toHaveAttribute("datetime", "2026-11-15");
      expect(screen.getByText(formatDate("2026-11-15"))).toHaveClass("sr-only");
    });
  });
});
