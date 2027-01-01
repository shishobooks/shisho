import type { HttpRequest, HttpResponse, HttpStack } from "tus-js-client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  FIRST_PIECE_SIZE,
  smallerPieceSize,
  SMALLEST_PIECE_SIZE,
  Transfers,
  uploadProgress,
} from "@/libraries/uploadTransfers";
import type { UploadResponse } from "@/types";

const MiB = 1024 * 1024;

// A tus server behind a proxy that refuses request bodies over `limit`, as
// nginx does with a 413 over its client_max_body_size.
// The server made each transfer with the file's size, as Shisho does.
class FakeServer implements HttpStack {
  lengths = new Map<string, number>();
  offsets = new Map<string, number>();
  pieces: number[] = [];
  refused = 0;
  // Answers a file's pieces with this instead, while it returns one.
  answer?: (id: string) => { status: number; body?: string } | undefined;
  // Files whose pieces wait for their release before any answer.
  held = new Map<string, Promise<void>>();

  constructor(
    private limit: number,
    lengths: Record<string, number> = {},
  ) {
    this.lengths = new Map(Object.entries(lengths));
  }

  getName() {
    return "fake";
  }

  createRequest(method: string, url: string): HttpRequest {
    const headers: Record<string, string> = {};
    const id = url.split("/").pop() ?? "";
    const respond = (
      status: number,
      header: Record<string, string> = {},
      body = "",
    ): HttpResponse => ({
      getStatus: () => status,
      getHeader: (name) => header[name],
      getBody: () => body,
      getUnderlyingObject: () => null,
    });
    return {
      getMethod: () => method,
      getURL: () => url,
      setHeader: (name, value) => {
        headers[name] = value;
      },
      getHeader: (name) => headers[name],
      setProgressHandler: () => {},
      abort: async () => {},
      getUnderlyingObject: () => null,
      send: async (body: Blob | Uint8Array | null) => {
        const offset = this.offsets.get(id) ?? 0;
        if (method === "HEAD") {
          return respond(200, {
            "Upload-Offset": String(offset),
            "Upload-Length": String(this.lengths.get(id) ?? 0),
          });
        }
        await this.held.get(id);
        const answer = this.answer?.(id);
        if (answer) return respond(answer.status, {}, answer.body);
        const size = body instanceof Blob ? body.size : (body?.byteLength ?? 0);
        if (size > this.limit) {
          this.refused++;
          return respond(413);
        }
        this.pieces.push(size);
        this.offsets.set(id, offset + size);
        return respond(204, { "Upload-Offset": String(offset + size) });
      },
    };
  }
}

const memoryStorage = () => {
  const items = new Map<string, string>();
  return {
    getItem: (k: string) => items.get(k) ?? null,
    setItem: (k: string, v: string) => void items.set(k, v),
    removeItem: (k: string) => void items.delete(k),
  };
};

const uploadOf = (files: { id: number; size: number }[]): UploadResponse => ({
  id: 7,
  created_at: "",
  updated_at: "",
  revision: 0,
  finished_at: null,
  library_id: 1,
  library_path_id: 1,
  books: [],
  files: files.map((f, i) => ({
    id: f.id,
    upload_book_id: null,
    position: i + 1,
    storage_id: `s${f.id}.epub`,
    name: `book${f.id}.epub`,
    folder: "",
    size: f.size,
    modified_at: null,
    status: "waiting",
    problem: null,
    file_type: "epub",
    title: null,
    file_id: null,
    received_bytes: null,
    supplement: false,
    copy_of_file_id: null,
    copy_of_upload_file_id: null,
    copy_answer: null,
    convertible: false,
    converted_file_type: null,
    converted_size: null,
    can_be_main: true,
    asking_copy: false,
    copy_of_book_id: null,
    converted_name: null,
    converted_from: null,
    keeps_original: false,
    upload_audiobook_id: null,
    disc_number: null,
    track_number: null,
    duration_seconds: null,
    track_title: null,
    track_id: null,
    metadata: null,
  })),
  audiobooks: [],
  book_id: null,
  library_books: [],
  outcomes: [],
  reviewing: false,
  review_ready: false,
  needs_review: false,
  matches_skipped: false,
  metadata: "identify",
  questions_left: 0,
  pending: true,
  complete: false,
});

