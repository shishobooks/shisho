// Sends an Upload's files to the server over tus, behind Shisho's own
// routes (ADR 0040). The browser holds the chosen files only in memory, so a
// file whose page was reloaded is sent again from where it stopped once the
// user chooses it again.
//
// Each file is sent in pieces. A reverse proxy in front of Shisho may refuse
// a request body over its limit (nginx's default is 1 MB), so pieces start at
// 16 MiB and halve whenever one is refused or the connection keeps dropping,
// down to just under that default, and the size that worked is kept for the
// rest of the Upload.
import { useSyncExternalStore } from "react";
import * as tus from "tus-js-client";

import {
  API,
  requestErrorMessage,
  ShishoAPIError,
  shishoErrorBody,
} from "@/libraries/api";
import type { UploadFileResponse, UploadResponse } from "@/types";

export const TRANSFER_BASE_PATH = "/api/uploads/transfers/";
export const FIRST_PIECE_SIZE = 16 * 1024 * 1024;
// Just under nginx's default client_max_body_size of 1 MB, leaving room
// for the request's headers.
export const SMALLEST_PIECE_SIZE = 960 * 1024;
// Files sent at once.
const CONCURRENT_TRANSFERS = 2;
// Attempts after a dropped connection before the next try sends smaller
// pieces.
const DROPS_BEFORE_SHRINKING = 2;
// Waits between tries while the server can't be reached, as while it
// restarts or the network is off.
const RETRY_DELAYS = [0, 1000, 3000, 5000];
const OFFLINE_RETRY_MS = 5000;
// How often progress re-renders the page, which can list thousands of files.
const PROGRESS_MS = 250;

/** The piece size to try after a piece of `size` was refused. */
export const smallerPieceSize = (size: number) =>
  Math.max(SMALLEST_PIECE_SIZE, Math.floor(size / 2));

export type TransferStatus =
  // Chosen, waiting its turn.
  | "queued"
  // Being sent.
  | "sending"
  // Sent in full; the server checks it next.
  | "sent"
  // Refused for good, as for too little free space.
  | "failed"
  // Taken out of the Upload partway: sent on from where it stopped if it's
  // put back.
  | "out";

export interface Transfer {
  uploadFileId: number;
  size: number;
  sent: number;
  status: TransferStatus;
  error?: string;
  // Shisho can't be reached, as while offline or restarting: sending
  // continues once it can.
  reconnecting?: boolean;
}

interface Entry {
  file: File;
  storageId: string;
  transfer: Transfer;
  upload?: tus.Upload;
  timer?: ReturnType<typeof setTimeout>;
  // Counts stops, so a start answered after its transfer stopped, as when
  // the file was taken out meanwhile, goes no further.
  run: number;
}

type TusOptions = ConstructorParameters<typeof tus.Upload>[1];

export interface TransfersOptions {
  // Tests replace how requests are sent and files read, since Vitest loads
  // tus-js-client's Node build.
  httpStack?: tus.HttpStack;
  fileReader?: TusOptions["fileReader"];
  startTransfer?: (uploadFileId: number) => Promise<void>;
  storage?: Pick<Storage, "getItem" | "setItem" | "removeItem">;
}

const pieceSizeKey = (uploadId: number) => `shisho.upload.${uploadId}.piece`;

const statusOf = (err: unknown) => {
  if (err instanceof tus.DetailedError) {
    return err.originalResponse?.getStatus() ?? 0;
  }
  return 0;
};

// Whether a refusal may pass, as while the server restarts behind a proxy.
const passing = (status: number) =>
  status === 0 || status === 423 || status >= 500;

// Why a piece was refused, as the server said it, read like any other
// request error.
const refusalOf = (err: unknown) => {
  const res = err instanceof tus.DetailedError ? err.originalResponse : null;
  let body: unknown;
  try {
    body = JSON.parse(res?.getBody() ?? "");
  } catch {
    body = undefined;
  }
  const { code, message } = shishoErrorBody(body);
  return requestErrorMessage(
    new ShishoAPIError(message ?? "", code, res?.getStatus() ?? 0),
    "Shisho couldn't take this file.",
  );
};

