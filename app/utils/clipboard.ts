// Copies text to the clipboard and reports whether it worked.
// navigator.clipboard exists only in secure contexts (HTTPS or localhost), and
// many self-hosted servers are reached over plain HTTP on a LAN, so fall back
// to a hidden textarea and execCommand there.
// On false, toast an error rather than a success.
export const copyText = async (text: string): Promise<boolean> => {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fall through to the legacy path, e.g. when permission is denied.
    }
  }

  // Put the textarea inside an open dialog, if any: a modal's focus trap
  // pulls focus back from anything outside it before the copy runs.
  const previous =
    document.activeElement instanceof HTMLElement
      ? document.activeElement
      : null;
  const container = previous?.closest('[role="dialog"]') ?? document.body;
  const textarea = document.createElement("textarea");
  textarea.value = text;
  textarea.setAttribute("readonly", "");
  textarea.style.position = "fixed";
  textarea.style.opacity = "0";
  container.appendChild(textarea);
  textarea.focus();
  textarea.select();
  try {
    return document.execCommand("copy");
  } catch {
    return false;
  } finally {
    textarea.remove();
    previous?.focus();
  }
};

const COVER_IMAGE_TYPES = ["image/jpeg", "image/png", "image/webp"];

/**
 * The first JPEG, PNG, or WebP among files, "unsupported" when the only
 * images are in other formats, or null when none is an image. A paste of
 * text carries no files, so it is null and the paste goes through as usual.
 */
export const pickCoverImage = (
  files: globalThis.File[],
): globalThis.File | "unsupported" | null => {
  const cover = files.find((f) => COVER_IMAGE_TYPES.includes(f.type));
  if (cover) return cover;
  return files.some((f) => f.type.startsWith("image/")) ? "unsupported" : null;
};

/**
 * Whether a button can read an image from the clipboard. Like writeText,
 * navigator.clipboard.read exists only over HTTPS or on localhost, and it
 * has no fallback; pasting with the keyboard works everywhere.
 */
export const canReadClipboardImage = (): boolean =>
  window.isSecureContext === true &&
  typeof navigator.clipboard?.read === "function";

/**
 * Reads an image from the clipboard, as pickCoverImage judges it. The
 * browser may ask permission; a refusal rejects with a NotAllowedError.
 */
export const readClipboardCoverImage = async (): Promise<
  globalThis.File | "unsupported" | null
> => {
  const files: globalThis.File[] = [];
  for (const item of await navigator.clipboard.read()) {
    for (const type of item.types) {
      if (type.startsWith("image/")) {
        const blob = await item.getType(type);
        files.push(new File([blob], "pasted-cover", { type }));
      }
    }
  }
  return pickCoverImage(files);
};