// Reads a browser File as tus-js-client's browser build does.
const blobReader = {
  openFile: async (file: Blob) => ({
    size: file.size,
    slice: async (start: number, end: number) => ({
      value: file.slice(start, end),
      done: end >= file.size,
    }),
    close: () => {},
  }),
};

// Runs the clock until every file is sent or stopped.
const waitUntilSent = async (transfers: Transfers) => {
  for (let i = 0; i < 1000 && transfers.isSending(); i++) {
    await vi.advanceTimersByTimeAsync(100);
  }
  expect(transfers.isSending()).toBe(false);
};

describe("smallerPieceSize", () => {
  it("halves down to just under nginx's default limit", () => {
    const sizes = [FIRST_PIECE_SIZE];
    while (
      smallerPieceSize(sizes[sizes.length - 1]) !== sizes[sizes.length - 1]
    ) {
      sizes.push(smallerPieceSize(sizes[sizes.length - 1]));
    }
    expect(sizes.map((s) => s / 1024)).toEqual([
      16384, 8192, 4096, 2048, 1024, 960,
    ]);
    expect(SMALLEST_PIECE_SIZE).toBeLessThan(MiB);
  });
});

describe("Transfers", () => {
  beforeEach(() => {
    vi.stubGlobal("__APP_VERSION__", "test");
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("sends smaller pieces until a proxy that refuses large ones takes them, then keeps that size", async () => {
    const first = new File([new Uint8Array(3 * MiB)], "book1.epub");
    const second = new File([new Uint8Array(2 * MiB + 10)], "book2.epub");
    const server = new FakeServer(1 * MiB, {
      "s1.epub": first.size,
      "s2.epub": second.size,
    });
    const storage = memoryStorage();
    const transfers = new Transfers({
      httpStack: server,
      fileReader: blobReader,
      startTransfer: async () => {},
      storage,
    });
    const upload = uploadOf([
      { id: 1, size: first.size },
      { id: 2, size: second.size },
    ]);

    transfers.send(upload, [{ file: first, uploadFileId: 1 }]);
    await waitUntilSent(transfers);
    expect(transfers.getSnapshot()[0]).toMatchObject({
      status: "sent",
      sent: first.size,
    });
    // 16, 8, 4, and 2 MiB were refused; 1 MiB pieces got through.
    expect(server.refused).toBe(4);
    expect(transfers.currentPieceSize()).toBe(MiB);
    expect(server.pieces).toEqual([MiB, MiB, MiB]);
    expect(server.offsets.get("s1.epub")).toBe(first.size);

    // The next file of the Upload starts at the size that worked.
    server.refused = 0;
    transfers.send(upload, [{ file: second, uploadFileId: 2 }]);
    await waitUntilSent(transfers);
    expect(server.refused).toBe(0);
    expect(server.offsets.get("s2.epub")).toBe(second.size);

    // So does this Upload after a reload.
    const reloaded = new Transfers({
      httpStack: server,
      fileReader: blobReader,
      startTransfer: async () => {},
      storage,
    });
    reloaded.sync(upload);
    expect(reloaded.currentPieceSize()).toBe(MiB);
  });

  it("continues a file from what arrived before", async () => {
    const server = new FakeServer(16 * MiB, { "s1.epub": 5000 });
    server.offsets.set("s1.epub", 1000);
    const transfers = new Transfers({
      httpStack: server,
      fileReader: blobReader,
      startTransfer: async () => {},
      storage: memoryStorage(),
    });
    const file = new File([new Uint8Array(5000)], "book1.epub");
    const upload = uploadOf([{ id: 1, size: file.size }]);
    upload.files[0].received_bytes = 1000;

    transfers.send(upload, [{ file, uploadFileId: 1 }]);
    await waitUntilSent(transfers);
    expect(server.pieces).toEqual([4000]);
  });

  it("stops a file the server refuses to take, with why", async () => {
    const transfers = new Transfers({
      httpStack: new FakeServer(16 * MiB),
      fileReader: blobReader,
      startTransfer: async () => {
        const { ShishoAPIError } = await import("@/libraries/api");
        throw new ShishoAPIError(
          "There isn't enough free space on the server for this file.",
          "invalid_state",
          422,
        );
      },
      storage: memoryStorage(),
    });
    const file = new File([new Uint8Array(10)], "book1.epub");
    transfers.send(uploadOf([{ id: 1, size: 10 }]), [
      { file, uploadFileId: 1 },
    ]);
    await waitUntilSent(transfers);
    expect(transfers.getSnapshot()[0]).toMatchObject({
      status: "failed",
      error: "There isn't enough free space on the server for this file.",
    });
  });

  it("keeps trying while a proxy answers for a restarting server, saying it's reconnecting", async () => {
    const file = new File([new Uint8Array(5000)], "book1.epub");
    const server = new FakeServer(16 * MiB, { "s1.epub": file.size });
    let failures = 8;
    server.answer = () => (failures-- > 0 ? { status: 502 } : undefined);
    const transfers = new Transfers({
      httpStack: server,
      fileReader: blobReader,
      startTransfer: async () => {},
      storage: memoryStorage(),
    });
    let reconnecting = false;
    transfers.subscribe(() => {
      reconnecting ||= transfers.getSnapshot()[0]?.reconnecting === true;
    });

    transfers.send(uploadOf([{ id: 1, size: file.size }]), [
      { file, uploadFileId: 1 },
    ]);
    await waitUntilSent(transfers);
    expect(reconnecting).toBe(true);
    expect(transfers.getSnapshot()[0].status).toBe("sent");
    expect(transfers.getSnapshot()[0].reconnecting).toBeFalsy();
    expect(server.pieces).toEqual([5000]);
    expect(transfers.currentPieceSize()).toBe(FIRST_PIECE_SIZE);
  });

  it("says in plain words why the server refused a file, and takes it again when chosen again", async () => {
    const file = new File([new Uint8Array(10)], "book1.epub");
    const server = new FakeServer(16 * MiB, { "s1.epub": 10 });
    server.answer = () => ({
      status: 422,
      body: JSON.stringify({
        error: {
          code: "invalid_state",
          message: "This file is no longer waiting to arrive.",
        },
      }),
    });
    const transfers = new Transfers({
      httpStack: server,
      fileReader: blobReader,
      startTransfer: async () => {},
      storage: memoryStorage(),
    });
    const upload = uploadOf([{ id: 1, size: 10 }]);

    transfers.send(upload, [{ file, uploadFileId: 1 }]);
    await waitUntilSent(transfers);
    expect(transfers.getSnapshot()[0]).toMatchObject({
      status: "failed",
      error: "This file is no longer waiting to arrive.",
    });
    expect(transfers.has(1)).toBe(false);

    server.answer = undefined;
    transfers.send(upload, [{ file, uploadFileId: 1 }]);
    await waitUntilSent(transfers);
    expect(transfers.getSnapshot()[0].status).toBe("sent");
  });

  it("starts the next file when the files being sent are taken out", async () => {
    const files = [1, 2, 3].map(
      (id) => new File([new Uint8Array(100)], `book${id}.epub`),
    );
    const server = new FakeServer(16 * MiB, {
      "s1.epub": 100,
      "s2.epub": 100,
      "s3.epub": 100,
    });
    // The first two never get an answer.
    server.held.set("s1.epub", new Promise(() => {}));
    server.held.set("s2.epub", new Promise(() => {}));
    const transfers = new Transfers({
      httpStack: server,
      fileReader: blobReader,
      startTransfer: async () => {},
      storage: memoryStorage(),
    });
    const upload = uploadOf(files.map((_, i) => ({ id: i + 1, size: 100 })));
    transfers.send(
      upload,
      files.map((file, i) => ({ file, uploadFileId: i + 1 })),
    );
    await vi.advanceTimersByTimeAsync(100);
    expect(transfers.getSnapshot().map((t) => t.status)).toEqual([
      "sending",
      "sending",
      "queued",
    ]);

    transfers.sync({ ...upload, files: upload.files.slice(2) });
    await waitUntilSent(transfers);
    expect(server.offsets.get("s3.epub")).toBe(100);
  });

  it("sends the rest of a file taken out partway and then put back", async () => {
    const file = new File([new Uint8Array(5000)], "book1.epub");
    const server = new FakeServer(16 * MiB, { "s1.epub": 5000 });
    let release = () => {};
    server.held.set(
      "s1.epub",
      new Promise<void>((resolve) => {
        release = resolve;
      }),
    );
    const transfers = new Transfers({
      httpStack: server,
      fileReader: blobReader,
      startTransfer: async () => {},
      storage: memoryStorage(),
    });
    const upload = uploadOf([{ id: 1, size: 5000 }]);
    transfers.send(upload, [{ file, uploadFileId: 1 }]);
    await vi.advanceTimersByTimeAsync(100);

    // Taken out while it's being sent: it stops, and isn't counted as sent.
    const removed = {
      ...upload,
      files: [{ ...upload.files[0], status: "removed" as const }],
    };
    transfers.sync(removed);
    expect(transfers.isSending()).toBe(false);
    expect(transfers.getSnapshot()[0].status).not.toBe("sent");

    // Put back, it carries on with the file this tab still holds.
    server.held.delete("s1.epub");
    release();
    transfers.sync(upload);
    expect(transfers.isSending()).toBe(true);
    await waitUntilSent(transfers);
    expect(server.offsets.get("s1.epub")).toBe(5000);
    expect(transfers.getSnapshot()[0].status).toBe("sent");
  });

  it("sends a file once when it's taken out and put back while Shisho is still making it ready", async () => {
    const file = new File([new Uint8Array(5000)], "book1.epub");
    const server = new FakeServer(16 * MiB, { "s1.epub": 5000 });
    let release = () => {};
    server.held.set(
      "s1.epub",
      new Promise<void>((resolve) => {
        release = resolve;
      }),
    );
    // The first start is slow to answer; the next answers at once.
    let answerFirst = () => {};
    let starts = 0;
    const transfers = new Transfers({
      httpStack: server,
      fileReader: blobReader,
      startTransfer: () =>
        starts++ === 0
          ? new Promise<void>((resolve) => {
              answerFirst = resolve;
            })
          : Promise.resolve(),
      storage: memoryStorage(),
    });
    const upload = uploadOf([{ id: 1, size: 5000 }]);
    transfers.send(upload, [{ file, uploadFileId: 1 }]);
    await vi.advanceTimersByTimeAsync(100);

    transfers.sync({
      ...upload,
      files: [{ ...upload.files[0], status: "removed" as const }],
    });
    transfers.sync(upload);
    await vi.advanceTimersByTimeAsync(100);
    // The first start's answer comes after the file was put back.
    answerFirst();
    await vi.advanceTimersByTimeAsync(100);

    server.held.delete("s1.epub");
    release();
    await waitUntilSent(transfers);
    expect(server.pieces).toEqual([5000]);
    expect(transfers.getSnapshot()[0].status).toBe("sent");
  });

  it("tries the size that works after a late refusal of a larger piece", async () => {
    const first = new File([new Uint8Array(2 * MiB)], "book1.epub");
    const second = new File([new Uint8Array(2 * MiB)], "book2.epub");
    // A proxy that takes only the smallest pieces.
    const server = new FakeServer(SMALLEST_PIECE_SIZE, {
      "s1.epub": first.size,
      "s2.epub": second.size,
    });
    let release = () => {};
    server.held.set(
      "s2.epub",
      new Promise<void>((resolve) => {
        release = resolve;
      }),
    );
    const transfers = new Transfers({
      httpStack: server,
      fileReader: blobReader,
      startTransfer: async () => {},
      storage: memoryStorage(),
    });
    transfers.send(
      uploadOf([
        { id: 1, size: first.size },
        { id: 2, size: second.size },
      ]),
      [
        { file: first, uploadFileId: 1 },
        { file: second, uploadFileId: 2 },
      ],
    );
    // The first file finds the smallest size while the second's first
    // piece, sent at the largest, waits for its refusal.
    for (
      let i = 0;
      i < 100 && server.offsets.get("s1.epub") !== first.size;
      i++
    ) {
      await vi.advanceTimersByTimeAsync(100);
    }
    expect(transfers.currentPieceSize()).toBe(SMALLEST_PIECE_SIZE);
    server.held.delete("s2.epub");
    release();
    await waitUntilSent(transfers);
    expect(transfers.getSnapshot()[1].status).toBe("sent");
    expect(server.offsets.get("s2.epub")).toBe(second.size);
  });
});

describe("uploadProgress", () => {
  it("measures the whole Upload, so a file that arrives stays counted", () => {
    const upload = uploadOf([
      { id: 1, size: 100 },
      { id: 2, size: 300 },
      { id: 3, size: 50 },
      { id: 4, size: 70 },
    ]);
    upload.files[0].status = "ready";
    upload.files[1].received_bytes = 100;
    // Taken out, and a type that was never sent, don't count.
    upload.files[2].status = "removed";
    upload.files[3].status = "problem";
    upload.files[3].problem = "unsupported";
    expect(uploadProgress(upload, [])).toEqual({ arrived: 200, total: 400 });
  });
});
