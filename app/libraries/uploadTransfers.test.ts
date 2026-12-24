import type { HttpRequest, HttpResponse, HttpStack } from "tus-js-client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  FIRST_PIECE_SIZE,
  smallerPieceSize,
  SMALLEST_PIECE_SIZE,
  Transfers,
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
    ): HttpResponse => ({
      getStatus: () => status,
      getHeader: (name) => header[name],
      getBody: () => "",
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
  })),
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
});
