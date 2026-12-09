// For the web app's unit test of bookfile.js.
export interface BookFile {
  size: number;
  read: (offset: number, length: number) => Promise<Uint8Array>;
}
export declare const localFile: (
  url: string,
  size: number,
) => BookFile & { url: string };
export declare const deflatedBytes: (
  file: BookFile,
  offset: number,
  length: number,
) => Promise<Uint8Array>;
export declare const inflated: (bytes: Uint8Array) => Promise<Blob>;
