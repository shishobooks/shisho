import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { Role } from "@/types";

import RoleRadioGroup from "./RoleRadioGroup";

const role = (id: number, name: string, description: string | null): Role => ({
  id,
  name,
  description,
  is_system: id < 10,
  created_at: "",
  updated_at: "",
});

const ROLES = [
  role(11, "Archivist", null),
  role(3, "viewer", "Browse, read, and listen, without changing the library."),
  role(
    1,
    "admin",
    "Everything, including users, plugins, and server settings.",
  ),
];

describe("RoleRadioGroup", () => {
  it("lists the built-in roles first, each described by its description", () => {
    render(
      <RoleRadioGroup
        idPrefix="test"
        onChange={vi.fn()}
        roles={ROLES}
        value={null}
      />,
    );

    const radios = screen.getAllByRole("radio");
    expect(radios.map((radio) => radio.getAttribute("value"))).toEqual([
      "1",
      "3",
      "11",
    ]);
    expect(
      screen.getByRole("radio", { name: /admin/ }),
    ).toHaveAccessibleDescription(
      "Everything, including users, plugins, and server settings.",
    );
    expect(
      screen.getByRole("radio", { name: /viewer/ }),
    ).toHaveAccessibleDescription(
      "Browse, read, and listen, without changing the library.",
    );
  });

  it("leaves nothing in place of a missing description", () => {
    render(
      <RoleRadioGroup
        idPrefix="test"
        onChange={vi.fn()}
        roles={[role(11, "Archivist", null), role(12, "Blank", "")]}
        value={null}
      />,
    );

    for (const radio of screen.getAllByRole("radio")) {
      expect(radio).not.toHaveAttribute("aria-describedby");
    }
    expect(screen.getByRole("radiogroup").querySelectorAll("p")).toHaveLength(
      0,
    );
  });

  it("reports the chosen role", async () => {
    const onChange = vi.fn();
    render(
      <RoleRadioGroup
        idPrefix="test"
        onChange={onChange}
        roles={ROLES}
        value={3}
      />,
    );

    expect(
      screen.getByRole("radiogroup", { name: "Select Role" }),
    ).toBeVisible();
    expect(screen.getByRole("radio", { name: /viewer/ })).toBeChecked();
    await userEvent.click(screen.getByRole("radio", { name: /Archivist/ }));
    expect(onChange).toHaveBeenCalledWith(11);
  });

  it("picks a role from its description too, while naming it by its name alone", async () => {
    const onChange = vi.fn();
    render(
      <RoleRadioGroup
        idPrefix="test"
        onChange={onChange}
        roles={ROLES}
        value={null}
      />,
    );

    expect(
      screen.getByRole("radio", { name: "viewer (system)" }),
    ).toBeVisible();
    await userEvent.click(
      screen.getByText(
        "Browse, read, and listen, without changing the library.",
      ),
    );
    expect(onChange).toHaveBeenCalledWith(3);
  });
});