/**
 * The files of the user's open Upload that this tab is sending, with how
 * much of each has arrived.
 */
export class Transfers {
  private uploadId: number | null = null;
  private entries = new Map<number, Entry>();
  private listeners = new Set<() => void>();
  private snapshot: Transfer[] = [];
  private pieceSize = FIRST_PIECE_SIZE;
  private onSent?: () => void;

  constructor(private options: TransfersOptions = {}) {}

  /** Called after each file is sent in full, so the page can refresh. */
  setOnSent(fn: (() => void) | undefined) {
    this.onSent = fn;
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  getSnapshot = () => this.snapshot;

  /** The piece size this Upload sends now. */
  currentPieceSize() {
    return this.pieceSize;
  }

  /** Whether any file is still to be sent. */
  isSending() {
    return this.snapshot.some(
      (t) => t.status === "queued" || t.status === "sending",
    );
  }

  /**
   * Whether this tab holds the file to send for an Upload file. A file that
   * failed isn't held, so choosing it again tries it again.
   */
  has(uploadFileId: number) {
    const entry = this.entries.get(uploadFileId);
    return entry !== undefined && entry.transfer.status !== "failed";
  }

  /**
   * Starts sending files of `upload` the user chose. Files already sent or
   * no longer waiting to arrive are left out.
   */
  send(upload: UploadResponse, chosen: { file: File; uploadFileId: number }[]) {
    this.forUpload(upload.id);
    const byId = new Map(upload.files.map((f) => [f.id, f]));
    for (const { file, uploadFileId } of chosen) {
      const remote = byId.get(uploadFileId);
      if (!remote || remote.status !== "waiting") continue;
      if (this.entries.get(uploadFileId)?.transfer.status === "sending") {
        continue;
      }
      const previous = this.entries.get(uploadFileId);
      if (previous) this.stop(previous);
      this.entries.set(uploadFileId, {
        run: (previous?.run ?? 0) + 1,
        file,
        storageId: remote.storage_id,
        transfer: {
          uploadFileId,
          size: remote.size,
          sent: remote.received_bytes ?? 0,
          status: "queued",
        },
      });
    }
    this.changed();
    this.pump();
  }

  /**
   * Follows the Upload as the server has it: transfers of files it no
   * longer waits for stop, a file put back carries on, and a different or
   * no Upload drops them all.
   */
  sync(upload: UploadResponse | null) {
    if (!upload) {
      this.forUpload(null);
      return;
    }
    this.forUpload(upload.id);
    let changed = false;
    for (const remote of upload.files) {
      const entry = this.entries.get(remote.id);
      if (!entry) continue;
      const { status } = entry.transfer;
      if (remote.status === "removed") {
        if (status !== "sent" && status !== "out") {
          this.stop(entry);
          entry.transfer = {
            ...entry.transfer,
            status: "out",
            error: undefined,
            reconnecting: false,
          };
          changed = true;
        }
        continue;
      }
      if (remote.status === "waiting") {
        if (status === "out") {
          this.stop(entry);
          entry.transfer = {
            ...entry.transfer,
            status: "queued",
            sent: remote.received_bytes ?? entry.transfer.sent,
          };
          changed = true;
        }
        continue;
      }
      if (status !== "sent") {
        this.stop(entry);
        entry.transfer = {
          ...entry.transfer,
          status: "sent",
          sent: entry.transfer.size,
        };
        changed = true;
      }
    }
    const ids = new Set(upload.files.map((f) => f.id));
    for (const [id, entry] of this.entries) {
      if (!ids.has(id)) {
        this.stop(entry);
        this.entries.delete(id);
        changed = true;
      }
    }
    if (changed) {
      this.changed();
      // Stopping a transfer frees its turn.
      this.pump();
    }
  }

  /** Stops every transfer, as when the Upload is discarded. */
  clear() {
    this.forUpload(null);
  }

  private forUpload(uploadId: number | null) {
    if (this.uploadId === uploadId) return;
    for (const entry of this.entries.values()) this.stop(entry);
    this.entries.clear();
    if (this.uploadId !== null && uploadId === null) {
      this.storage()?.removeItem(pieceSizeKey(this.uploadId));
    }
    this.uploadId = uploadId;
    const saved =
      uploadId === null
        ? null
        : this.storage()?.getItem(pieceSizeKey(uploadId));
    this.pieceSize = saved
      ? Number(saved) || FIRST_PIECE_SIZE
      : FIRST_PIECE_SIZE;
    this.changed();
  }

  private storage() {
    if (this.options.storage) return this.options.storage;
    try {
      return window.localStorage;
    } catch {
      return undefined;
    }
  }

  private shrink() {
    const next = smallerPieceSize(this.pieceSize);
    if (next === this.pieceSize) return false;
    this.pieceSize = next;
    if (this.uploadId !== null) {
      this.storage()?.setItem(pieceSizeKey(this.uploadId), String(next));
    }
    return true;
  }

  private stop(entry: Entry) {
    entry.run++;
    clearTimeout(entry.timer);
    void entry.upload?.abort();
    entry.upload = undefined;
  }

  private pump() {
    const sending = [...this.entries.values()].filter(
      (e) => e.transfer.status === "sending",
    ).length;
    let room = CONCURRENT_TRANSFERS - sending;
    for (const entry of this.entries.values()) {
      if (room <= 0) return;
      if (entry.transfer.status !== "queued") continue;
      room--;
      void this.start(entry);
    }
  }

  private update(entry: Entry, patch: Partial<Transfer>) {
    entry.transfer = { ...entry.transfer, ...patch };
    this.changed();
  }

  private progressTimer?: ReturnType<typeof setTimeout>;

  // Progress shows a few times a second, not on every event.
  private progress(entry: Entry, sent: number) {
    if (entry.transfer.reconnecting) {
      // Bytes are moving again.
      this.update(entry, { sent, reconnecting: false });
      return;
    }
    entry.transfer = { ...entry.transfer, sent };
    this.progressTimer ??= setTimeout(() => {
      this.progressTimer = undefined;
      this.changed();
    }, PROGRESS_MS);
  }

  private async start(entry: Entry) {
    const uploadId = this.uploadId;
    const run = entry.run;
    const current = () => this.uploadId === uploadId && entry.run === run;
    this.update(entry, { status: "sending", error: undefined });
    try {
      await (this.options.startTransfer ?? defaultStartTransfer)(
        entry.transfer.uploadFileId,
      );
    } catch (err) {
      if (!current()) return;
      // Shisho answered and refused it, as for too little free space.
      // Anything else, a proxy's error page or no answer, is tried again.
      if (err instanceof ShishoAPIError && err.code !== undefined) {
        this.update(entry, {
          status: "failed",
          error: requestErrorMessage(err, "Shisho couldn't take this file."),
        });
      } else {
        // The server couldn't be reached: try again shortly.
        this.update(entry, { status: "queued", reconnecting: true });
        entry.timer = setTimeout(() => this.pump(), OFFLINE_RETRY_MS);
        return;
      }
      this.pump();
      return;
    }
    if (!current()) return;
    this.sendPieces(entry, 0);
  }

  private sendPieces(entry: Entry, drops: number) {
    const uploadId = this.uploadId;
    const pieceSize = this.pieceSize;
    const upload = new tus.Upload(entry.file, {
      uploadUrl: TRANSFER_BASE_PATH + entry.storageId,
      uploadSize: entry.transfer.size,
      chunkSize: pieceSize,
      retryDelays: RETRY_DELAYS,
      storeFingerprintForResuming: false,
      headers: { "X-Version": __APP_VERSION__ },
      // Only when given: an option present but undefined replaces
      // tus-js-client's default.
      ...(this.options.httpStack && { httpStack: this.options.httpStack }),
      ...(this.options.fileReader && { fileReader: this.options.fileReader }),
      // A piece too large for a proxy is refused the same way each time,
      // so it's sent again smaller rather than retried.
      onShouldRetry: (err) => {
        if (!passing(statusOf(err))) return false;
        if (this.uploadId === uploadId && !entry.transfer.reconnecting) {
          this.update(entry, { reconnecting: true });
        }
        return true;
      },
      onProgress: (sent) => {
        if (this.uploadId === uploadId) this.progress(entry, sent);
      },
      onSuccess: () => {
        if (this.uploadId !== uploadId) return;
        entry.upload = undefined;
        this.update(entry, {
          status: "sent",
          sent: entry.transfer.size,
          reconnecting: false,
        });
        this.onSent?.();
        this.pump();
      },
      onError: (err) => {
        if (this.uploadId !== uploadId) return;
        entry.upload = undefined;
        const status = statusOf(err);
        if (status === 413) {
          // Another transfer may have sent smaller pieces since this one
          // started; this one tries that size before any smaller.
          if (pieceSize > this.pieceSize || this.shrink()) {
            this.sendPieces(entry, 0);
          } else {
            this.update(entry, {
              status: "failed",
              error:
                "A proxy in front of Shisho refuses even small pieces of this file. Raise its request body limit.",
            });
            this.pump();
          }
          return;
        }
        if (passing(status)) {
          // The connection keeps dropping, as some proxies do for a body
          // over their limit rather than refusing it: send smaller pieces.
          // A proxy's error while the server restarts passes too, so it's
          // tried again without shrinking.
          // Being offline drops nothing a proxy refused.
          const dropped = status === 0 && navigator.onLine !== false;
          const shrunk =
            dropped && drops + 1 >= DROPS_BEFORE_SHRINKING && this.shrink();
          if (!entry.transfer.reconnecting) {
            this.update(entry, { reconnecting: true });
          }
          entry.timer = setTimeout(
            () => this.sendPieces(entry, shrunk || !dropped ? 0 : drops + 1),
            OFFLINE_RETRY_MS,
          );
          return;
        }
        // The file is no longer waiting to arrive, as when it was taken out
        // or the Upload ended in another tab.
        this.update(entry, {
          status: "failed",
          error: refusalOf(err),
          reconnecting: false,
        });
        this.onSent?.();
        this.pump();
      },
    });
    entry.upload = upload;
    upload.start();
  }

  private changed() {
    this.snapshot = [...this.entries.values()].map((e) => e.transfer);
    for (const listener of this.listeners) listener();
  }
}

const defaultStartTransfer = async (uploadFileId: number) => {
  await API.request("POST", `/uploads/current/files/${uploadFileId}/transfer`);
};

/** This tab's transfers. */
export const transfers = new Transfers();

/** This tab's transfers, re-rendering as they progress. */
export const useTransfers = () =>
  useSyncExternalStore(transfers.subscribe, transfers.getSnapshot);

// Each snapshot's transfers by file, so a page of thousands of files finds
// each one at once.
const sendingById = new WeakMap<Transfer[], Map<number, Transfer>>();

/**
 * How much of each Upload file has arrived: this tab's progress where it's
 * sending the file, else what the server holds.
 */
export const arrivedBytes = (file: UploadFileResponse, sending: Transfer[]) =>
  arrivedWith(file, transferOf(file, sending));

/** arrivedBytes, given this tab's transfer of the file, if any. */
export const arrivedWith = (file: UploadFileResponse, local?: Transfer) =>
  file.status !== "waiting"
    ? file.size
    : Math.max(local?.sent ?? 0, file.received_bytes ?? 0);

/** This tab's transfer of an Upload file, if it's sending it. */
export const transferOf = (file: UploadFileResponse, sending: Transfer[]) => {
  let byId = sendingById.get(sending);
  if (!byId) {
    byId = new Map(sending.map((t) => [t.uploadFileId, t]));
    sendingById.set(sending, byId);
  }
  return byId.get(file.id);
};

/**
 * How much of the whole Upload has arrived, so a file that arrives stays
 * counted. Files taken out, and types that are never sent, aren't counted.
 */
export const uploadProgress = (upload: UploadResponse, sending: Transfer[]) => {
  let arrived = 0;
  let total = 0;
  for (const f of upload.files) {
    if (f.status === "removed") continue;
    if (f.problem === "unsupported" || f.problem === "audio") continue;
    total += f.size;
    arrived += arrivedBytes(f, sending);
  }
  return { arrived, total };
};
