import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Tabs, TabsList, TabsTrigger } from "./tabs";

describe("TabsTrigger", () => {
  // Tab lists scroll sideways on phones, and the scroll container clips
  // anything drawn outside a trigger, so the focus ring stays inside it.
  it("draws its focus ring inside the trigger", () => {
    render(
      <Tabs defaultValue="one">
        <TabsList className="overflow-x-auto">
          <TabsTrigger value="one">One</TabsTrigger>
        </TabsList>
      </Tabs>,
    );

    const trigger = screen.getByRole("tab", { name: "One" });
    expect(trigger).toHaveClass("focus-visible:ring-inset");
    expect(trigger.className).not.toMatch(/ring-offset/);
  });
});
