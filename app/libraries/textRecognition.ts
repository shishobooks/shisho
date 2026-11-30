import type { PSM, Worker } from "tesseract.js";

import type { TOCPageLine } from "@/types";

/**
 * Text recognition for chapters from a table of contents page, with
 * tesseract.js and its English model. Nothing loads until the first page is
 * read, and the worker then stays loaded, so the dialog's second opening
 * skips the load.
 * The worker, its WASM core, and the model come from Shisho's own assets
 * (the `shisho-tesseract-assets` plugin in vite.config.ts), never a CDN.
 */

export type RecognitionStatus = "loading" | "reading";

/**
 * How tesseract finds the lines on a page. A column reads most table of
 * contents pages well; sparse text finds numbers and titles scattered
 * across a page that a column misses, so the dialog reads a page that way
 * when the server says the first reading is unclear.
 */
export type RecognitionLayout = "column" | "sparse";

/**
 * Part of a page to read, as fractions of its width and height from its
 * top left corner. Reading only the chapter list keeps artwork around it
 * from being read as text.
 */
export interface RecognitionArea {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

// iOS Safari won't draw a canvas past about 16.7 million pixels.
const MAX_CROP_PIXELS = 16_000_000;

/**
 * How much an area of `width` by `height` pixels is enlarged before it's
 * read: small text reads better larger, up to twice its size, until the
 * longer side is about 2400 pixels. Past that, tesseract reads worse. A
 * huge area is shrunk to fit a canvas the browser can draw.
 */
export const cropScale = (width: number, height: number) =>
  Math.min(
    2,
    Math.max(1, 2400 / Math.max(width, height)),
    Math.sqrt(MAX_CROP_PIXELS / (width * height)),
  );

/** Places a line read in `area` on the whole page. */
export const inArea = (
  line: TOCPageLine,
  area: RecognitionArea,
): TOCPageLine => {
  const width = area.right - area.left;
  const height = area.bottom - area.top;
  return {
    ...line,
    box: {
      left: area.left + line.box.left * width,
      top: area.top + line.box.top * height,
      right: area.left + line.box.right * width,
      bottom: area.top + line.box.bottom * height,
    },
  };
};

/**
 * Whether recognition reads the File's language. Only English is loaded,
 * and a File with no language is tried in English.
 */
export const readsLanguage = (language: string | undefined) =>
  !language || language.toLowerCase().split("-")[0] === "en";

/**
 * Whether this browser can run text recognition. Shisho ships only the
 * WebAssembly SIMD build, which Safari 16.4, Chrome 91, Firefox 89, and
 * later run.
 */
export const canRecognizeText = async (): Promise<boolean> => {
  const { simd } = await import("wasm-feature-detect");
  return simd();
};

interface Recognition {
  worker: Worker;
  // tesseract's page segmentation mode for each layout.
  segmentation: Record<RecognitionLayout, PSM>;
}

let worker: Promise<Recognition> | null = null;

// Fails the page being read, when the worker fails while reading it.
let failReading: ((reason: Error) => void) | null = null;

/** Lets a failed worker go, so the next page loads a new one. */
const dropWorker = () => {
  const old = worker;
  worker = null;
  loaded = false;
  void old?.then((r) => r.worker.terminate()).catch(() => {});
};

const loadWorker = (): Promise<Recognition> => {
  if (!worker) {
    worker = (async () => {
      const { createWorker, OEM, PSM } = await import("tesseract.js");
      // The worker starts from a blob: URL, so every path is absolute.
      const base = new URL(`${__TESSERACT_ASSETS__}/`, window.location.origin)
        .href;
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
      const ready = await Promise.race([
        createWorker("eng", OEM.LSTM_ONLY, {
          workerPath: `${base}worker.min.js`,
          corePath: `${base}tesseract-core-simd-lstm.wasm.js`,
          langPath: base,
          // The browser's HTTP cache keeps the model; IndexedDB would keep a
          // second copy that outlives an upgrade.
          cacheMethod: "none",
          // Once loaded, a worker that fails fails the page it's reading,
          // or the read would wait forever.
          errorHandler: (error: unknown) => {
            const reason = new Error(`Text recognition failed: ${error}`);
            failed(reason);
            failReading?.(reason);
            dropWorker();
          },
        }),
        failure,
      ]);
      return {
        worker: ready,
        segmentation: { column: PSM.SINGLE_COLUMN, sparse: PSM.SPARSE_TEXT },
      };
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

// The worker's layout is a setting, not part of a job, so one page is read
// at a time: a read still running from a closed dialog can't take the next
// one's layout.
let reading: Promise<unknown> = Promise.resolve();
const inTurn = <T>(job: () => Promise<T>): Promise<T> => {
  const run = reading.then(job, job);
  reading = run.catch(() => {});
  return run;
};

// How long one page may take before the worker counts as stuck. A page
// takes a few seconds.
const READ_TIMEOUT_MS = 120_000;

type Reading = Awaited<ReturnType<Worker["recognize"]>>;

/**
 * Reads `source` on `ready` with `layout`. A worker that fails or stops
 * answering fails the read and is let go, so the pages after it still run.
 */
const readOn = (
  ready: Recognition,
  layout: RecognitionLayout,
  source: Blob,
): Promise<Reading> =>
  new Promise<Reading>((resolve, reject) => {
    const fail = (reason: Error) => {
      reject(reason);
      dropWorker();
    };
    failReading = fail;
    const timer = setTimeout(
      () => fail(new Error("Text recognition stopped answering")),
      READ_TIMEOUT_MS,
    );
    (async () => {
      await ready.worker.setParameters({
        tessedit_pageseg_mode: ready.segmentation[layout],
      });
      return ready.worker.recognize(source, {}, { blocks: true });
    })()
      .then(resolve, reject)
      .finally(() => {
        clearTimeout(timer);
        failReading = null;
      });
  });

/**
 * Reads the page image at `url`, or only `area` of it, and returns its
 * lines, each with its box as fractions of the whole page from its top left
 * corner. `onStatus` hears "loading" while recognition loads the first
 * time, then "reading".
 */
export const recognizePage = async (
  url: string,
  onStatus: (status: RecognitionStatus) => void,
  layout: RecognitionLayout = "column",
  area: RecognitionArea | null = null,
): Promise<TOCPageLine[]> => {
  if (!loaded) onStatus("loading");
  const [, image] = await Promise.all([loadWorker(), fetchImage(url)]);
  loaded = true;
  onStatus("reading");

  const { source, width, height } = await imageToRead(image, area);
  // The worker is fetched in turn, so one let go after an earlier page
  // failed is replaced.
  const { data } = await inTurn(async () =>
    readOn(await loadWorker(), layout, source),
  );
  const lines: TOCPageLine[] = [];
  for (const block of data.blocks ?? []) {
    for (const paragraph of block.paragraphs) {
      for (const line of paragraph.lines) {
        lines.push(...splitAtGaps(line.words, width, height));
      }
    }
  }
  return area ? lines.map((line) => inArea(line, area)) : lines;
};

/** The image to read, cropped to `area` and enlarged, and its size. */
const imageToRead = async (
  image: Blob,
  area: RecognitionArea | null,
): Promise<{ source: Blob; width: number; height: number }> => {
  const bitmap = await createImageBitmap(image);
  try {
    if (!area)
      return { source: image, width: bitmap.width, height: bitmap.height };
    const sx = area.left * bitmap.width;
    const sy = area.top * bitmap.height;
    const sw = (area.right - area.left) * bitmap.width;
    const sh = (area.bottom - area.top) * bitmap.height;
    const scale = cropScale(sw, sh);
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.round(sw * scale));
    canvas.height = Math.max(1, Math.round(sh * scale));
    const context = canvas.getContext("2d");
    if (!context) throw new Error("Couldn't crop the page to read it");
    context.imageSmoothingQuality = "high";
    context.drawImage(
      bitmap,
      sx,
      sy,
      sw,
      sh,
      0,
      0,
      canvas.width,
      canvas.height,
    );
    const source = await new Promise<Blob>((resolve, reject) =>
      canvas.toBlob(
        (blob) =>
          blob
            ? resolve(blob)
            : reject(new Error("Couldn't crop the page to read it")),
        "image/png",
      ),
    );
    return { source, width: canvas.width, height: canvas.height };
  } finally {
    bitmap.close();
  }
};

interface RecognizedWord {
  text: string;
  /** Tesseract's confidence in the word, from 0 to 100. */
  confidence: number;
  bbox: { x0: number; y0: number; x1: number; y1: number };
}

// Below these, a run of words is artwork read as text, or leader dots read
// as letters, more often than a table of contents line. Digits in a small
// font read less surely than words, so a run with one keeps a lower bar.
const MIN_CONFIDENCE = 50;
const MIN_NUMBER_CONFIDENCE = 30;

const isSure = (run: RecognizedWord[]) => {
  const mean = run.reduce((sum, w) => sum + w.confidence, 0) / run.length;
  if (mean >= MIN_CONFIDENCE) return true;
  return run.some(
    (w) => /[0-9]/.test(w.text) && w.confidence >= MIN_NUMBER_CONFIDENCE,
  );
};

/**
 * Splits one of tesseract's lines into the runs of words between its wide gaps,
 * with boxes as fractions of a `width` by `height` page. Tesseract runs a line
 * across a table of contents page's columns when their rows line up, and the
 * server can only find columns between boxes, not inside one. A gap wider than
 * twice the line's height is never a space between words. Runs tesseract isn't
 * sure of are left out: artwork behind a table of contents reads as scraps and
 * symbols that break up its columns.
 */
export const splitAtGaps = (
  words: RecognizedWord[],
  width: number,
  height: number,
): TOCPageLine[] => {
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
  return runs.filter(isSure).map((run) => ({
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
