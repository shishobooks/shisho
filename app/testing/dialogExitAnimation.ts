import { onTestFinished } from "vitest";

/**
 * Keeps a closing Radix dialog in the DOM through its exit animation for the
 * rest of the test, as a browser does. jsdom runs no animations, so Radix
 * otherwise unmounts the dialog at once, and a test can't see what it shows
 * while it closes.
 */
export const holdDialogExitAnimation = () => {
  const style = document.createElement("style");
  style.textContent =
    '[role="dialog"][data-state="closed"] { animation-name: exit; }';
  document.head.append(style);
  onTestFinished(() => style.remove());
};
