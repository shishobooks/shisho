import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import React from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ShishoAPIError } from "@/libraries/api";

import { PluginConfigForm } from "./PluginConfigForm";

const mockSaveConfig = vi.fn();
const mockSaveFields = vi.fn();
const mockToastError = vi.fn();

// Per-test override: when set, the corresponding mutateAsync rejects.
let saveConfigError: Error | null = null;
let saveFieldsError: Error | null = null;

vi.mock("sonner", () => ({
  toast: {
    success: vi.fn(),
    error: (...args: unknown[]) => mockToastError(...args),
  },
}));

const defaultConfig = {
  schema: {
    apiKey: {
      type: "string",
      label: "API Key",
      description: "",
      required: true,
      secret: false,
    },
    maxResults: {
      type: "number",
      label: "Max Results",
      description: "",
      required: false,
      secret: false,
      min: 1,
      max: 100,
    },
    splitMode: {
      type: "select",
      label: "Split Mode",
      description: "How to split subtitles",
      required: false,
      secret: false,
      options: [
        { value: "colon", label: "Colon" },
        { value: "dash", label: "Dash" },
      ],
    },
  },
  values: { apiKey: "", maxResults: 10, splitMode: "colon" },
  // Declare a field so the field-settings save path fires.
  declaredFields: ["title"],
  fieldSettings: { title: true },
  confidence_threshold: null,
};
// Per-test override of the config the plugin returns, and when it was
// fetched; raising configUpdatedAt and rerendering stands for a refetch.
let configData: Record<string, unknown> = defaultConfig;
let configUpdatedAt = 1;

vi.mock("@/hooks/queries/plugins", () => ({
  usePluginConfig: () => ({
    data: configData,
    isLoading: false,
    dataUpdatedAt: configUpdatedAt,
  }),
  useSavePluginConfig: () => ({
    mutateAsync: (args: unknown) => {
      mockSaveConfig(args);
      return saveConfigError
        ? Promise.reject(saveConfigError)
        : Promise.resolve();
    },
    isPending: false,
  }),
  useSavePluginFieldSettings: () => ({
    mutateAsync: (args: unknown) => {
      mockSaveFields(args);
      return saveFieldsError
        ? Promise.reject(saveFieldsError)
        : Promise.resolve();
    },
    isPending: false,
  }),
}));

const wrap = (ui: React.ReactNode) => (
  <QueryClientProvider
    client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
  >
    {ui}
  </QueryClientProvider>
);

