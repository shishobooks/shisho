import type { Worker } from "tesseract.js";

import type { ContentsPageLine } from "@/types";

/**
 * Text recognition for chapters from a Contents page, with tesseract.js and
 * its English model. Nothing loads until the first page is read, and the
 * worker then stays loaded, so the dialog's second opening skips the load.
 * The worker, its WASM core, and the model come from Shisho's own assets
 * (the `shisho-tesseract-assets` plugin in vite.config.ts), never a CDN.
 */

export type RecognitionStatus = "loading" | "reading";

let worker: Promise<Worker> | null = null;

const loadWorker = (): Promise<Worker> => {
  if (!worker) {
    worker = (async () => {
      const [{ createWorker, OEM }, { simd }] = await Promise.all([
        import("tesseract.js"),
        import("wasm-feature-detect"),
      ]);
      // The worker starts from a blob: URL, so every path is absolute.
      const base = new URL(`${__TESSERACT_ASSETS__}/`, window.location.origin)
        .href;
      const core = (await simd())
        ? "tesseract-core-simd-lstm.wasm.js"
        : "tesseract-core-lstm.wasm.js";
      // When the model fails to load, tesseract.js reports it to the error
      // handler and leaves createWorker waiting forever, with its worker
      // still running. Checking the model first keeps a missing one from
      // starting a worker at all, and the error handler settles the load
      // for any other failure.
      const model = await fetch(`${base}eng.traineddata.gz`, {
        method: "HEAD",
      });
      if (!model.ok) {
        throw new Error(
          `Text recognition failed to load its model (${model.status})`,
        );
      }
      let failed: (reason: Error) => void = () => {};
      const failure = new Promise<never>((_, reject) => (failed = reject));
      return Promise.race([
        createWorker("eng", OEM.LSTM_ONLY, {
          workerPath: `${base}worker.min.js`,
          corePath: `${base}${core}`,
          langPath: base,
          // The browser's HTTP cache keeps the model; IndexedDB would keep a
          // second copy that outlives an upgrade.
          cacheMethod: "none",
          errorHandler: (error: unknown) =>
            failed(new Error(`Text recognition failed to load: ${error}`)),
        }),
        failure,
      ]);
    })();
    // A failed load is tried again next time instead of failing forever.
    worker.catch(() => {
      worker = null;
    });
  }
  return worker;
};

/** Whether recognition has loaded, so reading a page starts at once. */
let loaded = false;

/**
 * Reads the page image at `url` and returns its lines, each with its box as
 * fractions of the page from its top left corner. `onStatus` hears
 * "loading" while recognition loads the first time, then "reading".
 */
export const recognizePage = async (
  url: string,
  onStatus: (status: RecognitionStatus) => void,
): Promise<ContentsPageLine[]> => {
  if (!loaded) onStatus("loading");
  const [ready, image] = await Promise.all([loadWorker(), fetchImage(url)]);
  loaded = true;
  onStatus("reading");

  const bitmap = await createImageBitmap(image);
  const { width, height } = bitmap;
  bitmap.close();

  const { data } = await ready.recognize(image, {}, { blocks: true });
  const lines: ContentsPageLine[] = [];
  for (const block of data.blocks ?? []) {
    for (const paragraph of block.paragraphs) {
      for (const line of paragraph.lines) {
        lines.push(...splitAtGaps(line.words, width, height));
      }
    }
  }
  return lines;
};

interface RecognizedWord {
  text: string;
  bbox: { x0: number; y0: number; x1: number; y1: number };
}

/**
 * Splits one of tesseract's lines into the runs of words between its wide
 * gaps, with boxes as fractions of a `width` by `height` page. Tesseract
 * runs a line across a Contents page's columns when their rows line up,
 * and the server can only find columns between boxes, not inside one. A
 * gap wider than twice the line's height is never a space between words.
 */
export const splitAtGaps = (
  words: RecognizedWord[],
  width: number,
  height: number,
): ContentsPageLine[] => {
  const kept = words.filter((w) => w.text.trim() !== "");
  const lineHeight = Math.max(0, ...kept.map((w) => w.bbox.y1 - w.bbox.y0));
  const runs: RecognizedWord[][] = [];
  for (const w of kept) {
    const run = runs[runs.length - 1];
    const previous = run?.[run.length - 1];
    if (previous && w.bbox.x0 - previous.bbox.x1 <= lineHeight * 2) {
      run.push(w);
    } else {
      runs.push([w]);
    }
  }
  return runs.map((run) => ({
    text: run.map((w) => w.text.trim()).join(" "),
    box: {
      left: clamp(Math.min(...run.map((w) => w.bbox.x0)) / width),
      top: clamp(Math.min(...run.map((w) => w.bbox.y0)) / height),
      right: clamp(Math.max(...run.map((w) => w.bbox.x1)) / width),
      bottom: clamp(Math.max(...run.map((w) => w.bbox.y1)) / height),
    },
  }));
};

const fetchImage = async (url: string): Promise<Blob> => {
  const response = await fetch(url, { credentials: "same-origin" });
  if (!response.ok) {
    throw new Error(`Failed to load the page (${response.status})`);
  }
  return response.blob();
};

const clamp = (value: number) => Math.min(1, Math.max(0, value));
