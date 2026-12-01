import { afterEach, describe, expect, it, vi } from "vitest";

import {
  canReadClipboardImage,
  copyText,
  pickCoverImage,
  readClipboardCoverImage,
} from "./clipboard";

const setClipboard = (value: unknown) =>
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value,
  });

afterEach(() => {
  setClipboard(undefined);
  document.body.innerHTML = "";
  vi.restoreAllMocks();
});

// jsdom has no execCommand, so install one that reports what was selected
// and where the selected element lived.
const stubExecCommand = (result: boolean) => {
  const seen: { text?: string; parent?: Element | null } = {};
  const execCommand = vi.fn(() => {
    const active = document.activeElement as HTMLTextAreaElement | null;
    seen.text = active?.value;
    seen.parent = active?.parentElement;
    return result;
  });
  Object.defineProperty(document, "execCommand", {
    configurable: true,
    value: execCommand,
  });
  return { execCommand, seen };
};

describe("copyText", () => {
  it("uses the async clipboard when it exists", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    setClipboard({ writeText });

    await expect(copyText("hello")).resolves.toBe(true);
    expect(writeText).toHaveBeenCalledWith("hello");
  });

  it("falls back to execCommand without the async clipboard", async () => {
    setClipboard(undefined);
    const { execCommand, seen } = stubExecCommand(true);

    await expect(copyText("http://lan/share/abc")).resolves.toBe(true);
    expect(execCommand).toHaveBeenCalledWith("copy");
    expect(seen.text).toBe("http://lan/share/abc");
    expect(document.querySelector("textarea")).toBeNull();
  });

  it("selects inside the open dialog so a focus trap cannot pull focus away", async () => {
    setClipboard(undefined);
    const dialog = document.createElement("div");
    dialog.setAttribute("role", "dialog");
    const button = document.createElement("button");
    dialog.appendChild(button);
    document.body.appendChild(dialog);
    button.focus();
    const { seen } = stubExecCommand(true);

    await copyText("text");

    expect(seen.text).toBe("text");
    expect(seen.parent).toBe(dialog);
    expect(document.activeElement).toBe(button);
  });

  it("falls back when the async clipboard rejects", async () => {
    setClipboard({ writeText: vi.fn().mockRejectedValue(new Error("denied")) });
    const { execCommand } = stubExecCommand(true);

    await expect(copyText("x")).resolves.toBe(true);
    expect(execCommand).toHaveBeenCalled();
  });

  it("reports failure when nothing can copy", async () => {
    setClipboard(undefined);
    stubExecCommand(false);

    await expect(copyText("x")).resolves.toBe(false);
  });
});

describe("pickCoverImage", () => {
  const png = new File(["p"], "a.png", { type: "image/png" });
  const gif = new File(["g"], "a.gif", { type: "image/gif" });
  const text = new File(["t"], "a.txt", { type: "text/plain" });

  it("takes the first JPEG, PNG, or WebP", () => {
    expect(pickCoverImage([text, gif, png])).toBe(png);
  });

  it("flags an image in a format covers can't use", () => {
    expect(pickCoverImage([text, gif])).toBe("unsupported");
  });

  it("is null when nothing is an image", () => {
    expect(pickCoverImage([text])).toBeNull();
    expect(pickCoverImage([])).toBeNull();
  });
});

describe("readClipboardCoverImage", () => {
  const setSecure = (value: boolean) =>
    Object.defineProperty(window, "isSecureContext", {
      configurable: true,
      value,
    });

  afterEach(() => setSecure(false));

  const item = (types: Record<string, Blob>) => ({
    types: Object.keys(types),
    getType: async (type: string) => types[type],
  });

  // navigator.clipboard.read exists only over HTTPS or on localhost.
  it("is available only in a secure context with clipboard.read", () => {
    setClipboard({ read: vi.fn() });
    setSecure(false);
    expect(canReadClipboardImage()).toBe(false);
    setSecure(true);
    expect(canReadClipboardImage()).toBe(true);
    setClipboard({ writeText: vi.fn() });
    expect(canReadClipboardImage()).toBe(false);
  });

  it("returns the clipboard's image as a file", async () => {
    const blob = new Blob(["png-bytes"], { type: "image/png" });
    setClipboard({
      read: vi
        .fn()
        .mockResolvedValue([
          item({ "text/plain": new Blob(["x"]) }),
          item({ "image/png": blob }),
        ]),
    });

    const result = await readClipboardCoverImage();

    expect(result).toBeInstanceOf(File);
    expect((result as File).type).toBe("image/png");
    expect(await (result as File).text()).toBe("png-bytes");
  });

  it("is null when the clipboard has no image", async () => {
    setClipboard({
      read: vi
        .fn()
        .mockResolvedValue([item({ "text/plain": new Blob(["x"]) })]),
    });
    expect(await readClipboardCoverImage()).toBeNull();
  });

  it("passes on a refused permission", async () => {
    setClipboard({
      read: vi
        .fn()
        .mockRejectedValue(new DOMException("denied", "NotAllowedError")),
    });
    await expect(readClipboardCoverImage()).rejects.toMatchObject({
      name: "NotAllowedError",
    });
  });
});