describe("PluginConfigForm", () => {
  beforeEach(() => {
    mockSaveConfig.mockClear();
    mockSaveFields.mockClear();
    mockToastError.mockClear();
    saveConfigError = null;
    saveFieldsError = null;
    configData = defaultConfig;
    configUpdatedAt = 1;
  });

  it("enables Save only when the plugin has settings or declared fields", () => {
    configData = { schema: {}, values: {}, declaredFields: [] };
    const { unmount } = render(
      wrap(<PluginConfigForm canWrite={true} id="test" scope="shisho" />),
    );
    expect(screen.getByRole("button", { name: /save/i })).toBeDisabled();
    unmount();

    configData = {
      schema: {},
      values: {},
      declaredFields: ["title"],
      fieldSettings: { title: true },
    };
    render(wrap(<PluginConfigForm canWrite={true} id="test" scope="shisho" />));
    expect(screen.getByRole("button", { name: /save/i })).toBeEnabled();
  });

  it("renders the declared schema fields", () => {
    render(wrap(<PluginConfigForm canWrite={true} id="test" scope="shisho" />));
    expect(screen.getByLabelText(/api key/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/max results/i)).toBeInTheDocument();
  });

  it("names each field switch and the confidence threshold by their labels", () => {
    render(wrap(<PluginConfigForm canWrite={true} id="test" scope="shisho" />));
    expect(screen.getByRole("switch", { name: "Title" })).toBeChecked();
    expect(
      screen.getByRole("spinbutton", {
        name: "Auto-identify confidence threshold",
      }),
    ).toBeInTheDocument();
  });

  it("calls save with updated values when the user clicks Save", async () => {
    render(wrap(<PluginConfigForm canWrite={true} id="test" scope="shisho" />));
    fireEvent.change(screen.getByLabelText(/api key/i), {
      target: { value: "sk-123" },
    });
    fireEvent.click(screen.getByRole("button", { name: /save/i }));
    await waitFor(() => {
      expect(mockSaveConfig).toHaveBeenCalledWith(
        expect.objectContaining({
          scope: "shisho",
          id: "test",
          config: expect.objectContaining({
            apiKey: "sk-123",
            splitMode: "colon",
          }),
        }),
      );
    });
  });

  it("renders select fields using Radix Select, not native <select>", () => {
    render(wrap(<PluginConfigForm canWrite={true} id="test" scope="shisho" />));
    // Radix Select renders a trigger with role="combobox"
    expect(
      screen.getByRole("combobox", { name: /split mode/i }),
    ).toHaveTextContent("Colon");
    // No native <select> elements should exist
    expect(document.querySelector("select")).toBeNull();
  });

  it("hides Save button and disables inputs when canWrite is false", () => {
    render(
      wrap(<PluginConfigForm canWrite={false} id="test" scope="shisho" />),
    );
    expect(
      screen.queryByRole("button", { name: /save/i }),
    ).not.toBeInTheDocument();
    expect(screen.getByLabelText(/api key/i)).toBeDisabled();
    expect(
      screen.getByRole("combobox", { name: /split mode/i }),
    ).toBeDisabled();
    expect(screen.getByRole("note")).toHaveTextContent(/view.*not change/i);
  });

  it("shows no read-only note when canWrite is true", () => {
    render(wrap(<PluginConfigForm canWrite={true} id="test" scope="shisho" />));
    expect(screen.queryByRole("note")).not.toBeInTheDocument();
  });

  describe("secret fields", () => {
    const secretConfig = (values: Record<string, unknown>) => ({
      schema: {
        token: {
          type: "string",
          label: "Token",
          description: "",
          required: false,
          secret: true,
        },
        certificate: {
          type: "textarea",
          label: "Certificate",
          description: "",
          required: false,
          secret: true,
        },
      },
      values,
      declaredFields: [],
      fieldSettings: {},
      confidence_threshold: null,
    });

    const renderSecrets = (values: Record<string, unknown>) => {
      configData = secretConfig(values);
      const onDirtyChange = vi.fn();
      render(
        wrap(
          <PluginConfigForm
            canWrite={true}
            id="test"
            onDirtyChange={onDirtyChange}
            scope="shisho"
          />,
        ),
      );
      return { onDirtyChange };
    };

    const savedConfig = async () => {
      fireEvent.click(screen.getByRole("button", { name: "Save" }));
      await waitFor(() => expect(mockSaveConfig).toHaveBeenCalled());
      return (
        mockSaveConfig.mock.calls[0][0] as { config: Record<string, string> }
      ).config;
    };

    it("shows a saved secret as empty with a note that a value is saved", () => {
      renderSecrets({ token: "***", certificate: "***" });
      const certificate = screen.getByLabelText("Certificate");
      expect(certificate).toHaveValue("");
      expect(certificate).toHaveAccessibleDescription(
        /a value is saved and hidden/i,
      );
      expect(screen.getByLabelText("Token")).toHaveValue("");
    });

    it("leaves untouched saved secrets out of the save", async () => {
      renderSecrets({ token: "***", certificate: "***" });
      const config = await savedConfig();
      expect(config).not.toHaveProperty("token");
      expect(config).not.toHaveProperty("certificate");
    });

    it("saves only the typed text when a line is added to a saved multi-line secret", async () => {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      const { onDirtyChange } = renderSecrets({
        token: "***",
        certificate: "***",
      });
      await user.type(
        screen.getByLabelText("Certificate"),
        "{End}{Enter}extra",
      );
      await waitFor(() => expect(onDirtyChange).toHaveBeenLastCalledWith(true));
      const config = await savedConfig();
      expect(config.certificate).toBe("\nextra");
      expect(config).not.toHaveProperty("token");
    });

    it("replaces a saved single-line secret with the typed value", async () => {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      renderSecrets({ token: "***" });
      await user.type(screen.getByLabelText("Token"), "new-token");
      const config = await savedConfig();
      expect(config.token).toBe("new-token");
    });

    it("clears a saved secret on request", async () => {
      const { onDirtyChange } = renderSecrets({ token: "***" });
      fireEvent.click(
        screen.getByRole("button", { name: "Clear saved value for Token" }),
      );
      await waitFor(() => expect(onDirtyChange).toHaveBeenLastCalledWith(true));
      expect(screen.getByLabelText("Token")).toHaveAccessibleDescription(
        /removed when you save/i,
      );

      // Changing your mind keeps the saved value.
      fireEvent.click(
        screen.getByRole("button", { name: "Keep saved value for Token" }),
      );
      await waitFor(() =>
        expect(onDirtyChange).toHaveBeenLastCalledWith(false),
      );
      fireEvent.click(
        screen.getByRole("button", { name: "Clear saved value for Token" }),
      );

      const config = await savedConfig();
      expect(config.token).toBe("");
    });

    it("empties a typed replacement when the saved value is cleared", async () => {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      renderSecrets({ token: "***" });
      await user.type(screen.getByLabelText("Token"), "new-token");
      await user.click(
        screen.getByRole("button", { name: "Clear saved value for Token" }),
      );
      expect(screen.getByLabelText("Token")).toHaveValue("");
      expect(screen.getByLabelText("Token")).toHaveAccessibleDescription(
        /removed when you save/i,
      );

      const config = await savedConfig();
      expect(config.token).toBe("");
    });

    it("typing after clearing replaces the saved value instead", async () => {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      renderSecrets({ token: "***" });
      await user.click(
        screen.getByRole("button", { name: "Clear saved value for Token" }),
      );
      await user.type(screen.getByLabelText("Token"), "new-token");
      expect(
        screen.getByRole("button", { name: "Clear saved value for Token" }),
      ).toBeInTheDocument();
      expect(screen.getByLabelText("Token")).toHaveAccessibleDescription(
        /anything you enter here replaces it/i,
      );

      // Deleting the typed text goes back to keeping the saved value.
      await user.clear(screen.getByLabelText("Token"));
      const config = await savedConfig();
      expect(config).not.toHaveProperty("token");
    });

    it("treats an empty secret as nothing saved", async () => {
      renderSecrets({ token: "" });
      expect(screen.getByLabelText("Token")).not.toHaveAccessibleDescription(
        /saved/i,
      );
      expect(
        screen.queryByRole("button", { name: "Clear saved value for Token" }),
      ).not.toBeInTheDocument();
      const config = await savedConfig();
      expect(config.token).toBe("");
    });
  });

  describe("series fields", () => {
    const seriesConfig = (fieldSettings: Record<string, boolean>) => ({
      ...defaultConfig,
      declaredFields: ["title", "series", "seriesNumber"],
      fieldSettings,
    });

    it("shows one Series and Number switch for both series fields", () => {
      configData = seriesConfig({});
      render(
        wrap(<PluginConfigForm canWrite={true} id="test" scope="shisho" />),
      );
      expect(
        screen.getByRole("switch", { name: "Series and Number" }),
      ).toBeChecked();
      expect(
        screen.queryByRole("switch", { name: "Series" }),
      ).not.toBeInTheDocument();
      expect(
        screen.queryByRole("switch", { name: "Series Number" }),
      ).not.toBeInTheDocument();
    });

    it("shows the group off when saved settings disagree, and turning it on writes both fields", async () => {
      configData = seriesConfig({ seriesNumber: false });
      render(
        wrap(<PluginConfigForm canWrite={true} id="test" scope="shisho" />),
      );
      const groupSwitch = screen.getByRole("switch", {
        name: "Series and Number",
      });
      expect(groupSwitch).not.toBeChecked();

      fireEvent.click(groupSwitch);
      fireEvent.click(screen.getByRole("button", { name: /save/i }));
      await waitFor(() => {
        expect(mockSaveFields).toHaveBeenCalledWith({
          scope: "shisho",
          id: "test",
          fields: { series: true, seriesNumber: true },
        });
      });
    });

    it("turning the group off writes both fields", async () => {
      configData = seriesConfig({});
      render(
        wrap(<PluginConfigForm canWrite={true} id="test" scope="shisho" />),
      );
      fireEvent.click(
        screen.getByRole("switch", { name: "Series and Number" }),
      );
      fireEvent.click(screen.getByRole("button", { name: /save/i }));
      await waitFor(() => {
        expect(mockSaveFields).toHaveBeenCalledWith({
          scope: "shisho",
          id: "test",
          fields: { series: false, seriesNumber: false },
        });
      });
    });

    it("is not dirty after toggling the group back to its saved state", async () => {
      configData = seriesConfig({ seriesNumber: false });
      const onDirtyChange = vi.fn();
      render(
        wrap(
          <PluginConfigForm
            canWrite={true}
            id="test"
            onDirtyChange={onDirtyChange}
            scope="shisho"
          />,
        ),
      );
      const groupSwitch = screen.getByRole("switch", {
        name: "Series and Number",
      });
      fireEvent.click(groupSwitch);
      await waitFor(() => expect(onDirtyChange).toHaveBeenLastCalledWith(true));
      fireEvent.click(groupSwitch);
      await waitFor(() =>
        expect(onDirtyChange).toHaveBeenLastCalledWith(false),
      );
    });
  });

  // Regression test: when the field-settings save fails we must NOT reset
  // initialValues — otherwise hasChanges flips back to false and the user
  // can navigate away thinking the save succeeded.
  it("keeps the form dirty if the field-settings save fails", async () => {
    saveFieldsError = new ShishoAPIError("boom", "internal", 500);
    const onDirtyChange = vi.fn();

    render(
      wrap(
        <PluginConfigForm
          canWrite={true}
          id="test"
          onDirtyChange={onDirtyChange}
          scope="shisho"
        />,
      ),
    );

    // Toggle the declared-field switch so the field-settings save fires.
    fireEvent.click(screen.getByRole("switch"));
    await waitFor(() => {
      expect(onDirtyChange).toHaveBeenCalledWith(true);
    });

    fireEvent.click(screen.getByRole("button", { name: /save/i }));

    // Both mutations should have been attempted.
    await waitFor(() => {
      expect(mockSaveConfig).toHaveBeenCalled();
      expect(mockSaveFields).toHaveBeenCalled();
    });

    // Toast surfaces the failure.
    await waitFor(() => {
      expect(mockToastError).toHaveBeenCalledWith(
        expect.stringContaining("boom"),
        undefined,
      );
    });

    // After the failed save, the latest dirty state must still be true.
    expect(onDirtyChange).toHaveBeenLastCalledWith(true);
  });
  // A reload or update refetches the settings while the admin may be
  // editing them. The refetch takes the server's values only for fields
  // the admin hasn't touched, and the form stays dirty, so the navigation
  // guard still protects the edits.
  it("keeps edited fields when the settings refetch", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    configData = {
      ...defaultConfig,
      schema: {
        ...defaultConfig.schema,
        token: {
          type: "string",
          label: "Token",
          description: "",
          required: false,
          secret: true,
        },
      },
      values: { ...defaultConfig.values, token: "***" },
    };
    const onDirtyChange = vi.fn();
    // A new element each time, so the rerender renders the form again.
    const ui = () => (
      <PluginConfigForm
        canWrite={true}
        id="test"
        onDirtyChange={onDirtyChange}
        scope="shisho"
      />
    );
    const { rerender } = render(wrap(ui()));
    await user.type(screen.getByLabelText("Token"), "new-token");
    await user.type(screen.getByLabelText(/api key/i), "typed-key");
    await waitFor(() => expect(onDirtyChange).toHaveBeenLastCalledWith(true));

    configData = {
      ...configData,
      values: { apiKey: "", maxResults: 25, splitMode: "colon", token: "***" },
    };
    configUpdatedAt = 2;
    rerender(wrap(ui()));

    await waitFor(() =>
      expect(screen.getByLabelText(/max results/i)).toHaveValue(25),
    );
    expect(screen.getByLabelText("Token")).toHaveValue("new-token");
    expect(screen.getByLabelText(/api key/i)).toHaveValue("typed-key");
    expect(onDirtyChange).toHaveBeenLastCalledWith(true);
  });
});
